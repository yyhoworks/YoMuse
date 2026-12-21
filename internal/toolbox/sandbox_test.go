package toolbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSandboxInfiniteLoopInterruptAndSSRFGuard(t *testing.T) {
	_, _, tbSvc := newTestToolbox(t)

	// 1. Metadata parse stops an infinite top-level loop cleanly.
	_, err := parseScriptMetadata("hang_top", `while (true) {}`)
	if err == nil {
		t.Fatal("expected top-level infinite loop to fail parse with timeout")
	}

	// 2. Runtime infinite loop is interrupted cleanly when parent context expires.
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	_, err = tbSvc.executeScriptInSandbox(ctx, "hang_run", `
		exports.meta = { id: 'hang_run', name: 'Hang' }
		exports.run = function () { while (true) {} }
	`, 10, nil, false, nil)
	if err == nil {
		t.Fatal("expected runtime infinite loop to be interrupted")
	}

	// 3. Throwing/infinite exported getters & result getters are trapped cleanly (no panic/hang).
	if _, err := parseScriptMetadata("bad_getter", `
		Object.defineProperty(exports, 'meta', { get() { throw new Error('boom-meta') } });
		exports.run = function () { return 'ok' }
	`); err == nil {
		t.Fatal("expected throwing exports.meta getter to return error rather than panic")
	}
	if _, err := tbSvc.executeScriptInSandbox(t.Context(), "bad_res_getter", `
		exports.meta = { id: 'bad_res_getter', name: 'BadRes' }
		exports.run = function () { return { get summary() { throw new Error('boom-res') } } }
	`, 5, nil, false, nil); err == nil {
		t.Fatal("expected throwing result getter to be trapped cleanly")
	}

	// 4. Catastrophic regex backtracking terminates via regexp2.DefaultMatchTimeout instead of hanging.
	startRe := time.Now()
	_, err = tbSvc.executeScriptInSandbox(t.Context(), "redos_test", `
		exports.meta = { id: 'redos_test', name: 'ReDoS' }
		exports.run = function () { return /^(a+)+$/.test('a'.repeat(35) + '!') }
	`, 10, nil, false, nil)
	if err == nil || time.Since(startRe) > 5*time.Second {
		t.Fatalf("expected catastrophic regex to fail within timeout, elapsed=%v err=%v", time.Since(startRe), err)
	}

	// 5. SSRF blocklist rejects cloud metadata IP and scoped IPv6 link-local addresses.
	for _, blockedURL := range []string{
		"http://169.254.169.254/latest/meta-data",
		"http://[fe80::1%25eth0]/",
		"http://metadata.google.internal/",
	} {
		_, err = tbSvc.executeScriptInSandbox(t.Context(), "ssrf_test", `
			exports.meta = { id: 'ssrf_test', name: 'SSRF' }
			exports.run = function (ctx) { return ctx.http.get('`+blockedURL+`') }
		`, 10, nil, false, nil)
		if err == nil || !strings.Contains(err.Error(), "元数据") {
			t.Fatalf("expected metadata SSRF block error for %s, got %v", blockedURL, err)
		}
	}
}

func TestScriptLifecycleSecretsHotReloadAndExecution(t *testing.T) {
	st, _, tbSvc := newTestToolbox(t)

	// Mock external HTTP endpoint hit by script.
	var receivedAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"ok":true}`))
	}))
	defer srv.Close()

	var notifiedTitle string
	tbSvc.SetScriptDeps(ScriptDeps{
		Version:     func() string { return "0.4.0-test" },
		StrmEnabled: func(context.Context) bool { return true },
		SendNotify: func(_ context.Context, title, _ string) error {
			notifiedTitle = title
			return nil
		},
		ListTorrents: func(context.Context) ([]TorrentBrief, error) {
			return []TorrentBrief{{Hash: "abc", Name: "Demo.2026"}}, nil
		},
		ListSubscribes: func(context.Context) ([]SubscribeBrief, error) {
			return []SubscribeBrief{{ID: "s1", Name: "DemoShow", LackEpisode: 2}}, nil
		},
		EmbyStats: func(context.Context) MediaStatsBrief {
			return MediaStatsBrief{MovieCount: 10, TVCount: 5, EpisodeCount: 120}
		},
		HTTPClient: srv.Client(),
	})

	// 1. Reject invalid IDs & builtin collisions.
	if _, _, err := tbSvc.SaveScript(t.Context(), "../evil", `exports.run = function(){}`, false); err == nil {
		t.Fatal("expected path traversal ID rejected")
	}
	if _, _, err := tbSvc.SaveScript(t.Context(), "qb_clean", `exports.run = function(){}`, false); err == nil {
		t.Fatal("expected builtin ID collision rejected")
	}

	// 2. Save valid script tool with password field + HTTP + KV + notify + host ctx APIs.
	code := `
