package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"
)

const (
	maxViewKPIs    = 8
	maxViewColumns = 10
	maxViewRows    = 200
	maxViewActions = 8
)

// ScriptViewKPI is one numeric/metric tile in a declarative script workbench.
type ScriptViewKPI struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Tone  string `json:"tone,omitempty"` // default | primary | success | warning | danger
}

// ScriptViewBadge is an optional row status pill.
type ScriptViewBadge struct {
	Text string `json:"text"`
	Tone string `json:"tone,omitempty"`
}

// ScriptViewRow is one row inside a declarative script workbench table.
type ScriptViewRow struct {
	ID    string           `json:"id"`
	Cells []string         `json:"cells"`
	Badge *ScriptViewBadge `json:"badge,omitempty"`
}

// ScriptViewTable describes a searchable table rendered safely with native Vuetify/YOMUSE styling.
type ScriptViewTable struct {
	Searchable bool            `json:"searchable"`
	Columns    []string        `json:"columns"`
	Rows       []ScriptViewRow `json:"rows"`
}

// ScriptViewAction is a safe button wired back to exports.onAction(actionId, payload, ctx).
type ScriptViewAction struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Tone    string `json:"tone,omitempty"` // default | primary | success | warning | danger
	Confirm string `json:"confirm,omitempty"`
}

// ScriptViewPayload is the strictly sanitized declarative UI payload returned by exports.view(ctx).
type ScriptViewPayload struct {
	Title     string             `json:"title,omitempty"`
	Subtitle  string             `json:"subtitle,omitempty"`
	Notice    string             `json:"notice,omitempty"`
	KPIs      []ScriptViewKPI    `json:"kpis"`
	Table     *ScriptViewTable   `json:"table,omitempty"`
	Actions   []ScriptViewAction `json:"actions"`
	UpdatedAt string             `json:"updated_at"`
}

func sanitizeViewTone(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "primary", "sky", "info":
		return "primary"
	case "success", "emerald":
		return "success"
	case "warning", "amber":
		return "warning"
	case "danger", "error", "rose":
		return "danger"
	default:
		return "default"
	}
}

func normalizeScriptViewPayload(raw goja.Value) ScriptViewPayload {
	out := ScriptViewPayload{
		KPIs:      []ScriptViewKPI{},
		Actions:   []ScriptViewAction{},
		UpdatedAt: time.Now().Format("15:04:05"),
	}
	if raw == nil || goja.IsUndefined(raw) || goja.IsNull(raw) {
		return out
	}
	b, err := json.Marshal(raw.Export())
	if err != nil {
		return out
	}
	var parsed struct {
		Title    string `json:"title"`
		Subtitle string `json:"subtitle"`
		Notice   string `json:"notice"`
		KPIs     []struct {
			Label string `json:"label"`
			Value any    `json:"value"`
			Tone  string `json:"tone"`
		} `json:"kpis"`
		Table *struct {
			Searchable bool     `json:"searchable"`
			Columns    []string `json:"columns"`
			Rows       []struct {
				ID    string `json:"id"`
				Cells []any  `json:"cells"`
				Badge *struct {
					Text string `json:"text"`
					Tone string `json:"tone"`
				} `json:"badge"`
			} `json:"rows"`
		} `json:"table"`
		Actions []struct {
			ID      string `json:"id"`
			Label   string `json:"label"`
			Tone    string `json:"tone"`
			Confirm string `json:"confirm"`
		} `json:"actions"`
	}
	if json.Unmarshal(b, &parsed) != nil {
		return out
	}

	out.Title = truncateRunes(strings.TrimSpace(parsed.Title), 80)
	out.Subtitle = truncateRunes(strings.TrimSpace(parsed.Subtitle), 180)
	out.Notice = truncateRunes(strings.TrimSpace(parsed.Notice), 300)

	for i, k := range parsed.KPIs {
		if i >= maxViewKPIs {
			break
		}
		lbl := truncateRunes(strings.TrimSpace(k.Label), 32)
		if lbl == "" {
			continue
		}
		out.KPIs = append(out.KPIs, ScriptViewKPI{
			Label: lbl,
			Value: truncateRunes(strings.TrimSpace(optStr(k.Value)), 40),
			Tone:  sanitizeViewTone(k.Tone),
		})
	}

	if parsed.Table != nil && len(parsed.Table.Columns) > 0 {
		cols := make([]string, 0, min(len(parsed.Table.Columns), maxViewColumns))
		for i, c := range parsed.Table.Columns {
			if i >= maxViewColumns {
				break
			}
			cols = append(cols, truncateRunes(strings.TrimSpace(c), 32))
		}
		rows := make([]ScriptViewRow, 0, min(len(parsed.Table.Rows), maxViewRows))
		for i, r := range parsed.Table.Rows {
			if i >= maxViewRows {
				break
			}
			cells := make([]string, 0, len(cols))
			for j := 0; j < len(cols); j++ {
				if j < len(r.Cells) {
					cells = append(cells, truncateRunes(strings.TrimSpace(optStr(r.Cells[j])), 160))
				} else {
					cells = append(cells, "")
				}
			}
			rid := strings.TrimSpace(r.ID)
			if rid == "" {
				rid = fmt.Sprintf("row-%d", i+1)
			}
			row := ScriptViewRow{ID: truncateRunes(rid, 64), Cells: cells}
			if r.Badge != nil && strings.TrimSpace(r.Badge.Text) != "" {
				row.Badge = &ScriptViewBadge{
					Text: truncateRunes(strings.TrimSpace(r.Badge.Text), 32),
					Tone: sanitizeViewTone(r.Badge.Tone),
				}
			}
			rows = append(rows, row)
		}
		out.Table = &ScriptViewTable{
			Searchable: parsed.Table.Searchable,
			Columns:    cols,
			Rows:       rows,
		}
	}

	for i, act := range parsed.Actions {
		if i >= maxViewActions {
			break
		}
		aid := strings.TrimSpace(act.ID)
		lbl := strings.TrimSpace(act.Label)
		if aid == "" || lbl == "" {
			continue
		}
		out.Actions = append(out.Actions, ScriptViewAction{
			ID:      truncateRunes(aid, 48),
			Label:   truncateRunes(lbl, 36),
			Tone:    sanitizeViewTone(act.Tone),
			Confirm: truncateRunes(strings.TrimSpace(act.Confirm), 160),
		})
	}
	return out
}

