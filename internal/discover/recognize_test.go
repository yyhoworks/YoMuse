package discover

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestRecognizeMediaScoringDetailCacheAndLLMFallback(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	var detailCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/search/movie":
			q := r.URL.Query().Get("query")
			if q == "Arrival" {
				// Deliberately put a wrong-year noisy result at index 0 and the real match at index 1!
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": []map[string]any{
						{"id": 111, "title": "The Arrival Revisited", "original_title": "The Arrival Revisited", "release_date": "1996-05-31", "vote_average": 6.1},
						{"id": 329865, "title": "降临", "original_title": "Arrival", "release_date": "2016-11-11", "vote_average": 7.6},
					},
				})
				return
			}
			if q == "Dune" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": []map[string]any{
						{"id": 438631, "title": "沙丘", "original_title": "Dune", "release_date": "2021-09-15", "vote_average": 7.8},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
		case "/3/movie/329865":
			detailCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                329865,
				"title":             "降临",
				"original_title":    "Arrival",
				"release_date":      "2016-11-11",
				"overview":          "Linguist communicates with aliens.",
				"vote_average":      7.6,
				"original_language": "en",
				"poster_path":       "/arrival.jpg",
				"genres":            []map[string]any{{"id": 18, "name": "剧情"}, {"id": 878, "name": "科幻"}},
				"production_countries": []map[string]any{
					{"iso_3166_1": "US", "name": "United States"},
				},
				"external_ids": map[string]any{"imdb_id": "tt2543164"},
			})
		case "/3/movie/438631":
			detailCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                438631,
				"title":             "沙丘",
				"original_title":    "Dune",
				"release_date":      "2021-09-15",
				"original_language": "en",
				"genres":            []map[string]any{{"id": 878, "name": "科幻"}},
				"external_ids":      map[string]any{"imdb_id": "tt1160419"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	_ = st.SetSetting(ctx, "TMDB_API_KEY", "test-key")
	// Point TMDB requests at our httptest server via custom RoundTripper rewriting host/scheme.
	llmCalled := false
	svc := New(st, nil, nil, func(_ context.Context, raw string) (string, string, int, error) {
		llmCalled = true
		return "Dune", "2021", 0, nil
	})
	svc.client = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			cloned := req.Clone(req.Context())
			cloned.URL.Scheme = "http"
			cloned.URL.Host = srv.Listener.Addr().String()
			return http.DefaultTransport.RoundTrip(cloned)
		}),
	}

	// 1. Scored matching MUST pick id=329865 (index 1) instead of blind cards[0] (id=111).
	rec, err := svc.RecognizeMedia(ctx, "Arrival.2016.2160p.mkv", "Arrival", "Arrival", "2016", "电影", 0)
	if err != nil {
		t.Fatalf("RecognizeMedia Arrival: %v", err)
	}
	if rec.TmdbID != 329865 || rec.Title != "降临" || rec.IMDbID != "tt2543164" || rec.OriginalLanguage != "en" {
		t.Fatalf("unexpected recognized Arrival: %+v", rec)
	}
	if len(rec.GenreIDs) != 2 || len(rec.OriginCountries) != 1 || rec.OriginCountries[0] != "US" {
		t.Fatalf("missing TMDB detail metadata: %+v", rec)
	}

	// 2. Repeated lookup hits in-memory cache without re-querying TMDB detail endpoint.
	before := detailCalls.Load()
	rec2, err := svc.RecognizeMedia(ctx, "Arrival.2016.2160p.mkv", "Arrival", "Arrival", "2016", "电影", 0)
	if err != nil || rec2.TmdbID != 329865 || detailCalls.Load() != before {
		t.Fatalf("expected cache hit without new detail call: before=%d after=%d rec=%+v err=%v", before, detailCalls.Load(), rec2, err)
	}

	// 3. Unknown title triggers LLM fallback and resolves via TMDB.
	recLLM, err := svc.RecognizeMedia(ctx, "[WeirdGroup] UnknownAlias_2021.mkv", "UnknownAlias", "", "2021", "电影", 0)
	if err != nil {
		t.Fatalf("RecognizeMedia LLM fallback: %v", err)
	}
	if !llmCalled || recLLM.TmdbID != 438631 || recLLM.MatchedBy != "llm+tmdb" {
		t.Fatalf("expected LLM+TMDB fallback match for Dune, got llmCalled=%v rec=%+v", llmCalled, recLLM)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
