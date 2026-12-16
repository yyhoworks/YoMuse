package system

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestEmbyMediaServerEndpointsAndImageProxy(t *testing.T) {
	var sawTokenHeader bool
	embyMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Emby-Token") != "demo-emby-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sawTokenHeader = true
		switch {
		case r.URL.Path == "/emby/Users":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"Id": "u1", "Name": "demo_user", "Policy": map[string]any{"IsAdministrator": true}},
				{"Id": "u2", "Name": "guest", "Policy": map[string]any{"IsAdministrator": false}},
			})
		case r.URL.Path == "/emby/System/Info":
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "srv-123"})
		case r.URL.Path == "/emby/Items/Counts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"MovieCount":   614,
				"SeriesCount":  74,
				"EpisodeCount": 1653,
			})
		case r.URL.Path == "/emby/Users/u1/Views":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{
						"Id":             "lib-mv",
						"Name":           "电影",
						"CollectionType": "movies",
						"Path":           "/media/movies",
						"ImageTags":      map[string]string{"Primary": "tag-mv"},
					},
					{
						"Id":             "lib-pl",
						"Name":           "播放列表",
						"CollectionType": "playlists",
					},
				},
			})
		case r.URL.Path == "/emby/Users/u1/Items":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"TotalRecordCount": 614,
				"Items": []map[string]any{
					{"Id": "m1", "ImageTags": map[string]string{"Primary": "t1"}},
				},
			})
		case r.URL.Path == "/emby/Users/u1/Items/Latest":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"Id":                    "ep-1",
					"Name":                  "第12集",
					"Type":                  "Episode",
					"SeriesId":              "ser-1",
					"SeriesName":            "苍穹之下",
					"SeriesPrimaryImageTag": "ser-tag",
					"ParentIndexNumber":     1,
					"IndexNumber":           12,
					"ProductionYear":        2026,
				},
			})
		case r.URL.Path == "/emby/Sessions":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"UserName":   "demo_user",
					"DeviceName": "LivingRoom-TV",
					"PlayState":  map[string]any{"PositionTicks": 500},
					"NowPlayingItem": map[string]any{
						"Id":           "mv-9",
						"Name":         "星际远征",
						"Type":         "Movie",
						"RunTimeTicks": 1000,
						"ImageTags":    map[string]string{"Primary": "mv-tag"},
					},
				},
			})
		case strings.HasPrefix(r.URL.Path, "/emby/Items/") && strings.HasSuffix(r.URL.Path, "/Images/Primary"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("PNGDATA"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer embyMock.Close()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "emby.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfgJSON, _ := json.Marshal([]map[string]any{
		{
			"name":           "Emby",
			"type":           "emby",
			"enabled":        true,
			"sync_libraries": []string{"all"},
			"config": map[string]any{
				"host":      embyMock.URL,
				"play_host": embyMock.URL,
				"apikey":    "demo-emby-key",
			},
		},
	})
	if err := st.SetSetting(t.Context(), "MediaServers", string(cfgJSON)); err != nil {
		t.Fatal(err)
	}

	svc := New(t.Context(), st, nil, "v0.2.3", nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Live Emby Statistic
	stat, ok := svc.FetchMediaServerStatistic(t.Context())
	if !ok || stat.MovieCount != 614 || stat.TVCount != 74 || stat.EpisodeCount != 1653 || stat.UserCount != 2 {
		t.Fatalf("unexpected emby stat: ok=%v stat=%+v", ok, stat)
	}

	// 2. Libraries
	libRec := httptest.NewRecorder()
	mux.ServeHTTP(libRec, httptest.NewRequest(http.MethodGet, "/api/v1/mediaserver/library?server=Emby", nil))
	if libRec.Code != http.StatusOK || !strings.Contains(libRec.Body.String(), `"item_count":614`) || strings.Contains(libRec.Body.String(), "播放列表") {
		t.Fatalf("unexpected library response: %d %s", libRec.Code, libRec.Body.String())
	}

	// 3. Latest
	latRec := httptest.NewRecorder()
	mux.ServeHTTP(latRec, httptest.NewRequest(http.MethodGet, "/api/v1/mediaserver/latest?server=Emby&count=8", nil))
	if latRec.Code != http.StatusOK || !strings.Contains(latRec.Body.String(), "苍穹之下") || !strings.Contains(latRec.Body.String(), "S01E12") {
		t.Fatalf("unexpected latest response: %d %s", latRec.Code, latRec.Body.String())
	}

	// 4. Playing
	playRec := httptest.NewRecorder()
	mux.ServeHTTP(playRec, httptest.NewRequest(http.MethodGet, "/api/v1/mediaserver/playing?server=Emby", nil))
	if playRec.Code != http.StatusOK || !strings.Contains(playRec.Body.String(), "LivingRoom-TV") || !strings.Contains(playRec.Body.String(), `"percent":50`) {
		t.Fatalf("unexpected playing response: %d %s", playRec.Code, playRec.Body.String())
	}

	// 5. Image proxy injects X-Emby-Token cleanly for configured MediaServer host
	imgURL := embyMock.URL + "/emby/Items/mv-9/Images/Primary?maxWidth=460"
	imgRec := httptest.NewRecorder()
	mux.ServeHTTP(imgRec, httptest.NewRequest(http.MethodGet, "/api/v1/system/img/0?imgurl="+imgURL, nil))
	if imgRec.Code != http.StatusOK || imgRec.Body.String() != "PNGDATA" || !sawTokenHeader {
		t.Fatalf("unexpected image proxy response: %d %q sawToken=%v", imgRec.Code, imgRec.Body.String(), sawTokenHeader)
	}
}
