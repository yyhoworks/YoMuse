package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// CancelScript interrupts an active execution of a script tool if running.
func (s *Service) CancelScript(id string) bool {
	s.mu.Lock()
	ent, ok := s.scripts[id]
	var cancel context.CancelFunc
	if ok && ent.Running && ent.Cancel != nil {
		cancel = ent.Cancel
	}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

// Shutdown stops new script admissions, cancels all active runs and editor tests, and waits for completion.
func (s *Service) Shutdown() {
	s.prefMu.Lock()
	s.mu.Lock()
	s.shuttingDown = true
	cancels := make([]context.CancelFunc, 0, len(s.activeCancels))
	for _, fn := range s.activeCancels {
		if fn != nil {
			cancels = append(cancels, fn)
		}
	}
	s.mu.Unlock()
	s.prefMu.Unlock()

	for _, fn := range cancels {
		fn()
	}
	s.wg.Wait()
}

// Wait blocks until the script scheduler and all accounted script runs finish.
func (s *Service) Wait() {
	s.wg.Wait()
}

func (s *Service) deriveExecutionContext(parentCtx context.Context) (context.Context, context.CancelFunc) {
	base := parentCtx
	if base == nil {
		base = context.Background()
	}
	runCtx, cancel := context.WithCancel(base)
	s.mu.RLock()
	svcCtx := s.svcCtx
	s.mu.RUnlock()
	if svcCtx != nil && svcCtx != base {
		stop := context.AfterFunc(svcCtx, cancel)
		origCancel := cancel
		cancel = func() {
			stop()
			origCancel()
		}
	}
	return runCtx, cancel
}

// RunScriptSync executes a saved script tool synchronously with atomic enabled-admission,
// single-flight protection, generation-scoped completion, and shutdown accounting.
func (s *Service) RunScriptSync(ctx context.Context, id string) (ScriptRunResult, error) {
	id = strings.TrimSpace(id)
	if err := validateScriptID(id); err != nil {
		return ScriptRunResult{}, err
	}
	s.ReloadScripts()

	// Strict lock order: prefMu -> mu coordinates disable transitions with run admission.
	s.prefMu.Lock()
	enabled := s.IsToolEnabled(ctx, id)
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptRunResult{}, errors.New("服务正在停止，已拒绝新的脚本执行")
	}
	if !enabled {
		s.mu.Unlock()
		s.prefMu.Unlock()
		return ScriptRunResult{}, errors.New("该脚本工具已在「管理工具箱」中停用，请先重新启用")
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
		return ScriptRunResult{}, fmt.Errorf("脚本存在语法错误，请先修复：%s", msg)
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
	runCtx, baseCancel := context.WithCancel(ctx)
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
	ent.Running = true
	ent.ExecToken = token
	ent.Cancel = cancel
	s.activeCancels[token] = cancel
	code := ent.Code
	timeoutSec := ent.TimeoutSec
	schema := append([]FieldSchema(nil), ent.Descriptor.Schema...)
	perms := append([]string(nil), ent.Descriptor.Permissions...)
	hasRun := ent.Descriptor.HasRun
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

	if !hasRun {
		return ScriptRunResult{}, errors.New("该脚本仅声明事件或 Webhook 入口，请通过「代码 -> 模拟试跑」或对应触发器调用")
	}

	cfg := s.buildRuntimeConfig(ctx, id, schema, nil)
	canPersistKV := func() bool {
		s.mu.RLock()
		defer s.mu.RUnlock()
		cur, exists := s.scripts[id]
		return exists && cur == ent && !cur.Deleted && cur.ExecToken == token
	}
	res, _, err := s.executeScriptInvocation(runCtx, id, code, timeoutSec, cfg, true, canPersistKV, scriptInvocation{
		Mode:        "run",
		Permissions: perms,
	})

	now := time.Now()
	s.mu.Lock()
	if cur, exists := s.scripts[id]; exists && cur == ent && !cur.Deleted && cur.ExecToken == token {
		cur.LastRun = now
		if cur.Schedule != nil {
			cur.NextRun = cur.Schedule.Next(now)
		}
		if err != nil {
			cur.LastErr = err.Error()
			// Always overwrite LastResult so a later failure is never masked by an older success.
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
	s.mu.Unlock()
	return res, err
}

// TestUnsavedScript dry-runs unsaved editor code in the sandbox (accounted under shutdown Wait()).
func (s *Service) TestUnsavedScript(ctx context.Context, rawID, code string, configOverrides map[string]any) (ToolDescriptor, ScriptRunResult, error) {
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		return ToolDescriptor{}, ScriptRunResult{}, errors.New("服务正在停止，已拒绝新的脚本试跑")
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

	parsed, err := parseScriptMetadata(strings.TrimSpace(rawID), code)
	if err != nil {
		return ToolDescriptor{}, ScriptRunResult{}, err
	}
	id := parsed.Descriptor.ID
	cfg := s.buildRuntimeConfig(runCtx, id, parsed.Descriptor.Schema, configOverrides)
	res, err := s.executeScriptInSandbox(runCtx, id, code, parsed.TimeoutSec, cfg, false, nil)
	if err != nil {
		return parsed.Descriptor, ScriptRunResult{}, err
	}
	return parsed.Descriptor, res, nil
}

// StartScheduler starts the background cron loop for scheduled script tools.
func (s *Service) StartScheduler(ctx context.Context) {
	s.mu.Lock()
	if s.svcCtx == nil {
		s.svcCtx = ctx
	}
	s.mu.Unlock()

	s.ReloadScripts()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				s.runDueScripts(ctx, now)
			}
		}
	}()
}

