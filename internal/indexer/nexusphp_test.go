package indexer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

const sampleNexusPHPHTML = `
<html><body>
<table class="torrents" border="0" cellpadding="0" cellspacing="0">
  <tr><td class="colhead">类型</td><td class="colhead">标题</td><td class="colhead">评论</td><td class="colhead">时间</td><td class="colhead">大小</td><td class="colhead">做种</td><td class="colhead">下载</td><td class="colhead">完成</td></tr>
  <tr>
    <td class="rowfollow">剧集</td>
    <td class="rowfollow">
      <table class="torrentname" width="100%">
        <tr>
          <td class="embedded">
            <a title="Rakshasa.Street.S01.2016.2160p.WEB-DL.HEVC.AAC-DemoTeam" href="details.php?id=98765&amp;hit=1"><b>Rakshasa.Street.S01...</b></a>
            <img class="pro_free2up" src="pic/trans.gif" alt="2X Free" />
            <img class="hitandrun" src="pic/trans.gif" alt="H&amp;R" />
            <br /><span>镇魂街 第一季 全24集 4K国漫</span>
          </td>
          <td class="embedded"><a href="download.php?id=98765"><img class="download" src="pic/trans.gif" /></a></td>
        </tr>
      </table>
    </td>
    <td class="rowfollow">3</td>
    <td class="rowfollow"><span title="2026-12-10 12:34:56">6天</span></td>
    <td class="rowfollow">12.5<br />GB</td>
    <td class="rowfollow">88</td>
    <td class="rowfollow">14</td>
    <td class="rowfollow">320</td>
  </tr>
</table>
</body></html>
`

func TestParseNexusPHPTorrentsHTMLAndSearchAllStream(t *testing.T) {
	items := parseNexusPHPTorrentsHTML(sampleNexusPHPHTML, "DemoPT", "https://pt.example.test", "pk_demo_123")
	if len(items) != 1 {
		t.Fatalf("expected 1 torrent, got %d", len(items))
	}
	got := items[0]
	if got.Title != "Rakshasa.Street.S01.2016.2160p.WEB-DL.HEVC.AAC-DemoTeam" {
		t.Fatalf("unexpected title: %q", got.Title)
	}
	if !strings.Contains(got.Description, "镇魂街") {
		t.Fatalf("expected chinese subtitle, got %q", got.Description)
	}
	if !strings.Contains(got.Enclosure, "download.php?id=98765") || !strings.Contains(got.Enclosure, "passkey=pk_demo_123") {
		t.Fatalf("expected download url with passkey, got %q", got.Enclosure)
	}
	if got.Size <= 12*1024*1024*1024 || got.Seeders != 88 || got.Peers != 14 || got.Grabs != 320 {
		t.Fatalf("unexpected metrics: size=%d seeders=%d peers=%d grabs=%d", got.Size, got.Seeders, got.Peers, got.Grabs)
	}
	if got.DownloadVolume != 0 || got.UploadVolume != 2 || !got.HitAndRun {
		t.Fatalf("expected 2XFree + H&R, got dl=%v up=%v hr=%v", got.DownloadVolume, got.UploadVolume, got.HitAndRun)
	}
	if got.PubDate != "2026-12-10 12:34:56" {
		t.Fatalf("unexpected pubdate: %q", got.PubDate)
	}

	// End-to-end HTTP test via mock NexusPHP site + SSE stream endpoint.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/torrents.php" || (r.URL.Query().Get("search") != "" && r.URL.Query().Get("search") != "镇魂街") {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Cookie") != "c_secure_uid=demo" {
			http.Error(w, "missing cookie", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(sampleNexusPHPHTML))
	}))
	defer ts.Close()

	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "indexer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, err = st.DB().ExecContext(ctx, `INSERT INTO sites(id, name, kind, rss_url, enabled) VALUES ('mp3-site-10', 'DemoPT', 'rss', ?, 1)`, ts.URL+"/torrentrss.php?passkey=pk_demo_123")
	if err != nil {
		t.Fatal(err)
	}
	_ = st.SetSetting(ctx, "SITE_URL_mp3-site-10", ts.URL)
	_ = st.SetSetting(ctx, "SITE_COOKIE_mp3-site-10", "c_secure_uid=demo")
	_ = st.SetSetting(ctx, "IndexerSites", `[10]`)

	svc := New(st, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/search/title?keyword=%E9%95%87%E9%AD%82%E8%A1%97", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Rakshasa.Street.S01") || !strings.Contains(rec.Body.String(), `"volume_factor":"2X免费"`) || !strings.Contains(rec.Body.String(), `"name":"Rakshasa Street"`) || !strings.Contains(rec.Body.String(), `"site":10`) {
		t.Fatalf("JSON search failed: %d %s", rec.Code, rec.Body.String())
	}

	streamRec := httptest.NewRecorder()
	mux.ServeHTTP(streamRec, httptest.NewRequest(http.MethodGet, "/api/v1/search/title/stream?keyword=%E9%95%87%E9%AD%82%E8%A1%97", nil))
	body := streamRec.Body.String()
	if streamRec.Code != http.StatusOK || !strings.Contains(body, `"type":"replace"`) || !strings.Contains(body, `"type":"done"`) || !strings.Contains(body, "DemoTeam") {
		t.Fatalf("SSE search stream failed: %d %s", streamRec.Code, body)
	}

	browseRec := httptest.NewRecorder()
	mux.ServeHTTP(browseRec, httptest.NewRequest(http.MethodGet, "/api/v1/site/resource/10", nil))
	if browseRec.Code != http.StatusOK || !strings.Contains(browseRec.Body.String(), "Rakshasa.Street.S01") || !strings.Contains(browseRec.Body.String(), `"site":10`) {
		t.Fatalf("site browse failed: %d %s", browseRec.Code, browseRec.Body.String())
	}

	// Verify single-quoted class='torrents' and apostrophe inside double-quoted title attribute.
	edgeHTML := `<table class='torrents'><tr><td><a title="King's.Speech.2010.2160p" href='details.php?id=42'>King's Speech</a><br /><span>İstanbul 字幕</span></td><td>4.2 GB</td><td>12</td><td>3</td><td>99</td></tr></table>`
	edgeItems := parseNexusPHPTorrentsHTML(edgeHTML, "DemoPT", "https://pt.example.test", "")
	if len(edgeItems) != 1 || edgeItems[0].Title != "King's.Speech.2010.2160p" || edgeItems[0].Seeders != 12 {
		t.Fatalf("edge HTML parse failed: %+v", edgeItems)
	}
}
