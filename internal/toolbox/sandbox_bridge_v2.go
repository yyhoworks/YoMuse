package toolbox

import (
	"errors"
	"fmt"
	"strings"

	"github.com/dop251/goja"
)

// attachJSContextV2Bindings extends the sandbox ctx with permission-gated write APIs,
// read-only traffic/transfer/TMDB helpers, and pure-Go Chinese text utilities.
func attachJSContextV2Bindings(vm *goja.Runtime, obj, qbObj, subObj, embyObj *goja.Object, env *scriptExecEnv) {
	// 1. Permission-gated qBittorrent write helpers (explicitly excludes torrent deletion).
	_ = qbObj.Set("setCategory", func(hashesVal any, category string) bool {
		if err := env.requirePerm(PermQBWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		hashes := toStringSlice(hashesVal)
		if len(hashes) == 0 {
			return false
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.qb.setCategory(%v, %q)", hashes, strings.TrimSpace(category)))
			return true
		}
		if env.deps.QBSetCategory == nil {
			panic(vm.NewGoError(errors.New("qBittorrent 写入能力未启用")))
		}
		if err := env.deps.QBSetCategory(env.ctx, hashes, category); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = qbObj.Set("addTags", func(hashesVal any, tagsVal any) bool {
		if err := env.requirePerm(PermQBWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		hashes := toStringSlice(hashesVal)
		tags := toStringSlice(tagsVal)
		if len(hashes) == 0 || len(tags) == 0 {
			return false
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.qb.addTags(%v, %v)", hashes, tags))
			return true
		}
		if env.deps.QBAddTags == nil {
			panic(vm.NewGoError(errors.New("qBittorrent 写入能力未启用")))
		}
		if err := env.deps.QBAddTags(env.ctx, hashes, tags); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = qbObj.Set("removeTags", func(hashesVal any, tagsVal any) bool {
		if err := env.requirePerm(PermQBWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		hashes := toStringSlice(hashesVal)
		tags := toStringSlice(tagsVal)
		if len(hashes) == 0 || len(tags) == 0 {
			return false
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.qb.removeTags(%v, %v)", hashes, tags))
			return true
		}
		if env.deps.QBRemoveTags == nil {
			panic(vm.NewGoError(errors.New("qBittorrent 写入能力未启用")))
		}
		if err := env.deps.QBRemoveTags(env.ctx, hashes, tags); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = qbObj.Set("pause", func(hashesVal any) bool {
		if err := env.requirePerm(PermQBWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		hashes := toStringSlice(hashesVal)
		if len(hashes) == 0 {
			return false
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.qb.pause(%v)", hashes))
			return true
		}
		if env.deps.QBPause == nil {
			panic(vm.NewGoError(errors.New("qBittorrent 控制能力未启用")))
		}
		if err := env.deps.QBPause(env.ctx, hashes); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = qbObj.Set("resume", func(hashesVal any) bool {
		if err := env.requirePerm(PermQBWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		hashes := toStringSlice(hashesVal)
		if len(hashes) == 0 {
			return false
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.qb.resume(%v)", hashes))
			return true
		}
		if env.deps.QBResume == nil {
			panic(vm.NewGoError(errors.New("qBittorrent 控制能力未启用")))
		}
		if err := env.deps.QBResume(env.ctx, hashes); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})
	_ = qbObj.Set("setLimit", func(hashesVal any, dlLimit, upLimit int64) bool {
		if err := env.requirePerm(PermQBWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		hashes := toStringSlice(hashesVal)
		if len(hashes) == 0 {
			return false
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.qb.setLimit(%v, dl=%d, up=%d)", hashes, dlLimit, upLimit))
			return true
		}
		if env.deps.QBSetLimit == nil {
			panic(vm.NewGoError(errors.New("qBittorrent 限速能力未启用")))
		}
		if err := env.deps.QBSetLimit(env.ctx, hashes, dlLimit, upLimit); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})

	// 2. Permission-gated subscribe write helpers.
	_ = subObj.Set("create", func(raw map[string]any) SubscribeBrief {
		if err := env.requirePerm(PermSubscribesWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		in := CreateSubscribeInput{
			TmdbID:      toInt(raw["tmdb_id"]),
			Type:        fmt.Sprint(raw["type"]),
			Name:        strings.TrimSpace(fmt.Sprint(raw["name"])),
			Year:        strings.TrimSpace(fmt.Sprint(raw["year"])),
			Season:      toInt(raw["season"]),
			BestVersion: toBool(raw["best_version"]),
			Filter:      strings.TrimSpace(fmt.Sprint(raw["filter"])),
			SavePath:    strings.TrimSpace(fmt.Sprint(raw["save_path"])),
		}
		if in.Name == "" || in.Name == "<nil>" {
			panic(vm.NewGoError(errors.New("创建订阅缺少必填字段 name")))
		}
		if in.Type == "<nil>" {
			in.Type = ""
		}
		if in.Year == "<nil>" {
			in.Year = ""
		}
		if in.Filter == "<nil>" {
			in.Filter = ""
		}
		if in.SavePath == "<nil>" {
			in.SavePath = ""
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.subscribes.create(tmdb_id=%d, name=%q, type=%q)", in.TmdbID, in.Name, in.Type))
			return SubscribeBrief{ID: "dry-run-sub", Name: in.Name, Year: in.Year, Type: in.Type, TMDBID: in.TmdbID, Season: in.Season, State: "R"}
		}
		if env.deps.CreateSubscribe == nil {
			panic(vm.NewGoError(errors.New("订阅写入能力未启用")))
		}
		created, err := env.deps.CreateSubscribe(env.ctx, in)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return created
	})
	_ = subObj.Set("updateState", func(id, state string) bool {
		if err := env.requirePerm(PermSubscribesWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		st := strings.ToUpper(strings.TrimSpace(state))
		if st != "R" && st != "S" && st != "P" {
			panic(vm.NewGoError(fmt.Errorf("无效订阅状态 %q（仅允许 R / S / P）", state)))
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.subscribes.updateState(%q, %q)", id, st))
			return true
		}
		if env.deps.UpdateSubscribeState == nil {
			panic(vm.NewGoError(errors.New("订阅状态写入能力未启用")))
		}
		if err := env.deps.UpdateSubscribeState(env.ctx, strings.TrimSpace(id), st); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})

	// 3. Emby refresh helper.
	_ = embyObj.Set("refresh", func(call goja.FunctionCall) goja.Value {
		targetPath := ""
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			targetPath = strings.TrimSpace(call.Argument(0).String())
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.emby.refresh(%q)", targetPath))
			return vm.ToValue(true)
		}
		if env.deps.EmbyRefresh == nil {
			return vm.ToValue(false)
		}
		if err := env.deps.EmbyRefresh(env.ctx, targetPath); err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(true)
	})

	// 4. Read-only sites traffic, transfer history, TMDB queries, and pure-Go Chinese text utils.
	sitesObj := vm.NewObject()
	_ = sitesObj.Set("getTraffic", func() []SiteTrafficBrief {
		if env.deps.ListSiteTraffic == nil {
			return []SiteTrafficBrief{}
		}
		list, err := env.deps.ListSiteTraffic(env.ctx)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if list == nil {
			return []SiteTrafficBrief{}
		}
		return list
	})
	_ = obj.Set("sites", sitesObj)
	attachJSContextV3Bindings(vm, obj, qbObj, subObj, sitesObj, embyObj, env)
	attachJSContextFSBindings(vm, obj, env)

	transferObj := vm.NewObject()
	_ = transferObj.Set("listHistory", func(call goja.FunctionCall) goja.Value {
		limit := 30
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			if n := toInt(call.Argument(0).Export()); n > 0 && n <= 200 {
				limit = n
			}
		}
		if env.deps.ListTransferHistory == nil {
			return vm.ToValue([]TransferBrief{})
		}
		list, err := env.deps.ListTransferHistory(env.ctx, limit)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(list)
	})
	_ = obj.Set("transfer", transferObj)

	tmdbObj := vm.NewObject()
	_ = tmdbObj.Set("search", func(call goja.FunctionCall) goja.Value {
		q := strings.TrimSpace(call.Argument(0).String())
		mt := ""
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			mt = strings.TrimSpace(call.Argument(1).String())
		}
		if env.deps.TMDBSearch == nil {
			return vm.ToValue([]TMDBSearchItem{})
		}
		items, err := env.deps.TMDBSearch(env.ctx, q, mt)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(items)
	})
	_ = tmdbObj.Set("get", func(call goja.FunctionCall) goja.Value {
		p := strings.TrimSpace(call.Argument(0).String())
		var query map[string]string
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			query = toStringMap(call.Argument(1).Export())
		}
		if env.deps.TMDBGet == nil {
			panic(vm.NewGoError(errors.New("TMDB 查询能力未启用")))
		}
		res, err := env.deps.TMDBGet(env.ctx, p, query)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(res)
	})
	_ = obj.Set("tmdb", tmdbObj)

	textObj := vm.NewObject()
	_ = textObj.Set("pinyin", func(call goja.FunctionCall) goja.Value {
		input := call.Argument(0).String()
		style := "normal"
		sep := ""
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			if opts, ok := call.Argument(1).Export().(map[string]any); ok {
				if st, ok := opts["style"].(string); ok {
					style = st
				}
				if sp, ok := opts["sep"].(string); ok {
					sep = sp
				}
			} else if st, ok := call.Argument(1).Export().(string); ok {
				style = st
			}
		}
		return vm.ToValue(ToPinyin(input, style, sep))
	})
	_ = textObj.Set("t2s", func(input string) string { return ConvertChinese(input, "t2s") })
	_ = textObj.Set("s2t", func(input string) string { return ConvertChinese(input, "s2t") })
	_ = obj.Set("text", textObj)
}

func toStringSlice(v any) []string {
	switch raw := v.(type) {
	case string:
		t := strings.TrimSpace(raw)
		if t == "" {
			return nil
		}
		return []string{t}
	case []string:
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if t := strings.TrimSpace(item); t != "" {
				out = append(out, t)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if item == nil {
				continue
			}
			if t := strings.TrimSpace(fmt.Sprint(item)); t != "" {
				out = append(out, t)
			}
		}
		return out
	default:
		return nil
	}
}

func toBool(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return strings.EqualFold(strings.TrimSpace(b), "true") || strings.TrimSpace(b) == "1"
	case int:
		return b != 0
	case float64:
		return b != 0
	default:
		return false
	}
}
