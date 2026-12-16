package dashboard

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/internal/system"
)

func TestDashboardSystemInfoAndScheduleProgress(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	sysSvc := system.New(t.Context(), st, nil, "v0.2.2", nil)
	svc := New(st, sysSvc, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/system", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Success bool `json:"success"`
		Data    struct {
			Hostname        string `json:"hostname"`
			OperatingSystem string `json:"operating_system"`
			Runtime         *int64 `json:"runtime"`
			Version         string `json:"version"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !env.Success || env.Data.Hostname == "" || env.Data.OperatingSystem == "" || env.Data.Runtime == nil || *env.Data.Runtime < 0 || env.Data.Version != "v0.2.2" {
		t.Fatalf("unexpected system info payload: %+v", env)
	}

	progRec := httptest.NewRecorder()
	mux.ServeHTTP(progRec, httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/schedule/rss_poll/progress", nil))
	if progRec.Code != http.StatusOK {
		t.Fatalf("schedule progress expected 200, got %d", progRec.Code)
	}
}
