package downloader

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestTransmissionCorePushListAndControl(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	var addedFilename string
	var appliedLabels []string
	var stoppedIDs []string
	trSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Transmission-Session-Id") != "sid-123" {
			w.Header().Set("X-Transmission-Session-Id", "sid-123")
			w.WriteHeader(http.StatusConflict)
			return
		}
		var req struct {
			Method    string         `json:"method"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "torrent-add":
			addedFilename, _ = req.Arguments["filename"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"torrent-added": map[string]any{"hashString": "tr-hash-001"},
				},
			})
		case "torrent-set":
			if raw, ok := req.Arguments["labels"].([]any); ok {
				for _, v := range raw {
					if s, ok := v.(string); ok {
						appliedLabels = append(appliedLabels, s)
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		case "torrent-get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"torrents": []map[string]any{{
						"hashString":  "tr-hash-001",
						"name":        "Demo.Movie.2025.2160p.mkv",
						"status":      6,
						"percentDone": 1.0,
						"totalSize":   4200000000,
						"downloadDir": "/downloads/movies",
						"labels":      []string{"YOMUSE", "电影"},
					}},
				},
			})
		case "torrent-stop":
			if ids, ok := req.Arguments["ids"].([]any); ok {
				for _, v := range ids {
					if s, ok := v.(string); ok {
						stoppedIDs = append(stoppedIDs, s)
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		}
	}))
	defer trSrv.Close()

	dlsJSON, _ := json.Marshal([]map[string]any{{
		"name":    "Transmission-Main",
		"type":    "transmission",
		"enabled": true,
		"default": true,
		"config":  map[string]any{"host": trSrv.URL, "username": "demo_user", "password": "secret"},
	}})
	_ = st.SetSetting(ctx, "Downloaders", string(dlsJSON))

	svc := New(st)
	if err := svc.AddTorrentWithMeta(ctx, TorrentAddInput{
		TorrentURL: "magnet:?xt=urn:btih:0123456789abcdef",
		Title:      "Demo.Movie.2025.2160p",
		SavePath:   "/downloads/movies",
		Category:   "电影",
		SiteTag:    "DemoPT",
		MediaTag:   "电影",
	}); err != nil {
		t.Fatalf("AddTorrentWithMeta to Transmission failed: %v", err)
	}
	if addedFilename != "magnet:?xt=urn:btih:0123456789abcdef" || len(appliedLabels) == 0 {
		t.Fatalf("unexpected TR add result: file=%q labels=%v", addedFilename, appliedLabels)
	}

	all, err := svc.ListAllTorrents(ctx)
	if err != nil || len(all) != 1 || all[0].Hash != "tr-hash-001" || all[0].State != "uploading" || all[0].Progress != 1.0 {
		t.Fatalf("unexpected ListAllTorrents from TR: err=%v list=%+v", err, all)
	}

	if err := svc.ControlTorrent(ctx, "tr-hash-001", "stop", false); err != nil || len(stoppedIDs) != 1 || stoppedIDs[0] != "tr-hash-001" {
		t.Fatalf("ControlTorrent stop on TR failed: err=%v ids=%v", err, stoppedIDs)
	}
}