func (s *Service) runDueScripts(ctx context.Context, now time.Time) {
	s.ReloadScripts()
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		return
	}
	var due []string
	for _, id := range s.scriptOrder {
		ent := s.scripts[id]
		if ent == nil || ent.Deleted || ent.LoadError != "" || ent.Schedule == nil || ent.Running || ent.NextRun.IsZero() {
			continue
		}
		if !now.Before(ent.NextRun) {
			due = append(due, id)
		}
	}
	s.mu.Unlock()

	for _, id := range due {
		if !s.IsToolEnabled(ctx, id) {
			s.mu.Lock()
			if ent, ok := s.scripts[id]; ok && ent.Schedule != nil {
				ent.NextRun = ent.Schedule.Next(now)
			}
			s.mu.Unlock()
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
			_, _ = s.RunScriptSync(ctx, scriptID)
		}(id)
	}
}

func (s *Service) loadScriptConfigRaw(ctx context.Context, id string) map[string]any {
	out := map[string]any{}
	if s == nil || s.store == nil || id == "" {
		return out
	}
	raw, ok, err := s.store.GetSetting(ctx, settingPrefixScriptConfig+id)
	if err == nil && ok && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func (s *Service) buildRuntimeConfig(ctx context.Context, id string, schema []FieldSchema, overrides map[string]any) map[string]any {
	saved := s.loadScriptConfigRaw(ctx, id)
	out := make(map[string]any, len(schema))
	for _, f := range schema {
		if f.Default != nil {
			out[f.Key] = f.Default
		}
		if v, ok := saved[f.Key]; ok {
			out[f.Key] = v
		}
		if overrides != nil {
			if ov, ok := overrides[f.Key]; ok {
				if f.Type == "password" && strings.TrimSpace(fmt.Sprint(ov)) == "" {
					continue
				}
				out[f.Key] = ov
			}
		}
	}
	return out
}

func buildRedactedConfig(schema []FieldSchema, raw map[string]any) (map[string]any, []string) {
	cfg := make(map[string]any, len(schema))
	secrets := []string{}
	for _, f := range schema {
		val, ok := raw[f.Key]
		if f.Type == "password" {
			cfg[f.Key] = ""
			if ok && strings.TrimSpace(fmt.Sprint(val)) != "" {
				secrets = append(secrets, f.Key)
			}
			continue
		}
		if ok {
			cfg[f.Key] = val
		} else if f.Default != nil {
			cfg[f.Key] = f.Default
		} else {
			switch f.Type {
			case "switch":
				cfg[f.Key] = false
			case "number":
				cfg[f.Key] = 0
			default:
				cfg[f.Key] = ""
			}
		}
	}
	return cfg, secrets
}
