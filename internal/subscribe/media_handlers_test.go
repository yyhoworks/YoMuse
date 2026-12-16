package subscribe

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestMediaSubscribeSourceIsolationAndSeasonZeroDelete(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := New(st, nil, nil)
	defer svc.Shutdown()
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	for _, s := range []struct {
		id     string
		season int
	}{
		{"sub-s0", 0},
		{"sub-s1", 1},
		{"sub-s2", 2},
	} {
		_, err := st.DB().ExecContext(t.Context(), `
			INSERT INTO subscriptions(id, media_type, tmdb_id, title, year, season, state)
			VALUES (?, '电视剧', 123, 'DemoShow', '2025', ?, 'R')
		`, s.id, s.season)
		if err != nil {
			t.Fatal(err)
		}
	}

	// Non-TMDB source must NOT match or delete TMDB subscription 123.
	delForeign := httptest.NewRecorder()
	mux.ServeHTTP(delForeign, httptest.NewRequest(http.MethodDelete, "/api/v1/subscribe/media/123?media_source=bangumi", nil))
	if delForeign.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-TMDB delete, got %d: %s", delForeign.Code, delForeign.Body.String())
	}
	subs, _ := svc.List(t.Context())
	if len(subs) != 3 {
		t.Fatalf("expected all 3 TMDB subscriptions untouched, got %d", len(subs))
	}

	// Invalid negative season must return 400 and delete nothing.
	delBad := httptest.NewRecorder()
	mux.ServeHTTP(delBad, httptest.NewRequest(http.MethodDelete, "/api/v1/subscribe/media/123?media_source=themoviedb&season=-1", nil))
	if delBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative season, got %d", delBad.Code)
	}

	// Deleting season=0 must delete ONLY season 0, leaving seasons 1 and 2 intact.
	delS0 := httptest.NewRecorder()
	mux.ServeHTTP(delS0, httptest.NewRequest(http.MethodDelete, "/api/v1/subscribe/media/123?media_source=themoviedb&season=0", nil))
	if delS0.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting season 0, got %d: %s", delS0.Code, delS0.Body.String())
	}
	subs, _ = svc.List(t.Context())
	if len(subs) != 2 {
		t.Fatalf("expected 2 remaining subscriptions (seasons 1 and 2), got %d", len(subs))
	}
}
