package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/store"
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
	ID           string `json:"id"`
	Type         string `json:"type"`
	TmdbID       int    `json:"tmdbid"`
	Name         string `json:"name"`
	Year         string `json:"year"`
	Season       int    `json:"season"`
	TotalEpisode int    `json:"total_episode"`
	LackEpisode  int    `json:"lack_episode"`
	BestVersion  int    `json:"best_version"`
	Promoted     bool   `json:"promoted,omitempty"`
	Filter       string `json:"filter"`
	SavePath     string `json:"save_path"`
	State        string `json:"state"`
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
	SrcPath   string `json:"src_path"`
	DestPath  string `json:"dest_path"`
	Mode      string `json:"mode"`
	MediaType string `json:"media_type"`
	Title     string `json:"title"`
	Year      string `json:"year"`
	TmdbID    int    `json:"tmdbid"`
	Season    int    `json:"season"`
	Episode   int    `json:"episode"`
	Status    bool   `json:"status"`
	ErrMsg    string `json:"errmsg,omitempty"`
}

// MP3ImportOptions configures dry-run preview vs live write.
type MP3ImportOptions struct {
	DryRun bool `json:"dry_run"`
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
	PluginConfigs   int      `json:"plugin_configs"`
	CategoryYAML    bool     `json:"category_yaml"`
	Warnings        []string `json:"warnings,omitempty"`
}

// ImportSnapshotFile loads a JSON snapshot file and imports it idempotently into st.
func ImportSnapshotFile(ctx context.Context, st *store.Store, path string) (ImportReport, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ImportReport{}, err
	}
	var snap MP3Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return ImportReport{}, fmt.Errorf("parse mp3 snapshot: %w", err)
	}
	return ImportSnapshotWithOptions(ctx, st, snap, MP3ImportOptions{})
}

// ImportSnapshot idempotently writes MP3 configuration, directories, subscriptions, sites, and history into SQLite.
func ImportSnapshot(ctx context.Context, st *store.Store, snap MP3Snapshot) (ImportReport, error) {
	return ImportSnapshotWithOptions(ctx, st, snap, MP3ImportOptions{})
}