exports.meta = {
  id: 'demo_checker',
  name: '示例巡检脚本',
  meta: '自定义 · 沙箱测试',
  description: '验证 HTTP、KV、Emby/QB/订阅读取与加密凭据注入。',
  icon: 'mdi-radar',
  tone: 'emerald',
  schedule: '*/30 * * * *',
  schedule_text: '每 30 分钟',
}
exports.schema = [
  { key: 'endpoint', label: '接口地址', type: 'text', default: '' },
  { key: 'api_token', label: '接口令牌', type: 'password' },
]
exports.run = function (ctx) {
  const prevRuns = Number(ctx.kv.get('runs') || 0)
  ctx.kv.set('runs', prevRuns + 1)
  const r = ctx.http.post(ctx.config.endpoint, { hello: 'world' }, {
    headers: { Authorization: 'Bearer ' + ctx.config.api_token }
  })
  const stats = ctx.emby.stats()
  const subs = ctx.subscribes.list()
  const torrents = ctx.qb.listTorrents()
  ctx.notify.send('巡检完成', 'runs=' + (prevRuns + 1))
  return {
    summary: 'HTTP ' + r.status + ' · 电影 ' + stats.movie_count + ' · 订阅 ' + subs.length + ' · qB ' + torrents.length,
    short_summary: '第 ' + (prevRuns + 1) + ' 次成功',
    level: r.ok ? 'success' : 'error',
    items: [
      { label: '接口调用', status: r.ok ? 'ok' : 'error', badge: 'HTTP ' + r.status, detail: 'ok' },
    ],
  }
}
`
	desc, snap, err := tbSvc.SaveScript(t.Context(), "demo_checker", code, false)
	if err != nil {
		t.Fatalf("SaveScript failed: %v", err)
	}
	// Create mode (overwrite=false) MUST reject overwriting an existing script ID.
	if _, _, err := tbSvc.SaveScript(t.Context(), "demo_checker", code, false); err == nil {
		t.Fatal("expected overwrite=false to reject existing script ID")
	}
	// Mutable KV objects returned from kv.get MUST NOT bypass the 64 KiB cap or mutate stored state.
	_, kvErr := tbSvc.executeScriptInSandbox(t.Context(), "demo_checker", `
		exports.meta = { id: 'demo_checker', name: 'KV' }
		exports.run = function (ctx) {
			ctx.kv.set('obj', { a: 1 })
			const ref = ctx.kv.get('obj')
			ref.large = 'x'.repeat(100000)
			return { summary: 'ok' }
		}
	`, 5, nil, true, nil)
	if kvErr != nil {
		t.Fatalf("expected isolated kv.get clone to remain safe, got %v", kvErr)
	}
	if rawKV, ok, _ := st.GetSetting(t.Context(), settingPrefixScriptKV+"demo_checker"); !ok || len(rawKV) > 1024 {
		t.Fatalf("expected mutated ref not persisted to KV, len=%d", len(rawKV))
	}
	// Oversized file dropped into tools dir MUST be rejected cleanly with load_error.
	oversizePath := filepath.Join(tbSvc.ToolsDir(), "too_big.js")
	if err := os.WriteFile(oversizePath, []byte(strings.Repeat("a", maxScriptFileBytes+16)), 0o644); err != nil {
		t.Fatal(err)
	}
	// Uppercase .JS extension MUST be ignored consistently.
	if err := os.WriteFile(filepath.Join(tbSvc.ToolsDir(), "upper_case.JS"), []byte(`exports.run=function(){}`), 0o644); err != nil {
		t.Fatal(err)
	}
	tbSvc.ReloadScripts()
	snapCheck := tbSvc.Snapshot(t.Context())
	foundBigErr := false
	for _, tool := range snapCheck.Tools {
		if tool.ID == "too_big" && tool.LoadError != "" {
			foundBigErr = true
		}
		if tool.ID == "upper_case" {
			t.Fatal("uppercase .JS file should not be loaded")
		}
	}
	if !foundBigErr {
		t.Fatal("expected oversized script surfaced with load_error")
	}
	_ = os.Remove(oversizePath)
	if desc.ConfigMode != ConfigModeSchema || len(desc.Schema) != 2 || !desc.HasSchedule {
		t.Fatalf("unexpected descriptor: %+v", desc)
	}
	if len(snap.Tools) != 7 {
		t.Fatalf("expected 6 builtin + 1 script = 7 tools, got %d", len(snap.Tools))
	}

	// 3. Save config with secret password -> verify encrypted in DB, redacted on GET, preserved on blank update.
	detail, err := tbSvc.SaveScriptConfig(t.Context(), "demo_checker", map[string]any{
		"endpoint":  srv.URL,
		"api_token": "super-secret-token-value",
	})
	if err != nil {
		t.Fatalf("SaveScriptConfig failed: %v", err)
	}
	if detail.Config["api_token"] != "" {
		t.Fatalf("password field MUST be redacted on GET, got %v", detail.Config["api_token"])
	}
	if len(detail.ConfiguredSecretKeys) != 1 || detail.ConfiguredSecretKeys[0] != "api_token" {
		t.Fatalf("expected api_token in configured_secret_keys, got %v", detail.ConfiguredSecretKeys)
	}

	// Verify DB row is encrypted at rest (enc:v1:).
	var rawDBVal string
	if err := st.DB().QueryRowContext(t.Context(), `SELECT value FROM settings WHERE key = ?`, settingPrefixScriptConfig+"demo_checker").Scan(&rawDBVal); err != nil {
		t.Fatalf("read raw DB setting: %v", err)
	}
	if !strings.HasPrefix(rawDBVal, "enc:v1:") || strings.Contains(rawDBVal, "super-secret-token-value") {
		t.Fatalf("expected ToolScriptConfig encrypted at rest, got %q", rawDBVal)
	}

	// Saving again with blank password preserves original secret.
	if _, err := tbSvc.SaveScriptConfig(t.Context(), "demo_checker", map[string]any{
		"endpoint":  srv.URL,
		"api_token": "",
	}); err != nil {
		t.Fatalf("SaveScriptConfig blank preserve failed: %v", err)
	}

	// 4. Execute script and verify secret was injected, KV persisted across runs, notify fired.
	res1, err := tbSvc.RunScriptSync(t.Context(), "demo_checker")
	if err != nil {
		t.Fatalf("RunScriptSync #1 failed: %v", err)
	}
	if receivedAuth != "Bearer super-secret-token-value" {
		t.Fatalf("expected secret token injected in sandbox, got %q", receivedAuth)
	}
	if notifiedTitle != "巡检完成" || res1.ShortSummary != "第 1 次成功" {
		t.Fatalf("unexpected run #1 result: title=%q res=%+v", notifiedTitle, res1)
	}
	res2, err := tbSvc.RunScriptSync(t.Context(), "demo_checker")
	if err != nil {
		t.Fatalf("RunScriptSync #2 failed: %v", err)
	}
	if res2.ShortSummary != "第 2 次成功" {
		t.Fatalf("expected KV counter incremented to 2, got %+v", res2)
	}

	// 5. Dropping a broken .js directly into tools dir surfaces load_error without crashing other tools.
	brokenPath := filepath.Join(tbSvc.ToolsDir(), "broken_drop.js")
	if err := os.WriteFile(brokenPath, []byte(`exports.meta = {`), 0o644); err != nil {
		t.Fatal(err)
	}
	snapAfterDrop := tbSvc.Snapshot(t.Context())
	foundBroken := false
	for _, tool := range snapAfterDrop.Tools {
		if tool.ID == "broken_drop" && tool.LoadError != "" {
			foundBroken = true
		}
	}
	if !foundBroken {
		t.Fatalf("expected broken_drop.js surfaced with load_error, got %+v", snapAfterDrop.Tools)
	}

	// 6. Disabling script prevents RunScriptSync; deleting removes file, config, and KV.
	off := false
	if _, err := tbSvc.UpdatePreference(t.Context(), "demo_checker", &off, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := tbSvc.RunScriptSync(t.Context(), "demo_checker"); err == nil {
		t.Fatal("expected disabled script to refuse execution")
	}

	snapDel, err := tbSvc.DeleteScript(t.Context(), "demo_checker")
	if err != nil {
		t.Fatalf("DeleteScript failed: %v", err)
	}
	for _, tool := range snapDel.Tools {
		if tool.ID == "demo_checker" {
			t.Fatal("deleted script still present in registry snapshot")
		}
	}
	if _, ok, _ := st.GetSetting(t.Context(), settingPrefixScriptConfig+"demo_checker"); ok {
		t.Fatal("expected deleted script config purged")
	}
	if _, ok, _ := st.GetSetting(t.Context(), settingPrefixScriptKV+"demo_checker"); ok {
		t.Fatal("expected deleted script KV purged")
	}
}

func TestScriptHTTPEndpointsAndStarterTemplates(t *testing.T) {
	_, _, tbSvc := newTestToolbox(t)
	mux := http.NewServeMux()
	tbSvc.RegisterRoutes(mux)

	// Verify all starter templates parse cleanly.
	for _, tpl := range StarterTemplates() {
		if _, err := parseScriptMetadata(tpl.ID, tpl.Code); err != nil {
			t.Fatalf("starter template %q failed metadata validation: %v", tpl.ID, err)
		}
	}

	recTpl := httptest.NewRecorder()
	mux.ServeHTTP(recTpl, httptest.NewRequest(http.MethodGet, "/api/v1/toolbox/templates", nil))
	if recTpl.Code != http.StatusOK {
		t.Fatalf("GET templates expected 200, got %d", recTpl.Code)
	}

	// Test unsaved dry-run endpoint.
	body, _ := json.Marshal(map[string]any{
		"id":   "quick_test",
		"code": `exports.meta = { id: 'quick_test', name: 'Quick' }; exports.run = function (ctx) { ctx.log('hello'); return { summary: 'ok-' + ctx.env.strm_enabled } }`,
	})
	recTest := httptest.NewRecorder()
	mux.ServeHTTP(recTest, httptest.NewRequest(http.MethodPost, "/api/v1/toolbox/scripts/test", strings.NewReader(string(body))))
	if recTest.Code != http.StatusOK || !strings.Contains(recTest.Body.String(), "ok-true") {
		t.Fatalf("POST /scripts/test unexpected response: %d %s", recTest.Code, recTest.Body.String())
	}

	// Shutdown cancels active manual script execution and Wait returns cleanly.
	if _, _, err := tbSvc.SaveScript(t.Context(), "long_run", `
		exports.meta = { id: 'long_run', name: 'Long' }
		exports.run = function () { while (true) {} }
	`, false); err != nil {
		t.Fatal(err)
	}
	runDone := make(chan error, 1)
	go func() {
		_, err := tbSvc.RunScriptSync(context.Background(), "long_run")
		runDone <- err
	}()
	time.Sleep(80 * time.Millisecond)
	tbSvc.Shutdown()
	select {
	case err := <-runDone:
		if err == nil {
			t.Fatal("expected manual run cancelled by Shutdown")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown did not cancel active manual run")
	}
}
