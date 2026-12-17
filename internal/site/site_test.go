package site

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestSiteMetaHydrationAndCompatRoutes(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := New(st)
	site := Site{ID: "mp3-site-1", Name: "DemoPT", Kind: "rss", RSSURL: "https://demo.example.test/rss.php", IsActive: true}
	if err := svc.Save(t.Context(), &site); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(t.Context(), "site_meta:mp3-site-1", `{"url":"https://demo.example.test/","cookie":"c_secure_uid=demo","ua":"CustomUA"}`); err != nil {
		t.Fatal(err)
	}

	got, err := svc.GetByID(t.Context(), "mp3-site-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "https://demo.example.test/" || got.Domain != "demo.example.test" {
		t.Fatalf("expected hydrated url & domain from site_meta, got %+v", got)
	}

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	for _, ep := range []string{"/api/v1/site/icon/mp3-site-1", "/api/v1/site/userdata/latest", "/api/v1/site/statistic"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ep, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d", ep, rec.Code)
		}
	}

	site2 := Site{ID: "mp3-site-2", Name: "AlphaPT", Kind: "rss", RSSURL: "https://alpha.example.test/rss.php", IsActive: true}
	if err := svc.Save(t.Context(), &site2); err != nil {
		t.Fatal(err)
	}
	priReq := httptest.NewRequest(http.MethodPost, "/api/v1/site/priorities", strings.NewReader(`[{"id":"mp3-site-1","pri":1},{"id":"mp3-site-2","pri":2}]`))
	priRec := httptest.NewRecorder()
	mux.ServeHTTP(priRec, priReq)
	if priRec.Code != http.StatusOK {
		t.Fatalf("priorities expected 200, got %d: %s", priRec.Code, priRec.Body.String())
	}
	ordered, err := svc.List(t.Context())
	if err != nil || len(ordered) != 2 || ordered[0].ID != "mp3-site-1" {
		t.Fatalf("expected persisted priority ordering mp3-site-1 first, got %+v (err=%v)", ordered, err)
	}

	// Verify www. domain normalization, site_userdata, site_statistics, and site_icons endpoints.
	if err := st.SetSetting(t.Context(), "site_meta:mp3-site-1", `{"url":"https://www.demo.example.test/","domain":"demo.example.test","cookie":"c_secure_uid=demo","ua":"CustomUA"}`); err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().ExecContext(t.Context(), `
		INSERT INTO site_userdata(domain, name, username, upload, download, ratio, bonus, updated_day)
		VALUES ('demo.example.test', 'DemoPT', 'demo_user', 1073741824, 536870912, 2.0, 1234.5, '2026-12-16')
	`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().ExecContext(t.Context(), `
		INSERT INTO site_statistics(domain, success, fail, seconds, lst_state, lst_mod_date)
		VALUES ('demo.example.test', 10, 0, 1, 0, '2026-12-16 10:00:00')
	`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().ExecContext(t.Context(), `
		INSERT INTO site_icons(domain, name, url, base64)
		VALUES ('demo.example.test', 'DemoPT', 'https://demo.example.test/', 'data:image/png;base64,iVBORw0KGgo=')
	`)
	if err != nil {
		t.Fatal(err)
	}

	udRec := httptest.NewRecorder()
	mux.ServeHTTP(udRec, httptest.NewRequest(http.MethodGet, "/api/v1/site/userdata/latest", nil))
	if udRec.Code != http.StatusOK || !strings.Contains(udRec.Body.String(), `"demo_user"`) {
		t.Fatalf("expected userdata latest to contain demo_user, got %d: %s", udRec.Code, udRec.Body.String())
	}

	statRec := httptest.NewRecorder()
	mux.ServeHTTP(statRec, httptest.NewRequest(http.MethodGet, "/api/v1/site/statistic/demo.example.test", nil))
	if statRec.Code != http.StatusOK || !strings.Contains(statRec.Body.String(), `"lst_state":0`) {
		t.Fatalf("expected site statistic lst_state=0, got %d: %s", statRec.Code, statRec.Body.String())
	}

	iconRec := httptest.NewRecorder()
	mux.ServeHTTP(iconRec, httptest.NewRequest(http.MethodGet, "/api/v1/site/icon/mp3-site-1", nil))
	if iconRec.Code != http.StatusOK || !strings.Contains(iconRec.Body.String(), `data:image/png;base64,`) {
		t.Fatalf("expected base64 site icon, got %d: %s", iconRec.Code, iconRec.Body.String())
	}

	// P1 #1 & P2 #13: PUT site with boolean proxy/render flags and explicit empty string clearing downloader/filter.
	putBody := `{"id":"mp3-site-1","name":"DemoPT","url":"https://demo.example.test/","rss":"https://demo.example.test/rss.php","proxy":false,"render":true,"public":false,"downloader":"qB","filter":"4K","is_active":true}`
	putRec := httptest.NewRecorder()
	mux.ServeHTTP(putRec, httptest.NewRequest(http.MethodPut, "/api/v1/site/", strings.NewReader(putBody)))
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT site with bool flags expected 200, got %d: %s", putRec.Code, putRec.Body.String())
	}
	clearBody := `{"id":"mp3-site-1","name":"DemoPT","url":"https://demo.example.test/","proxy":false,"render":false,"downloader":"","filter":"","is_active":true}`
	clearRec := httptest.NewRecorder()
	mux.ServeHTTP(clearRec, httptest.NewRequest(http.MethodPut, "/api/v1/site/", strings.NewReader(clearBody)))
	if clearRec.Code != http.StatusOK {
		t.Fatalf("PUT site clearing fields expected 200, got %d: %s", clearRec.Code, clearRec.Body.String())
	}
	afterClear, err := svc.GetByID(t.Context(), "mp3-site-1")
	if err != nil {
		t.Fatal(err)
	}
	if afterClear.Downloader != nil || afterClear.Filter != nil {
		t.Fatalf("expected cleared downloader/filter to be nil, got downloader=%v filter=%v", afterClear.Downloader, afterClear.Filter)
	}

	// P2 #8: POST /api/v1/site/userdata/{id} refreshes and persists live parsed stats.
	fakeSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html>上传量: 2.50 GB 下载量: 1.00 GB 分享率: 2.50 魔力值: 888.5</html>`))
	}))
	defer fakeSite.Close()
	if err := st.SetSetting(t.Context(), "SITE_URL_mp3-site-1", fakeSite.URL); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(t.Context(), "SITE_COOKIE_mp3-site-1", "uid=demo"); err != nil {
		t.Fatal(err)
	}
	refRec := httptest.NewRecorder()
	mux.ServeHTTP(refRec, httptest.NewRequest(http.MethodPost, "/api/v1/site/userdata/mp3-site-1", nil))
	if refRec.Code != http.StatusOK || !strings.Contains(refRec.Body.String(), `"bonus":888.5`) {
		t.Fatalf("POST userdata refresh expected 200 with bonus 888.5, got %d: %s", refRec.Code, refRec.Body.String())
	}

	// P2 #9: Atomic RecordStatistic increments without losing counts.
	svc.RecordStatistic(t.Context(), "demo.example.test", true, 1)
	svc.RecordStatistic(t.Context(), "demo.example.test", true, 1)
	statAfter, ok := svc.GetStatistic(t.Context(), "demo.example.test")
	if !ok || statAfter.Success != 13 {
		t.Fatalf("expected atomic success count 13 (10 initial + 1 refresh + 2 records), got %+v", statAfter)
	}
}

func TestAutoSignIn404AndExcludedSites(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "signin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html>签到已得 100 魔力值</html>`))
	}))
	defer srvOK.Close()

	srv404 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv404.Close()

	svc := New(st)
	for _, entry := range []struct {
		id, name, url string
	}{
		{"s1", "DemoOK", srvOK.URL},
		{"s2", "DemoNoPage", srv404.URL},
		{"s3", "DemoIgnored", srvOK.URL},
	} {
		s := Site{ID: FlexID(entry.id), Name: entry.name, Kind: "rss", IsActive: true}
		if err := svc.Save(t.Context(), &s); err != nil {
			t.Fatal(err)
		}
		_ = st.SetSetting(t.Context(), "site_meta:"+entry.id, `{"url":"`+entry.url+`","cookie":"uid=demo"}`)
	}
	_ = st.SetSetting(t.Context(), "ToolSignInExcludedSites", `["DemoIgnored"]`)

	res, err := svc.AutoSignIn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]string{}
	for _, r := range res {
		name, _ := r["site"].(string)
		status, _ := r["status"].(string)
		byName[name] = status
	}
	if byName["DemoOK"] != "ok" || byName["DemoNoPage"] != "no_page" || byName["DemoIgnored"] != "ignored" {
		t.Fatalf("unexpected signin statuses: %+v", byName)
	}
}
