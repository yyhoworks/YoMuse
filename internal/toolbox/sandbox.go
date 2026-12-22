package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/dlclark/regexp2/v2"
	"github.com/dop251/goja"
	"github.com/robfig/cron/v3"
)

func init() {
	// Cap native regexp2 backtracking so catastrophic JS regexes cannot hang past VM interrupts.
	regexp2.DefaultMatchTimeout = 2 * time.Second
}

const (
	defaultScriptTimeoutSec = 30
	maxScriptTimeoutSec     = 120
	metadataParseTimeout    = 2 * time.Second

	EventDownloadAdded      = "download.added"
	EventTransferDone       = "transfer.done"
	EventSubscribeCompleted = "subscribe.completed"
	EventEmbyWebhook        = "emby.webhook"

	PermQBWrite          = "qb.write"
	PermTRWrite          = "tr.write"
	PermDownloaderAdd    = "downloader.add"
	PermDownloaderDelete = "downloader.delete"
	PermSubscribesWrite  = "subscribes.write"
	PermSitesWrite       = "sites.write"
	PermEmbyWrite        = "emby.write"
	PermFSRead           = "fs.read"
	PermFSWrite          = "fs.write"
	PermFSDelete         = "fs.delete"
	PermHTTPExtended     = "http.extended"
)

