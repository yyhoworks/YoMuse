package toolbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

const (
	settingKeyCustomTemplates        = "ToolboxCustomTemplates"
	settingKeyHiddenBuiltinTemplates = "ToolboxHiddenBuiltinTemplates"
	maxCustomScriptTemplates         = 100
	// Allow JSON string escaping overhead for scripts up to 256 KiB; decoded code size is strictly capped at maxScriptFileBytes.
	maxTemplateRequestBytes = maxScriptFileBytes*2 + 16384
)

var nonSlugChars = regexp.MustCompile(`[^a-z0-9_-]+`)

func (s *Service) loadCustomTemplatesLocked(ctx context.Context) ([]ScriptTemplate, error) {
	if s.store == nil {
		return []ScriptTemplate{}, nil
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyCustomTemplates)
	if err != nil {
		return nil, fmt.Errorf("读取自定义模板存储失败: %w", err)
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return []ScriptTemplate{}, nil
	}
	var list []ScriptTemplate
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("解析自定义模板存储失败: %w", err)
	}
	for i := range list {
		list[i].Builtin = false
		if strings.TrimSpace(list[i].Category) == "" {
			list[i].Category = "我的模板"
		}
		if strings.TrimSpace(list[i].Trigger) == "" {
			list[i].Trigger = "按需"
		}
	}
	return list, nil
}

