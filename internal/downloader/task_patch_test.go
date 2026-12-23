package downloader

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestPatchTaskDispatchesToTransmissionAndNeverHitsQB(t *testing.T) {
	var qbMu sync.Mutex
	qbHit := false
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		qbMu.Lock()
		qbHit = true
		qbMu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer qbSrv.Close()

	var trMu sync.Mutex
	trMethods := []string{}
	var lastSetArgs map[string]any
	trSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method    string         `json:"method"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		trMu.Lock()
		trMethods = append(trMethods, req.Method)
		if req.Method == "torrent-set" {
			lastSetArgs = req.Arguments
		}
		trMu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "torrent-get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"torrents": []map[string]any{{
						"id":         42,
						"hashString": "abc123",
						"labels":     []string{"existing"},
						"trackers":   []map[string]any{{"id": 1, "tier": 0, "announce": "https://old.example.test/announce"}},
					}},
				},
			})
		case "session-get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result":    "success",
				"arguments": map[string]any{"rpc-version": 17},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success", "arguments": map[string]any{}})
		}
	}))
	defer trSrv.Close()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "dl.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	dlCfg, _ := json.Marshal([]map[string]any{
		{"name": "QB-Main", "type": "qbittorrent", "enabled": true, "default": true, "config": map[string]any{"host": qbSrv.URL}},
		{"name": "TR-Main", "type": "transmission", "enabled": true, "default": false, "config": map[string]any{"host": trSrv.URL}},
	})
	if err := st.SetSetting(t.Context(), "Downloaders", string(dlCfg)); err != nil {
		t.Fatal(err)
	}

	svc := New(st)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	payload := map[string]any{
		"downloader":         "TR-Main",
		"save_path":          "/downloads/movies",
		"tags":               []string{"hd"},
		"trackers":           []string{"https://new.example.test/announce"},
		"download_limit":     512,
		"ratio_limit":        2.5,
		"seeding_time_limit": 120,
	}
	raw, _ := json.Marshal(payload)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/download/abc123", bytes.NewReader(raw))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	qbMu.Lock()
	if qbHit {
		qbMu.Unlock()
		t.Fatal("Transmission patch unexpectedly sent HTTP traffic to qBittorrent")
	}
	qbMu.Unlock()

	trMu.Lock()
	defer trMu.Unlock()
	if len(trMethods) < 4 {
		t.Fatalf("expected Transmission RPC calls, got %v", trMethods)
	}
	if lastSetArgs["downloadLimit"] == nil || lastSetArgs["seedRatioLimit"] == nil || lastSetArgs["seedIdleLimit"] == nil {
		t.Fatalf("expected Transmission limits in final torrent-set, got %+v", lastSetArgs)
	}

	// Explicit category edit on Transmission must report failure without hitting qB.
	catRec := httptest.NewRecorder()
	catReq := httptest.NewRequest(http.MethodPatch, "/api/v1/download/abc123", bytes.NewBufferString(`{"downloader":"TR-Main","category":"电影"}`))
	mux.ServeHTTP(catRec, catReq)
	if catRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 when only unsupported Transmission category is edited, got %d: %s", catRec.Code, catRec.Body.String())
	}
}

func TestPatchQBitCategoryAutoCreatesOn409(t *testing.T) {
	createdCats := map[string]bool{}
	setAttempts := 0
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/createCategory":
			_ = r.ParseForm()
			createdCats[r.FormValue("category")] = true
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/setCategory":
			_ = r.ParseForm()
			setAttempts++
			cat := r.FormValue("category")
			if cat != "" && !createdCats[cat] {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer qbSrv.Close()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	_ = st.SetSetting(t.Context(), "QB_HOST", qbSrv.URL)

	svc := New(st)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/download/hash99", bytes.NewBufferString(`{"category":"新分类4K"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("M6: expected 200 after auto-creating category on 409, got %d: %s", rec.Code, rec.Body.String())
	}
	if !createdCats["新分类4K"] || setAttempts != 2 {
		t.Fatalf("M6: expected createCategory + retry setCategory, created=%v attempts=%d", createdCats, setAttempts)
	}
}
