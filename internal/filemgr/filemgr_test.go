package filemgr

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestCloudStorageDeleteNeverTouchesLocalFilesystem(t *testing.T) {
	tmp := t.TempDir()
	victim := filepath.Join(tmp, "keep-me.mkv")
	if err := os.WriteFile(victim, []byte("precious"), 0o644); err != nil {
		t.Fatalf("seed victim: %v", err)
	}

	svc := New(nil, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	body := `{"storage":"cloud:acc-115","path":"` + filepath.ToSlash(victim) + `"}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/storage/delete", bytes.NewBufferString(body)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting cloud local delete, got %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatalf("local file was deleted by cloud storage request!")
	}
}

func TestLocalFileManagerCRUDAndOptions(t *testing.T) {
	ctx := t.Context()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "fm.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO directories(id, name, media_type, src_path, dest_path, transfer_mode, write_nfo, notify, enabled)
		VALUES ('d1', 'Movies', '电影', '/downloads/movies', '/media/movies', 'link', 1, 1, 1)
	`)
	if err != nil {
		t.Fatal(err)
	}

	svc := New(st, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Options, directories, and download paths.
	for _, ep := range []string{"/api/v1/storage/options", "/api/v1/storage/catalog", "/api/v1/storage/directories", "/api/v1/download/paths"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ep, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d: %s", ep, rec.Code, rec.Body.String())
		}
	}

	workDir := filepath.Join(tmp, "root")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 2. Mkdir -> List -> Rename -> Delete lifecycle on local storage.
	mkBody, _ := json.Marshal(map[string]string{"storage": "local", "path": workDir, "name": "Season 01"})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/storage/mkdir", bytes.NewReader(mkBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("mkdir failed: %d %s", rec.Code, rec.Body.String())
	}
	createdDir := filepath.Join(workDir, "Season 01")
	sampleFile := filepath.Join(createdDir, "ep01.mkv")
	if err := os.WriteFile(sampleFile, []byte("demo"), 0o644); err != nil {
		t.Fatal(err)
	}

	listBody, _ := json.Marshal(map[string]string{"storage": "local", "path": createdDir})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/storage/list", bytes.NewReader(listBody)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ep01.mkv") {
		t.Fatalf("list failed: %d %s", rec.Code, rec.Body.String())
	}

	renBody, _ := json.Marshal(map[string]string{"storage": "local", "path": sampleFile, "new_name": "ep01_fixed.mkv"})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/storage/rename", bytes.NewReader(renBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("rename failed: %d %s", rec.Code, rec.Body.String())
	}
	renamedFile := filepath.Join(createdDir, "ep01_fixed.mkv")
	if _, err := os.Stat(renamedFile); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}

	delBody, _ := json.Marshal(map[string]string{"storage": "local", "path": renamedFile})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/storage/delete", bytes.NewReader(delBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete failed: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(renamedFile); !os.IsNotExist(err) {
		t.Fatalf("expected deleted file to not exist")
	}

	// Path traversal in mkdir/rename must be rejected.
	badMk, _ := json.Marshal(map[string]string{"storage": "local", "path": workDir, "name": "../escape"})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/storage/mkdir", bytes.NewReader(badMk)))
	if rec.Code == http.StatusOK {
		t.Fatalf("expected traversal mkdir rejected, got 200")
	}
}

func TestSaveStorageInstancesPreservesConfig(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	_ = st.SetSetting(ctx, "Storages", `[{"id":"nas-1","type":"local","name":"旧名","config":{"token":"keep-me"}}]`)

	svc := New(st, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	payload := `[{"id":"nas-2","type":"115","name":"网盘"},{"id":"nas-1","type":"local","name":"本地媒体库"}]`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/storage/instances", bytes.NewBufferString(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save storage instances failed: %d %s", rec.Code, rec.Body.String())
	}
	raw, _, _ := st.GetSetting(ctx, "Storages")
	if !strings.Contains(raw, `"token":"keep-me"`) || !strings.Contains(raw, `"name":"本地媒体库"`) {
		t.Fatalf("expected existing config preserved and name updated, got %s", raw)
	}
}