// ImportSnapshotWithOptions performs atomic, lossless idempotent import or dry-run preview.
func ImportSnapshotWithOptions(ctx context.Context, st *store.Store, snap MP3Snapshot, opts MP3ImportOptions) (ImportReport, error) {
	rep := ImportReport{
		DryRun:   opts.DryRun,
		Warnings: append([]string(nil), snap.Warnings...),
	}
	if st == nil {
		return rep, errors.New("store is nil")
	}

	var tx *sql.Tx
	if !opts.DryRun {
		var err error
		tx, err = st.DB().BeginTx(ctx, nil)
		if err != nil {
			return rep, fmt.Errorf("begin mp3 import tx: %w", err)
		}
		defer tx.Rollback()
	}

	saveStr := func(key, val string) error {
		if strings.TrimSpace(val) == "" || opts.DryRun {
			return nil
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO settings(key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
		`, key, val)
		return err
	}
	saveJSON := func(key string, v any) error {
		if opts.DryRun {
			return nil
		}
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return saveStr(key, string(b))
	}

	// 1. Apply system_settings and extract flat QB/Emby keys.
	for k, v := range snap.SystemSettings {
		key := strings.TrimSpace(k)
		if key == "" || v == nil {
			continue
		}
		rawVal := settingToString(v)
		if strings.TrimSpace(rawVal) == "" {
			continue
		}
		if err := saveStr(key, rawVal); err != nil {
			return rep, fmt.Errorf("save setting %s: %w", key, err)
		}
		rep.SystemSettings++
		if err := extractFlatServiceSettings(saveStr, key, rawVal, opts.DryRun); err != nil {
			return rep, err
		}
	}

	// 2. Apply optional app.env key/values.
	if strings.TrimSpace(snap.AppEnv) != "" {
		for k, v := range ParseAppEnv(snap.AppEnv) {
			if err := saveStr(k, v); err != nil {
				return rep, fmt.Errorf("save app.env %s: %w", k, err)
			}
			rep.SystemSettings++
		}
	}

	// 3. Apply optional category.yaml secondary classification rules.
	if strings.TrimSpace(snap.CategoryYAML) != "" {
		if err := saveStr("category.yaml", snap.CategoryYAML); err != nil {
			return rep, fmt.Errorf("save category.yaml: %w", err)
		}
		rep.CategoryYAML = true
	}

	if len(snap.CustomIdentifiers) > 0 {
		if err := saveJSON("CustomIdentifiers", snap.CustomIdentifiers); err != nil {
			return rep, fmt.Errorf("save CustomIdentifiers: %w", err)
		}
		rep.Identifiers = len(snap.CustomIdentifiers)
	}
	if len(snap.CustomReleaseGroups) > 0 {
		if err := saveJSON("CustomReleaseGroups", snap.CustomReleaseGroups); err != nil {
			return rep, fmt.Errorf("save CustomReleaseGroups: %w", err)
		}
	}
	if len(snap.Customization) > 0 {
		if err := saveJSON("Customization", snap.Customization); err != nil {
			return rep, fmt.Errorf("save Customization: %w", err)
		}
	}
	if len(snap.TorrentsPriority) > 0 {
		if err := saveJSON("TorrentsPriority", snap.TorrentsPriority); err != nil {
			return rep, fmt.Errorf("save TorrentsPriority: %w", err)
		}
	}
	if len(snap.Directories) > 0 {
		if err := saveJSON("Directories", snap.Directories); err != nil {
			return rep, fmt.Errorf("save Directories: %w", err)
		}
	}

	for i, d := range snap.Directories {
		if strings.TrimSpace(d.SrcPath) == "" && strings.TrimSpace(d.DestPath) == "" {
			continue
		}
		if !opts.DryRun {
			id := fmt.Sprintf("mp3-dir-%d", i+1)
			mode := firstNonEmpty(d.TransferType, "link")
			_, err := tx.ExecContext(ctx, `
				INSERT INTO directories(id, name, media_type, src_path, dest_path, transfer_mode, write_nfo, notify, enabled)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)
				ON CONFLICT(id) DO UPDATE SET
					name = excluded.name, media_type = excluded.media_type,
					src_path = excluded.src_path, dest_path = excluded.dest_path,
					transfer_mode = excluded.transfer_mode, write_nfo = excluded.write_nfo, notify = excluded.notify
			`, id, d.Name, d.MediaType, d.SrcPath, d.DestPath, mode, boolToInt(d.Scraping), boolToInt(d.Notify))
			if err != nil {
				return rep, fmt.Errorf("save directory %s: %w", id, err)
			}
		}
		rep.Directories++
	}

	for i, sub := range snap.Subscriptions {
		if strings.TrimSpace(sub.Name) == "" {
			continue
		}
		if !opts.DryRun {
			id := firstNonEmpty(sub.ID, fmt.Sprintf("mp3-sub-%d", i+1))
			state := firstNonEmpty(sub.State, "R")
			_, err := tx.ExecContext(ctx, `
				INSERT INTO subscriptions(id, media_type, tmdb_id, title, year, season, total_episode, lack_episode, best_version, promoted, filter_rule, save_path, state)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(id) DO UPDATE SET
					title = excluded.title, season = excluded.season,
					total_episode = excluded.total_episode, lack_episode = excluded.lack_episode,
					best_version = excluded.best_version, promoted = excluded.promoted,
					filter_rule = excluded.filter_rule, save_path = excluded.save_path,
					state = excluded.state, updated_at = CURRENT_TIMESTAMP
			`, id, sub.Type, sub.TmdbID, sub.Name, sub.Year, sub.Season, sub.TotalEpisode, sub.LackEpisode, sub.BestVersion, boolToInt(sub.Promoted), sub.Filter, sub.SavePath, state)
			if err != nil {
				return rep, fmt.Errorf("save subscription %s: %w", id, err)
			}
		}
		rep.Subscriptions++
	}

	for i, site := range snap.Sites {
		if strings.TrimSpace(site.Name) == "" {
			continue
		}
		if !opts.DryRun {
			id := firstNonEmpty(site.ID, fmt.Sprintf("mp3-site-%d", i+1))
			kind := site.Kind
			if kind == "" {
				if site.RSS != "" {
					kind = "rss"
				} else {
					kind = "prowlarr"
				}
			}
			_, err := tx.ExecContext(ctx, `
				INSERT INTO sites(id, name, kind, rss_url, hr_hours, min_ratio, enabled)
				VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(id) DO UPDATE SET
					name = excluded.name, kind = excluded.kind,
					rss_url = CASE WHEN excluded.rss_url != '' THEN excluded.rss_url ELSE sites.rss_url END,
					hr_hours = excluded.hr_hours, min_ratio = excluded.min_ratio, enabled = excluded.enabled,
					updated_at = CURRENT_TIMESTAMP
			`, id, site.Name, kind, site.RSS, site.HRHours, site.Ratio, boolToInt(site.Enabled))
			if err != nil {
				return rep, fmt.Errorf("save site %s: %w", id, err)
			}
			if site.Cookie != "" || site.UA != "" || site.URL != "" {
				if err := saveJSON("site_meta:"+id, map[string]any{
					"url": site.URL, "cookie": site.Cookie, "ua": site.UA, "proxy": site.Proxy,
				}); err != nil {
					return rep, fmt.Errorf("save site_meta %s: %w", id, err)
				}
			}
		}
		rep.Sites++
	}

	for _, th := range snap.TransferHistory {
		if strings.TrimSpace(th.SrcPath) == "" {
			continue
		}
		if !opts.DryRun {
			var exists int
			err := tx.QueryRowContext(ctx, `SELECT 1 FROM transfer_history WHERE src_path = ? AND dest_path = ? LIMIT 1`, th.SrcPath, th.DestPath).Scan(&exists)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return rep, fmt.Errorf("check transfer_history duplicate: %w", err)
			}
			if exists == 1 {
				continue
			}
			_, err = tx.ExecContext(ctx, `
				INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status, errmsg)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, th.SrcPath, th.DestPath, firstNonEmpty(th.Mode, "link"), th.MediaType, th.Title, th.Year, th.TmdbID, th.Season, th.Episode, boolToInt(th.Status), th.ErrMsg)
			if err != nil {
				return rep, fmt.Errorf("insert transfer_history: %w", err)
			}
		}
		rep.TransferHistory++
	}

	if len(snap.DashboardLayout) > 0 {
		if err := saveJSON("user_config:DashboardGridLayout", snap.DashboardLayout); err != nil {
			return rep, fmt.Errorf("save DashboardGridLayout: %w", err)
		}
	}
	for k, v := range snap.PluginConfigs {
		if err := saveJSON("mp3_plugin:"+k, v); err != nil {
			return rep, fmt.Errorf("save plugin config %s: %w", k, err)
		}
		rep.PluginConfigs++
	}

	if !opts.DryRun {
		if err := tx.Commit(); err != nil {
			return rep, fmt.Errorf("commit mp3 import tx: %w", err)
		}
	}
	return rep, nil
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
