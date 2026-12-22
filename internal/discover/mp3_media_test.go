package discover

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestMP3MediaGroupsSeasonsMappingAndBangumiCredits(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	_ = st.SetSetting(ctx, "TMDB_API_KEY", "k")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/tv/100/episode_groups":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{{"id": "grp-1", "name": "DVD Order", "group_count": 2, "episode_count": 12}},
			})
		case "/3/tv/episode_group/grp-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"groups": []map[string]any{{
					"id": "g1", "name": "Part 1", "order": 1,
					"episodes": []map[string]any{
						{"id": 1001, "name": "Ep A", "order": 0, "air_date": "2024-01-01"},
						{"id": 1001, "name": "Ep A dup", "order": 0, "air_date": "2024-01-01"},
						{"id": 1002, "name": "Ep B", "order": 1, "air_date": "2024-01-08"},
					},
				}},
			})
		case "/3/tv/100":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":   100,
				"name": "Demo Anime",
				"seasons": []map[string]any{
					{"season_number": 1, "name": "Season 1", "episode_count": 12, "poster_path": "/s1.jpg"},
					{"season_number": 2, "name": "Season 2", "episode_count": 12, "poster_path": "/s2.jpg"},
				},
			})
		case "/3/search/tv":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{{"id": 100, "name": "Demo Anime", "first_air_date": "2024-01-01", "vote_average": 8.5}},
			})
		case "/v0/subjects/42/characters":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id": 9, "name": "Heroine",
				"actors": []map[string]any{{"id": 77, "name": "Voice Actress", "images": map[string]string{"large": "https://img.example.test/va.jpg"}}},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	svc := New(st, nil, nil, nil)
	svc.client = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			cl := req.Clone(req.Context())
			cl.URL.Scheme = "http"
			cl.URL.Host = upstream.Listener.Addr().String()
			return http.DefaultTransport.RoundTrip(cl)
		}),
	}

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	decode := func(method, path string, body []byte, target any) {
		t.Helper()
		var req *http.Request
		if body != nil {
			req = httptest.NewRequest(method, path, bytes.NewReader(body))
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s status=%d body=%s", method, path, rec.Code, rec.Body.String())
		}
		var env struct {
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || !env.Success {
			t.Fatalf("envelope decode %s: err=%v raw=%s", path, err, rec.Body.String())
		}
		if err := json.Unmarshal(env.Data, target); err != nil {
			t.Fatalf("data decode %s: %v", path, err)
		}
	}

	var groups []map[string]any
	decode(http.MethodGet, "/api/v1/media/groups/100", nil, &groups)
	if len(groups) != 1 || groups[0]["id"] != "grp-1" {
		t.Fatalf("unexpected media groups: %+v", groups)
	}

	var gSeasons []map[string]any
	decode(http.MethodGet, "/api/v1/media/group/seasons/grp-1", nil, &gSeasons)
	if len(gSeasons) != 1 || gSeasons[0]["episode_count"] != float64(2) {
		t.Fatalf("expected merged 2 episodes in group season, got %+v", gSeasons)
	}

	var seasons []map[string]any
	decode(http.MethodGet, "/api/v1/media/seasons?media_source=themoviedb&media_id=100&season=2", nil, &seasons)
	if len(seasons) != 1 || seasons[0]["season_number"] != float64(2) {
		t.Fatalf("expected filtered season 2, got %+v", seasons)
	}

	var mapping MediaMapping
	decode(http.MethodPost, "/api/v1/media/mapping/match", []byte(`{"media_source":"douban","media_id":"35001","media_type":"电视剧","title":"Demo Anime","year":"2024"}`), &mapping)
	if mapping.TmdbID != 100 || mapping.MediaSource != "douban" || mapping.TmdbType != "tv" || mapping.Type != "tv" {
		t.Fatalf("unexpected matched mapping: %+v", mapping)
	}
	var cached MediaMapping
	decode(http.MethodGet, "/api/v1/media/mapping?media_source=douban&media_id=35001", nil, &cached)
	if cached.TmdbID != 100 {
		t.Fatalf("expected cached mapping lookup to hit, got %+v", cached)
	}

	var bgmCredits []map[string]any
	decode(http.MethodGet, "/api/v1/bangumi/credits/42", nil, &bgmCredits)
	if len(bgmCredits) != 1 || bgmCredits[0]["name"] != "Voice Actress" {
		t.Fatalf("unexpected bangumi credits: %+v", bgmCredits)
	}
}
