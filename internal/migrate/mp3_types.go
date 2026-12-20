package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// MP3Snapshot represents a lossless exported snapshot from MoviePilot V3 (PostgreSQL or SQLite).
// Compatibility note: retained for lossless migration from MoviePilot V3; retire once cutover completes.
type MP3Snapshot struct {
	CustomIdentifiers   []string             `json:"custom_identifiers,omitempty"`
	CustomReleaseGroups []string             `json:"custom_release_groups,omitempty"`
	Customization       []string             `json:"customization,omitempty"`
	TorrentsPriority    []string             `json:"torrents_priority,omitempty"`
	SystemSettings      map[string]any       `json:"system_settings,omitempty"`
	CategoryYAML        string               `json:"category_yaml,omitempty"`
	AppEnv              string               `json:"app_env,omitempty"`
	Directories         []MP3Directory       `json:"directories,omitempty"`
	Subscriptions       []MP3Subscription    `json:"subscriptions,omitempty"`
	Sites               []MP3Site            `json:"sites,omitempty"`
	TransferHistory     []MP3TransferHistory `json:"transfer_history,omitempty"`
	Users               []MP3User            `json:"users,omitempty"`
	UserConfigs         []MP3UserConfig      `json:"user_configs,omitempty"`
	DashboardLayout     map[string]any       `json:"dashboard_layout,omitempty"`
	PluginConfigs       map[string]any       `json:"plugin_configs,omitempty"`
	Warnings            []string             `json:"warnings,omitempty"`
}

type MP3Directory struct {
	Name          string `json:"name"`
	MediaType     string `json:"media_type"`
	MediaCategory string `json:"media_category,omitempty"`
	SrcPath       string `json:"download_path"`
	DestPath      string `json:"library_path"`
	TransferType  string `json:"transfer_type"`
	MonitorType   string `json:"monitor_type,omitempty"`
	Scraping      bool   `json:"scraping"`
	Notify        bool   `json:"notify"`
}

type MP3Subscription struct {
	ID           string  `json:"id"`
	Type         string  `json:"type"`
	TmdbID       int     `json:"tmdbid"`
	Name         string  `json:"name"`
	Year         string  `json:"year"`
	Season       int     `json:"season"`
	TotalEpisode int     `json:"total_episode"`
	LackEpisode  int     `json:"lack_episode"`
	BestVersion  int     `json:"best_version"`
	Promoted     bool    `json:"promoted,omitempty"`
	Filter       string  `json:"filter"`
	SavePath     string  `json:"save_path"`
	State        string  `json:"state"`
	Poster       string  `json:"poster,omitempty"`
	Backdrop     string  `json:"backdrop,omitempty"`
	Vote         float64 `json:"vote,omitempty"`
	Description  string  `json:"description,omitempty"`
}

type MP3Site struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	URL     string  `json:"url,omitempty"`
	RSS     string  `json:"rss"`
	Cookie  string  `json:"cookie,omitempty"`
	UA      string  `json:"ua,omitempty"`
	Proxy   bool    `json:"proxy,omitempty"`
	HRHours int     `json:"hr_hours"`
	Ratio   float64 `json:"min_ratio"`
	Enabled bool    `json:"is_active"`
}

type MP3TransferHistory struct {
	SrcPath     string `json:"src_path"`
	DestPath    string `json:"dest_path"`
	Mode        string `json:"mode"`
	MediaType   string `json:"media_type"`
	Title       string `json:"title"`
	Year        string `json:"year"`
	TmdbID      int    `json:"tmdbid"`
	Season      int    `json:"season"`
	Episode     int    `json:"episode"`
	Seasons     string `json:"seasons,omitempty"`
	Episodes    string `json:"episodes,omitempty"`
	Status      bool   `json:"status"`
	ErrMsg      string `json:"errmsg,omitempty"`
	Image       string `json:"image,omitempty"`
	Date        string `json:"date,omitempty"`
	SrcStorage  string `json:"src_storage,omitempty"`
	DestStorage string `json:"dest_storage,omitempty"`
	FileSize    int64  `json:"file_size,omitempty"`
	Category    string `json:"category,omitempty"`
}

