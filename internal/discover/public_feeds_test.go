package discover

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestDoubanSlugMappingAndMediaSourceSchema(t *testing.T) {
	if slug, mt := doubanCollectionSlug("douban_showing"); slug != "movie_showing" || mt != "电影" {
		t.Fatalf("unexpected showing mapping: %s %s", slug, mt)
	}
	if slug, mt := doubanCollectionSlug("douban_tv_animation"); slug != "tv_animation" || mt != "电视剧" {
		t.Fatalf("unexpected animation mapping: %s %s", slug, mt)
	}

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := New(st, nil, nil, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/media/source", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var env struct {
		Success bool `json:"success"`
		Data    []struct {
			MediaSource string   `json:"media_source"`
			MediaTypes  []string `json:"media_types"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !env.Success || len(env.Data) < 2 {
		t.Fatalf("unexpected media sources: %+v", env)
	}
	for _, s := range env.Data {
		if s.MediaSource == "" || len(s.MediaTypes) == 0 {
			t.Fatalf("media_source / media_types must be populated: %+v", s)
		}
	}

	recSrc := httptest.NewRecorder()
	mux.ServeHTTP(recSrc, httptest.NewRequest(http.MethodGet, "/api/v1/recommend/source", nil))
	if recSrc.Code != http.StatusOK {
		t.Fatalf("expected 200 for recommend/source, got %d", recSrc.Code)
	}
}