var (
	scriptIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,47}$`)
	scriptIconPattern = regexp.MustCompile(`^mdi-[a-z0-9-]+$`)
	validToolTones    = map[string]bool{"sky": true, "emerald": true, "amber": true, "rose": true, "slate": true}
	validFieldTypes   = map[string]bool{"text": true, "password": true, "number": true, "switch": true, "select": true, "textarea": true}
	validScriptEvents = map[string]bool{
		EventDownloadAdded:      true,
		EventTransferDone:       true,
		EventSubscribeCompleted: true,
		EventEmbyWebhook:        true,
	}
	validScriptPermissions = map[string]bool{
		PermQBWrite:          true,
		PermTRWrite:          true,
		PermDownloaderAdd:    true,
		PermDownloaderDelete: true,
		PermSubscribesWrite:  true,
		PermSitesWrite:       true,
		PermEmbyWrite:        true,
		PermFSRead:           true,
		PermFSWrite:          true,
		PermFSDelete:         true,
		PermHTTPExtended:     true,
	}
	cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
)

// ScriptRunItem mirrors ToolboxResultDialog's structured item row.
type ScriptRunItem struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Status string `json:"status"` // "ok" | "skip" | "error"
	Badge  string `json:"badge"`
	Detail string `json:"detail"`
}

// ScriptRunResult is the normalized execution receipt returned by a script tool.
type ScriptRunResult struct {
	Summary      string          `json:"summary"`
	ShortSummary string          `json:"short_summary"`
	Level        string          `json:"level"` // "success" | "info" | "warning" | "error"
	Time         string          `json:"time"`
	DurationMS   int64           `json:"duration_ms"`
	Items        []ScriptRunItem `json:"items"`
}

type parsedScriptMeta struct {
	Descriptor ToolDescriptor
	TimeoutSec int
	Schedule   cron.Schedule
}

func validateScriptID(id string) error {
	if !scriptIDPattern.MatchString(id) {
		return fmt.Errorf("脚本 ID 须为 2~48 位小写字母、数字、下划线或连字符（当前：%q）", id)
	}
	return nil
}

// runSandboxed keeps the timeout/interrupt watcher active AND traps Goja getter/exception panics
// across the entire VM execution, export extraction, and result marshaling lifecycle.
func runSandboxed[T any](ctx context.Context, vm *goja.Runtime, fn func() (T, error)) (res T, err error) {
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt("脚本执行已超时或被主动取消")
		case <-done:
		}
	}()
	defer func() {
		close(done)
		if r := recover(); r != nil {
			if ctx.Err() != nil {
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					err = fmt.Errorf("脚本执行超时，已强制中止")
				} else {
					err = fmt.Errorf("脚本执行已被取消")
				}
				return
			}
			if goErr, ok := r.(error); ok {
				err = fmt.Errorf("脚本异常: %w", goErr)
			} else {
				err = fmt.Errorf("脚本异常: %v", r)
			}
		} else if err != nil && ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				err = fmt.Errorf("脚本执行超时，已强制中止")
			} else {
				err = fmt.Errorf("脚本执行已被取消")
			}
		}
	}()
	return fn()
}

func initSandboxedVM() (*goja.Runtime, *goja.Object) {
	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	exports := vm.NewObject()
	moduleObj := vm.NewObject()
	_ = moduleObj.Set("exports", exports)
	_ = vm.Set("exports", exports)
	_ = vm.Set("module", moduleObj)
	return vm, moduleObj
}

func extractExports(vm *goja.Runtime, moduleObj *goja.Object) *goja.Object {
	if modExp := moduleObj.Get("exports"); modExp != nil && !goja.IsUndefined(modExp) && !goja.IsNull(modExp) {
		if obj := modExp.ToObject(vm); obj != nil {
			return obj
		}
	}
	if exp := vm.Get("exports"); exp != nil && !goja.IsUndefined(exp) && !goja.IsNull(exp) {
		return exp.ToObject(vm)
	}
	return nil
}

// parseScriptMetadata evaluates top-level declarations in a 2s side-effect-free sandbox
// with interruption & panic recovery active throughout export/getter inspection.
func parseScriptMetadata(fallbackID, code string) (parsedScriptMeta, error) {
	if len(code) == 0 || strings.TrimSpace(code) == "" {
		return parsedScriptMeta{}, fmt.Errorf("脚本内容不能为空")
	}
	if len(code) > maxScriptFileBytes {
		return parsedScriptMeta{}, fmt.Errorf("脚本大小不能超过 256KB")
	}

	ctx, cancel := context.WithTimeout(context.Background(), metadataParseTimeout)
	defer cancel()

	vm, moduleObj := initSandboxedVM()
	return runSandboxed(ctx, vm, func() (parsedScriptMeta, error) {
		if _, err := vm.RunString(code); err != nil {
			return parsedScriptMeta{}, fmt.Errorf("脚本语法或初始化错误: %w", err)
		}

		exp := extractExports(vm, moduleObj)
		if exp == nil {
			return parsedScriptMeta{}, fmt.Errorf("脚本必须导出 exports.meta 及至少一个入口函数（run / onEvent / onWebhook）")
		}
		_, hasRun := goja.AssertFunction(exp.Get("run"))
		_, hasOnEvent := goja.AssertFunction(exp.Get("onEvent"))
		_, hasOnWebhook := goja.AssertFunction(exp.Get("onWebhook"))
		_, hasView := goja.AssertFunction(exp.Get("view"))
		_, hasAction := goja.AssertFunction(exp.Get("onAction"))
		if !hasRun && !hasOnEvent && !hasOnWebhook && !hasView {
			return parsedScriptMeta{}, fmt.Errorf("脚本必须至少导出 exports.run、exports.onEvent、exports.onWebhook 或 exports.view 之一")
		}

		var meta struct {
			ID               string   `json:"id"`
			Name             string   `json:"name"`
			Meta             string   `json:"meta"`
			Description      string   `json:"description"`
			Icon             string   `json:"icon"`
			Tone             string   `json:"tone"`
			Version          string   `json:"version"`
			Author           string   `json:"author"`
			Category         string   `json:"category"`
			Homepage         string   `json:"homepage"`
			UpdateURL        string   `json:"update_url"`
			MinYomuseVersion string   `json:"min_yomuse_version"`
			Schedule         string   `json:"schedule"`
			ScheduleText     string   `json:"schedule_text"`
			TimeoutSec       int      `json:"timeout_sec"`
			Events           []string `json:"events"`
			Webhook          bool     `json:"webhook"`
			Permissions      []string `json:"permissions"`
		}
		if mv := exp.Get("meta"); mv != nil && !goja.IsUndefined(mv) && !goja.IsNull(mv) {
			if b, err := json.Marshal(mv.Export()); err == nil {
				_ = json.Unmarshal(b, &meta)
			}
		}
		// Optional Tampermonkey-style // ==YoMuseScript== header fallback for distribution fields.
		hdr := parseUserScriptHeader(code)
		if strings.TrimSpace(meta.Version) == "" {
			meta.Version = hdr["version"]
		}
		if strings.TrimSpace(meta.Author) == "" {
			meta.Author = hdr["author"]
		}
		if strings.TrimSpace(meta.Category) == "" {
			meta.Category = hdr["category"]
		}
		if strings.TrimSpace(meta.Homepage) == "" {
			meta.Homepage = hdr["homepage"]
		}
		if strings.TrimSpace(meta.UpdateURL) == "" {
			meta.UpdateURL = hdr["updateurl"]
		}
		if strings.TrimSpace(meta.MinYomuseVersion) == "" {
			meta.MinYomuseVersion = hdr["minyomuse"]
		}

		events := make([]string, 0, len(meta.Events))
		seenEv := map[string]bool{}
		for _, rawEv := range meta.Events {
			ev := strings.ToLower(strings.TrimSpace(rawEv))
			if ev == "" || seenEv[ev] {
				continue
			}
			if !validScriptEvents[ev] {
				return parsedScriptMeta{}, fmt.Errorf("不支持的事件名称 %q（可选：download.added / transfer.done / subscribe.completed / emby.webhook）", rawEv)
			}
			seenEv[ev] = true
			events = append(events, ev)
		}
		if len(events) > 0 && !hasOnEvent {
			return parsedScriptMeta{}, fmt.Errorf("meta.events 已声明监听事件，脚本必须导出 exports.onEvent = function(ev, ctx) { ... }")
		}
		webhookEnabled := meta.Webhook || hasOnWebhook
		if webhookEnabled && !hasOnWebhook {
			return parsedScriptMeta{}, fmt.Errorf("meta.webhook 已开启，脚本必须导出 exports.onWebhook = function(req, ctx) { ... }")
		}
		perms := make([]string, 0, len(meta.Permissions))
		seenPerm := map[string]bool{}
		for _, rawPerm := range meta.Permissions {
			p := strings.ToLower(strings.TrimSpace(rawPerm))
			if p == "" || seenPerm[p] {
				continue
			}
			if !validScriptPermissions[p] {
				return parsedScriptMeta{}, fmt.Errorf("不支持的权限声明 %q（可选：qb.write / tr.write / downloader.add / downloader.delete / subscribes.write / sites.write / emby.write / fs.read / fs.write / fs.delete / http.extended）", rawPerm)
			}
			seenPerm[p] = true
			perms = append(perms, p)
		}

		id := strings.TrimSpace(fallbackID)
		if id == "" {
			id = strings.TrimSpace(meta.ID)
		}
		if err := validateScriptID(id); err != nil {
			return parsedScriptMeta{}, err
		}
		name := strings.TrimSpace(meta.Name)
		if name == "" {
			name = id
		}
		subtitle := strings.TrimSpace(meta.Meta)
		if subtitle == "" {
			subtitle = "脚本扩展 · /data/tools"
		}
		desc := strings.TrimSpace(meta.Description)
		if desc == "" {
			desc = "用户自定义单文件 JS 沙箱工具。"
		}
		icon := strings.TrimSpace(meta.Icon)
		if !scriptIconPattern.MatchString(icon) {
			icon = "mdi-script-text-outline"
		}
		tone := strings.ToLower(strings.TrimSpace(meta.Tone))
		if !validToolTones[tone] {
			tone = "sky"
		}
		timeoutSec := meta.TimeoutSec
		if timeoutSec <= 0 {
			timeoutSec = defaultScriptTimeoutSec
		}
		if timeoutSec > maxScriptTimeoutSec {
			timeoutSec = maxScriptTimeoutSec
		}

		var sched cron.Schedule
		cronExpr := strings.TrimSpace(meta.Schedule)
		if cronExpr != "" {
			parsed, err := cronParser.Parse(cronExpr)
			if err != nil {
				return parsedScriptMeta{}, fmt.Errorf("无效的 5 位 Cron 表达式 %q: %w", cronExpr, err)
			}
			sched = parsed
		}
		schedText := strings.TrimSpace(meta.ScheduleText)
		if schedText == "" {
			switch {
			case cronExpr != "":
				schedText = "Cron " + cronExpr
			case len(events) > 0:
				schedText = "事件触发"
			case webhookEnabled:
				schedText = "Webhook"
			default:
				schedText = "按需执行"
			}
		}

		var schema []FieldSchema
		if sv := exp.Get("schema"); sv != nil && !goja.IsUndefined(sv) && !goja.IsNull(sv) {
			if b, err := json.Marshal(sv.Export()); err == nil {
				var rawFields []FieldSchema
				if json.Unmarshal(b, &rawFields) == nil {
					seen := map[string]bool{}
					for _, f := range rawFields {
						f.Key = strings.TrimSpace(f.Key)
						if f.Key == "" || seen[f.Key] {
							continue
						}
						seen[f.Key] = true
						f.Type = strings.ToLower(strings.TrimSpace(f.Type))
						if !validFieldTypes[f.Type] {
							f.Type = "text"
						}
						if strings.TrimSpace(f.Label) == "" {
							f.Label = f.Key
						}
						schema = append(schema, f)
					}
				}
			}
		}

		cfgMode := ConfigModeNone
		if len(schema) > 0 {
			cfgMode = ConfigModeSchema
		}

		return parsedScriptMeta{
			Descriptor: ToolDescriptor{
				ID:               id,
				Origin:           OriginScript,
				Name:             name,
				Meta:             subtitle,
				Description:      desc,
				Icon:             icon,
				Tone:             tone,
				Version:          strings.TrimSpace(meta.Version),
				Author:           strings.TrimSpace(meta.Author),
				Category:         strings.TrimSpace(meta.Category),
				Homepage:         strings.TrimSpace(meta.Homepage),
				UpdateURL:        strings.TrimSpace(meta.UpdateURL),
				MinYomuseVersion: strings.TrimSpace(meta.MinYomuseVersion),
				ScheduleCron:     cronExpr,
				ScheduleText:     schedText,
				HasSchedule:      cronExpr != "",
				HasRun:           hasRun,
				HasView:          hasView,
				HasAction:        hasAction,
				Events:           events,
				Webhook:          webhookEnabled,
				Permissions:      perms,
				ConfigMode:       cfgMode,
				Schema:           schema,
			},
			TimeoutSec: timeoutSec,
			Schedule:   sched,
		}, nil
	})
}

type scriptInvocation struct {
	Mode        string // "run" | "event" | "webhook"
	EventName   string
	Payload     any
	Permissions []string
	DryRun      bool
}

func (s *Service) executeScriptInSandbox(
	parentCtx context.Context,
	scriptID string,
	code string,
	timeoutSec int,
	cfg map[string]any,
	persistKV bool,
	canPersistKV func() bool,
) (ScriptRunResult, error) {
	parsed, err := parseScriptMetadata(scriptID, code)
	if err != nil {
		return ScriptRunResult{}, err
	}
	res, _, err := s.executeScriptInvocation(parentCtx, scriptID, code, timeoutSec, cfg, persistKV, canPersistKV, scriptInvocation{
		Mode:        "run",
		Permissions: parsed.Descriptor.Permissions,
	})
	return res, err
}

func (s *Service) executeScriptInvocation(
	parentCtx context.Context,
	scriptID string,
	code string,
	timeoutSec int,
	cfg map[string]any,
	persistKV bool,
	canPersistKV func() bool,
	inv scriptInvocation,
) (ScriptRunResult, *WebhookResponse, error) {
	if timeoutSec <= 0 {
		timeoutSec = defaultScriptTimeoutSec
	}
	if timeoutSec > maxScriptTimeoutSec {
		timeoutSec = maxScriptTimeoutSec
	}
	mode := strings.ToLower(strings.TrimSpace(inv.Mode))
	if mode == "" {
		mode = "run"
	}

	runCtx, cancel := context.WithTimeout(parentCtx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	permSet := make(map[string]bool, len(inv.Permissions))
	for _, p := range inv.Permissions {
		permSet[p] = true
	}

	start := time.Now()
	env := &scriptExecEnv{
		ctx:         runCtx,
		scriptID:    scriptID,
		deps:        s.scriptDeps,
		svc:         s,
		permissions: permSet,
		dryRun:      inv.DryRun,
	}

	type execOut struct {
		res ScriptRunResult
		wh  *WebhookResponse
	}
	vm, moduleObj := initSandboxedVM()
	out, err := runSandboxed(runCtx, vm, func() (execOut, error) {
		if _, err := vm.RunString(code); err != nil {
			return execOut{}, fmt.Errorf("脚本加载失败: %w", err)
		}
		exp := extractExports(vm, moduleObj)
		if exp == nil {
			return execOut{}, fmt.Errorf("脚本未导出 exports")
		}
		ctxObj := buildJSContextObject(vm, env, cfg)

		var rawRes goja.Value
		switch mode {
		case "event":
			fn, ok := goja.AssertFunction(exp.Get("onEvent"))
			if !ok {
				return execOut{}, fmt.Errorf("脚本未导出 exports.onEvent(ev, ctx)")
			}
			var callErr error
			rawRes, callErr = fn(goja.Undefined(), vm.ToValue(inv.Payload), ctxObj)
			if callErr != nil {
				return execOut{}, callErr
			}
		case "webhook":
			fn, ok := goja.AssertFunction(exp.Get("onWebhook"))
			if !ok {
				return execOut{}, fmt.Errorf("脚本未导出 exports.onWebhook(req, ctx)")
			}
			var callErr error
			rawRes, callErr = fn(goja.Undefined(), vm.ToValue(inv.Payload), ctxObj)
			if callErr != nil {
				return execOut{}, callErr
			}
			wh := normalizeWebhookResponse(rawRes)
			res := normalizeScriptResult(rawRes, env.snapshotLogs(), time.Since(start))
			return execOut{res: res, wh: &wh}, nil
		default:
			fn, ok := goja.AssertFunction(exp.Get("run"))
			if !ok {
				return execOut{}, fmt.Errorf("脚本未导出 exports.run(ctx)")
			}
			var callErr error
			rawRes, callErr = fn(goja.Undefined(), ctxObj)
			if callErr != nil {
				return execOut{}, callErr
			}
		}
		return execOut{res: normalizeScriptResult(rawRes, env.snapshotLogs(), time.Since(start))}, nil
	})
	if err != nil {
		return ScriptRunResult{}, nil, err
	}
	if persistKV && !inv.DryRun && (canPersistKV == nil || canPersistKV()) {
		if ferr := env.flushKV(context.Background()); ferr != nil {
			return ScriptRunResult{}, nil, ferr
		}
	}
	return out.res, out.wh, nil
}
