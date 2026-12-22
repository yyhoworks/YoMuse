package toolbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestServerSideTampermonkeyV3BridgesViewAndUpdates(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/tm3.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st, nil)

	var trPaused, addedURLs []string
	var updatedSubFilter string
	var toggledSite string
	svc.SetScriptDeps(ScriptDeps{
		Version:     func() string { return "0.7.0" },
		StrmEnabled: func(context.Context) bool { return true },
		TRListTorrents: func(context.Context) ([]TRTorrentBrief, error) {
			return []TRTorrentBrief{{Hash: "tr1", Name: "Demo.S01E01.mkv", Ratio: 2.5}}, nil
		},
		TRPause: func(_ context.Context, hashes []string) error {
			trPaused = append(trPaused, hashes...)
			return nil
		},
		AddTorrent: func(_ context.Context, in AddTorrentInput) error {
			addedURLs = append(addedURLs, in.Downloader+"|"+in.URL)
			return nil
		},
		UpdateSubscribe: func(_ context.Context, id string, patch UpdateSubscribeInput) error {
			if patch.FilterRule != nil {
				updatedSubFilter = id + ":" + *patch.FilterRule
			}
			return nil
		},
		ListSites: func(context.Context) ([]SiteBrief, error) {
			return []SiteBrief{{ID: "s1", Name: "DemoPT", Domain: "demo.example.test", IsActive: true}}, nil
		},
		SetSiteEnabled: func(_ context.Context, id string, en bool) error {
			toggledSite = id
			return nil
		},
	})

	// 1. Tampermonkey-style header + v3 APIs + declarative view & action
	codeV1 := `// ==YoMuseScript==
// @version 1.0.0
// @author demo_user
// @category 下载与辅种
// ==/YoMuseScript==
exports.meta = {
  id: 'v3_demo',
  name: 'V3 油猴测试',
  permissions: ['tr.write', 'downloader.add', 'subscribes.write', 'sites.write']
}
exports.run = function(ctx) {
  const list = ctx.tr.listTorrents()
  ctx.tr.pause([list[0].hash])
  ctx.tr.addTorrent({ url: 'magnet:?xt=urn:btih:123456', paused: true })
  ctx.subscribes.update('sub-1', { filter_rule: '4K|REMUX' })
  const sites = ctx.sites.list()
  ctx.sites.setEnabled(sites[0].id, false)
  ctx.kv.set('runs', (ctx.kv.get('runs') || 0) + 1)
  return { summary: 'done' }
}
exports.view = function(ctx) {
  return {
    title: 'V3 面板',
    kpis: [{ label: '执行次数', value: ctx.kv.get('runs') || 0, tone: 'primary' }],
    table: { searchable: true, columns: ['名称'], rows: [{ id: '1', cells: ['Demo.S01E01.mkv'], badge: { text: '已处理', tone: 'success' } }] },
    actions: [{ id: 'bump', label: '计数+1', tone: 'primary' }]
  }
}
exports.onAction = function(actionId, payload, ctx) {
  if (actionId === 'bump') {
    ctx.kv.set('runs', (ctx.kv.get('runs') || 0) + 1)
    return { summary: '已加一' }
  }
  return { summary: 'noop' }
}
`
	if _, _, err := svc.SaveScript(ctx, "v3_demo", codeV1, true); err != nil {
		t.Fatalf("SaveScript: %v", err)
	}
	res, err := svc.RunScriptSync(ctx, "v3_demo")
	if err != nil || res.Summary != "done" {
		t.Fatalf("RunScriptSync failed: res=%#v err=%v", res, err)
	}
	if len(trPaused) != 1 || len(addedURLs) != 1 || updatedSubFilter != "sub-1:4K|REMUX" || toggledSite != "s1" {
		t.Fatalf("v3 bridges mismatch: trPaused=%v added=%v sub=%q site=%q", trPaused, addedURLs, updatedSubFilter, toggledSite)
	}

	view, err := svc.LoadScriptView(ctx, "v3_demo")
	if err != nil || len(view.KPIs) != 1 || view.KPIs[0].Value != "1" || view.Table == nil || len(view.Table.Rows) != 1 {
		t.Fatalf("LoadScriptView unexpected: %#v err=%v", view, err)
	}
	actRes, err := svc.ExecuteScriptAction(ctx, "v3_demo", "bump", nil)
	if err != nil || actRes.Summary != "已加一" {
		t.Fatalf("ExecuteScriptAction failed: %#v err=%v", actRes, err)
	}
	view2, _ := svc.LoadScriptView(ctx, "v3_demo")
	if view2.KPIs[0].Value != "2" {
		t.Fatalf("expected KPI updated to 2, got %#v", view2.KPIs)
	}

	// 2. FetchScriptPreview + Privilege Escalation Detection + scripts.json source browsing
	var srv *httptest.Server
	codeV2 := strings.Replace(codeV1, "@version 1.0.0", "@version 1.1.0", 1)
	codeV2 = strings.Replace(codeV2, "'sites.write'", "'sites.write', 'qb.write'", 1)
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3_demo.js":
			_, _ = w.Write([]byte(codeV2))
		case "/scripts.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "Demo Script Source",
				"scripts": []map[string]any{{
					"id": "v3_demo", "name": "V3 油猴测试", "version": "1.1.0",
					"author": "demo_user", "category": "下载与辅种",
					"url": srv.URL + "/v3_demo.js",
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	preview, err := svc.FetchScriptPreview(ctx, srv.URL+"/v3_demo.js")
	if err != nil {
		t.Fatalf("FetchScriptPreview: %v", err)
	}
	if !preview.AlreadyInstalled || !preview.HasChanges || !preview.Escalated {
		t.Fatalf("expected installed+changed+escalated, got %#v", preview)
	}
	if len(preview.AddedPermissions) != 1 || preview.AddedPermissions[0] != "qb.write" {
		t.Fatalf("expected added permission qb.write, got %v", preview.AddedPermissions)
	}
	if len(preview.DiffLines) == 0 {
		t.Fatalf("expected non-empty diff lines")
	}

	if _, err := svc.SaveScriptSourceURLs(ctx, []string{srv.URL + "/scripts.json"}); err != nil {
		t.Fatalf("SaveScriptSourceURLs: %v", err)
	}
	feeds, items := svc.BrowseScriptSources(ctx)
	if len(feeds) != 1 || !feeds[0].OK || len(items) != 1 || !items[0].Installed || !items[0].HasUpdate {
		t.Fatalf("BrowseScriptSources mismatch: feeds=%#v items=%#v", feeds, items)
	}

	// 3. GitHub blob -> raw conversion check
	gotRaw := ConvertGitHubBlobToRaw("https://github.com/demo/repo/blob/main/scripts/test.js")
	if gotRaw != "https://raw.githubusercontent.com/demo/repo/main/scripts/test.js" {
		t.Fatalf("unexpected raw URL: %s", gotRaw)
	}
}

func TestSandboxControlledDeleteAndEmbyPostGuardrails(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/test.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	var removedCalls []string
	var embyPostCalls []string
	var deletedSubIDs []string

	svc := New(st, nil)
	svc.SetScriptDeps(ScriptDeps{
		ListDownloadClients: func(context.Context) []DownloaderClientBrief {
			return []DownloaderClientBrief{{Name: "QB-Main", Type: "qbittorrent", Enabled: true, Default: true}}
		},
		RemoveTorrents: func(_ context.Context, target string, hashes []string, opts RemoveTorrentOptions, scriptID string) (RemoveTorrentResult, error) {
			removedCalls = append(removedCalls, target+":"+strings.Join(hashes, ","))
			return RemoveTorrentResult{
				Deleted:       []string{"h-ok"},
				SkippedHR:     []string{"h-hr"},
				SkippedExempt: []string{"h-keep"},
				NotFound:      []string{},
				DeleteFiles:   opts.DeleteFiles,
				RespectHR:     opts.RespectHR,
			}, nil
		},
		CheckHRProtected: func(_ context.Context, _, hash string) (HRCheckResult, error) {
			if hash == "h-hr" {
				return HRCheckResult{Protected: true, Reason: "命中 H&R 标签"}, nil
			}
			return HRCheckResult{}, nil
		},
		EmbyPost: func(_ context.Context, ep string, _ any) (any, error) {
			embyPostCalls = append(embyPostCalls, ep)
			return map[string]any{"ok": true}, nil
		},
		DeleteSubscribe: func(_ context.Context, id string) error {
			deletedSubIDs = append(deletedSubIDs, id)
			return nil
		},
	})

	// 1. Without downloader.delete permission -> MUST reject at runtime.
	noPermCode := `
exports.meta = { id: 'no_del_perm', name: '无删种权限' }
exports.run = function(ctx) {
  ctx.qb.remove(['h-ok'])
  return { summary: 'should fail' }
}
`
	if _, _, err := svc.SaveScript(ctx, "no_del_perm", noPermCode, true); err != nil {
		t.Fatalf("save no_del_perm: %v", err)
	}
	if _, err := svc.RunScriptSync(ctx, "no_del_perm"); err == nil || !strings.Contains(err.Error(), "downloader.delete") {
		t.Fatalf("expected missing downloader.delete error, got %v", err)
	}

	// 2. With downloader.delete + emby.write + subscribes.write: Dry-Run intercepts all writes; real run calls hooks.
	guardCode := `
exports.meta = {
  id: 'guard_demo',
  name: '删种与 Emby 写回测试',
  permissions: ['downloader.delete', 'emby.write', 'subscribes.write'],
}
exports.run = function(ctx) {
  const clients = ctx.download.listClients()
  const hr = ctx.qb.isHRProtected('h-hr')
  const r = ctx.qb.remove(['h-ok', 'h-hr', 'h-keep'], { deleteFiles: false, respectHR: true })
  ctx.emby.post('/Items/123', { Name: 'Demo' })
  ctx.subscribes.delete('sub-1')
  return {
    summary: 'clients=' + clients.length + ' hrCheck=' + hr.protected + ' del=' + r.deleted.length + ' hr=' + r.skipped_hr.length + ' dry=' + r.dry_run,
  }
}
`
	if _, _, err := svc.SaveScript(ctx, "guard_demo", guardCode, true); err != nil {
		t.Fatalf("save guard_demo: %v", err)
	}
	_, dryRes, _, err := svc.SimulateScript(ctx, SimulateScriptRequest{
		ID:     "guard_demo",
		Code:   guardCode,
		Mode:   "run",
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if len(removedCalls) != 0 || len(embyPostCalls) != 0 || len(deletedSubIDs) != 0 {
		t.Fatalf("dry-run must not mutate: removed=%v emby=%v sub=%v", removedCalls, embyPostCalls, deletedSubIDs)
	}
	if !strings.Contains(dryRes.Summary, "dry=true") || !strings.Contains(dryRes.Summary, "hrCheck=true") {
		t.Fatalf("expected dry=true & hrCheck=true in summary, got %s", dryRes.Summary)
	}

	realRes, err := svc.RunScriptSync(ctx, "guard_demo")
	if err != nil {
		t.Fatalf("real run failed: %v", err)
	}
	if len(removedCalls) != 1 || len(embyPostCalls) != 1 || len(deletedSubIDs) != 1 {
		t.Fatalf("expected all 3 real mutations once, got removed=%v emby=%v sub=%v", removedCalls, embyPostCalls, deletedSubIDs)
	}
	if !strings.Contains(realRes.Summary, "del=1 hr=1") {
		t.Fatalf("unexpected real summary: %s", realRes.Summary)
	}

	// 3. ctx.emby.post path traversal MUST be rejected.
	travCode := `
exports.meta = { id: 'emby_trav', name: '路径校验测试', permissions: ['emby.write'] }
exports.run = function(ctx) {
  ctx.emby.post('/../System/Shutdown', {})
  return { summary: 'should reject' }
}
`
	if _, _, err := svc.SaveScript(ctx, "emby_trav", travCode, true); err != nil {
		t.Fatalf("save emby_trav: %v", err)
	}
	if _, err := svc.RunScriptSync(ctx, "emby_trav"); err == nil || !strings.Contains(err.Error(), "合法相对路径") {
		t.Fatalf("expected traversal rejection, got %v", err)
	}

	// 4. Full ctx.fs.* (fs.read / fs.write / fs.delete) + Dry-Run + root safety check.
	workDir := strings.ReplaceAll(t.TempDir(), `\`, `/`)
	fsCode := `
exports.meta = {
  id: 'fs_demo',
  name: '文件系统全套能力测试',
  permissions: ['fs.read', 'fs.write', 'fs.delete'],
}
exports.run = function(ctx) {
  const dir = ` + "`" + workDir + "`" + `
  ctx.fs.mkdir(dir + '/sub')
  ctx.fs.writeText(dir + '/sub/a.txt', 'hello-yomuse')
  ctx.fs.copy(dir + '/sub/a.txt', dir + '/sub/b.txt')
  ctx.fs.link(dir + '/sub/a.txt', dir + '/sub/c.txt')
  ctx.fs.rename(dir + '/sub/b.txt', dir + '/sub/b2.txt')
  const txt = ctx.fs.stat(dir + '/sub/b2.txt').exists ? ctx.fs.readText(dir + '/sub/b2.txt') : 'dry'
  const items = ctx.fs.stat(dir + '/sub').exists ? ctx.fs.list(dir + '/sub').length : 0
  ctx.fs.remove(dir + '/sub', { recursive: true })
  const gone = !ctx.fs.stat(dir + '/sub').exists
  return { summary: 'txt=' + txt + ' items=' + items + ' gone=' + gone }
}
`
	if _, _, err := svc.SaveScript(ctx, "fs_demo", fsCode, true); err != nil {
		t.Fatalf("save fs_demo: %v", err)
	}
	_, dryFS, _, err := svc.SimulateScript(ctx, SimulateScriptRequest{ID: "fs_demo", Code: fsCode, Mode: "run", DryRun: true})
	if err != nil || !strings.Contains(dryFS.Summary, "txt=dry") {
		t.Fatalf("expected dry-run fs without mutating disk, got res=%#v err=%v", dryFS, err)
	}
	realFS, err := svc.RunScriptSync(ctx, "fs_demo")
	if err != nil || !strings.Contains(realFS.Summary, "txt=hello-yomuse items=3 gone=true") {
		t.Fatalf("expected full fs lifecycle pass, got res=%#v err=%v", realFS, err)
	}

	// 5. Minimal root sanity check: deleting filesystem root MUST fail.
	rootCode := `
exports.meta = { id: 'fs_root', name: '防误删根目录测试', permissions: ['fs.delete'] }
exports.run = function(ctx) {
  ctx.fs.remove('/', { recursive: true })
  return { summary: 'should fail' }
}
`
	if _, _, err := svc.SaveScript(ctx, "fs_root", rootCode, true); err != nil {
		t.Fatalf("save fs_root: %v", err)
	}
	if _, err := svc.RunScriptSync(ctx, "fs_root"); err == nil {
		t.Fatalf("expected root deletion error")
	}
}

func TestTemplateLibraryCRUDAndRestore(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/tpl.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st, nil)
	initial, hidden := svc.ListTemplates(ctx)
	if len(initial) < 10 || hidden != 0 {
		t.Fatalf("expected >=10 built-in templates and 0 hidden, got len=%d hidden=%d", len(initial), hidden)
	}

	// 1. Create custom template
	customCode := "exports.meta = { id: 'my_demo_tpl', name: '我的模板', permissions: ['fs.delete'] }\nexports.run = function(ctx) { return { summary: 'ok' } }"
	afterAdd, hidden, err := svc.SaveCustomTemplate(ctx, ScriptTemplate{
		Name:        "我的清理模板",
		Category:    "我的模板",
		Description: "测试自定义模板",
		Code:        customCode,
	})
	if err != nil {
		t.Fatalf("SaveCustomTemplate: %v", err)
	}
	if len(afterAdd) != len(initial)+1 || afterAdd[0].Builtin || !afterAdd[0].HighRisk || hidden != 0 {
		t.Fatalf("unexpected afterAdd first=%#v total=%d", afterAdd[0], len(afterAdd))
	}
	customID := afterAdd[0].ID

	// 1b. Creating a SECOND template with identical exports.meta.id MUST NOT overwrite the first.
	afterAdd2, _, err := svc.SaveCustomTemplate(ctx, ScriptTemplate{
		Name:        "我的第二个模板",
		Category:    "我的模板",
		Description: "测试同 meta.id 不覆盖",
		Code:        customCode,
	})
	if err != nil || len(afterAdd2) != len(initial)+2 || afterAdd2[0].ID == customID {
		t.Fatalf("second create should allocate unique ID without overwriting first: len=%d id1=%q id2=%q err=%v", len(afterAdd2), customID, afterAdd2[0].ID, err)
	}
	customID2 := afterAdd2[0].ID

	// 1c. Invalid infinite-loop / syntax-error script MUST be rejected on save (never stored).
	if _, _, err := svc.SaveCustomTemplate(ctx, ScriptTemplate{
		Name: "坏脚本",
		Code: "exports.meta = { id: 'bad' ",
	}); err == nil {
		t.Fatalf("expected invalid JS template to be rejected")
	}

	// 2. Hide a built-in template
	afterHide, hidden, err := svc.DeleteTemplate(ctx, "openlist_refresh")
	if err != nil || hidden != 1 || len(afterHide) != len(initial)+1 {
		t.Fatalf("hide builtin failed: len=%d hidden=%d err=%v", len(afterHide), hidden, err)
	}

	// 3. Permanently delete custom templates
	_, _, err = svc.DeleteTemplate(ctx, customID2)
	if err != nil {
		t.Fatalf("delete custom2 failed: %v", err)
	}
	afterDelCustom, hidden, err := svc.DeleteTemplate(ctx, customID)
	if err != nil || hidden != 1 || len(afterDelCustom) != len(initial)-1 {
		t.Fatalf("delete custom failed: len=%d hidden=%d err=%v", len(afterDelCustom), hidden, err)
	}

	// 4. Restore hidden built-in templates
	restored, hidden, err := svc.RestoreBuiltinTemplates(ctx)
	if err != nil || hidden != 0 || len(restored) != len(initial) {
		t.Fatalf("restore builtins failed: len=%d hidden=%d err=%v", len(restored), hidden, err)
	}

	// 5. Corrupted persisted JSON MUST fail closed on mutation instead of overwriting.
	_ = st.SetSetting(ctx, settingKeyCustomTemplates, `{corrupt-json`)
	if _, _, err := svc.SaveCustomTemplate(ctx, ScriptTemplate{Name: "新模板", Code: customCode}); err == nil {
		t.Fatalf("expected save to abort when custom template store is corrupted")
	}
}
