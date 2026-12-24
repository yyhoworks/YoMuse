package discover

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

type discoverRT func(*http.Request) (*http.Response, error)

func (f discoverRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDiscoverTMDBSearchDetailAndMediaStatus(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "disc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetSetting(ctx, "TMDB_API_KEY", "demo-tmdb-key"); err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO subscriptions(id, media_type, tmdb_id, title, year, season, state)
		VALUES ('sub-1', '电影', 550, 'Fight Club', '1999', 0, 'R')
	`)
	if err != nil {
		t.Fatal(err)
	}

	svc := New(st, nil, func() string { return "" }, nil)
	svc.client = &http.Client{
		Transport: discoverRT(func(r *http.Request) (*http.Response, error) {
			var body string
			switch {
			case strings.Contains(r.URL.Path, "/3/search/multi"), strings.Contains(r.URL.Path, "/3/search/movie"):
				body = `{"results":[{"id":550,"media_type":"movie","title":"Fight Club","original_title":"Fight Club","release_date":"1999-10-15","poster_path":"/p.jpg","vote_average":8.4}]}`
			case strings.Contains(r.URL.Path, "/3/discover/movie"):
				body = `{"results":[{"id":550,"title":"Fight Club","release_date":"1999-10-15","vote_average":8.4}]}`
			case strings.Contains(r.URL.Path, "/3/movie/550"):
				body = `{"id":550,"title":"Fight Club","original_title":"Fight Club","release_date":"1999-10-15","overview":"Demo overview","poster_path":"/p.jpg","backdrop_path":"/b.jpg","vote_average":8.4,"genres":[{"id":18,"name":"Drama"}]}`
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		}),
	}

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Source lists.
	for _, ep := range []string{"/api/v1/discover/source", "/api/v1/media/source"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ep, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d", ep, rec.Code)
		}
	}

	// 2. Discover TMDB movies.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/discover/tmdb_movies?page=1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Fight Club") {
		t.Fatalf("discover tmdb_movies failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Media search.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/media/search?title=Fight+Club&type=media", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Fight Club") {
		t.Fatalf("media search failed: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Media detail.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/media/tmdb:550?type_name=电影", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Demo overview") {
		t.Fatalf("media detail failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Batch media status reflects active subscription.
	statusReq, _ := json.Marshal([]map[string]any{
		{"media_source": "themoviedb", "media_id": "550", "mtype": "电影"},
	})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/media/status", bytes.NewReader(statusReq)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"subscribed":true`) {
		t.Fatalf("media status failed: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Disabled music recommendation sources return empty list instead of falling back to Douban movies.
	for _, ep := range []string{"/api/v1/recommend/music_weekly", "/api/v1/recommend/music_douban"} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ep, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"data":[]`) {
			t.Fatalf("expected empty data for disabled music recommend %s, got %d %s", ep, rec.Code, rec.Body.String())
		}
	}
}