// MP3ImportOptions configures dry-run preview vs live write.
type MP3ImportOptions struct {
	DryRun bool `json:"dry_run"`
}

type MP3User struct {
	ID             int64          `json:"id,omitempty"`
	Name           string         `json:"name"`
	Email          string         `json:"email,omitempty"`
	HashedPassword string         `json:"hashed_password,omitempty"`
	IsActive       bool           `json:"is_active"`
	IsSuperuser    bool           `json:"is_superuser"`
	Avatar         string         `json:"avatar,omitempty"`
	IsOTP          bool           `json:"is_otp,omitempty"`
	Permissions    map[string]any `json:"permissions,omitempty"`
	Settings       map[string]any `json:"settings,omitempty"`
}

type MP3UserConfig struct {
	Username string `json:"username"`
	Key      string `json:"key"`
	Value    any    `json:"value"`
}

// ImportReport counts items migrated from a MoviePilot V3 snapshot or SQLite database.
type ImportReport struct {
	DryRun          bool     `json:"dry_run"`
	Identifiers     int      `json:"identifiers"`
	SystemSettings  int      `json:"system_settings"`
	Directories     int      `json:"directories"`
	Subscriptions   int      `json:"subscriptions"`
	Sites           int      `json:"sites"`
	TransferHistory int      `json:"transfer_history"`
	Users           int      `json:"users"`
	PluginConfigs   int      `json:"plugin_configs"`
	CategoryYAML    bool     `json:"category_yaml"`
	Warnings        []string `json:"warnings,omitempty"`
}

func parseMP3Number(raw string, fallback int) int {
	if fallback > 0 {
		return fallback
	}
	var digits strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		} else if digits.Len() > 0 {
			break
		}
	}
	if digits.Len() == 0 {
		return 0
	}
	n := 0
	for _, r := range digits.String() {
		n = n*10 + int(r-'0')
	}
	return n
}

func settingToString(v any) string {
	switch tv := v.(type) {
	case string:
		return tv
	default:
		b, err := json.Marshal(tv)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

func extractFlatServiceSettings(saveStr func(string, string) error, key, raw string, dryRun bool) error {
	if dryRun {
		return nil
	}
	switch key {
	case "Downloaders":
		var list []struct {
			Type    string         `json:"type"`
			Enabled bool           `json:"enabled"`
			Config  map[string]any `json:"config"`
		}
		if json.Unmarshal([]byte(raw), &list) == nil {
			for _, d := range list {
				if !d.Enabled || !strings.EqualFold(d.Type, "qbittorrent") {
					continue
				}
				if h, _ := d.Config["host"].(string); strings.TrimSpace(h) != "" {
					if err := saveStr("QB_HOST", strings.TrimSpace(h)); err != nil {
						return err
					}
				}
				if u, _ := d.Config["username"].(string); strings.TrimSpace(u) != "" {
					if err := saveStr("QB_USER", strings.TrimSpace(u)); err != nil {
						return err
					}
				}
				if p, _ := d.Config["password"].(string); strings.TrimSpace(p) != "" {
					if err := saveStr("QB_PASSWORD", strings.TrimSpace(p)); err != nil {
						return err
					}
				}
				break
			}
		}
	case "MediaServers":
		var list []struct {
			Type    string         `json:"type"`
			Enabled bool           `json:"enabled"`
			Config  map[string]any `json:"config"`
		}
		if json.Unmarshal([]byte(raw), &list) == nil {
			for _, s := range list {
				if !s.Enabled || !strings.EqualFold(s.Type, "emby") {
					continue
				}
				if h, _ := s.Config["host"].(string); strings.TrimSpace(h) != "" {
					if err := saveStr("EMBY_HOST", strings.TrimSpace(h)); err != nil {
						return err
					}
				}
				if k, _ := s.Config["apikey"].(string); strings.TrimSpace(k) != "" {
					if err := saveStr("EMBY_API_KEY", strings.TrimSpace(k)); err != nil {
						return err
					}
				}
				break
			}
		}
	}
	return nil
}

func sqliteTableExists(ctx context.Context, db *sql.DB, table string) (bool, error) {
	var name string
	err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return name == table, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
