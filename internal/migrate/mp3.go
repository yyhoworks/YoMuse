package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/yyhoworks/YoMovie/internal/store"
)

// MP3Snapshot represents a read-only exported JSON snapshot from MoviePilot V3 PostgreSQL.
// Compatibility note: retained only for one-time migration from MoviePilot V3;
// retire once all NAS production instances have completed cutover.
type MP3Snapshot struct {
	CustomIdentifiers   []string               `json:"custom_identifiers"`
	CustomReleaseGroups []string               `json:"custom_release_groups"`
	Customization       []string               `json:"customization"`
	TorrentsPriority    []string               `json:"torrents_priority"`
	Directories         []MP3Directory         `json:"directories"`
	Subscriptions       []MP3Subscription      `json:"subscriptions"`
	Sites               []MP3Site              `json:"sites"`
	DashboardLayout     map[string]any         `json:"dashboard_layout,omitempty"`
	PluginConfigs       map[string]any         `json:"plugin_configs,omitempty"`
}

type MP3Directory struct {
	Name         string `json:"name"`
	MediaType    string `json:"media_type"`
	SrcPath      string `json:"download_path"`
	DestPath     string `json:"library_path"`
	TransferType string `json:"transfer_type"`
	Scraping     bool   `json:"scraping"`
	Notify       bool   `json:"notify"`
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
	Filter       string `json:"filter"`
	SavePath     string `json:"save_path"`
	State        string `json:"state"`
}

type MP3Site struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	RSS     string  `json:"rss"`
	HRHours int     `json:"hr_hours"`
	Ratio   float64 `json:"min_ratio"`
	Enabled bool    `json:"is_active"`
}

// ImportReport counts items migrated from a MoviePilot V3 snapshot.
type ImportReport struct {
	Identifiers   int `json:"identifiers"`
	Directories   int `json:"directories"`
	Subscriptions int `json:"subscriptions"`
	Sites         int `json:"sites"`
	PluginConfigs int `json:"plugin_configs"`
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
	return ImportSnapshot(ctx, st, snap)
}

// ImportSnapshot idempotently writes MP3 configuration, directories, subscriptions, and sites into SQLite.
func ImportSnapshot(ctx context.Context, st *store.Store, snap MP3Snapshot) (ImportReport, error) {
	var rep ImportReport
	if st == nil {
		return rep, errors.New("store is nil")
	}
	saveJSON := func(key string, v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return st.SetSetting(ctx, key, string(b))
	}
	if len(snap.CustomIdentifiers) > 0 {
		if err := saveJSON("CustomIdentifiers", snap.CustomIdentifiers); err != nil {
			return rep, err
		}
		rep.Identifiers = len(snap.CustomIdentifiers)
	}
	if len(snap.CustomReleaseGroups) > 0 {
		_ = saveJSON("CustomReleaseGroups", snap.CustomReleaseGroups)
	}
	if len(snap.Customization) > 0 {
		_ = saveJSON("Customization", snap.Customization)
	}
	if len(snap.TorrentsPriority) > 0 {
		_ = saveJSON("TorrentsPriority", snap.TorrentsPriority)
	}
	for i, d := range snap.Directories {
		id := fmt.Sprintf("mp3-dir-%d", i+1)
		mode := d.TransferType
		if mode == "" {
			mode = "link"
		}
		nfo := 0
		if d.Scraping {
			nfo = 1
		}
		notify := 1
		if !d.Notify {
			notify = 0
		}
		_, err := st.DB().ExecContext(ctx, `
			INSERT INTO directories(id, name, media_type, src_path, dest_path, transfer_mode, write_nfo, notify, enabled)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name, media_type = excluded.media_type,
				src_path = excluded.src_path, dest_path = excluded.dest_path,
				transfer_mode = excluded.transfer_mode, write_nfo = excluded.write_nfo, notify = excluded.notify
		`, id, d.Name, d.MediaType, d.SrcPath, d.DestPath, mode, nfo, notify)
		if err != nil {
			return rep, err
		}
		rep.Directories++
	}
	for i, sub := range snap.Subscriptions {
		id := strings.TrimSpace(sub.ID)
		if id == "" {
			id = fmt.Sprintf("mp3-sub-%d", i+1)
		}
		state := sub.State
		if state == "" {
			state = "R"
		}
		_, err := st.DB().ExecContext(ctx, `
			INSERT INTO subscriptions(id, media_type, tmdb_id, title, year, season, total_episode, lack_episode, best_version, filter_rule, save_path, state)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				title = excluded.title, season = excluded.season,
				total_episode = excluded.total_episode, lack_episode = excluded.lack_episode,
				best_version = excluded.best_version, filter_rule = excluded.filter_rule,
				save_path = excluded.save_path, state = excluded.state, updated_at = CURRENT_TIMESTAMP
		`, id, sub.Type, sub.TmdbID, sub.Name, sub.Year, sub.Season, sub.TotalEpisode, sub.LackEpisode, sub.BestVersion, sub.Filter, sub.SavePath, state)
		if err != nil {
			return rep, err
		}
		rep.Subscriptions++
	}
	for i, site := range snap.Sites {
		id := strings.TrimSpace(site.ID)
		if id == "" {
			id = fmt.Sprintf("mp3-site-%d", i+1)
		}
		kind := site.Kind
		if kind == "" {
			if site.RSS != "" {
				kind = "rss"
			} else {
				kind = "prowlarr"
			}
		}
		en := 0
		if site.Enabled {
			en = 1
		}
		_, err := st.DB().ExecContext(ctx, `
			INSERT INTO sites(id, name, kind, rss_url, hr_hours, min_ratio, enabled)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name, kind = excluded.kind, rss_url = excluded.rss_url,
				hr_hours = excluded.hr_hours, min_ratio = excluded.min_ratio, enabled = excluded.enabled
		`, id, site.Name, kind, site.RSS, site.HRHours, site.Ratio, en)
		if err != nil {
			return rep, err
		}
		rep.Sites++
	}
	if len(snap.DashboardLayout) > 0 {
		raw, _ := json.Marshal(snap.DashboardLayout)
		_, _ = st.DB().ExecContext(ctx, `
			INSERT INTO user_configs(key, value, updated_at) VALUES ('DashboardGridLayout', ?, CURRENT_TIMESTAMP)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
		`, string(raw))
	}
	for k, v := range snap.PluginConfigs {
		if err := saveJSON("PLUGIN_"+k, v); err == nil {
			rep.PluginConfigs++
		}
	}
	return rep, nil
}

// RegisterRoute mounts POST /api/v1/system/import-mp3 for one-click Web UI import.
func RegisterRoute(mux *http.ServeMux, st *store.Store, onImported func(context.Context)) {
	mux.HandleFunc("POST /api/v1/system/import-mp3", func(w http.ResponseWriter, r *http.Request) {
		var snap MP3Snapshot
		if err := json.NewDecoder(r.Body).Decode(&snap); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "无效的 MP3 导出快照 JSON"})
			return
		}
		rep, err := ImportSnapshot(r.Context(), st, snap)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": err.Error()})
			return
		}
		if onImported != nil {
			onImported(r.Context())
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": rep})
	})
}
