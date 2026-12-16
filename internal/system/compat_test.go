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

func TestImageProxyAllowlistAndRejection(t *testing.T) {
	if !isAllowedImageHost("image.tmdb.org", "", "") {
		t.Fatal("expected image.tmdb.org to be allowed")
	}
	if !isAllowedImageHost("img1.doubanio.com", "", "") {
		t.Fatal("expected doubanio subdomain to be allowed")
	}
	if !isAllowedImageHost("emby.local", "http://emby.local:8096", "") {
		t.Fatal("expected configured emby host to be allowed")
	}
	if !isAllowedImageHost("tmdb-mirror.example.com", "", "https://tmdb-mirror.example.com") {
		t.Fatal("expected configured TMDB_IMAGE_DOMAIN to be allowed")
	}
	if isAllowedImageHost("169.254.169.254", "", "") || isAllowedImageHost("evil.example.com", "", "") {
		t.Fatal("expected non-allowlisted host to be rejected")
	}

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := New(t.Context(), st, nil, "test", nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/img/1?imgurl=http://169.254.169.254/latest/meta-data", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed host, got %d", rec.Code)
	}

	reqMissing := httptest.NewRequest(http.MethodGet, "/api/v1/system/cache/image", nil)
	recMissing := httptest.NewRecorder()
	mux.ServeHTTP(recMissing, reqMissing)
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when url/imgurl missing, got %d", recMissing.Code)
	}
}

func TestClassificationPolicyCompatEndpoint(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	sampleYAML := "movie:\n  动画电影:\n    genre_ids: '16'\n  华语电影:\n    original_language: 'zh,cn'\ntv:\n  国漫:\n    genre_ids: '16'\n"
	if err := st.SetSetting(t.Context(), "category.yaml", sampleYAML); err != nil {
		t.Fatal(err)
	}

	svc := New(t.Context(), st, nil, "test", nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/media/classification/policy", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var env struct {
		Success bool `json:"success"`
		Data    struct {
			SchemaVersion int `json:"schema_version"`
			Categories    []struct {
				ID        string `json:"id"`
				MediaType string `json:"media_type"`
				Name      string `json:"name"`
			} `json:"categories"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal policy: %v", err)
	}
	if !env.Success || env.Data.SchemaVersion != 2 {
		t.Fatalf("expected success=true schema_version=2, got %+v", env)
	}
	movieCount, tvCount := 0, 0
	for _, c := range env.Data.Categories {
		switch c.MediaType {
		case "电影":
			movieCount++
		case "电视剧":
			tvCount++
		}
	}
	if movieCount != 2 || tvCount != 1 {
		t.Fatalf("unexpected parsed categories: movie=%d tv=%d (%+v)", movieCount, tvCount, env.Data.Categories)
	}

	// Verify imported MediaClassificationPolicy is updated cleanly on PUT and reflected on subsequent GET.
	if err := st.SetSetting(t.Context(), "MediaClassificationPolicy", `{"active":{"schema_version":2,"revision":5,"categories":[{"id":"old","media_type":"电影","name":"旧分类","path":["旧分类"],"enabled":true,"labels":[]}]}}`); err != nil {
		t.Fatal(err)
	}
	putBody := `{"schema_version":2,"revision":6,"mode":"first_match","enrichment_mode":"primary_only","categories":[{"id":"new","media_type":"电影","name":"新分类","path":["新分类"],"enabled":true,"labels":[]}],"rules":[]}`
	putRec := httptest.NewRecorder()
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/media/classification/policy", strings.NewReader(putBody))
	mux.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT policy expected 200, got %d: %s", putRec.Code, putRec.Body.String())
	}
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/v1/media/classification/policy", nil))
	if !strings.Contains(getRec.Body.String(), `"新分类"`) || strings.Contains(getRec.Body.String(), `"旧分类"`) {
		t.Fatalf("expected GET after PUT to reflect saved policy, got: %s", getRec.Body.String())
	}
}

func TestCompatZero404Endpoints(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := New(t.Context(), st, nil, "v0.2.2", nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	for _, ep := range []string{
		"/api/v1/message/notification",
		"/api/v1/download/clients",
		"/api/v1/mediaserver/clients",
		"/api/v1/system/usage/statistic",
		"/api/v1/user/",
		"/api/v1/mfa/passkey/list",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ep, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d: %s", ep, rec.Code, rec.Body.String())
		}
	}
}
