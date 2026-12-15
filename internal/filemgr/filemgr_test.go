package filemgr

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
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
