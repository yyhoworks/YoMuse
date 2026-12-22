package downloader

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestReplaceTrackersAndLinkedDeleteAcrossQBAndTR(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "dl.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Prepare local media files on disk for partial vs full torrent delete checks.
	dirMulti := filepath.Join(tmp, "dl", "ShowPack")
	_ = os.MkdirAll(dirMulti, 0o755)
	ep1 := filepath.Join(dirMulti, "E01.mkv")
	ep2 := filepath.Join(dirMulti, "E02.mkv")
	_ = os.WriteFile(ep2, []byte("still-here"), 0o644) // ep1 already deleted, ep2 remains!

	dirSingle := filepath.Join(tmp, "dl", "MovieOne")
	_ = os.MkdirAll(dirSingle, 0o755)
	movieFile := filepath.Join(dirSingle, "Movie.mkv") // already deleted!

	var mu sync.Mutex
	var qbEdited, trEdited, trStopped, trRemoved, qbDeleted []string

	// Mock qBittorrent (paused torrent with empty main tracker field!)
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]Torrent{
				{Hash: "qbhash1", Name: "MovieOne", SavePath: filepath.Join(tmp, "dl"), ContentPath: movieFile, Tracker: "", State: "stoppedUP"},
			})
		case "/api/v2/torrents/trackers":
			_ = json.NewEncoder(w).Encode([]TrackerDetail{
				{URL: "https://old.example.test/announce.php?passkey=secret123"},
			})
		case "/api/v2/torrents/editTracker":
			_ = r.ParseForm()
			mu.Lock()
			qbEdited = append(qbEdited, r.FormValue("hash")+"->"+r.FormValue("newUrl"))
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/files":
			_ = json.NewEncoder(w).Encode([]qbFileEntry{{Name: "MovieOne/Movie.mkv", Size: 100}})
		case "/api/v2/torrents/delete":
			_ = r.ParseForm()
			mu.Lock()
			qbDeleted = append(qbDeleted, r.FormValue("hashes"))
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer qbSrv.Close()

	// Mock Transmission RPC with 409 session handshake!
	trSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Transmission-Session-Id") != "sid-test-123" {
			w.Header().Set("X-Transmission-Session-Id", "sid-test-123")
			w.WriteHeader(http.StatusConflict)
			return
		}
		var req struct {
			Method    string         `json:"method"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "session-get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result":    "success",
				"arguments": map[string]any{"rpc-version": 17},
			})
		case "torrent-get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"torrents": []trTorrent{
						{
							ID:          7,
							HashString:  "trhash1",
							Name:        "ShowPack",
							DownloadDir: filepath.Join(tmp, "dl"),
							Files:       []trFile{{Name: "ShowPack/E01.mkv", Length: 50}, {Name: "ShowPack/E02.mkv", Length: 50}},
							Trackers:    []trTracker{{ID: 1, Tier: 0, Announce: "https://old.example.test/announce?passkey=abc"}},
						},
					},
				},
			})
		case "torrent-set":
			mu.Lock()
			if tl, ok := req.Arguments["trackerList"].(string); ok {
				trEdited = append(trEdited, "trackerList:"+tl)
			} else if trp, ok := req.Arguments["trackerReplace"]; ok {
				b, _ := json.Marshal(trp)
				trEdited = append(trEdited, "trackerReplace:"+string(b))
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		case "torrent-stop":
			mu.Lock()
			b, _ := json.Marshal(req.Arguments["ids"])
			trStopped = append(trStopped, string(b))
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		case "torrent-remove":
			mu.Lock()
			b, _ := json.Marshal(req.Arguments["ids"])
			trRemoved = append(trRemoved, string(b))
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "unsupported"})
		}
	}))
	defer trSrv.Close()

	// Configure both QB and TR in Downloaders setting.
	dlsJSON, _ := json.Marshal([]map[string]any{
		{"name": "MainQB", "type": "qbittorrent", "enabled": true, "default": true, "config": map[string]any{"host": qbSrv.URL, "username": "u", "password": "p"}},
		{"name": "MainTR", "type": "transmission", "enabled": true, "default": false, "config": map[string]any{"host": trSrv.URL, "username": "u", "password": "p"}},
	})
	_ = st.SetSetting(ctx, "Downloaders", string(dlsJSON))

	svc := New(st)

	// 1. Dry-run tracker replace across BOTH QB (empty tr.Tracker!) and TR.
	dryRep, err := svc.ReplaceTrackersDetailed(ctx, TrackerReplaceRequest{
		RulesText: "old.example.test|new.example.test",
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if dryRep.Scanned != 2 || dryRep.Matched != 2 || dryRep.Updated != 0 {
		t.Fatalf("unexpected dry-run report: %#v", dryRep)
	}
	for _, it := range dryRep.Items {
		if strings.Contains(it.OrigURL, "secret123") || strings.Contains(it.OrigURL, "passkey=abc") {
			t.Fatalf("expected passkey masked in preview, got %s", it.OrigURL)
		}
	}

	// 2. Real execute across QB + TR.
	rep, err := svc.ReplaceTrackersDetailed(ctx, TrackerReplaceRequest{
		RulesText: "old.example.test|new.example.test",
		DryRun:    false,
	})
	if err != nil {
		t.Fatalf("real replace failed: %v", err)
	}
	if rep.Updated != 2 || len(qbEdited) != 1 || len(trEdited) != 1 {
		t.Fatalf("expected 1 QB + 1 TR updated, got rep=%#v qb=%v tr=%v", rep, qbEdited, trEdited)
	}

	// 3. Linked delete: partial file on TR (ep1 deleted, ep2 remains) -> MUST STOP, not remove.
	trAct := svc.HandleLinkedFileDeleted(ctx, ep1, true)
	if len(trAct.StoppedHashes) != 1 || len(trAct.DeletedHashes) != 0 || len(trStopped) != 1 || len(trRemoved) != 0 {
		t.Fatalf("expected TR partial delete to stop only, got act=%#v stopped=%v removed=%v", trAct, trStopped, trRemoved)
	}

	// 4. Linked delete: single-file torrent on QB (all media gone) -> MUST DELETE torrent task.
	qbAct := svc.HandleLinkedFileDeleted(ctx, movieFile, true)
	if len(qbAct.DeletedHashes) != 1 || len(qbDeleted) != 1 {
		t.Fatalf("expected QB full delete to remove torrent, got act=%#v deleted=%v", qbAct, qbDeleted)
	}

	// 5. Fail-closed H&R protection: when a configured downloader is unreachable, MUST return protected=true.
	qbSrv.Close()
	if prot, reason := svc.InspectLinkedFileHRProtection(ctx, movieFile); !prot || reason == "" {
		t.Fatalf("expected fail-closed H&R protection when downloader is unreachable, got prot=%v reason=%q", prot, reason)
	}
}

func TestSandboxRemoveTorrentsEnforcesHRAndExemptGuardrails(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "sandbox_rm.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	var qbDeletedHashes []string
	var qbDeletedFiles bool
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"hash": "h-safe", "name": "Normal.Movie.2025", "tags": "movie", "tracker": "https://normal.example.test/announce"},
				{"hash": "h-hr-tag", "name": "HR.Tagged.2025", "tags": "HR,movie", "tracker": "https://normal.example.test/announce"},
				{"hash": "h-hr-rec", "name": "HR.Record.2025", "tags": "movie", "tracker": "https://normal.example.test/announce"},
				{"hash": "h-exempt", "name": "Keep.Seeding.2025", "tags": "保种,movie", "tracker": "https://normal.example.test/announce"},
			})
		case "/api/v2/torrents/delete":
			_ = r.ParseForm()
			qbDeletedHashes = append(qbDeletedHashes, strings.Split(r.FormValue("hashes"), "|")...)
			qbDeletedFiles = r.FormValue("deleteFiles") == "true"
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer qbSrv.Close()

	var trRemoved []string
	trSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Method string         `json:"method"`
			Args   map[string]any `json:"arguments"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body.Method {
		case "torrent-get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"torrents": []map[string]any{
						{"hashString": "tr-safe", "name": "TR.Safe", "labels": []string{"done"}, "trackers": []map[string]any{{"announce": "https://normal.example.test/announce"}}},
						{"hashString": "tr-keep", "name": "TR.Keep", "labels": []string{"keep"}, "trackers": []map[string]any{{"announce": "https://normal.example.test/announce"}}},
					},
				},
			})
		case "torrent-remove":
			if ids, ok := body.Args["ids"].([]any); ok {
				for _, id := range ids {
					trRemoved = append(trRemoved, id.(string))
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		}
	}))
	defer trSrv.Close()

	dlsJSON, _ := json.Marshal([]map[string]any{
		{"name": "QB-1", "type": "qbittorrent", "enabled": true, "default": true, "config": map[string]any{"host": qbSrv.URL}},
		{"name": "TR-1", "type": "transmission", "enabled": true, "config": map[string]any{"host": trSrv.URL}},
	})
	_ = st.SetSetting(ctx, "Downloaders", string(dlsJSON))
	// Persist an H&R record for h-hr-rec.
	_ = st.SetSetting(ctx, settingKeyHRRecords, `{"h-hr-rec":{"hash":"h-hr-rec","title":"HR.Record.2025","explicit_hr":true}}`)

	svc := New(st)

	// 1. QB with RespectHR=true: only h-safe deleted; h-hr-tag & h-hr-rec -> SkippedHR; h-exempt -> SkippedExempt; h-missing -> NotFound.
	res, err := svc.SandboxRemoveTorrents(ctx, "qbittorrent", []string{"h-safe", "h-hr-tag", "h-hr-rec", "h-exempt", "h-missing"}, SandboxRemoveOptions{DeleteFiles: false, RespectHR: true}, "test_script")
	if err != nil {
		t.Fatalf("SandboxRemoveTorrents QB (RespectHR=true): %v", err)
	}
	if len(res.Deleted) != 1 || res.Deleted[0] != "h-safe" || qbDeletedFiles {
		t.Fatalf("expected only h-safe deleted (deleteFiles=false), got res=%#v deleteFiles=%v", res, qbDeletedFiles)
	}
	if len(res.SkippedHR) != 2 || len(res.SkippedExempt) != 1 || len(res.NotFound) != 1 {
		t.Fatalf("unexpected guardrail buckets: %#v", res)
	}
	if len(qbDeletedHashes) != 1 || qbDeletedHashes[0] != "h-safe" {
		t.Fatalf("expected only h-safe sent to QB delete API, got %v", qbDeletedHashes)
	}

	// 1b. Optional HR probe helper + direct delete when RespectHR=false.
	prot, reason, err := svc.SandboxCheckHRProtected(ctx, "qbittorrent", "h-hr-tag")
	if err != nil || !prot || reason == "" {
		t.Fatalf("expected h-hr-tag protected, got prot=%v reason=%q err=%v", prot, reason, err)
	}
	directRes, err := svc.SandboxRemoveTorrents(ctx, "qbittorrent", []string{"h-exempt"}, SandboxRemoveOptions{DeleteFiles: true, RespectHR: false}, "test_script")
	if err != nil || len(directRes.Deleted) != 1 || !qbDeletedFiles {
		t.Fatalf("expected RespectHR=false direct delete to succeed with deleteFiles=true, got res=%#v err=%v", directRes, err)
	}

	// 2. TR with RespectHR=true: only tr-safe deleted; tr-keep skipped by default exclude_tags ("keep").
	trRes, err := svc.SandboxRemoveTorrents(ctx, "transmission", []string{"tr-safe", "tr-keep"}, SandboxRemoveOptions{DeleteFiles: false, RespectHR: true}, "test_script")
	if err != nil {
		t.Fatalf("SandboxRemoveTorrents TR: %v", err)
	}
	if len(trRes.Deleted) != 1 || trRes.Deleted[0] != "tr-safe" || len(trRes.SkippedExempt) != 1 || len(trRemoved) != 1 {
		t.Fatalf("unexpected TR sandbox remove result: res=%#v removed=%v", trRes, trRemoved)
	}

	// 3. Fail-closed when RespectHR=true and guard store JSON is corrupted.
	_ = st.SetSetting(ctx, settingKeyHRRecords, `{bad-json`)
	if _, err := svc.SandboxRemoveTorrents(ctx, "qbittorrent", []string{"h-safe"}, SandboxRemoveOptions{RespectHR: true}, "test_script"); err == nil {
		t.Fatalf("expected fail-closed error when HR records JSON is corrupted")
	}
	_ = st.SetSetting(ctx, settingKeyHRRecords, `{}`)

	// 4. AddTorrentSandbox blocks IPv4-mapped IPv6 cloud metadata address.
	if err := svc.AddTorrentSandbox(ctx, SandboxAddTorrentInput{
		Downloader: "qbittorrent",
		URL:        "http://[::ffff:169.254.169.254]/secret.torrent",
	}); err == nil {
		t.Fatalf("expected IPv4-mapped IPv6 metadata URL to be blocked")
	}

	// 5. Fail-closed when RespectHR=true and QB is down.
	qbSrv.Close()
	if _, err := svc.SandboxRemoveTorrents(ctx, "qbittorrent", []string{"h-safe"}, SandboxRemoveOptions{RespectHR: true}, "test_script"); err == nil {
		t.Fatalf("expected fail-closed error when QB is unreachable")
	}
}
