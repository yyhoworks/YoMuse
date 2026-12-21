package downloader

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func padHTML(body string) string {
	return "<html><head><title>DemoPT</title></head><body>" + body + strings.Repeat(" ", 220) + "</body></html>"
}

func TestParseDetailPageHRIsolationAndMarkers(t *testing.T) {
	// 1. Nav bar "H&R:" and NFO description containing "H&R: 5day" MUST NOT cause false positive!
	cleanHTML := padHTML(`
		<div id="info_block"><a href="myhr.php">H&amp;R: 2/10</a></div>
		<table id="outer"><tr><td>
			<h1>Demo.Movie.2026.2160p</h1>
			<table>
				<tr><td class="rowhead">下载</td><td class="rowfollow"><a href="download.php?id=12345">demo.torrent</a></td></tr>
				<tr><td class="rowhead">基本信息</td><td class="rowfollow">大小: 12GB | 类型: 电影</td></tr>
				<tr><td class="rowhead">简介</td><td class="rowfollow">NFO: H&amp;R: 5day <span class="circle-text">H5</span></td></tr>
			</table>
		</td></tr></table>
	`)
	res := ParseDetailPageHR(cleanHTML, 200, "https://demo-a.example.test/details.php?id=12345", "12345")
	if res.Status != "non_hr" || res.IsHR == nil || *res.IsHR || res.HRPageMode != "myhr" {
		t.Fatalf("expected clean non_hr with myhr mode, got %+v", res)
	}

	// 2. Circle-text H5 badge in H1 -> hr with 120h seed hours.
	h5HTML := padHTML(`
		<table id="outer"><tr><td>
			<h1>Demo.Series.S01 <span class="circle-text">H5</span></h1>
			<table><tr><td class="rowhead">下载</td><td class="rowfollow"><a href="download.php?id=67890">s01.torrent</a></td></tr></table>
		</td></tr></table>
	`)
	resH5 := ParseDetailPageHR(h5HTML, 200, "https://demo-a.example.test/details.php?id=67890", "67890")
	if resH5.Status != "hr" || resH5.SeedHours == nil || *resH5.SeedHours != 120 {
		t.Fatalf("expected H5 -> 120h hr, got %+v", resH5)
	}

	// 3. Basic Info "H&R: 3day" -> hr with 72h.
	kvHTML := padHTML(`
		<table id="outer"><tr><td>
			<table>
				<tr><td class="rowhead">基本信息</td><td class="rowfollow">大小: 8GB | H&amp;R: 3day | 做种: 12</td></tr>
			</table>
		</td></tr></table>
	`)
	resKV := ParseDetailPageHR(kvHTML, 200, "https://demo-a.example.test/details.php?id=111", "111")
	if resKV.Status != "hr" || resKV.SeedHours == nil || *resKV.SeedHours != 72 {
		t.Fatalf("expected H&R: 3day -> 72h, got %+v", resKV)
	}

	// 4. Negative value "H&R: 免HR" -> non_hr.
	negHTML := padHTML(`
		<table id="outer"><tr><td>
			<table>
				<tr><td class="rowhead">H&amp;R</td><td class="rowfollow">免HR</td></tr>
				<tr><td class="rowhead">基本信息</td><td class="rowfollow">大小: 5GB</td></tr>
			</table>
		</td></tr></table>
	`)
	resNeg := ParseDetailPageHR(negHTML, 200, "https://demo-a.example.test/details.php?id=222", "222")
	if resNeg.Status != "non_hr" {
		t.Fatalf("expected negative H&R value -> non_hr, got %+v", resNeg)
	}

	// 5. Cloudflare challenge page -> fail-closed error.
	cfHTML := padHTML(`<title>Just a moment...</title><div class="cf-browser-verification">Checking your browser</div>`)
	resCF := ParseDetailPageHR(cfHTML, 200, "https://demo-a.example.test/details.php?id=333", "333")
	if resCF.Status != "error" {
		t.Fatalf("expected fail-closed error on CF challenge, got %+v", resCF)
	}
}

func TestIsSafeSameSiteURL(t *testing.T) {
	allowed := []string{"demo-a.example.test"}
	if !IsSafeSameSiteURL("https://demo-a.example.test/details.php?id=1", allowed, "https", 443) {
		t.Fatalf("expected valid same-site URL to pass")
	}
	if IsSafeSameSiteURL("https://evil.example.org/details.php?id=1", allowed, "https", 443) {
		t.Fatalf("expected cross-domain URL to be rejected")
	}
	if IsSafeSameSiteURL("http://demo-a.example.test/details.php?id=1", allowed, "https", 443) {
		t.Fatalf("expected scheme downgrade to be rejected")
	}
	if IsSafeSameSiteURL("https://192.168.1.10/details.php?id=1", []string{"192.168.1.10"}, "https", 443) {
		t.Fatalf("expected private IP to be rejected")
	}
}

