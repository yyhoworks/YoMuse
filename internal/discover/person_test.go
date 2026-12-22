package discover

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestTMDBPersonRoutesAndSeasonValidation(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	tmdb := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/person/123":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 123, "name": "Demo Actor", "biography": "Bio text", "profile_path": "/p.jpg",
			})
		case "/3/person/123/combined_credits":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cast": []map[string]any{
					{"id": 55, "media_type": "movie", "title": "Demo Film", "release_date": "2025-01-01", "popularity": 90.0},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer tmdb.Close()
	_ = st.SetSetting(ctx, "TMDB_API_DOMAIN", tmdb.URL)
	_ = st.SetSetting(ctx, "TMDB_API_KEY", "demo-key")

	svc := New(st, nil, nil, nil)
	svc.client = tmdb.Client()
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// Must hit handleTMDBPersonDetail rather than handleTMDBSeasonEpisodes
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tmdb/person/123", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("person detail status=%d body=%s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Data struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil || detail.Data.ID != 123 || detail.Data.Name != "Demo Actor" {
		t.Fatalf("unexpected person detail: %s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/tmdb/person/credits/123", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("person credits status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Non-numeric /api/v1/tmdb/{id}/{season} must return 404
	req = httptest.NewRequest(http.MethodGet, "/api/v1/tmdb/bogus/123", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for non-numeric tmdb/{id}/{season}, got %d", rec.Code)
	}
}
