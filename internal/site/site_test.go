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
}