func (s *Service) saveCustomTemplatesLocked(ctx context.Context, list []ScriptTemplate) error {
	if s.store == nil {
		return nil
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return s.store.SetSetting(ctx, settingKeyCustomTemplates, string(b))
}

func (s *Service) loadHiddenBuiltinTemplateIDsLocked(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	if s.store == nil {
		return out, nil
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyHiddenBuiltinTemplates)
	if err != nil {
		return nil, fmt.Errorf("读取已隐藏内置模板列表失败: %w", err)
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return out, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("解析已隐藏内置模板列表失败: %w", err)
	}
	for _, id := range ids {
		if c := strings.TrimSpace(id); c != "" {
			out[c] = true
		}
	}
	return out, nil
}

func (s *Service) saveHiddenBuiltinTemplateIDsLocked(ctx context.Context, set map[string]bool) error {
	if s.store == nil {
		return nil
	}
	ids := make([]string, 0, len(set))
	for id, hidden := range set {
		if hidden && strings.TrimSpace(id) != "" {
			ids = append(ids, id)
		}
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return s.store.SetSetting(ctx, settingKeyHiddenBuiltinTemplates, string(b))
}

func deriveTemplateMetaOutsideLock(idHint, code string) (parsedScriptMeta, error) {
	return parseScriptMetadata(idHint, code)
}

func applyDerivedTemplateBadges(tpl *ScriptTemplate, parsed parsedScriptMeta) {
	if tpl == nil {
		return
	}
	if strings.TrimSpace(tpl.Name) == "" {
		tpl.Name = parsed.Descriptor.Name
	}
	if strings.TrimSpace(tpl.Description) == "" {
		tpl.Description = parsed.Descriptor.Description
	}
	if strings.TrimSpace(tpl.Trigger) == "" {
		switch {
		case parsed.Descriptor.HasView:
			tpl.Trigger = "面板"
		case parsed.Descriptor.Webhook:
			tpl.Trigger = "Webhook"
		case len(parsed.Descriptor.Events) > 0 && parsed.Descriptor.HasSchedule:
			tpl.Trigger = "定时 + 事件"
		case len(parsed.Descriptor.Events) > 0:
			tpl.Trigger = "事件"
		case parsed.Descriptor.HasSchedule:
			tpl.Trigger = "定时"
		default:
			tpl.Trigger = "按需"
		}
	}
	tpl.HighRisk = false
	for _, p := range parsed.Descriptor.Permissions {
		if p == PermDownloaderDelete || p == PermFSDelete {
			tpl.HighRisk = true
			break
		}
	}
}

func builtinTemplateIDSet() map[string]bool {
	set := map[string]bool{}
	for _, t := range StarterTemplates() {
		set[t.ID] = true
	}
	return set
}

func randomHexSuffix(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "custom"
	}
	return hex.EncodeToString(b)
}

func allocateUniqueCustomTemplateID(base string, existingCustoms []ScriptTemplate, builtins map[string]bool) string {
	used := make(map[string]bool, len(existingCustoms)+len(builtins))
	for id := range builtins {
		used[id] = true
	}
	for _, t := range existingCustoms {
		used[t.ID] = true
	}
	slug := strings.ToLower(strings.TrimSpace(base))
	slug = strings.Trim(nonSlugChars.ReplaceAllString(slug, "_"), "_-")
	if len(slug) < 2 {
		slug = "tpl"
	}
	if len(slug) > 36 {
		slug = strings.TrimRight(slug[:36], "_-")
	}
	if validateScriptID(slug) == nil && !used[slug] {
		return slug
	}
	for i := 0; i < 8; i++ {
		cand := fmt.Sprintf("%s_%s", slug, randomHexSuffix(3))
		if len(cand) > 48 {
			cand = cand[:48]
		}
		if validateScriptID(cand) == nil && !used[cand] {
			return cand
		}
	}
	return "tpl_" + randomHexSuffix(6)
}

// ListTemplates returns user-created custom templates followed by non-hidden built-in templates.
// Zero VM execution happens here: badges are precomputed at save time and statically set on built-ins.
func (s *Service) ListTemplates(ctx context.Context) ([]ScriptTemplate, int) {
	s.prefMu.Lock()
	defer s.prefMu.Unlock()
	list, hiddenCnt, _ := s.listTemplatesLocked(ctx)
	return list, hiddenCnt
}

func (s *Service) listTemplatesLocked(ctx context.Context) ([]ScriptTemplate, int, error) {
	customs, cerr := s.loadCustomTemplatesLocked(ctx)
	if cerr != nil {
		customs = []ScriptTemplate{}
	}
	hidden, herr := s.loadHiddenBuiltinTemplateIDsLocked(ctx)
	if herr != nil {
		hidden = map[string]bool{}
	}
	builtins := StarterTemplates()

	out := make([]ScriptTemplate, 0, len(customs)+len(builtins))
	out = append(out, customs...)
	hiddenCount := 0
	for _, b := range builtins {
		if hidden[b.ID] {
			hiddenCount++
			continue
		}
		b.Builtin = true
		if strings.TrimSpace(b.Trigger) == "" {
			b.Trigger = "按需"
		}
		out = append(out, b)
	}
	if cerr != nil {
		return out, hiddenCount, cerr
	}
	return out, hiddenCount, herr
}

// SaveCustomTemplate creates a new uniquely-identified custom template (when in.ID is empty)
// or updates an existing custom template (when in.ID explicitly matches one).
// Metadata validation runs OUTSIDE prefMu so long/invalid scripts can never stall shared locks.
func (s *Service) SaveCustomTemplate(ctx context.Context, in ScriptTemplate) ([]ScriptTemplate, int, error) {
	if strings.TrimSpace(in.Code) == "" {
		return nil, 0, errors.New("模板代码不能为空")
	}
	if len(in.Code) > maxScriptFileBytes {
		return nil, 0, errors.New("模板代码大小不能超过 256KB")
	}

	explicitID := strings.TrimSpace(in.ID)
	parsed, perr := deriveTemplateMetaOutsideLock(explicitID, in.Code)
	if perr != nil {
		return nil, 0, fmt.Errorf("模板代码预检未通过：%w", perr)
	}

	item := ScriptTemplate{
		Name:        strings.TrimSpace(in.Name),
		Category:    strings.TrimSpace(in.Category),
		Description: strings.TrimSpace(in.Description),
		Code:        in.Code,
		Builtin:     false,
		Trigger:     strings.TrimSpace(in.Trigger),
	}
	applyDerivedTemplateBadges(&item, parsed)
	if item.Category == "" {
		item.Category = "我的模板"
	}
	if item.Description == "" {
		item.Description = "用户自定义脚本模板"
	}
	if item.Trigger == "" {
		item.Trigger = "按需"
	}

	s.prefMu.Lock()
	defer s.prefMu.Unlock()

	customs, err := s.loadCustomTemplatesLocked(ctx)
	if err != nil {
		return nil, 0, err
	}
	builtins := builtinTemplateIDSet()

	if explicitID != "" {
		foundIdx := -1
		for i := range customs {
			if customs[i].ID == explicitID {
				foundIdx = i
				break
			}
		}
		if foundIdx >= 0 {
			item.ID = explicitID
			customs[foundIdx] = item
		} else {
			if len(customs) >= maxCustomScriptTemplates {
				return nil, 0, fmt.Errorf("自定义模板数量已达上限 (%d)", maxCustomScriptTemplates)
			}
			item.ID = allocateUniqueCustomTemplateID(explicitID, customs, builtins)
			customs = append([]ScriptTemplate{item}, customs...)
		}
	} else {
		if len(customs) >= maxCustomScriptTemplates {
			return nil, 0, fmt.Errorf("自定义模板数量已达上限 (%d)", maxCustomScriptTemplates)
		}
		item.ID = allocateUniqueCustomTemplateID(parsed.Descriptor.ID, customs, builtins)
		customs = append([]ScriptTemplate{item}, customs...)
	}

	if item.Name == "" {
		item.Name = item.ID
	}
	if err := s.saveCustomTemplatesLocked(ctx, customs); err != nil {
		return nil, 0, err
	}
	list, hiddenCnt, _ := s.listTemplatesLocked(ctx)
	return list, hiddenCnt, nil
}

// DeleteTemplate permanently deletes a custom template, or hides a built-in template from the library.
func (s *Service) DeleteTemplate(ctx context.Context, rawID string) ([]ScriptTemplate, int, error) {
	id := strings.TrimSpace(rawID)
	if id == "" {
		return nil, 0, errors.New("缺少模板 ID")
	}

	s.prefMu.Lock()
	defer s.prefMu.Unlock()

	customs, err := s.loadCustomTemplatesLocked(ctx)
	if err != nil {
		return nil, 0, err
	}
	nextCustoms := make([]ScriptTemplate, 0, len(customs))
	removedCustom := false
	for _, t := range customs {
		if t.ID == id {
			removedCustom = true
			continue
		}
		nextCustoms = append(nextCustoms, t)
	}
	if removedCustom {
		if err := s.saveCustomTemplatesLocked(ctx, nextCustoms); err != nil {
			return nil, 0, err
		}
		list, hiddenCnt, _ := s.listTemplatesLocked(ctx)
		return list, hiddenCnt, nil
	}

	if builtinTemplateIDSet()[id] {
		hidden, herr := s.loadHiddenBuiltinTemplateIDsLocked(ctx)
		if herr != nil {
			return nil, 0, herr
		}
		hidden[id] = true
		if err := s.saveHiddenBuiltinTemplateIDsLocked(ctx, hidden); err != nil {
			return nil, 0, err
		}
		list, hiddenCnt, _ := s.listTemplatesLocked(ctx)
		return list, hiddenCnt, nil
	}

	return nil, 0, fmt.Errorf("未找到模板 %q", id)
}

// RestoreBuiltinTemplates unhides all previously hidden built-in templates.
func (s *Service) RestoreBuiltinTemplates(ctx context.Context) ([]ScriptTemplate, int, error) {
	s.prefMu.Lock()
	defer s.prefMu.Unlock()
	if err := s.saveHiddenBuiltinTemplateIDsLocked(ctx, map[string]bool{}); err != nil {
		return nil, 0, err
	}
	list, hiddenCnt, _ := s.listTemplatesLocked(ctx)
	return list, hiddenCnt, nil
}

func (s *Service) handleSaveTemplate(w http.ResponseWriter, r *http.Request) {
	var body ScriptTemplate
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTemplateRequestBytes)).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的模板保存请求（单文件代码上限 256KB）")
		return
	}
	list, hiddenCnt, err := s.SaveCustomTemplate(r.Context(), body)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, "已保存到模板库", map[string]any{
		"templates":            list,
		"hidden_builtin_count": hiddenCnt,
	})
}

func (s *Service) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	list, hiddenCnt, err := s.DeleteTemplate(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, "模板已移除", map[string]any{
		"templates":            list,
		"hidden_builtin_count": hiddenCnt,
	})
}

func (s *Service) handleRestoreTemplates(w http.ResponseWriter, r *http.Request) {
	list, hiddenCnt, err := s.RestoreBuiltinTemplates(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "已恢复全部内置模板", map[string]any{
		"templates":            list,
		"hidden_builtin_count": hiddenCnt,
	})
}
