package system

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/notify"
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
		"/api/v1/media/classification/history",
		"/api/v1/history/download",
		"/api/v1/transfer/tasks/manual-reviews",
		"/api/v1/system/database/backups",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ep, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d: %s", ep, rec.Code, rec.Body.String())
		}
	}
	for _, retired := range []string{
		"/api/v1/plugin/agent_pets",
		"/api/v1/github/community",
		"/api/v1/mfa/passkey/list",
		"/api/v1/message/webpush/public-key",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, retired, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("retired stub %s should return 404, got %d", retired, rec.Code)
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

	// Verify GitHub auth routes are retired (404) and raw GITHUB_TOKEN never leaks on /api/v1/system/env.
	if err := st.SetSetting(t.Context(), "GITHUB_TOKEN", "ghp_demo1234567890abcd"); err != nil {
		t.Fatal(err)
	}
	recRetiredGH := httptest.NewRecorder()
	mux.ServeHTTP(recRetiredGH, httptest.NewRequest(http.MethodGet, "/api/v1/github/auth/status", nil))
	if recRetiredGH.Code != http.StatusNotFound {
		t.Fatalf("retired github/auth/status expected 404, got %d", recRetiredGH.Code)
	}
	recEnvAfter := httptest.NewRecorder()
	mux.ServeHTTP(recEnvAfter, httptest.NewRequest(http.MethodGet, "/api/v1/system/env", nil))
	if strings.Contains(recEnvAfter.Body.String(), "ghp_demo1234567890abcd") {
		t.Fatalf("raw GITHUB_TOKEN must not leak in /api/v1/system/env")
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

	// Verify llm/manage and storage/manage real actions return 200 without spurious 501 toasts.
	recLLM := httptest.NewRecorder()
	mux.ServeHTTP(recLLM, httptest.NewRequest(http.MethodPost, "/api/v1/llm/manage", strings.NewReader(`{"target":"","action":"list_providers","params":{}}`)))
	if recLLM.Code != http.StatusOK || !strings.Contains(recLLM.Body.String(), `"openai"`) {
		t.Fatalf("expected 200 with providers for llm/manage list_providers, got %d: %s", recLLM.Code, recLLM.Body.String())
	}
	recLLMUnsupported := httptest.NewRecorder()
	mux.ServeHTTP(recLLMUnsupported, httptest.NewRequest(http.MethodPost, "/api/v1/llm/manage", strings.NewReader(`{"action":"start_auth"}`)))
	if recLLMUnsupported.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501 for unsupported llm oauth action, got %d", recLLMUnsupported.Code)
	}

	recStorageTrans := httptest.NewRecorder()
	mux.ServeHTTP(recStorageTrans, httptest.NewRequest(http.MethodPost, "/api/v1/storage/manage", strings.NewReader(`{"target":"local","action":"support_transtype","params":{}}`)))
	if recStorageTrans.Code != http.StatusOK || !strings.Contains(recStorageTrans.Body.String(), `"link"`) {
		t.Fatalf("expected 200 with local transfer types, got %d: %s", recStorageTrans.Code, recStorageTrans.Body.String())
	}
	recStorageUsage := httptest.NewRecorder()
	mux.ServeHTTP(recStorageUsage, httptest.NewRequest(http.MethodPost, "/api/v1/storage/manage", strings.NewReader(`{"target":"local","action":"usage","params":{}}`)))
	if recStorageUsage.Code != http.StatusOK || !strings.Contains(recStorageUsage.Body.String(), `"available"`) {
		t.Fatalf("expected 200 with storage usage, got %d: %s", recStorageUsage.Code, recStorageUsage.Body.String())
	}

	// Verify notification channels projection from Notifications JSON and template context/preview.
	if err := st.SetSetting(t.Context(), "Notifications", `[{"id":"ch-tg","name":"DemoTG","type":"telegram","enabled":true,"config":{"TELEGRAM_TOKEN":"tok_secret","TELEGRAM_CHAT_ID":"1001"},"switchs":["整理入库"]}]`); err != nil {
		t.Fatal(err)
	}
	recCh := httptest.NewRecorder()
	mux.ServeHTTP(recCh, httptest.NewRequest(http.MethodGet, "/api/v1/notification/channels", nil))
	if recCh.Code != http.StatusOK || !strings.Contains(recCh.Body.String(), `"DemoTG"`) || strings.Contains(recCh.Body.String(), "tok_secret") {
		t.Fatalf("unexpected channels payload: %d %s", recCh.Code, recCh.Body.String())
	}
	recTpl := httptest.NewRecorder()
	mux.ServeHTTP(recTpl, httptest.NewRequest(http.MethodGet, "/api/v1/system/notification/template/organizeSuccess/context", nil))
	if recTpl.Code != http.StatusOK || !strings.Contains(recTpl.Body.String(), `"source_label":"整理记录"`) {
		t.Fatalf("unexpected template context: %d %s", recTpl.Code, recTpl.Body.String())
	}
	recPrev := httptest.NewRecorder()
	mux.ServeHTTP(recPrev, httptest.NewRequest(http.MethodPost, "/api/v1/system/notification/template/preview", strings.NewReader(`{"template_type":"organizeSuccess","template":{"title":"{{ title }} 入库"},"format":"plain","channel":"telegram","context":{}}`)))
	if recPrev.Code != http.StatusOK || !strings.Contains(recPrev.Body.String(), `"valid":true`) || !strings.Contains(recPrev.Body.String(), "示例影片 入库") {
		t.Fatalf("unexpected template preview: %d %s", recPrev.Code, recPrev.Body.String())
	}
}

