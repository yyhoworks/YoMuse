package toolbox

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"
)

func buildJSContextObject(vm *goja.Runtime, env *scriptExecEnv, cfg map[string]any) *goja.Object {
	if cfg == nil {
		cfg = map[string]any{}
	}
	obj := vm.NewObject()
	_ = obj.Set("config", cfg)

	ver := ""
	if env.deps.Version != nil {
		ver = env.deps.Version()
	}
	strmOn := true
	if env.deps.StrmEnabled != nil {
		strmOn = env.deps.StrmEnabled(env.ctx)
	}
	_ = obj.Set("env", map[string]any{
		"version":      ver,
		"strm_enabled": strmOn,
	})

	_ = obj.Set("log", func(call goja.FunctionCall) goja.Value {
		env.appendLog("info", formatJSArgs(call.Arguments))
		return goja.Undefined()
	})
	_ = obj.Set("warn", func(call goja.FunctionCall) goja.Value {
		env.appendLog("warn", formatJSArgs(call.Arguments))
		return goja.Undefined()
	})
	_ = obj.Set("error", func(call goja.FunctionCall) goja.Value {
		env.appendLog("error", formatJSArgs(call.Arguments))
		return goja.Undefined()
	})

	httpObj := vm.NewObject()
	_ = httpObj.Set("request", func(opts map[string]any) map[string]any {
		method, _ := opts["method"].(string)
		rawURL, _ := opts["url"].(string)
		headers := toStringMap(opts["headers"])
		body := opts["body"]
		if body == nil {
			body = opts["json"]
		}
		timeoutSec := toInt(opts["timeout_sec"])
		res, err := env.doHTTP(method, rawURL, body, headers, timeoutSec)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return res
	})
	_ = httpObj.Set("get", func(call goja.FunctionCall) goja.Value {
		rawURL := call.Argument(0).String()
		opts := map[string]any{}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			if m, ok := call.Arguments[1].Export().(map[string]any); ok {
				opts = m
			}
		}
		res, err := env.doHTTP("GET", rawURL, nil, toStringMap(opts["headers"]), toInt(opts["timeout_sec"]))
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(res)
	})
	_ = httpObj.Set("post", func(call goja.FunctionCall) goja.Value {
		rawURL := call.Argument(0).String()
		var body any
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			body = call.Arguments[1].Export()
		}
		opts := map[string]any{}
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Arguments[2]) && !goja.IsNull(call.Arguments[2]) {
			if m, ok := call.Arguments[2].Export().(map[string]any); ok {
				opts = m
			}
		}
		res, err := env.doHTTP("POST", rawURL, body, toStringMap(opts["headers"]), toInt(opts["timeout_sec"]))
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(res)
	})
	_ = obj.Set("http", httpObj)

	notifyObj := vm.NewObject()
	_ = notifyObj.Set("send", func(title, text string) bool {
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.notify.send(%q, %q)", strings.TrimSpace(title), strings.TrimSpace(text)))
			return true
		}
		if env.deps.SendNotify == nil {
			return false
		}
		if err := env.deps.SendNotify(env.ctx, strings.TrimSpace(title), strings.TrimSpace(text)); err != nil {
			env.appendLog("warn", "通知发送失败: "+err.Error())
			return false
		}
		return true
	})
	_ = obj.Set("notify", notifyObj)

	qbObj := vm.NewObject()
	_ = qbObj.Set("listTorrents", func() []TorrentBrief {
		if env.deps.ListTorrents == nil {
			return []TorrentBrief{}
		}
		list, err := env.deps.ListTorrents(env.ctx)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if list == nil {
			return []TorrentBrief{}
		}
		return list
	})
	_ = obj.Set("qb", qbObj)

	subObj := vm.NewObject()
	_ = subObj.Set("list", func() []SubscribeBrief {
		if env.deps.ListSubscribes == nil {
			return []SubscribeBrief{}
		}
		list, err := env.deps.ListSubscribes(env.ctx)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if list == nil {
			return []SubscribeBrief{}
		}
		return list
	})
	_ = obj.Set("subscribes", subObj)

	embyObj := vm.NewObject()
	_ = embyObj.Set("stats", func() MediaStatsBrief {
		if env.deps.EmbyStats == nil {
			return MediaStatsBrief{}
		}
		return env.deps.EmbyStats(env.ctx)
	})
	_ = embyObj.Set("get", func(endpoint string) any {
		if env.deps.EmbyGet == nil {
			panic(vm.NewGoError(errors.New("Emby 查询能力未启用")))
		}
		res, err := env.deps.EmbyGet(env.ctx, endpoint)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return res
	})
	_ = obj.Set("emby", embyObj)

	kvObj := vm.NewObject()
	_ = kvObj.Set("get", func(key string) any { return env.kvGet(key) })
	_ = kvObj.Set("set", func(key string, val any) bool {
		if err := env.kvSet(key, val); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = kvObj.Set("del", func(key string) bool {
		env.kvDel(key)
		return true
	})
	_ = obj.Set("kv", kvObj)

	attachJSContextV2Bindings(vm, obj, qbObj, subObj, embyObj, env)
	return obj
}

func formatJSArgs(args []goja.Value) string {
	parts := make([]string, 0, len(args))
	for _, a := range args {
		if a == nil || goja.IsUndefined(a) {
			parts = append(parts, "undefined")
		} else if goja.IsNull(a) {
			parts = append(parts, "null")
		} else {
			parts = append(parts, a.String())
		}
	}
	return strings.Join(parts, " ")
}

func toStringMap(v any) map[string]string {
	out := map[string]string{}
	m, ok := v.(map[string]any)
	if !ok {
		return out
	}
	for k, val := range m {
		if val == nil {
			continue
		}
		out[k] = fmt.Sprint(val)
	}
	return out
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}

const (
	maxResultItems        = 200
	maxResultSummaryRunes = 1024
	maxResultFieldRunes   = 512
)

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

func normalizeScriptResult(raw goja.Value, logs []scriptLogEntry, elapsed time.Duration) ScriptRunResult {
	res := ScriptRunResult{
		Summary:      "脚本执行完成",
		ShortSummary: "执行完成",
		Level:        "success",
		Time:         time.Now().Format("15:04:05"),
		DurationMS:   elapsed.Milliseconds(),
		Items:        []ScriptRunItem{},
	}

	if raw != nil && !goja.IsUndefined(raw) && !goja.IsNull(raw) {
		exported := raw.Export()
		switch v := exported.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				res.Summary = strings.TrimSpace(v)
				res.ShortSummary = res.Summary
			}
		case map[string]any:
			if s, ok := v["summary"].(string); ok && strings.TrimSpace(s) != "" {
				res.Summary = strings.TrimSpace(s)
			}
			if ss, ok := v["short_summary"].(string); ok && strings.TrimSpace(ss) != "" {
				res.ShortSummary = strings.TrimSpace(ss)
			} else {
				res.ShortSummary = res.Summary
			}
			if lv, ok := v["level"].(string); ok {
				switch strings.ToLower(strings.TrimSpace(lv)) {
				case "success", "info", "warning", "error":
					res.Level = strings.ToLower(strings.TrimSpace(lv))
				}
			}
			if rawItems, ok := v["items"].([]any); ok {
				for idx, it := range rawItems {
					if len(res.Items) >= maxResultItems {
						break
					}
					m, ok := it.(map[string]any)
					if !ok {
						continue
					}
					status := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["status"])))
					if status != "ok" && status != "skip" && status != "error" {
						status = "ok"
					}
					label := strings.TrimSpace(fmt.Sprint(m["label"]))
					if label == "" || label == "<nil>" {
						label = fmt.Sprintf("条目 %d", idx+1)
					}
					badge := strings.TrimSpace(fmt.Sprint(m["badge"]))
					if badge == "" || badge == "<nil>" {
						if status == "error" {
							badge = "失败"
						} else if status == "skip" {
							badge = "跳过"
						} else {
							badge = "完成"
						}
					}
					detail := ""
					if m["detail"] != nil {
						detail = strings.TrimSpace(fmt.Sprint(m["detail"]))
					}
					res.Items = append(res.Items, ScriptRunItem{
						Key:    fmt.Sprintf("item-%d", idx),
						Label:  truncateRunes(label, maxResultFieldRunes),
						Status: status,
						Badge:  truncateRunes(badge, 64),
						Detail: truncateRunes(detail, maxResultFieldRunes),
					})
				}
			}
		}
	}
	res.Summary = truncateRunes(res.Summary, maxResultSummaryRunes)
	res.ShortSummary = truncateRunes(res.ShortSummary, 160)

	if len(res.Items) == 0 && len(logs) > 0 {
		for idx, lg := range logs {
			st := "ok"
			badge := "日志"
			if lg.Level == "warn" {
				st = "skip"
				badge = "告警"
			} else if lg.Level == "error" {
				st = "error"
				badge = "错误"
			}
			res.Items = append(res.Items, ScriptRunItem{
				Key:    fmt.Sprintf("log-%d", idx),
				Label:  fmt.Sprintf("日志 #%d", idx+1),
				Status: st,
				Badge:  badge,
				Detail: lg.Message,
			})
		}
	}
	return res
}
