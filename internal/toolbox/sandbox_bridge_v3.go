package toolbox

import (
	"errors"
	"fmt"
	"strings"

	"github.com/dop251/goja"
)

// attachJSContextV3Bindings adds Server-Side Tampermonkey v3 bindings:
// ctx.tr.*, ctx.qb/tr.addTorrent & guarded remove, ctx.download.listClients,
// ctx.emby.post, ctx.subscribes.update/delete, and ctx.sites.list/setEnabled.
func attachJSContextV3Bindings(vm *goja.Runtime, obj, qbObj, subObj, sitesObj, embyObj *goja.Object, env *scriptExecEnv) {
	// 1. Controlled torrent push, removal & optional H&R check on qBittorrent.
	_ = qbObj.Set("addTorrent", func(raw map[string]any) bool {
		return handleSandboxAddTorrent(vm, env, "qbittorrent", raw)
	})
	_ = qbObj.Set("remove", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(handleSandboxRemoveTorrents(vm, env, "qbittorrent", call))
	})
	_ = qbObj.Set("isHRProtected", func(hash string) HRCheckResult {
		return handleSandboxCheckHR(vm, env, "qbittorrent", hash)
	})

	// 2. Transmission bridge (listTorrents, tr.write mutations, downloader.add, and guarded downloader.delete).
	trObj := vm.NewObject()
	_ = trObj.Set("listTorrents", func() []TRTorrentBrief {
		if env.deps.TRListTorrents == nil {
			return []TRTorrentBrief{}
		}
		list, err := env.deps.TRListTorrents(env.ctx)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if list == nil {
			return []TRTorrentBrief{}
		}
		return list
	})
	_ = trObj.Set("setLabels", func(hashesVal any, labelsVal any) bool {
		if err := env.requirePerm(PermTRWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		hashes := toStringSlice(hashesVal)
		labels := toStringSlice(labelsVal)
		if len(hashes) == 0 {
			return false
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.tr.setLabels(%v, %v)", hashes, labels))
			return true
		}
		if env.deps.TRSetLabels == nil {
			panic(vm.NewGoError(errors.New("Transmission 写入能力未启用")))
		}
		if err := env.deps.TRSetLabels(env.ctx, hashes, labels); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = trObj.Set("pause", func(hashesVal any) bool {
		if err := env.requirePerm(PermTRWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		hashes := toStringSlice(hashesVal)
		if len(hashes) == 0 {
			return false
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.tr.pause(%v)", hashes))
			return true
		}
		if env.deps.TRPause == nil {
			panic(vm.NewGoError(errors.New("Transmission 控制能力未启用")))
		}
		if err := env.deps.TRPause(env.ctx, hashes); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = trObj.Set("resume", func(hashesVal any) bool {
		if err := env.requirePerm(PermTRWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		hashes := toStringSlice(hashesVal)
		if len(hashes) == 0 {
			return false
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.tr.resume(%v)", hashes))
			return true
		}
		if env.deps.TRResume == nil {
			panic(vm.NewGoError(errors.New("Transmission 控制能力未启用")))
		}
		if err := env.deps.TRResume(env.ctx, hashes); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = trObj.Set("setLimit", func(hashesVal any, dlLimit, upLimit int64) bool {
		if err := env.requirePerm(PermTRWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		hashes := toStringSlice(hashesVal)
		if len(hashes) == 0 {
			return false
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.tr.setLimit(%v, dl=%d, up=%d)", hashes, dlLimit, upLimit))
			return true
		}
		if env.deps.TRSetLimit == nil {
			panic(vm.NewGoError(errors.New("Transmission 限速能力未启用")))
		}
		if err := env.deps.TRSetLimit(env.ctx, hashes, dlLimit, upLimit); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = trObj.Set("addTorrent", func(raw map[string]any) bool {
		return handleSandboxAddTorrent(vm, env, "transmission", raw)
	})
	_ = trObj.Set("remove", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(handleSandboxRemoveTorrents(vm, env, "transmission", call))
	})
	_ = trObj.Set("isHRProtected", func(hash string) HRCheckResult {
		return handleSandboxCheckHR(vm, env, "transmission", hash)
	})
	_ = obj.Set("tr", trObj)

	// 2b. Read-only downloader client inventory (never exposes credentials).
	dlObj := vm.NewObject()
	_ = dlObj.Set("listClients", func() []DownloaderClientBrief {
		if env.deps.ListDownloadClients == nil {
			return []DownloaderClientBrief{}
		}
		list := env.deps.ListDownloadClients(env.ctx)
		if list == nil {
			return []DownloaderClientBrief{}
		}
		return list
	})
	_ = obj.Set("download", dlObj)

	// 3. Subscribe whitelisted patch update (reuses subscribes.write).
	_ = subObj.Set("update", func(id string, raw map[string]any) bool {
		if err := env.requirePerm(PermSubscribesWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		cleanID := strings.TrimSpace(id)
		if cleanID == "" {
			panic(vm.NewGoError(errors.New("订阅 ID 不能为空")))
		}
		var patch UpdateSubscribeInput
		if v, ok := raw["filter_rule"]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			patch.FilterRule = &s
		} else if v, ok := raw["filter"]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			patch.FilterRule = &s
		}
		if v, ok := raw["save_path"]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			patch.SavePath = &s
		}
		if v, ok := raw["best_version"]; ok && v != nil {
			b := toBool(v)
			patch.BestVersion = &b
		}
		if v, ok := raw["total_episode"]; ok && v != nil {
			n := toInt(v)
			patch.TotalEpisode = &n
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.subscribes.update(%q, %+v)", cleanID, raw))
			return true
		}
		if env.deps.UpdateSubscribe == nil {
			panic(vm.NewGoError(errors.New("订阅规则更新能力未启用")))
		}
		if err := env.deps.UpdateSubscribe(env.ctx, cleanID, patch); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = subObj.Set("delete", func(id string) bool {
		if err := env.requirePerm(PermSubscribesWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		cleanID := strings.TrimSpace(id)
		if cleanID == "" {
			panic(vm.NewGoError(errors.New("订阅 ID 不能为空")))
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.subscribes.delete(%q)", cleanID))
			return true
		}
		if env.deps.DeleteSubscribe == nil {
			panic(vm.NewGoError(errors.New("订阅删除能力未启用")))
		}
		if err := env.deps.DeleteSubscribe(env.ctx, cleanID); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})

	// 3b. Authenticated Emby/Jellyfin write-back helper (emby.write, relative path only, API key stays in Go).
	if embyObj != nil {
		_ = embyObj.Set("post", func(call goja.FunctionCall) goja.Value {
			if err := env.requirePerm(PermEmbyWrite); err != nil {
				panic(vm.NewGoError(err))
			}
			ep := strings.TrimSpace(call.Argument(0).String())
			if !strings.HasPrefix(ep, "/") || strings.HasPrefix(ep, "//") || strings.Contains(ep, "..") || strings.ContainsAny(ep, "\r\n") {
				panic(vm.NewGoError(errors.New("ctx.emby.post 仅允许以单个 / 开头的合法相对路径")))
			}
			var body any
			if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
				body = call.Argument(1).Export()
			}
			if env.dryRun {
				env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.emby.post(%q)", ep))
				return vm.ToValue(map[string]any{"ok": true, "dry_run": true})
			}
			if env.deps.EmbyPost == nil {
				panic(vm.NewGoError(errors.New("Emby 写入能力未启用")))
			}
			res, err := env.deps.EmbyPost(env.ctx, ep, body)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			return vm.ToValue(res)
		})
	}

	// 4. Non-secret site listing + sites.write enable/disable toggle (never exposes cookies/tokens).
	if sitesObj != nil {
		_ = sitesObj.Set("list", func() []SiteBrief {
			if env.deps.ListSites == nil {
				return []SiteBrief{}
			}
			list, err := env.deps.ListSites(env.ctx)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			if list == nil {
				return []SiteBrief{}
			}
			return list
		})
		_ = sitesObj.Set("setEnabled", func(id string, enabled bool) bool {
			if err := env.requirePerm(PermSitesWrite); err != nil {
				panic(vm.NewGoError(err))
			}
			cleanID := strings.TrimSpace(id)
			if cleanID == "" {
				panic(vm.NewGoError(errors.New("站点 ID 不能为空")))
			}
			if env.dryRun {
				env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.sites.setEnabled(%q, %v)", cleanID, enabled))
				return true
			}
			if env.deps.SetSiteEnabled == nil {
				panic(vm.NewGoError(errors.New("站点开关写入能力未启用")))
			}
			if err := env.deps.SetSiteEnabled(env.ctx, cleanID, enabled); err != nil {
				panic(vm.NewGoError(err))
			}
			return true
		})
	}
}

func handleSandboxAddTorrent(vm *goja.Runtime, env *scriptExecEnv, defaultType string, raw map[string]any) bool {
	if err := env.requirePerm(PermDownloaderAdd); err != nil {
		panic(vm.NewGoError(err))
	}
	u := strings.TrimSpace(fmt.Sprint(raw["url"]))
	if u == "" || u == "<nil>" {
		panic(vm.NewGoError(errors.New("推种缺少必填字段 url")))
	}
	low := strings.ToLower(u)
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "magnet:") {
		panic(vm.NewGoError(errors.New("仅允许推送 http://、https:// 或 magnet: 种子链接")))
	}

	dlName := defaultType
	if v, ok := raw["downloader"].(string); ok && strings.TrimSpace(v) != "" {
		dlName = strings.TrimSpace(v)
	}
	in := AddTorrentInput{
		Downloader: dlName,
		URL:        u,
		SavePath:   strings.TrimSpace(optStr(raw["save_path"])),
		Category:   strings.TrimSpace(optStr(raw["category"])),
		Tags:       toStringSlice(raw["tags"]),
		Paused:     toBool(raw["paused"]),
	}
	if env.dryRun {
		env.appendLog("info", fmt.Sprintf("[DRY-RUN] addTorrent(%s, url=%q, paused=%v, tags=%v)", in.Downloader, truncateRunes(in.URL, 64), in.Paused, in.Tags))
		return true
	}
	if env.deps.AddTorrent == nil {
		panic(vm.NewGoError(errors.New("下载器推种能力未启用")))
	}
	if err := env.deps.AddTorrent(env.ctx, in); err != nil {
		panic(vm.NewGoError(err))
	}
	return true
}

func handleSandboxCheckHR(vm *goja.Runtime, env *scriptExecEnv, defaultType, hash string) HRCheckResult {
	if env.deps.CheckHRProtected == nil {
		return HRCheckResult{}
	}
	got, err := env.deps.CheckHRProtected(env.ctx, defaultType, strings.TrimSpace(hash))
	if err != nil {
		panic(vm.NewGoError(err))
	}
	return got
}

func handleSandboxRemoveTorrents(vm *goja.Runtime, env *scriptExecEnv, defaultType string, call goja.FunctionCall) RemoveTorrentResult {
	if err := env.requirePerm(PermDownloaderDelete); err != nil {
		panic(vm.NewGoError(err))
	}
	res := RemoveTorrentResult{
		Deleted:       []string{},
		SkippedHR:     []string{},
		SkippedExempt: []string{},
		NotFound:      []string{},
		DryRun:        env.dryRun,
	}
	if len(call.Arguments) == 0 || goja.IsUndefined(call.Arguments[0]) || goja.IsNull(call.Arguments[0]) {
		return res
	}
	hashes := dedupStrings(toStringSlice(call.Argument(0).Export()))
	if len(hashes) == 0 {
		return res
	}
	opts := RemoveTorrentOptions{}
	target := defaultType
	if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
		if rawOpts, ok := call.Argument(1).Export().(map[string]any); ok {
			if v, exists := rawOpts["deleteFiles"]; exists {
				opts.DeleteFiles = toBool(v)
			} else if v, exists := rawOpts["delete_files"]; exists {
				opts.DeleteFiles = toBool(v)
			}
			if v, exists := rawOpts["respectHR"]; exists {
				opts.RespectHR = toBool(v)
			} else if v, exists := rawOpts["respect_hr"]; exists {
				opts.RespectHR = toBool(v)
			}
			if dl, ok := rawOpts["downloader"].(string); ok && strings.TrimSpace(dl) != "" {
				target = strings.TrimSpace(dl)
			}
		}
	}
	res.DeleteFiles = opts.DeleteFiles
	res.RespectHR = opts.RespectHR

	if env.dryRun {
		env.appendLog("info", fmt.Sprintf("[DRY-RUN] %s.remove(count=%d, deleteFiles=%v, respectHR=%v, hashes=%v)",
			target, len(hashes), opts.DeleteFiles, opts.RespectHR, hashes))
		return res
	}
	if env.deps.RemoveTorrents == nil {
		panic(vm.NewGoError(errors.New("下载器删种能力未启用")))
	}
	got, err := env.deps.RemoveTorrents(env.ctx, target, hashes, opts, env.scriptID)
	if err != nil {
		panic(vm.NewGoError(err))
	}
	env.appendLog("warn", fmt.Sprintf("[AUDIT] %s.remove deleteFiles=%v respectHR=%v deleted=%d skipped_hr=%d skipped_exempt=%d not_found=%d",
		target, opts.DeleteFiles, opts.RespectHR, len(got.Deleted), len(got.SkippedHR), len(got.SkippedExempt), len(got.NotFound)))
	return got
}

func dedupStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		k := strings.ToLower(strings.TrimSpace(s))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, strings.TrimSpace(s))
	}
	return out
}

func optStr(v any) string {
	if v == nil {
		return ""
	}
	s := fmt.Sprint(v)
	if s == "<nil>" {
		return ""
	}
	return s
}

// parseUserScriptHeader extracts optional Tampermonkey-style // ==YoMuseScript== directives.
func parseUserScriptHeader(code string) map[string]string {
	out := map[string]string{}
	inBlock := false
	for _, rawLine := range strings.Split(strings.ReplaceAll(code, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "// ==YoMuseScript==") || strings.HasPrefix(line, "// ==UserScript==") {
			inBlock = true
			continue
		}
		if inBlock && (strings.HasPrefix(line, "// ==/YoMuseScript==") || strings.HasPrefix(line, "// ==/UserScript==")) {
			break
		}
		if !inBlock || !strings.HasPrefix(line, "//") {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(line, "//"))
		if !strings.HasPrefix(body, "@") {
			continue
		}
		fields := strings.Fields(body)
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(strings.TrimPrefix(fields[0], "@"))
		val := strings.TrimSpace(strings.TrimPrefix(body, fields[0]))
		if key != "" && val != "" {
			out[key] = val
		}
	}
	return out
}