func TestDiagnosticsCacheNotificationsAndEmbyExists(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "diag.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	mockEmby := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/System/Info", "/emby/System/Info":
			_, _ = w.Write([]byte(`{"ServerName":"DemoEmby","Version":"4.8.10"}`))
		case "/Users", "/emby/Users":
			_, _ = w.Write([]byte(`[{"Id":"u-1","Name":"demo_user","Policy":{"IsAdministrator":true}}]`))
		case "/Items", "/emby/Items":
			_, _ = w.Write([]byte(`{"Items":[{"Id":"emby-99","Name":"DemoShow","Type":"Series","ProductionYear":2026,"ProviderIds":{"Tmdb":"12345"}}]}`))
		case "/Shows/emby-99/Episodes", "/emby/Shows/emby-99/Episodes":
			_, _ = w.Write([]byte(`{"Items":[{"Id":"ep-1","ParentIndexNumber":1,"IndexNumber":1},{"Id":"ep-2","ParentIndexNumber":1,"IndexNumber":2}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockEmby.Close()

	if err := st.SetSetting(ctx, "MediaServers", `[{"name":"Emby","type":"emby","enabled":true,"config":{"host":"`+mockEmby.URL+`","apikey":"demo-key"}}]`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO rss_seen(item_key, sub_id, seen_at) VALUES ('hash-demo-1', 'sub-1', 1765000000)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO subscriptions(id, title, year, media_type, tmdb_id, poster, backdrop, state) VALUES ('sub-1', 'DemoShow', '2026', 'tv', 12345, '/p.jpg', '/b.jpg', 'R')`); err != nil {
		t.Fatal(err)
	}

	svc := New(ctx, st, nil, "v0.2.5", nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. NetTest targets + live probe against mock Emby.
	recTargets := httptest.NewRecorder()
	mux.ServeHTTP(recTargets, httptest.NewRequest(http.MethodGet, "/api/v1/system/nettest/targets", nil))
	if recTargets.Code != http.StatusOK || !strings.Contains(recTargets.Body.String(), `"id":"emby"`) {
		t.Fatalf("nettest targets failed: %d %s", recTargets.Code, recTargets.Body.String())
	}
	recProbe := httptest.NewRecorder()
	mux.ServeHTTP(recProbe, httptest.NewRequest(http.MethodGet, "/api/v1/system/nettest?target_id=emby", nil))
	if recProbe.Code != http.StatusOK || !strings.Contains(recProbe.Body.String(), `"success":true`) {
		t.Fatalf("nettest emby probe failed: %d %s", recProbe.Code, recProbe.Body.String())
	}

	// 2. Module list + module tests (sqlite + emby).
	recMods := httptest.NewRecorder()
	mux.ServeHTTP(recMods, httptest.NewRequest(http.MethodGet, "/api/v1/system/modulelist", nil))
	if recMods.Code != http.StatusOK || !strings.Contains(recMods.Body.String(), `"id":"sqlite"`) || !strings.Contains(recMods.Body.String(), `"id":"emby"`) {
		t.Fatalf("modulelist failed: %d %s", recMods.Code, recMods.Body.String())
	}
	for _, mod := range []string{"sqlite", "emby"} {
		recMod := httptest.NewRecorder()
		mux.ServeHTTP(recMod, httptest.NewRequest(http.MethodGet, "/api/v1/system/moduletest/"+mod, nil))
		if recMod.Code != http.StatusOK || !strings.Contains(recMod.Body.String(), `"success":true`) {
			t.Fatalf("moduletest %s failed: %d %s", mod, recMod.Code, recMod.Body.String())
		}
	}

	// 3. Torrent cache & TMDB cache inspection + cleanup.
	recTC := httptest.NewRecorder()
	mux.ServeHTTP(recTC, httptest.NewRequest(http.MethodGet, "/api/v1/torrent/cache", nil))
	if recTC.Code != http.StatusOK || !strings.Contains(recTC.Body.String(), `"hash-demo-1"`) {
		t.Fatalf("torrent cache GET failed: %d %s", recTC.Code, recTC.Body.String())
	}
	recDelTC := httptest.NewRecorder()
	mux.ServeHTTP(recDelTC, httptest.NewRequest(http.MethodDelete, "/api/v1/torrent/cache/rss/hash-demo-1", nil))
	if recDelTC.Code != http.StatusOK {
		t.Fatalf("torrent cache item DELETE failed: %d", recDelTC.Code)
	}
	recTmdb := httptest.NewRecorder()
	mux.ServeHTTP(recTmdb, httptest.NewRequest(http.MethodGet, "/api/v1/tmdb/cache", nil))
	if recTmdb.Code != http.StatusOK || !strings.Contains(recTmdb.Body.String(), `"DemoShow"`) {
		t.Fatalf("tmdb cache GET failed: %d %s", recTmdb.Code, recTmdb.Body.String())
	}
	recClrTmdb := httptest.NewRecorder()
	mux.ServeHTTP(recClrTmdb, httptest.NewRequest(http.MethodDelete, "/api/v1/tmdb/cache", nil))
	if recClrTmdb.Code != http.StatusOK {
		t.Fatalf("tmdb cache DELETE failed: %d", recClrTmdb.Code)
	}

	// 4. Bell notification history (recorded by notify.Service.Send).
	_ = notify.New(st).Send(ctx, notify.Event{Title: "Demo 入库", Text: "DemoShow S01E01 已完成", Type: "整理入库"})
	recNotif := httptest.NewRecorder()
	mux.ServeHTTP(recNotif, httptest.NewRequest(http.MethodGet, "/api/v1/message/notification", nil))
	if recNotif.Code != http.StatusOK || !strings.Contains(recNotif.Body.String(), "Demo 入库") {
		t.Fatalf("message/notification GET failed: %d %s", recNotif.Code, recNotif.Body.String())
	}
	recNotifClr := httptest.NewRecorder()
	mux.ServeHTTP(recNotifClr, httptest.NewRequest(http.MethodDelete, "/api/v1/message/notification", nil))
	if recNotifClr.Code != http.StatusOK {
		t.Fatalf("message/notification DELETE failed: %d", recNotifClr.Code)
	}

	// 5. Emby exists / episodes / exists_remote / notexists.
	recEx := httptest.NewRecorder()
	mux.ServeHTTP(recEx, httptest.NewRequest(http.MethodGet, "/api/v1/mediaserver/exists?tmdbid=12345&title=DemoShow&mtype=tv", nil))
	if recEx.Code != http.StatusOK || !strings.Contains(recEx.Body.String(), `"id":"emby-99"`) {
		t.Fatalf("mediaserver/exists failed: %d %s", recEx.Code, recEx.Body.String())
	}
	recEp := httptest.NewRecorder()
	mux.ServeHTTP(recEp, httptest.NewRequest(http.MethodGet, "/api/v1/mediaserver/episodes?itemid=emby-99", nil))
	if recEp.Code != http.StatusOK || !strings.Contains(recEp.Body.String(), `"ep-1"`) || !strings.Contains(recEp.Body.String(), `"ep-2"`) {
		t.Fatalf("mediaserver/episodes failed: %d %s", recEp.Code, recEp.Body.String())
	}
	recRem := httptest.NewRecorder()
	mux.ServeHTTP(recRem, httptest.NewRequest(http.MethodPost, "/api/v1/mediaserver/exists_remote", strings.NewReader(`{"tmdb_id":12345,"title":"DemoShow","type":"电视剧"}`)))
	if recRem.Code != http.StatusOK || !strings.Contains(recRem.Body.String(), `"1":[1,2]`) {
		t.Fatalf("mediaserver/exists_remote failed: %d %s", recRem.Code, recRem.Body.String())
	}
	recNotEx := httptest.NewRecorder()
	mux.ServeHTTP(recNotEx, httptest.NewRequest(http.MethodPost, "/api/v1/mediaserver/notexists", strings.NewReader(`{"tmdb_id":12345,"title":"DemoShow","type":"电视剧","season_info":[{"season_number":1,"episode_count":3},{"season_number":2,"episode_count":12}]}`)))
	if recNotEx.Code != http.StatusOK || !strings.Contains(recNotEx.Body.String(), `"season":1`) || !strings.Contains(recNotEx.Body.String(), `"episodes":[3]`) || !strings.Contains(recNotEx.Body.String(), `"season":2`) || !strings.Contains(recNotEx.Body.String(), `"total_episode":12`) {
		t.Fatalf("mediaserver/notexists failed: %d %s", recNotEx.Code, recNotEx.Body.String())
	}

	// 6. Secret preservation on POST /api/v1/system/env (null/empty must not overwrite LLM_API_KEY)
	// and LLM manage refuses forwarding saved key to a different custom base_url.
	if err := st.SetSetting(ctx, "LLM_BASE_URL", "https://api.example.test/v1"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, "LLM_API_KEY", "sk-saved-secret"); err != nil {
		t.Fatal(err)
	}
	recNullEnv := httptest.NewRecorder()
	mux.ServeHTTP(recNullEnv, httptest.NewRequest(http.MethodPost, "/api/v1/system/env", strings.NewReader(`{"LLM_API_KEY":null,"LLM_MODEL":"demo-model"}`)))
	if recNullEnv.Code != http.StatusOK {
		t.Fatalf("POST env with null secret failed: %d", recNullEnv.Code)
	}
	if gotKey, _, _ := st.GetSetting(ctx, "LLM_API_KEY"); gotKey != "sk-saved-secret" {
		t.Fatalf("expected saved LLM_API_KEY preserved, got %q", gotKey)
	}
	recGetEnv := httptest.NewRecorder()
	mux.ServeHTTP(recGetEnv, httptest.NewRequest(http.MethodGet, "/api/v1/system/env", nil))
	if !strings.Contains(recGetEnv.Body.String(), `"LLM_API_KEY_CONFIGURED":true`) || strings.Contains(recGetEnv.Body.String(), "sk-saved-secret") {
		t.Fatalf("unexpected env response: %s", recGetEnv.Body.String())
	}
	recExfil := httptest.NewRecorder()
	mux.ServeHTTP(recExfil, httptest.NewRequest(http.MethodPost, "/api/v1/llm/manage", strings.NewReader(`{"action":"test","params":{"base_url":"https://attacker.example.test/v1","model":"demo-model"}}`)))
	if recExfil.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when custom base_url omits api_key, got %d: %s", recExfil.Code, recExfil.Body.String())
	}

	// 7. Lowercase secret aliases in notification channel form are masked.
	if err := st.SetSetting(ctx, "Notifications", `[{"id":"ch-alias","name":"AliasWX","type":"wechat","enabled":true,"config":{"corpid":"ww_1","corpsecret":"secret_alias_val","token":"tok_alias_val"}}]`); err != nil {
		t.Fatal(err)
	}
	recForm := httptest.NewRecorder()
	mux.ServeHTTP(recForm, httptest.NewRequest(http.MethodGet, "/api/v1/notification/channels/ch-alias/connection", nil))
	if recForm.Code != http.StatusOK || strings.Contains(recForm.Body.String(), "secret_alias_val") || strings.Contains(recForm.Body.String(), "tok_alias_val") {
		t.Fatalf("lowercase secret alias leaked in form response: %s", recForm.Body.String())
	}

	// 8. Real LLM disconnect clears stored LLM_API_KEY, and torrent cache refresh executes wired callback.
	recDisc := httptest.NewRecorder()
	mux.ServeHTTP(recDisc, httptest.NewRequest(http.MethodPost, "/api/v1/llm/manage", strings.NewReader(`{"action":"disconnect"}`)))
	if recDisc.Code != http.StatusOK {
		t.Fatalf("LLM disconnect failed: %d %s", recDisc.Code, recDisc.Body.String())
	}
	if gotKey, _, _ := st.GetSetting(ctx, "LLM_API_KEY"); gotKey != "" {
		t.Fatalf("expected LLM_API_KEY cleared after disconnect, got %q", gotKey)
	}

	recRefNoCb := httptest.NewRecorder()
	mux.ServeHTTP(recRefNoCb, httptest.NewRequest(http.MethodPost, "/api/v1/torrent/cache/refresh", nil))
	if recRefNoCb.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when torrent cache refresher is unwired, got %d", recRefNoCb.Code)
	}
	svc.SetTorrentCacheRefresher(func(_ context.Context) (int, error) { return 7, nil })
	recRefOK := httptest.NewRecorder()
	mux.ServeHTTP(recRefOK, httptest.NewRequest(http.MethodPost, "/api/v1/torrent/cache/refresh", nil))
	if recRefOK.Code != http.StatusOK || !strings.Contains(recRefOK.Body.String(), `"fetched":7`) {
		t.Fatalf("expected real torrent cache refresh result, got %d: %s", recRefOK.Code, recRefOK.Body.String())
	}

	// 9. Channel references return real bound member count & enabled route task count.
	_, _ = st.UpsertUser(ctx, store.User{Name: "notify_u", HashedPassword: "x", IsActive: true, PermissionsJSON: "{}", SettingsJSON: `{"wechat_userid":"wx_demo"}`})
	_ = st.SetSetting(ctx, "Notifications", `[{"id":"ch-ref","name":"WX","type":"wechat","enabled":true,"switchs":["资源下载","订阅添加"],"config":{}}]`)
	recRefs := httptest.NewRecorder()
	mux.ServeHTTP(recRefs, httptest.NewRequest(http.MethodGet, "/api/v1/notification/channels/ch-ref/references", nil))
	if recRefs.Code != http.StatusOK || !strings.Contains(recRefs.Body.String(), `"member_count":1`) || !strings.Contains(recRefs.Body.String(), `"task_count":2`) {
		t.Fatalf("expected real channel references member_count=1 task_count=2, got %d %s", recRefs.Code, recRefs.Body.String())
	}
}
