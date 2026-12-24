package system

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func setupSystemTestMux(t *testing.T) (*Service, *http.ServeMux, *store.Store) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(context.Background(), st, nil, "test", nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	return svc, mux, st
}

func doJSONReq(t *testing.T, mux *http.ServeMux, method, rawURL string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			t.Fatalf("encode payload: %v", err)
		}
	}
	req := httptest.NewRequest(method, rawURL, &body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestCustomRulesGroupsAndIdentifiersCRUD(t *testing.T) {
	_, mux, st := setupSystemTestMux(t)

	// 1. Custom rule CRUD including URL-encoded slash ID "A/B"
	rec := doJSONReq(t, mux, http.MethodPost, "/api/v1/rule/custom", map[string]any{
		"rule_id": "A/B", "name": "规则AB", "include": "WEB-DL",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create custom rule: got %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSONReq(t, mux, http.MethodPost, "/api/v1/rule/custom", map[string]any{
		"rule_id": "B", "name": "规则B", "include": "REMUX",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create second rule: got %d", rec.Code)
	}
	// GET returns { count, rules } envelope expected by web/src/api/rule.ts
	rec = doJSONReq(t, mux, http.MethodGet, "/api/v1/rule/custom", nil)
	var listResp struct {
		Data struct {
			Count int                `json:"count"`
			Rules []CustomFilterRule `json:"rules"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil || listResp.Data.Count != 2 || len(listResp.Data.Rules) != 2 {
		t.Fatalf("unexpected rule list response: %s", rec.Body.String())
	}

	// Create a rule group referencing A/B
	rec = doJSONReq(t, mux, http.MethodPost, "/api/v1/rule/groups", map[string]any{
		"name": "主力组", "rule_string": "A/B > B",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create group: got %d %s", rec.Code, rec.Body.String())
	}

	// Deleting referenced rule must return 409 Conflict
	rec = doJSONReq(t, mux, http.MethodDelete, "/api/v1/rule/custom/"+url.PathEscape("A/B"), nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 deleting referenced rule, got %d %s", rec.Code, rec.Body.String())
	}

	// Rename rule A/B -> C propagates into FilterRuleGroups
	rec = doJSONReq(t, mux, http.MethodPut, "/api/v1/rule/custom/"+url.PathEscape("A/B"), map[string]any{
		"new_rule_id": "C", "include": "",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update custom rule: got %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSONReq(t, mux, http.MethodGet, "/api/v1/rule/groups", nil)
	var grpResp struct {
		Data struct {
			Count      int               `json:"count"`
			RuleGroups []FilterRuleGroup `json:"rule_groups"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &grpResp); err != nil || len(grpResp.Data.RuleGroups) != 1 || grpResp.Data.RuleGroups[0].RuleString != "C > B" {
		t.Fatalf("expected group rule_string propagated to 'C > B', got %s", rec.Body.String())
	}

	// Reorder with stale expected_rule_ids must fail 409; valid reorder succeeds
	rec = doJSONReq(t, mux, http.MethodPut, "/api/v1/rule/custom/reorder", map[string]any{
		"rule_ids": []string{"B", "C"}, "expected_rule_ids": []string{"STALE"},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 stale reorder, got %d", rec.Code)
	}
	rec = doJSONReq(t, mux, http.MethodPut, "/api/v1/rule/custom/reorder", map[string]any{
		"rule_ids": []string{"B", "C"}, "expected_rule_ids": []string{"C", "B"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("valid reorder failed: %d %s", rec.Code, rec.Body.String())
	}

	// Delete group cleans SubscribeFilterRules reference
	_ = st.SetSetting(context.Background(), "SubscribeFilterRules", `["主力组","4K"]`)
	rec = doJSONReq(t, mux, http.MethodDelete, "/api/v1/rule/groups/"+url.PathEscape("主力组"), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete group: %d %s", rec.Code, rec.Body.String())
	}
	if raw, _, _ := st.GetSetting(context.Background(), "SubscribeFilterRules"); raw != `["4K"]` {
		t.Fatalf("expected SubscribeFilterRules scrubbed to [\"4K\"], got %s", raw)
	}

	// Now rule C can be deleted
	rec = doJSONReq(t, mux, http.MethodDelete, "/api/v1/rule/custom/C", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete unreferenced rule: %d %s", rec.Code, rec.Body.String())
	}

	// Custom identifiers GET envelope + POST CAS
	rec = doJSONReq(t, mux, http.MethodPost, "/api/v1/system/identifiers", map[string]any{
		"identifiers":          []string{"Old => New", "Foo <> Bar"},
		"expected_identifiers": []string{},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("replace identifiers: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSONReq(t, mux, http.MethodGet, "/api/v1/system/identifiers", nil)
	var idResp struct {
		Data struct {
			Count       int      `json:"count"`
			Identifiers []string `json:"identifiers"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &idResp); err != nil || idResp.Data.Count != 2 || len(idResp.Data.Identifiers) != 2 {
		t.Fatalf("unexpected identifiers response: %s", rec.Body.String())
	}
	rec = doJSONReq(t, mux, http.MethodPost, "/api/v1/system/identifiers", map[string]any{
		"identifiers":          []string{"X"},
		"expected_identifiers": []string{"STALE"},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on stale identifiers CAS, got %d", rec.Code)
	}
}

func TestRunSchedulerGetDatabaseBackupsAndClassification(t *testing.T) {
	svc, mux, _ := setupSystemTestMux(t)

	ran := false
	svc.RegisterJob(JobSpec{
		ID:   "demo_job",
		Name: "Demo",
		Run: func(context.Context) error {
			ran = true
			return nil
		},
	})
	// GET /api/v1/system/runscheduler?jobid=demo_job&sync=1 must work (frontend sends GET)
	rec := doJSONReq(t, mux, http.MethodGet, "/api/v1/system/runscheduler?jobid=demo_job&sync=1", nil)
	if rec.Code != http.StatusOK || !ran {
		t.Fatalf("GET runscheduler failed: code=%d ran=%v body=%s", rec.Code, ran, rec.Body.String())
	}

	// Database backup create -> list -> verify -> delete
	rec = doJSONReq(t, mux, http.MethodPost, "/api/v1/system/database/backups", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("create backup failed: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data DatabaseBackupArtifact `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Data.Name == "" || created.Data.DBType != "sqlite" || created.Data.CreatedAt == "" {
		t.Fatalf("unexpected backup artifact: %s", rec.Body.String())
	}
	rec = doJSONReq(t, mux, http.MethodPost, "/api/v1/system/database/backups/"+url.PathEscape(created.Data.Name)+"/verify", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"valid":true`)) {
		t.Fatalf("verify backup failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSONReq(t, mux, http.MethodDelete, "/api/v1/system/database/backups/"+url.PathEscape(created.Data.Name), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete backup failed: %d %s", rec.Code, rec.Body.String())
	}

	// Classification validate, preview, publish (with CAS), impact, rollback
	pol1 := map[string]any{
		"categories": []map[string]any{
			{"id": "c-movie", "media_type": "电影", "name": "华语电影", "path": []string{"华语电影"}, "enabled": true},
			{"id": "c-other", "media_type": "电影", "name": "其他电影", "path": []string{"其他电影"}, "enabled": true},
		},
		"rules": []map[string]any{{
			"id":          "r1",
			"name":        "华语匹配",
			"kind":        "category",
			"enabled":     true,
			"priority":    1,
			"media_types": []string{"电影"},
			"sources":     []string{},
			"when": map[string]any{
				"all": []map[string]any{{
					"field":    "media.language",
					"operator": "in",
					"value":    []string{"zh", "cn"},
				}},
			},
			"target": map[string]any{
				"category_id": "c-movie",
				"labels":      []string{"华语"},
			},
		}},
	}
	rec = doJSONReq(t, mux, http.MethodPost, "/api/v1/media/classification/validate", map[string]any{"policy": pol1})
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"valid":true`)) {
		t.Fatalf("validate classification failed: %d %s", rec.Code, rec.Body.String())
	}
	// Invalid nested target.category_id and unsupported operator must fail validation.
	badPol := map[string]any{
		"categories": []map[string]any{{"id": "c-movie", "media_type": "电影", "name": "华语电影", "path": []string{"华语电影"}, "enabled": true}},
		"rules": []map[string]any{{
			"id":      "r-bad",
			"kind":    "category",
			"enabled": true,
			"when":    map[string]any{"field": "media.language", "operator": "bogus_op", "value": "zh"},
			"target":  map[string]any{"category_id": "nonexistent", "labels": []string{}},
		}},
	}
	rec = doJSONReq(t, mux, http.MethodPost, "/api/v1/media/classification/validate", map[string]any{"policy": badPol})
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"valid":false`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`unknown_category_ref`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`unsupported_operator`)) {
		t.Fatalf("expected nested validation errors, got: %d %s", rec.Code, rec.Body.String())
	}

	// Publish rev 1 -> 2, verify stale expected_revision returns 409 conflict.
	rec = doJSONReq(t, mux, http.MethodPut, "/api/v1/media/classification/policy", map[string]any{"expected_revision": 1, "policy": pol1})
	if rec.Code != http.StatusOK {
		t.Fatalf("publish pol1 failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSONReq(t, mux, http.MethodPut, "/api/v1/media/classification/policy", map[string]any{"expected_revision": 1, "policy": pol1})
	if rec.Code != http.StatusConflict || !bytes.Contains(rec.Body.Bytes(), []byte(`classification_revision_conflict`)) {
		t.Fatalf("expected 409 CAS conflict on stale publish, got: %d %s", rec.Code, rec.Body.String())
	}

	rec = doJSONReq(t, mux, http.MethodPost, "/api/v1/media/classification/preview", map[string]any{
		"input": map[string]any{"kind": "media", "media": map[string]any{"type": "电影", "original_language": "zh", "title": "示例"}},
	})
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"rule_id":"r1"`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`"华语"`)) {
		t.Fatalf("preview nested rule failed: %d %s", rec.Code, rec.Body.String())
	}
	// Publish rev 2 -> 3 then rollback to rev 2 -> creates rev 4
	pol2 := map[string]any{"categories": []map[string]any{{"id": "c-2", "media_type": "电影", "name": "外语电影", "path": []string{"外语电影"}, "enabled": true}}, "rules": []any{}}
	rec = doJSONReq(t, mux, http.MethodPut, "/api/v1/media/classification/policy", map[string]any{"expected_revision": 2, "policy": pol2})
	if rec.Code != http.StatusOK {
		t.Fatalf("publish pol2 failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSONReq(t, mux, http.MethodPost, "/api/v1/media/classification/rollback/2", map[string]any{"expected_revision": 3})
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"restored_from_revision":2`)) {
		t.Fatalf("rollback failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestManualReviewsContractShape(t *testing.T) {
	_, mux, st := setupSystemTestMux(t)

	_, err := st.DB().ExecContext(t.Context(), `
		INSERT INTO transfer_history (src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status, errmsg)
		VALUES ('/dl/sample.mkv', '/media/Movies/Sample (2025)/Sample.mkv', 'link', '电影', 'Sample', '2025', 100, 0, 0, 0, 'disk full')
	`)
	if err != nil {
		t.Fatalf("seed transfer_history: %v", err)
	}

	rec := doJSONReq(t, mux, http.MethodGet, "/api/v1/transfer/tasks/manual-reviews?state=manual_review&page=1&page_size=20", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("manual-reviews failed: %d %s", rec.Code, rec.Body.String())
	}
	var page struct {
		Data struct {
			Total    int `json:"total"`
			Page     int `json:"page"`
			PageSize int `json:"page_size"`
			Items    []struct {
				TaskID         string `json:"task_id"`
				State          string `json:"state"`
				ReviewRevision int    `json:"review_revision"`
				Source         struct {
					Storage string `json:"storage"`
					Path    string `json:"path"`
				} `json:"source"`
				Step struct {
					OperationID string         `json:"operation_id"`
					Kind        string         `json:"kind"`
					Intent      map[string]any `json:"intent"`
					Error       string         `json:"error"`
				} `json:"step"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode page: %v", err)
	}
	if page.Data.Total != 1 || len(page.Data.Items) != 1 || page.Data.Page != 1 || page.Data.PageSize != 20 {
		t.Fatalf("unexpected page envelope: %+v", page.Data)
	}
	item := page.Data.Items[0]
	if item.State != "manual_review" || item.Source.Storage != "local" || item.Source.Path != "/dl/sample.mkv" ||
		item.Step.Kind != "legacy_execution_review" || item.Step.OperationID == "" || item.Step.Error != "disk full" ||
		item.Step.Intent["target_path"] != "/media/Movies/Sample (2025)/Sample.mkv" || item.ReviewRevision != 1 {
		t.Fatalf("unexpected manual review item shape: %+v", item)
	}

	recRetry := doJSONReq(t, mux, http.MethodGet, "/api/v1/transfer/tasks/manual-reviews?state=retry_wait", nil)
	if recRetry.Code != http.StatusOK || !bytes.Contains(recRetry.Body.Bytes(), []byte(`"total":0`)) {
		t.Fatalf("expected empty retry_wait list, got: %d %s", recRetry.Code, recRetry.Body.String())
	}
}

func TestClassificationRejectsInvalidAndRollbacksToRev1(t *testing.T) {
	_, mux, st := setupSystemTestMux(t)
	_ = st.SetSetting(t.Context(), "category.yaml", "movie:\n  华语电影:\n    original_language: zh\n")

	// M7-1: Invalid policy referencing unknown category must be rejected with 400.
	badPol := map[string]any{
		"expected_revision": 1,
		"policy": map[string]any{
			"categories": []map[string]any{{"id": "c-1", "media_type": "电影", "name": "华语", "path": []string{"华语"}, "enabled": true}},
			"rules": []map[string]any{{
				"id":     "r-bad",
				"kind":   "classify",
				"target": map[string]any{"category_id": "non-existent"},
			}},
		},
	}
	recBad := doJSONReq(t, mux, http.MethodPut, "/api/v1/media/classification/policy", badPol)
	if recBad.Code != http.StatusBadRequest || !bytes.Contains(recBad.Body.Bytes(), []byte(`invalid_classification_policy`)) {
		t.Fatalf("M7: expected 400 invalid_classification_policy, got %d: %s", recBad.Code, recBad.Body.String())
	}

	// M7-2: Valid publish rev 1 -> 2 must preserve rev 1 baseline so rollback/1 succeeds.
	goodPol := map[string]any{
		"expected_revision": 1,
		"policy": map[string]any{
			"categories": []map[string]any{{"id": "c-2", "media_type": "电影", "name": "新版分类", "path": []string{"新版分类"}, "enabled": true}},
			"rules":      []any{},
		},
	}
	recPub := doJSONReq(t, mux, http.MethodPut, "/api/v1/media/classification/policy", goodPol)
	if recPub.Code != http.StatusOK {
		t.Fatalf("publish rev 2 failed: %d %s", recPub.Code, recPub.Body.String())
	}
	recRB := doJSONReq(t, mux, http.MethodPost, "/api/v1/media/classification/rollback/1", map[string]any{"expected_revision": 2})
	if recRB.Code != http.StatusOK || !bytes.Contains(recRB.Body.Bytes(), []byte(`"restored_from_revision":1`)) || !bytes.Contains(recRB.Body.Bytes(), []byte(`华语电影`)) {
		t.Fatalf("M7: expected rollback to rev 1 restoring 华语电影, got %d: %s", recRB.Code, recRB.Body.String())
	}
}

func TestPublicSettingsAllowlistAndRuleGroupCascade(t *testing.T) {
	_, mux, st := setupSystemTestMux(t)

	// H4: DefaultMovieSubscribeConfig & IndexerSites must round-trip through /public/{key},
	// while Storages must strip secret config fields.
	_ = st.SetSetting(t.Context(), "DefaultMovieSubscribeConfig", `{"quality":"WEB-DL","resolution":"2160p"}`)
	_ = st.SetSetting(t.Context(), "IndexerSites", `["site-1","site-2"]`)
	_ = st.SetSetting(t.Context(), "Storages", `[{"id":"s1","name":"Cloud","type":"115","enabled":true,"config":{"cookie":"secret-val"}}]`)

	recDef := doJSONReq(t, mux, http.MethodGet, "/api/v1/system/setting/public/DefaultMovieSubscribeConfig", nil)
	if recDef.Code != http.StatusOK || !bytes.Contains(recDef.Body.Bytes(), []byte(`2160p`)) {
		t.Fatalf("H4: expected public DefaultMovieSubscribeConfig value, got %d: %s", recDef.Code, recDef.Body.String())
	}
	recIdx := doJSONReq(t, mux, http.MethodGet, "/api/v1/system/setting/public/IndexerSites", nil)
	if recIdx.Code != http.StatusOK || !bytes.Contains(recIdx.Body.Bytes(), []byte(`site-1`)) {
		t.Fatalf("H4: expected public IndexerSites value, got %d: %s", recIdx.Code, recIdx.Body.String())
	}
	recSt := doJSONReq(t, mux, http.MethodGet, "/api/v1/system/setting/public/Storages", nil)
	if recSt.Code != http.StatusOK || !bytes.Contains(recSt.Body.Bytes(), []byte(`"Cloud"`)) || bytes.Contains(recSt.Body.Bytes(), []byte(`secret-val`)) {
		t.Fatalf("H4: expected sanitized public Storages without secrets, got %d: %s", recSt.Code, recSt.Body.String())
	}

	// H3: Deleting a filter rule group cascades to frontend *FilterRuleGroups keys.
	recAddGrp := doJSONReq(t, mux, http.MethodPost, "/api/v1/rule/groups", map[string]any{"name": "删组测试", "rule_string": "4K"})
	if recAddGrp.Code != http.StatusOK {
		t.Fatalf("create rule group failed: %d %s", recAddGrp.Code, recAddGrp.Body.String())
	}
	_ = st.SetSetting(t.Context(), "SubscribeFilterRuleGroups", `["删组测试","保留组"]`)
	_ = st.SetSetting(t.Context(), "SearchFilterRuleGroups", `["删组测试"]`)
	_ = st.SetSetting(t.Context(), "BestVersionFilterRuleGroups", `["删组测试"]`)
	recDel := doJSONReq(t, mux, http.MethodDelete, "/api/v1/rule/groups/"+url.PathEscape("删组测试"), nil)
	if recDel.Code != http.StatusOK {
		t.Fatalf("delete rule group failed: %d %s", recDel.Code, recDel.Body.String())
	}
	if v, _, _ := st.GetSetting(t.Context(), "SubscribeFilterRuleGroups"); v != `["保留组"]` {
		t.Fatalf("expected SubscribeFilterRuleGroups scrubbed, got %s", v)
	}
	if v, _, _ := st.GetSetting(t.Context(), "SearchFilterRuleGroups"); v != `[]` {
		t.Fatalf("expected SearchFilterRuleGroups scrubbed, got %s", v)
	}
	if v, _, _ := st.GetSetting(t.Context(), "BestVersionFilterRuleGroups"); v != `[]` {
		t.Fatalf("expected BestVersionFilterRuleGroups scrubbed, got %s", v)
	}
}

func TestRuleGroupValidationStartupAuditAndRuleTestBuiltins(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Seed a legacy broken rule group before Service startup to test startup audit + UI annotation.
	_ = st.SetSetting(ctx, "FilterRuleGroups", `[{"name":"历史坏组","rule_string":"4K & !NO_SUCH_RULE"}]`)
	logs := NewLogRing(100)

	wasmPath := filepath.Join("..", "..", "dist", "mp_core_wasm.wasm")
	pool, _ := mpcore.NewPoolFromFile(ctx, wasmPath, 1)
	if pool != nil {
		defer pool.Close(ctx)
	}

	svc := New(ctx, st, pool, "test", logs)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Startup audit must emit a WARN log about the stale rule group.
	foundWarn := false
	for _, entry := range logs.Snapshot(50) {
		if strings.Contains(entry, "WARN") && strings.Contains(entry, "历史坏组") && strings.Contains(entry, "NO_SUCH_RULE") {
			foundWarn = true
			break
		}
	}
	if !foundWarn {
		t.Fatalf("expected startup audit WARN log for 历史坏组/NO_SUCH_RULE, got %+v", logs.Snapshot(50))
	}

	// 2. Listing rule groups annotates invalid_rules so frontend cards can show a warning badge.
	recList := doJSONReq(t, mux, http.MethodGet, "/api/v1/rule/groups", nil)
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), `"invalid_rules":["NO_SUCH_RULE"]`) {
		t.Fatalf("expected invalid_rules annotation in /api/v1/rule/groups, got %d: %s", recList.Code, recList.Body.String())
	}

	// 3. Creating a rule group with an unknown rule or malformed syntax must return 400.
	recBad := doJSONReq(t, mux, http.MethodPost, "/api/v1/rule/groups", map[string]any{
		"name": "非法新组", "rule_string": "4K & !UNKNOWN_TOKEN",
	})
	if recBad.Code != http.StatusBadRequest || !strings.Contains(recBad.Body.String(), "UNKNOWN_TOKEN") {
		t.Fatalf("expected 400 rejecting unknown token on group create, got %d: %s", recBad.Code, recBad.Body.String())
	}
	recSyntax := doJSONReq(t, mux, http.MethodPost, "/api/v1/rule/groups", map[string]any{
		"name": "语法错组", "rule_string": "4K && 1080P",
	})
	if recSyntax.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting malformed rule syntax, got %d: %s", recSyntax.Code, recSyntax.Body.String())
	}
	// Custom rule IDs containing whitespace or operators must be rejected.
	for _, badID := range []string{"A&B", "A B", "A>B", "A!B"} {
		recID := doJSONReq(t, mux, http.MethodPost, "/api/v1/rule/custom", map[string]any{
			"rule_id": badID, "name": "非法ID", "include": "Demo",
		})
		if recID.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 rejecting invalid rule ID %q, got %d: %s", badID, recID.Code, recID.Body.String())
		}
	}

	// 4. Creating a rule group mixing new built-ins (BLU, CNSUB, WEBDL, DOLBY) and a CustomFilterRule must succeed.
	recCustom := doJSONReq(t, mux, http.MethodPost, "/api/v1/rule/custom", map[string]any{
		"rule_id": "MYGRP", "name": "自定组", "include": "TeamDemo",
	})
	if recCustom.Code != http.StatusOK {
		t.Fatalf("create custom rule failed: %d %s", recCustom.Code, recCustom.Body.String())
	}
	recGood := doJSONReq(t, mux, http.MethodPost, "/api/v1/rule/groups", map[string]any{
		"name": "蓝光中字组", "rule_string": "BLU & CNSUB > !BLU & WEBDL & DOLBY & MYGRP",
	})
	if recGood.Code != http.StatusOK {
		t.Fatalf("expected valid builtin+custom rule group accepted, got %d: %s", recGood.Code, recGood.Body.String())
	}

	// 5. rule_test / ruletest must load built-ins + custom rules and fail on unknown rules.
	if pool == nil {
		return
	}
	recTest := doJSONReq(t, mux, http.MethodPost, "/api/v1/system/rule_test", map[string]any{
		"title":    "Movie.2025.2160p.WEB-DL.H265.Dolby.Vision-TeamDemo",
		"subtitle": "简繁中字",
		"rules":    []string{"WEBDL & DOLBY & CNSUB & MYGRP"},
	})
	if recTest.Code != http.StatusOK || !strings.Contains(recTest.Body.String(), `"matched":true`) {
		t.Fatalf("expected rule_test to match built-in+custom rules, got %d: %s", recTest.Code, recTest.Body.String())
	}
	recTestBad := doJSONReq(t, mux, http.MethodPost, "/api/v1/system/rule_test", map[string]any{
		"title": "Movie.2025.2160p.WEB-DL",
		"rules": []string{"!UNKNOWN_RULE"},
	})
	if recTestBad.Code != http.StatusBadRequest || !strings.Contains(recTestBad.Body.String(), "UNKNOWN_RULE") {
		t.Fatalf("expected rule_test to reject unknown rule with 400, got %d: %s", recTestBad.Code, recTestBad.Body.String())
	}
	recGetGroup := doJSONReq(t, mux, http.MethodGet, "/api/v1/system/ruletest?title=Movie.2025.2160p.UHD.BluRay.HEVC&subtitle=%E4%B8%AD%E5%AD%97&rulegroup_name="+url.QueryEscape("蓝光中字组"), nil)
	if recGetGroup.Code != http.StatusOK || !strings.Contains(recGetGroup.Body.String(), `"matched":true`) {
		t.Fatalf("expected GET ruletest by rulegroup_name to match BLU & CNSUB, got %d: %s", recGetGroup.Code, recGetGroup.Body.String())
	}
}
