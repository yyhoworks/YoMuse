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
		"/api/v1/system/settings?setting_key=CustomReleaseGroups",
		"/api/v1/notification/channels",
		"/api/v1/notification/channels/notification-accounts",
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

func TestEnvAndGithubAuthStatusEndpoints(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := New(t.Context(), st, nil, "v0.2.3", nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// Persist typed env settings via POST /api/v1/system/env and verify typed decoding on GET.
	postEnv := httptest.NewRequest(http.MethodPost, "/api/v1/system/env", strings.NewReader(`{
		"COOKIECLOUD_HOST":"http://192.168.1.2:8088",
		"COOKIECLOUD_ENABLE_LOCAL":true,
		"COOKIECLOUD_INTERVAL":120,
		"SUBSCRIBE_RSS_INTERVAL":30,
		"MOVIE_RENAME_FORMAT":"{{title}} ({{year}})"
	}`))
	recPost := httptest.NewRecorder()
	mux.ServeHTTP(recPost, postEnv)
	if recPost.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/system/env expected 200, got %d: %s", recPost.Code, recPost.Body.String())
	}

	recGet := httptest.NewRecorder()
	mux.ServeHTTP(recGet, httptest.NewRequest(http.MethodGet, "/api/v1/system/env", nil))
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/system/env expected 200, got %d", recGet.Code)
	}
	var envResp struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recGet.Body.Bytes(), &envResp); err != nil {
		t.Fatalf("unmarshal env: %v", err)
	}
	if envResp.Data["COOKIECLOUD_HOST"] != "http://192.168.1.2:8088" {
		t.Fatalf("expected COOKIECLOUD_HOST, got %#v", envResp.Data["COOKIECLOUD_HOST"])
	}
	if envResp.Data["COOKIECLOUD_ENABLE_LOCAL"] != true {
		t.Fatalf("expected COOKIECLOUD_ENABLE_LOCAL=true bool, got %#v", envResp.Data["COOKIECLOUD_ENABLE_LOCAL"])
	}
	if envResp.Data["COOKIECLOUD_INTERVAL"] != float64(120) || envResp.Data["SUBSCRIBE_RSS_INTERVAL"] != float64(30) {
		t.Fatalf("expected int intervals, got %#v / %#v", envResp.Data["COOKIECLOUD_INTERVAL"], envResp.Data["SUBSCRIBE_RSS_INTERVAL"])
	}

	// Verify GitHub token status lifecycle without exposing raw token on /api/v1/system/env.
	recManual := httptest.NewRecorder()
	mux.ServeHTTP(recManual, httptest.NewRequest(http.MethodPost, "/api/v1/github/auth/manual", strings.NewReader(`{"token":"ghp_demo1234567890abcd"}`)))
	if recManual.Code != http.StatusOK {
		t.Fatalf("POST github manual expected 200, got %d: %s", recManual.Code, recManual.Body.String())
	}
	if !strings.Contains(recManual.Body.String(), `"configured":true`) || !strings.Contains(recManual.Body.String(), `"ghp_****abcd"`) {
		t.Fatalf("unexpected masked github status: %s", recManual.Body.String())
	}
	recEnvAfter := httptest.NewRecorder()
	mux.ServeHTTP(recEnvAfter, httptest.NewRequest(http.MethodGet, "/api/v1/system/env", nil))
	if strings.Contains(recEnvAfter.Body.String(), "ghp_demo1234567890abcd") {
		t.Fatalf("raw GITHUB_TOKEN must not leak in /api/v1/system/env")
	}

	recDel := httptest.NewRecorder()
	mux.ServeHTTP(recDel, httptest.NewRequest(http.MethodDelete, "/api/v1/github/auth/token", nil))
	if recDel.Code != http.StatusOK {
		t.Fatalf("DELETE github token expected 200, got %d", recDel.Code)
	}
	recStatus := httptest.NewRecorder()
	mux.ServeHTTP(recStatus, httptest.NewRequest(http.MethodGet, "/api/v1/github/auth/status", nil))
	if !strings.Contains(recStatus.Body.String(), `"configured":false`) {
		t.Fatalf("expected configured=false after delete, got %s", recStatus.Body.String())
	}

	// Verify Emby image path restriction and nested setting secret redaction.
	if !isAllowedEmbyImagePath("/emby/Items/12345/Images/Primary") || !isAllowedEmbyImagePath("/Items/abc/Images/Backdrop/0") {
		t.Fatal("expected valid Emby/Jellyfin image paths to be allowed")
	}
	if isAllowedEmbyImagePath("/emby/Users") || isAllowedEmbyImagePath("/emby/System/Configuration") || isAllowedEmbyImagePath("/Items/../Users/Images/Primary") {
		t.Fatal("expected non-image Emby paths to be rejected")
	}

	if err := st.SetSetting(t.Context(), "MediaServers", `[{"name":"Emby","config":{"host":"http://192.168.1.5:8096","apikey":"top-secret-key"}}]`); err != nil {
		t.Fatal(err)
	}
	recRedacted := httptest.NewRecorder()
	mux.ServeHTTP(recRedacted, httptest.NewRequest(http.MethodGet, "/api/v1/system/settings?setting_key=MediaServers", nil))
	if strings.Contains(recRedacted.Body.String(), "top-secret-key") || !strings.Contains(recRedacted.Body.String(), `"redacted":true`) {
		t.Fatalf("expected nested apikey to be redacted, got: %s", recRedacted.Body.String())
	}

	// Verify unsupported manage test action returns 501 instead of false-positive 200.
	recManage := httptest.NewRecorder()
	mux.ServeHTTP(recManage, httptest.NewRequest(http.MethodPost, "/api/v1/llm/manage", strings.NewReader(`{"action":"test"}`)))
	if recManage.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501 for unsupported llm test action, got %d", recManage.Code)
	}
}
