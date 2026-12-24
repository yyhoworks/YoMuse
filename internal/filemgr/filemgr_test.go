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
	dataDir := filepath.Join(tmp, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, filepath.Join(dataDir, "fm.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	workDir := filepath.Join(tmp, "media")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO directories(id, name, media_type, src_path, dest_path, transfer_mode, write_nfo, notify, enabled)
		VALUES ('d1', 'Movies', '电影', ?, '/media/movies', 'link', 1, 1, 1)
	`, workDir)
	if err != nil {
		t.Fatal(err)
	}

	svc := New(st, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Options, directories, and download paths (must return DownloadDirectory objects with download_path).
	for _, ep := range []string{"/api/v1/storage/options", "/api/v1/storage/catalog", "/api/v1/storage/directories", "/api/v1/download/paths"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ep, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d: %s", ep, rec.Code, rec.Body.String())
		}
		if ep == "/api/v1/download/paths" && !strings.Contains(rec.Body.String(), `"download_path"`) {
			t.Fatalf("GET /api/v1/download/paths must return DownloadDirectory objects, got %s", rec.Body.String())
		}
		if ep == "/api/v1/storage/catalog" {
			body := rec.Body.String()
			for _, want := range []string{`"local"`, `"115"`, `"quark"`, `"139"`, `"ali"`} {
				if !strings.Contains(body, want) {
					t.Fatalf("storage catalog missing implemented driver %s: %s", want, body)
				}
			}
			for _, unwanted := range []string{`"123"`, `"openlist"`} {
				if strings.Contains(body, unwanted) {
					t.Fatalf("storage catalog must not list unimplemented driver %s: %s", unwanted, body)
				}
			}
		}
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

func TestFileManagerPathGuardSecurity(t *testing.T) {
	ctx := t.Context()
	rootTmp := t.TempDir()
	dataDir := filepath.Join(rootTmp, "data")
	mediaDir := filepath.Join(rootTmp, "media")
	outsideDir := filepath.Join(rootTmp, "outside")
	for _, d := range []string{dataDir, mediaDir, outsideDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	st, err := store.Open(ctx, filepath.Join(dataDir, "yomuse.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Seed secret/outside/media files.
	outsideVictim := filepath.Join(outsideDir, "important.txt")
	if err := os.WriteFile(outsideVictim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	mediaFile := filepath.Join(mediaDir, "movie.mkv")
	if err := os.WriteFile(mediaFile, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Configure mediaDir as allowed AND intentionally attempt to smuggle dataDir into Directories (must still be blocked!).
	dirsJSON, _ := json.Marshal([]map[string]any{
		{"name": "Media", "storage": "local", "download_path": mediaDir, "library_path": mediaDir},
		{"name": "SneakyData", "storage": "local", "download_path": dataDir},
	})
	_ = st.SetSetting(ctx, "Directories", string(dirsJSON))

	svc := New(st, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	post := func(ep string, payload map[string]string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(payload)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, ep, bytes.NewReader(b)))
		return rec
	}

	// 1. Deleting an unconfigured outside path (e.g. /tmp/file) must return 403 and keep file intact.
	if rec := post("/api/v1/storage/delete", map[string]string{"storage": "local", "path": outsideVictim}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 deleting outside file, got %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(outsideVictim); err != nil {
		t.Fatalf("outside victim was deleted!")
	}

	// 2. Data directory (yomuse.db, secret.key) is ALWAYS forbidden on list/mkdir/rename/delete,
	// even if smuggled into Directories.
	secretKeyPath := filepath.Join(dataDir, "secret.key")
	if rec := post("/api/v1/storage/list", map[string]string{"storage": "local", "path": dataDir}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 listing dataDir, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/v1/storage/delete", map[string]string{"storage": "local", "path": secretKeyPath}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 deleting secret.key, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/v1/storage/rename", map[string]string{"storage": "local", "path": secretKeyPath, "new_name": "pwn.key"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 renaming secret.key, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/v1/storage/mkdir", map[string]string{"storage": "local", "path": dataDir, "name": "evil"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 mkdir in dataDir, got %d: %s", rec.Code, rec.Body.String())
	}
	// Listing parent of dataDir must hide the data directory entry.
	if rec := post("/api/v1/storage/list", map[string]string{"storage": "local", "path": rootTmp}); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"name":"data"`) {
		t.Fatalf("expected parent listing to succeed while hiding dataDir, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Deleting or renaming an allowlisted root itself must be forbidden (403).
	if rec := post("/api/v1/storage/delete", map[string]string{"storage": "local", "path": mediaDir}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 deleting allowlisted root itself, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/v1/storage/rename", map[string]string{"storage": "local", "path": mediaDir, "new_name": "media2"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 renaming allowlisted root itself, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Ancestor containing dataDir cannot be deleted even if an ancestor root were configured.
	t.Setenv("YOMUSE_FILEMGR_ROOTS", rootTmp)
	if rec := post("/api/v1/storage/delete", map[string]string{"storage": "local", "path": dataDir}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 deleting dataDir under env root, got %d: %s", rec.Code, rec.Body.String())
	}
	// Listing "/" with YOMUSE_FILEMGR_ROOTS returns virtual allowed roots only.
	if rec := post("/api/v1/storage/list", map[string]string{"storage": "local", "path": "/"}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), filepath.Base(rootTmp)) {
		t.Fatalf("expected virtual roots listing for '/', got %d: %s", rec.Code, rec.Body.String())
	}

	// 5. Symlink escape inside allowlisted root pointing to outsideDir or dataDir must be blocked.
	t.Setenv("YOMUSE_FILEMGR_ROOTS", mediaDir)
	escapeLink := filepath.Join(mediaDir, "escape_dir")
	if serr := os.Symlink(outsideDir, escapeLink); serr == nil {
		if rec := post("/api/v1/storage/list", map[string]string{"storage": "local", "path": escapeLink}); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 listing symlink escaping allowRoot, got %d: %s", rec.Code, rec.Body.String())
		}
		if rec := post("/api/v1/storage/delete", map[string]string{"storage": "local", "path": filepath.Join(escapeLink, "important.txt")}); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 deleting file through escaping symlink, got %d: %s", rec.Code, rec.Body.String())
		}
		if rec := post("/api/v1/storage/delete", map[string]string{"storage": "local", "path": escapeLink}); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 deleting escaping symlink itself, got %d: %s", rec.Code, rec.Body.String())
		}
		if rec := post("/api/v1/storage/mkdir", map[string]string{"storage": "local", "path": escapeLink, "name": "sub"}); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 mkdir through escaping symlink, got %d: %s", rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(outsideVictim); err != nil {
			t.Fatalf("outside victim deleted via symlink escape!")
		}
	}

	// 6. Legitimate file deletion strictly inside mediaDir succeeds.
	if rec := post("/api/v1/storage/delete", map[string]string{"storage": "local", "path": mediaFile}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting legitimate media file, got %d: %s", rec.Code, rec.Body.String())
	}
}