func (s *Service) newScriptExecEnv(runCtx context.Context, scriptID string, perms []string, dryRun bool) *scriptExecEnv {
	permSet := make(map[string]bool, len(perms))
	for _, p := range perms {
		permSet[p] = true
	}
	s.mu.RLock()
	deps := s.scriptDeps
	s.mu.RUnlock()
	return &scriptExecEnv{
		ctx:         runCtx,
		scriptID:    scriptID,
		deps:        deps,
		svc:         s,
		permissions: permSet,
		dryRun:      dryRun,
	}
}

// LoadScriptView executes exports.view(ctx) inside the sandbox with shutdown/enabled admission
// and returns a sanitized declarative UI payload.
func (s *Service) LoadScriptView(ctx context.Context, id string) (ScriptViewPayload, error) {
	id = strings.TrimSpace(id)
	if err := validateScriptID(id); err != nil {
		return ScriptViewPayload{}, err
	}
	s.ReloadScripts()

	s.prefMu.Lock()
	enabled := s.IsToolEnabled(ctx, id)
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptViewPayload{}, errors.New("服务正在停止，已拒绝加载脚本面板")
	}
	if !enabled {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptViewPayload{}, fmt.Errorf("脚本 %s 已停用，请先重新启用", id)
	}
	ent, ok := s.scripts[id]
	if !ok || ent.Deleted {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptViewPayload{}, fmt.Errorf("未找到脚本工具 %s", id)
	}
	if ent.LoadError != "" {
		msg := ent.LoadError
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptViewPayload{}, fmt.Errorf("脚本存在语法错误：%s", msg)
	}
	if !ent.Descriptor.HasView {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptViewPayload{}, fmt.Errorf("脚本 %s 未导出 exports.view(ctx)", id)
	}
	s.runSeq++
	token := s.runSeq
	code := ent.Code
	timeoutSec := ent.TimeoutSec
	perms := append([]string(nil), ent.Descriptor.Permissions...)
	schema := append([]FieldSchema(nil), ent.Descriptor.Schema...)
	svcCtx := s.svcCtx
	baseCtx, baseCancel := context.WithTimeout(ctx, time.Duration(min(timeoutSec, 30))*time.Second)
	var stopLink func() bool
	if svcCtx != nil && svcCtx != ctx {
		stopLink = context.AfterFunc(svcCtx, baseCancel)
	}
	cancel := func() {
		if stopLink != nil {
			stopLink()
		}
		baseCancel()
	}
	runCtx := baseCtx
	s.activeCancels[token] = cancel
	s.wg.Add(1)
	s.mu.Unlock()
	s.prefMu.Unlock()

	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.activeCancels, token)
		s.mu.Unlock()
		s.wg.Done()
	}()

	cfg := s.buildRuntimeConfig(ctx, id, schema, nil)
	vm, moduleObj := initSandboxedVM()
	env := s.newScriptExecEnv(runCtx, id, perms, false)
	payload, err := runSandboxed(runCtx, vm, func() (ScriptViewPayload, error) {
		if _, err := vm.RunString(code); err != nil {
			return ScriptViewPayload{}, err
		}
		exp := extractExports(vm, moduleObj)
		if exp == nil {
			return ScriptViewPayload{}, errors.New("脚本缺少 exports")
		}
		fn, ok := goja.AssertFunction(exp.Get("view"))
		if !ok {
			return ScriptViewPayload{}, errors.New("脚本未导出 exports.view 函数")
		}
		ctxObj := buildJSContextObject(vm, env, cfg)
		val, err := fn(exp, ctxObj)
		if err != nil {
			return ScriptViewPayload{}, err
		}
		return normalizeScriptViewPayload(val), nil
	})
	if err != nil {
		return ScriptViewPayload{}, err
	}
	s.mu.RLock()
	cur, exists := s.scripts[id]
	canPersist := exists && cur == ent && !cur.Deleted
	s.mu.RUnlock()
	if canPersist {
		if ferr := env.flushKV(context.Background()); ferr != nil {
			return ScriptViewPayload{}, ferr
		}
	}
	return payload, nil
}

