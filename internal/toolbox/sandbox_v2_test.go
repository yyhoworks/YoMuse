package toolbox

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestSandboxV2PermissionsDryRunEventsAndPinyin(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st, nil)
	svc.SetBaseContext(ctx)
	defer svc.Shutdown()

	var mu sync.Mutex
	var taggedCalls []string
	var createdSubs []string
	svc.SetScriptDeps(ScriptDeps{
		QBSetCategory: func(_ context.Context, hashes []string, cat string) error {
			mu.Lock()
			taggedCalls = append(taggedCalls, "cat:"+strings.Join(hashes, ",")+":"+cat)
			mu.Unlock()
			return nil
		},
		QBAddTags: func(_ context.Context, hashes, tags []string) error {
			mu.Lock()
			taggedCalls = append(taggedCalls, "tags:"+strings.Join(hashes, ",")+":"+strings.Join(tags, ","))
			mu.Unlock()
			return nil
		},
		CreateSubscribe: func(_ context.Context, in CreateSubscribeInput) (SubscribeBrief, error) {
			mu.Lock()
			createdSubs = append(createdSubs, in.Name)
			mu.Unlock()
			return SubscribeBrief{ID: "sub-created-1", Name: in.Name, Type: in.Type, TMDBID: in.TmdbID}, nil
		},
		TMDBSearch: func(_ context.Context, query, _ string) ([]TMDBSearchItem, error) {
			return []TMDBSearchItem{{ID: 209867, MediaType: "电视剧", Name: query, Year: "2023"}}, nil
		},
	})

	// 1. Missing permission must fail even during Dry-Run.
	noPermCode := `
exports.meta = { id: 'no_perm', name: '无权限测试', events: ['download.added'] }
exports.onEvent = function (ev, ctx) {
  ctx.qb.addTags(ev.hash, ['4K'])
  return { summary: 'ok' }
}
`
	if _, _, _, err := svc.SimulateScript(ctx, SimulateScriptRequest{
		Code: noPermCode, Mode: "event", EventName: EventDownloadAdded,
		Payload: map[string]any{"hash": "h1"}, DryRun: true,
	}); err == nil || !strings.Contains(err.Error(), "qb.write") {
		t.Fatalf("expected missing qb.write permission error, got %v", err)
	}

	// 2. With qb.write declared, Dry-Run intercepts write without invoking real callback.
	permCode := `
exports.meta = { id: 'auto_tag', name: '自动分类', events: ['download.added'], permissions: ['qb.write'] }
exports.onEvent = function (ev, ctx) {
  ctx.qb.setCategory(ev.hash, 'anime')
  ctx.qb.addTags(ev.hash, ['4K', '动画'])
  const py = ctx.text.pinyin(ctx.text.t2s('葬送的芙莉蓮'), { style: 'first_letter' }).toUpperCase()
  return { summary: 'py=' + py }
}
`
	desc, simRes, _, err := svc.SimulateScript(ctx, SimulateScriptRequest{
		Code: permCode, Mode: "event", EventName: EventDownloadAdded,
		Payload: map[string]any{"hash": "h1"}, DryRun: true,
	})
	if err != nil {
		t.Fatalf("SimulateScript dry-run: %v", err)
	}
	if desc.ID != "auto_tag" || simRes.Summary != "py=ZSDFLL" {
		t.Fatalf("unexpected dry-run result: desc=%+v res=%+v", desc, simRes)
	}
	mu.Lock()
	if len(taggedCalls) != 0 {
		t.Fatalf("dry-run must not mutate real qB, got %v", taggedCalls)
	}
	mu.Unlock()

	// 3. Save event script and verify live async DispatchEvent executes and calls qB write deps.
	if _, _, err := svc.SaveScript(ctx, "auto_tag", permCode, true); err != nil {
		t.Fatalf("SaveScript: %v", err)
	}
	svc.DispatchEvent(ctx, EventDownloadAdded, map[string]any{"hash": "h2", "name": "Demo.2160p"})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(taggedCalls)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	gotCalls := append([]string(nil), taggedCalls...)
	mu.Unlock()
	if len(gotCalls) < 2 || gotCalls[0] != "cat:h2:anime" {
		t.Fatalf("expected live event calls to qB, got %v", gotCalls)
	}

	// 4. Save webhook script, verify per-script token verification, rotation, and HTTP execution.
	whCode := `
exports.meta = { id: 'wh_demo', name: 'Webhook 演示', webhook: true, permissions: ['subscribes.write'] }
exports.onWebhook = function (req, ctx) {
  const hits = ctx.tmdb.search(req.json.title)
  const sub = ctx.subscribes.create({ tmdb_id: hits[0].id, type: hits[0].media_type, name: hits[0].name })
  return { status: 201, summary: 'created ' + sub.name, body: { ok: true, id: sub.id } }
}
`
	if _, _, err := svc.SaveScript(ctx, "wh_demo", whCode, true); err != nil {
		t.Fatalf("SaveScript webhook: %v", err)
	}
	detail, err := svc.GetScript(ctx, "wh_demo")
	if err != nil || !strings.HasPrefix(detail.WebhookToken, "ym_sk_") {
		t.Fatalf("expected auto-generated webhook token, got %+v err=%v", detail, err)
	}

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/toolbox/scripts/wh_demo/hook?token="+detail.WebhookToken, bytes.NewBufferString(`{"title":"三体"}`))
	if !svc.VerifyWebhookRequest(req, "wh_demo") {
		t.Fatalf("expected valid webhook token verification")
	}
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/toolbox/scripts/wh_demo/hook?token=wrong", nil)
	if svc.VerifyWebhookRequest(badReq, "wh_demo") {
		t.Fatalf("expected invalid webhook token rejected")
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected webhook HTTP 201, got %d body=%s", rec.Code, rec.Body.String())
	}
	var whBody map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &whBody); err != nil || whBody["id"] != "sub-created-1" {
		t.Fatalf("unexpected webhook JSON body: %s", rec.Body.String())
	}

	rotated, err := svc.RotateWebhookToken(ctx, "wh_demo")
	if err != nil || rotated == detail.WebhookToken {
		t.Fatalf("expected rotated webhook token distinct from previous, got %q err=%v", rotated, err)
	}
	if svc.VerifyWebhookRequest(req, "wh_demo") {
		t.Fatalf("expected old token invalid after rotation")
	}

	// 5. Dry-Run must intercept even GET requests and cap oversized result items cleanly.
	hitExternal := false
	extSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hitExternal = true
		_, _ = w.Write([]byte("ok"))
	}))
	defer extSrv.Close()
	dryGetCode := `
exports.meta = { id: 'dry_cap', name: 'Dry Cap' }
exports.run = function (ctx) {
  ctx.http.get('` + extSrv.URL + `/trigger')
  const items = []
  for (let i = 0; i < 300; i++) items.push({ label: 'row-' + i, status: 'ok', badge: 'ok' })
  return { summary: 'done', items }
}
`
	_, capRes, _, err := svc.SimulateScript(ctx, SimulateScriptRequest{Code: dryGetCode, Mode: "run", DryRun: true})
	if err != nil {
		t.Fatalf("SimulateScript dry GET cap: %v", err)
	}
	if hitExternal {
		t.Fatalf("dry-run must NOT send real outbound GET requests")
	}
	if len(capRes.Items) != maxResultItems {
		t.Fatalf("expected items capped at %d, got %d", maxResultItems, len(capRes.Items))
	}
}

func TestAllStarterTemplatesValidateCleanly(t *testing.T) {
	tpls := StarterTemplates()
	if len(tpls) < 6 {
		t.Fatalf("expected at least 6 starter templates, got %d", len(tpls))
	}
	for _, tpl := range tpls {
		parsed, err := parseScriptMetadata(tpl.ID, tpl.Code)
		if err != nil {
			t.Fatalf("template %q failed metadata parse: %v", tpl.ID, err)
		}
		if parsed.Descriptor.ID != tpl.ID {
			t.Fatalf("template %q ID mismatch: got %q", tpl.ID, parsed.Descriptor.ID)
		}
	}
}
