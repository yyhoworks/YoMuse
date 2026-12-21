package toolbox

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/yyhoworks/YoMuse/internal/httpx"
)

const (
	settingPrefixScriptWebhookToken = "ToolScriptWebhookToken:"
	maxWebhookBodyBytes             = 512 << 10
)

// WebhookRequest is the sanitized HTTP request passed to exports.onWebhook(req, ctx).
type WebhookRequest struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Query   map[string]string `json:"query"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	JSON    any               `json:"json"`
}

// WebhookResponse is the normalized HTTP response returned by exports.onWebhook(req, ctx).
type WebhookResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    any               `json:"body"`
}

// SimulateScriptRequest configures an editor simulation run across run / event / webhook modes.
type SimulateScriptRequest struct {
	ID        string         `json:"id"`
	Code      string         `json:"code"`
	Mode      string         `json:"mode"`       // "run" | "event" | "webhook"
	EventName string         `json:"event_name"` // e.g., "download.added"
	Payload   any            `json:"payload"`
	Config    map[string]any `json:"config"`
	DryRun    bool           `json:"dry_run"`
}

func normalizeWebhookResponse(raw goja.Value) WebhookResponse {
	resp := WebhookResponse{Status: http.StatusOK, Body: map[string]any{"ok": true}}
	if raw == nil || goja.IsUndefined(raw) || goja.IsNull(raw) {
		return resp
	}
	exported := raw.Export()
	m, ok := exported.(map[string]any)
	if !ok {
		resp.Body = exported
		return resp
	}
	if st := toInt(m["status"]); st >= 200 && st <= 599 {
		resp.Status = st
	}
	if hdrs := toStringMap(m["headers"]); len(hdrs) > 0 {
		resp.Headers = hdrs
	}
	if body, exists := m["body"]; exists {
		resp.Body = body
	} else {
		resp.Body = m
	}
	if encoded, err := json.Marshal(resp.Body); err != nil || len(encoded) > 256<<10 {
		resp.Status = http.StatusInternalServerError
		resp.Body = map[string]any{"error": "Webhook 响应体超出 256KB 上限或不可序列化"}
	}
	return resp
}

func generateWebhookToken() string {
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	return "ym_sk_" + hex.EncodeToString(buf)
}

func (s *Service) ensureWebhookToken(ctx context.Context, scriptID string) string {
	if s.store == nil || scriptID == "" {
		return ""
	}
	key := settingPrefixScriptWebhookToken + scriptID
	if tok, ok, err := s.store.GetSetting(ctx, key); err == nil && ok && strings.TrimSpace(tok) != "" {
		return strings.TrimSpace(tok)
	}
	tok := generateWebhookToken()
	_ = s.store.SetSetting(ctx, key, tok)
	return tok
}

// RotateWebhookToken generates and persists a brand-new per-script webhook token.
func (s *Service) RotateWebhookToken(ctx context.Context, id string) (string, error) {
	id = strings.TrimSpace(id)
	if err := validateScriptID(id); err != nil {
		return "", err
	}
	s.ReloadScripts()
	s.mu.RLock()
	ent, ok := s.scripts[id]
	hasWebhook := ok && ent.Descriptor.Webhook
	s.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("未找到脚本工具 %s", id)
	}
	if !hasWebhook {
		return "", fmt.Errorf("脚本 %s 未启用 exports.onWebhook 入口", id)
	}
	tok := generateWebhookToken()
	if s.store != nil {
		if err := s.store.SetSetting(ctx, settingPrefixScriptWebhookToken+id, tok); err != nil {
			return "", err
		}
	}
	return tok, nil
}

// VerifyWebhookRequest validates the per-script webhook token via constant-time comparison.
func (s *Service) VerifyWebhookRequest(r *http.Request, scriptID string) bool {
	if s == nil || s.store == nil || r == nil {
		return false
	}
	id := strings.TrimSpace(scriptID)
	if validateScriptID(id) != nil {
		return false
	}
	expected, ok, err := s.store.GetSetting(r.Context(), settingPrefixScriptWebhookToken+id)
	if err != nil || !ok || strings.TrimSpace(expected) == "" {
		return false
	}
	expected = strings.TrimSpace(expected)
	candidates := []string{
		r.URL.Query().Get("token"),
		r.URL.Query().Get("secret"),
		r.Header.Get("X-Webhook-Token"),
		r.Header.Get("X-Webhook-Secret"),
	}
	for _, cand := range candidates {
		c := strings.TrimSpace(cand)
		if c != "" && len(c) == len(expected) && subtle.ConstantTimeCompare([]byte(c), []byte(expected)) == 1 {
			return true
		}
	}
	return false
}

// DispatchEvent asynchronously triggers all enabled scripts subscribed to eventName.
func (s *Service) DispatchEvent(ctx context.Context, eventName string, payload map[string]any) {
	ev := strings.ToLower(strings.TrimSpace(eventName))
	if !validScriptEvents[ev] {
		return
	}
	s.ReloadScripts()

	s.mu.RLock()
	if s.shuttingDown {
		s.mu.RUnlock()
		return
	}
	var targets []string
	for _, id := range s.scriptOrder {
		ent := s.scripts[id]
		if ent == nil || ent.Deleted || ent.LoadError != "" {
			continue
		}
		for _, subEv := range ent.Descriptor.Events {
			if subEv == ev {
				targets = append(targets, id)
				break
			}
		}
	}
	baseCtx := s.svcCtx
	s.mu.RUnlock()

	if len(targets) == 0 {
		return
	}
	clonedPayload := map[string]any{"event": ev}
	for k, v := range payload {
		clonedPayload[k] = v
	}
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	for _, id := range targets {
		if !s.IsToolEnabled(baseCtx, id) {
			continue
		}
		// Hold mu across shuttingDown check + wg.Add(1) so Shutdown() cannot race into wg.Wait().
		s.mu.RLock()
		if s.shuttingDown {
			s.mu.RUnlock()
			return
		}
		s.wg.Add(1)
		s.mu.RUnlock()
		go func(scriptID string) {
			defer s.wg.Done()
			select {
			case s.eventSem <- struct{}{}:
				defer func() { <-s.eventSem }()
			case <-baseCtx.Done():
				return
			}
			_, _ = s.runScriptEventSync(baseCtx, scriptID, ev, clonedPayload)
		}(id)
	}
}

func linkExecutionContext(parentCtx, svcCtx context.Context) (context.Context, context.CancelFunc) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	runCtx, baseCancel := context.WithCancel(parentCtx)
	var stopLink func() bool
	if svcCtx != nil && svcCtx != parentCtx {
		stopLink = context.AfterFunc(svcCtx, baseCancel)
	}
	return runCtx, func() {
		if stopLink != nil {
			stopLink()
		}
		baseCancel()
	}
}

func (s *Service) runScriptEventSync(ctx context.Context, id, eventName string, payload map[string]any) (ScriptRunResult, error) {
	s.prefMu.Lock()
	enabled := s.IsToolEnabled(ctx, id)
	s.mu.Lock()
	if s.shuttingDown || !enabled {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptRunResult{}, errors.New("脚本已停用或服务正在停止")
	}
	ent, ok := s.scripts[id]
	if !ok || ent.Deleted || ent.LoadError != "" {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptRunResult{}, fmt.Errorf("脚本不可执行: %s", id)
	}
	s.runSeq++
	token := s.runSeq
	runCtx, cancel := linkExecutionContext(ctx, s.svcCtx)
	s.activeCancels[token] = cancel
	code := ent.Code
	timeoutSec := ent.TimeoutSec
	schema := append([]FieldSchema(nil), ent.Descriptor.Schema...)
	perms := append([]string(nil), ent.Descriptor.Permissions...)
	s.mu.Unlock()
	s.prefMu.Unlock()

	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.activeCancels, token)
		s.mu.Unlock()
	}()

	cfg := s.buildRuntimeConfig(runCtx, id, schema, nil)
	res, _, err := s.executeScriptInvocation(runCtx, id, code, timeoutSec, cfg, true, nil, scriptInvocation{
		Mode:        "event",
		EventName:   eventName,
		Payload:     payload,
		Permissions: perms,
	})
	s.recordScriptExecutionResult(id, ent, res, err)
	return res, err
}

// ExecuteScriptWebhook invokes exports.onWebhook(req, ctx) for an enabled script tool.
func (s *Service) ExecuteScriptWebhook(ctx context.Context, id string, req WebhookRequest) (WebhookResponse, ScriptRunResult, error) {
	id = strings.TrimSpace(id)
	if err := validateScriptID(id); err != nil {
		return WebhookResponse{Status: http.StatusBadRequest}, ScriptRunResult{}, err
	}
	s.ReloadScripts()

	s.prefMu.Lock()
	enabled := s.IsToolEnabled(ctx, id)
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return WebhookResponse{Status: http.StatusServiceUnavailable}, ScriptRunResult{}, errors.New("服务正在停止")
	}
	if !enabled {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return WebhookResponse{Status: http.StatusForbidden}, ScriptRunResult{}, errors.New("该脚本工具已在管理工具箱中停用")
	}
	ent, ok := s.scripts[id]
	if !ok || ent.Deleted || ent.LoadError != "" || !ent.Descriptor.Webhook {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return WebhookResponse{Status: http.StatusNotFound}, ScriptRunResult{}, fmt.Errorf("未找到已启用 Webhook 的脚本 %s", id)
	}
	s.runSeq++
	token := s.runSeq
	runCtx, cancel := linkExecutionContext(ctx, s.svcCtx)
	s.activeCancels[token] = cancel
	code := ent.Code
	timeoutSec := ent.TimeoutSec
	schema := append([]FieldSchema(nil), ent.Descriptor.Schema...)
	perms := append([]string(nil), ent.Descriptor.Permissions...)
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

	cfg := s.buildRuntimeConfig(runCtx, id, schema, nil)
	res, wh, err := s.executeScriptInvocation(runCtx, id, code, timeoutSec, cfg, true, nil, scriptInvocation{
		Mode:        "webhook",
		Payload:     req,
		Permissions: perms,
	})
	s.recordScriptExecutionResult(id, ent, res, err)
	if err != nil {
		return WebhookResponse{Status: http.StatusInternalServerError, Body: map[string]any{"error": err.Error()}}, res, err
	}
	if wh == nil {
		return WebhookResponse{Status: http.StatusOK, Body: map[string]any{"ok": true, "summary": res.Summary}}, res, nil
	}
	return *wh, res, nil
}

// SimulateScript runs unsaved or saved editor code in run / event / webhook mode with optional Dry-Run write interception.
func (s *Service) SimulateScript(ctx context.Context, req SimulateScriptRequest) (ToolDescriptor, ScriptRunResult, *WebhookResponse, error) {
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		return ToolDescriptor{}, ScriptRunResult{}, nil, errors.New("服务正在停止")
	}
	s.runSeq++
	token := s.runSeq
	s.wg.Add(1)
	s.mu.Unlock()

	runCtx, cancel := s.deriveExecutionContext(ctx)
	s.mu.Lock()
	s.activeCancels[token] = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.activeCancels, token)
		s.mu.Unlock()
		s.wg.Done()
	}()

	parsed, err := parseScriptMetadata(strings.TrimSpace(req.ID), req.Code)
	if err != nil {
		return ToolDescriptor{}, ScriptRunResult{}, nil, err
	}
	id := parsed.Descriptor.ID
	cfg := s.buildRuntimeConfig(runCtx, id, parsed.Descriptor.Schema, req.Config)
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		switch {
		case parsed.Descriptor.HasRun:
			mode = "run"
		case len(parsed.Descriptor.Events) > 0:
			mode = "event"
		case parsed.Descriptor.Webhook:
			mode = "webhook"
		default:
			mode = "run"
		}
	}
	payload := req.Payload
	if mode == "webhook" {
		if _, isWH := payload.(WebhookRequest); !isWH {
			rawBytes, _ := json.Marshal(payload)
			payload = WebhookRequest{
				Method:  http.MethodPost,
				Path:    "/api/v1/toolbox/scripts/" + id + "/hook",
				Query:   map[string]string{},
				Headers: map[string]string{"Content-Type": "application/json"},
				Body:    string(rawBytes),
				JSON:    payload,
			}
		}
	}

	res, wh, err := s.executeScriptInvocation(runCtx, id, req.Code, parsed.TimeoutSec, cfg, false, nil, scriptInvocation{
		Mode:        mode,
		EventName:   req.EventName,
		Payload:     payload,
		Permissions: parsed.Descriptor.Permissions,
		DryRun:      req.DryRun,
	})
	if err != nil {
		return parsed.Descriptor, ScriptRunResult{}, nil, err
	}
	return parsed.Descriptor, res, wh, nil
}

func (s *Service) recordScriptExecutionResult(id string, ent *scriptEntry, res ScriptRunResult, err error) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, exists := s.scripts[id]; exists && cur == ent && !cur.Deleted {
		cur.LastRun = now
		if err != nil {
			cur.LastErr = err.Error()
			cur.LastResult = &ScriptRunResult{
				Summary:      err.Error(),
				ShortSummary: "执行失败",
				Level:        "error",
				Time:         now.Format("15:04:05"),
				Items:        []ScriptRunItem{},
			}
		} else {
			cur.LastErr = ""
			copied := res
			cur.LastResult = &copied
		}
	}
}

func (s *Service) handleScriptWebhook(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBodyBytes+1))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "读取 Webhook 请求体失败")
		return
	}
	if len(rawBody) > maxWebhookBodyBytes {
		httpx.Fail(w, http.StatusRequestEntityTooLarge, "Webhook 请求体不能超过 512KB")
		return
	}
	var parsedJSON any
	if len(rawBody) > 0 {
		_ = json.Unmarshal(rawBody, &parsedJSON)
	}
	query := map[string]string{}
	for k, vals := range r.URL.Query() {
		if strings.EqualFold(k, "token") || strings.EqualFold(k, "secret") {
			continue
		}
		if len(vals) > 0 {
			query[k] = vals[0]
		}
	}
	headers := map[string]string{}
	for k, vals := range r.Header {
		if strings.EqualFold(k, "Authorization") || strings.EqualFold(k, "Cookie") || strings.EqualFold(k, "X-Webhook-Token") || strings.EqualFold(k, "X-Webhook-Secret") {
			continue
		}
		if len(vals) > 0 {
			headers[k] = vals[0]
		}
	}
	whResp, _, execErr := s.ExecuteScriptWebhook(r.Context(), id, WebhookRequest{
		Method:  r.Method,
		Path:    r.URL.Path,
		Query:   query,
		Headers: headers,
		Body:    string(rawBody),
		JSON:    parsedJSON,
	})
	if execErr != nil {
		httpx.Fail(w, whResp.Status, execErr.Error())
		return
	}
	for k, v := range whResp.Headers {
		w.Header().Set(k, v)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(whResp.Status)
	_ = json.NewEncoder(w).Encode(whResp.Body)
}