// ExecuteScriptAction invokes exports.onAction(actionId, payload, ctx) with the same atomic
// enabled-admission, single-flight concurrency lock, cancellation, and shutdown accounting as RunScriptSync.
func (s *Service) ExecuteScriptAction(ctx context.Context, id, actionID string, payload any) (ScriptRunResult, error) {
	id = strings.TrimSpace(id)
	actionID = strings.TrimSpace(actionID)
	if err := validateScriptID(id); err != nil {
		return ScriptRunResult{}, err
	}
	if actionID == "" {
		return ScriptRunResult{}, errors.New("动作 ID 不能为空")
	}
	s.ReloadScripts()

	s.prefMu.Lock()
	enabled := s.IsToolEnabled(ctx, id)
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptRunResult{}, errors.New("服务正在停止，已拒绝新的脚本动作")
	}
	if !enabled {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptRunResult{}, fmt.Errorf("脚本 %s 已停用，请先重新启用", id)
	}
	ent, ok := s.scripts[id]
	if !ok || ent.Deleted {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptRunResult{}, fmt.Errorf("未找到脚本工具 %s", id)
	}
	if ent.LoadError != "" {
		msg := ent.LoadError
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptRunResult{}, fmt.Errorf("脚本存在语法错误：%s", msg)
	}
	if !ent.Descriptor.HasAction {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptRunResult{}, fmt.Errorf("脚本 %s 未导出 exports.onAction(actionId, payload, ctx)", id)
	}
	if ent.Running {
		name := ent.Descriptor.Name
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptRunResult{}, fmt.Errorf("「%s」正在执行中，请稍候", name)
	}

	s.runSeq++
	token := s.runSeq
	svcCtx := s.svcCtx
	baseCtx, baseCancel := context.WithTimeout(ctx, time.Duration(ent.TimeoutSec)*time.Second)
	var stopLink func() bool
	if svcCtx != nil && svcCtx != ctx {
		stopLink = context.AfterFunc(svcCtx, baseCancel)
	}
	cancel := func() {
		if stopLink != nil {
			stopLink()
		}
		baseCancel()
	}
	runCtx := baseCtx
	ent.Running = true
	ent.ExecToken = token
	ent.Cancel = cancel
	s.activeCancels[token] = cancel
	code := ent.Code
	perms := append([]string(nil), ent.Descriptor.Permissions...)
	schema := append([]FieldSchema(nil), ent.Descriptor.Schema...)
	s.wg.Add(1)
	s.mu.Unlock()
	s.prefMu.Unlock()

	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.activeCancels, token)
		if cur, exists := s.scripts[id]; exists && cur == ent && cur.ExecToken == token {
			cur.Running = false
			cur.Cancel = nil
		}
		s.mu.Unlock()
		s.wg.Done()
	}()

	cfg := s.buildRuntimeConfig(ctx, id, schema, nil)
	started := time.Now()
	vm, moduleObj := initSandboxedVM()
	env := s.newScriptExecEnv(runCtx, id, perms, false)
	res, err := runSandboxed(runCtx, vm, func() (ScriptRunResult, error) {
		if _, err := vm.RunString(code); err != nil {
			return ScriptRunResult{}, err
		}
		exp := extractExports(vm, moduleObj)
		if exp == nil {
			return ScriptRunResult{}, errors.New("脚本缺少 exports")
		}
		fn, ok := goja.AssertFunction(exp.Get("onAction"))
		if !ok {
			return ScriptRunResult{}, errors.New("脚本未导出 exports.onAction 函数")
		}
		ctxObj := buildJSContextObject(vm, env, cfg)
		val, err := fn(exp, vm.ToValue(actionID), vm.ToValue(payload), ctxObj)
		if err != nil {
			return ScriptRunResult{}, err
		}
		return normalizeScriptResult(val, env.snapshotLogs(), time.Since(started)), nil
	})
	if err != nil {
		return ScriptRunResult{}, err
	}
	if ferr := env.flushKV(context.Background()); ferr != nil {
		return ScriptRunResult{}, ferr
	}
	return res, nil
}