func TestVerifyBeforeCleanMyHRAndHNRDiscoveryAndCache(t *testing.T) {
	creds := &SiteCreds{
		Domain: "demo-a.example.test",
		Name:   "DemoPT-A",
		URL:    "https://demo-a.example.test",
		Cookie: "c_secure_uid=demo",
	}
	verifier := NewSiteHRVerifier(func(_ context.Context, _, _ string) (*SiteCreds, bool) {
		return creds, true
	}, nil)

	calls := 0
	verifier.httpGet = func(_ context.Context, targetURL string, _ *SiteCreds) (int, string, string, error) {
		calls++
		switch targetURL {
		case "https://demo-a.example.test/myhr.php?hrtype=1":
			return http.StatusOK, "", padHTML(`<table id="outer"><tr><th>HR编号</th><th>种子名称</th></tr><tr><td>1</td><td><a href="details.php?id=1001">Still Inspecting</a></td></tr></table>`), nil
		case "https://demo-a.example.test/myhr.php?hrtype=2":
			return http.StatusOK, "", padHTML(`<table id="outer"><tr><th>HR编号</th><th>种子名称</th></tr><tr><td>2</td><td><a href="details.php?id=1002">Passed</a></td></tr></table>`), nil
		default:
			return http.StatusNotFound, "", "", nil
		}
	}

	now := time.Now()
	// Torrent 1001 is inspecting -> blocked.
	chk1 := verifier.VerifyBeforeClean(context.Background(), "1001", "demo-a.example.test", "DemoPT-A", "myhr", now)
	if chk1.AllowDelete || chk1.Status != "inspecting" {
		t.Fatalf("expected 1001 inspecting block, got %+v", chk1)
	}
	// Torrent 1002 is in passed list -> allowed, AND hits 30m cache (still only 2 calls!).
	chk2 := verifier.VerifyBeforeClean(context.Background(), "1002", "demo-a.example.test", "DemoPT-A", "myhr", now.Add(5*time.Minute))
	if !chk2.AllowDelete || chk2.Status != "passed" {
		t.Fatalf("expected 1002 passed, got %+v", chk2)
	}
	if calls != 2 {
		t.Fatalf("expected 2 cached HTTP calls total, got %d", calls)
	}
	// Torrent 9999 not in passed list -> unconfirmed block.
	chk3 := verifier.VerifyBeforeClean(context.Background(), "9999", "demo-a.example.test", "DemoPT-A", "myhr", now.Add(5*time.Minute))
	if chk3.AllowDelete || chk3.Status != "unconfirmed" {
		t.Fatalf("expected 9999 unconfirmed block, got %+v", chk3)
	}

	// Test hnr.php ephemeral nav discovery (hnr.php -> permission denied with nav link hnr.php?id=8888 -> valid empty).
	verifier.ClearCache()
	hnrCalls := []string{}
	verifier.httpGet = func(_ context.Context, targetURL string, _ *SiteCreds) (int, string, string, error) {
		hnrCalls = append(hnrCalls, targetURL)
		switch targetURL {
		case "https://demo-a.example.test/hnr.php":
			return http.StatusOK, "", padHTML(`<div id="info_block"><a href="hnr.php?id=8888">H&amp;R</a></div><table id="outer"><tr><td>您无权访问此页面</td></tr></table>`), nil
		case "https://demo-a.example.test/hnr.php?id=8888":
			return http.StatusOK, "", padHTML(`<table id="outer"><tr><td>当前没有 H&amp;R 记录</td></tr></table>`), nil
		default:
			return http.StatusNotFound, "", "", nil
		}
	}
	chkHNR := verifier.VerifyBeforeClean(context.Background(), "2001", "demo-a.example.test", "DemoPT-A", "hnr", now)
	if !chkHNR.AllowDelete || chkHNR.Status != "passed" {
		t.Fatalf("expected hnr nav-id discovery to succeed, got %+v", chkHNR)
	}
	if len(hnrCalls) != 2 || hnrCalls[1] != "https://demo-a.example.test/hnr.php?id=8888" {
		t.Fatalf("unexpected hnr discovery calls: %v", hnrCalls)
	}
}
