package system

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/notify"
)

type templateMeta struct {
	sourceLabel  string
	defaultTitle string
	defaultText  string
}

var templateCatalog = map[string]templateMeta{
	"organizeSuccess": {
		sourceLabel:  "整理记录",
		defaultTitle: "{{ title }} {{ season_episode }} 已入库",
		defaultText:  "类型：{{ type }}\n年份：{{ year }}\n大小：{{ size }}\n路径：{{ dest_path }}",
	},
	"downloadAdded": {
		sourceLabel:  "下载记录",
		defaultTitle: "{{ title }} {{ season_episode }} 开始下载",
		defaultText:  "站点：{{ site_name }}\n大小：{{ size }}\n分辨率：{{ resource_pix }}",
	},
	"subscribeAdded": {
		sourceLabel:  "订阅记录",
		defaultTitle: "已添加订阅：{{ title }}",
		defaultText:  "类型：{{ type }}\n年份：{{ year }}\n季数：{{ season_episode }}",
	},
	"subscribeComplete": {
		sourceLabel:  "订阅记录",
		defaultTitle: "订阅已完成：{{ title }}",
		defaultText:  "类型：{{ type }}\n年份：{{ year }}\n总集数：{{ total_episode }}",
	},
}

var templateVarsList = []string{
	"title", "year", "type", "season_episode", "site_name", "size", "resource_pix", "dest_path", "total_episode",
}

func (s *Service) loadNotificationTemplatesConfig(ctx context.Context) map[string]any {
	raw, ok, _ := s.store.GetSetting(ctx, "NotificationTemplates")
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var parsed map[string]any
	if json.Unmarshal([]byte(raw), &parsed) != nil || len(parsed) == 0 {
		return nil
	}
	// Strip keys not in the 4 supported scenario names so strict frontend validator passes.
	clean := map[string]any{}
	for k := range templateCatalog {
		if v, exists := parsed[k]; exists {
			if m, ok := v.(map[string]any); ok {
				entry := map[string]any{}
				for _, f := range []string{"title", "text", "rich_message"} {
					if fv, ok := m[f].(string); ok {
						entry[f] = fv
					}
				}
				clean[k] = entry
			}
		}
	}
	if len(clean) == 0 {
		return nil
	}
	return clean
}

func (s *Service) handleGetTemplateContext(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	meta, ok := templateCatalog[key]
	if !ok {
		meta = templateMeta{sourceLabel: "系统记录", defaultTitle: "{{ title }}", defaultText: "{{ text }}"}
	}
	out := map[string]any{
		"configuration": map[string]any{
			"value":    s.loadNotificationTemplatesConfig(r.Context()),
			"revision": "rev-1",
		},
		"defaults": map[string]string{
			"title": meta.defaultTitle,
			"text":  meta.defaultText,
		},
		"source_label": meta.sourceLabel,
		"variables":    templateVarsList,
	}
	httpx.OK(w, out)
}

func (s *Service) handleGetTemplateOptions(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	count, _ := strconv.Atoi(r.URL.Query().Get("count"))
	if count <= 0 || count > 50 {
		count = 20
	}
	httpx.OK(w, map[string]any{
		"items": []any{},
		"page":  page,
		"count": count,
		"total": 0,
	})
}

var reTemplatePlaceholder = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

func renderSimpleTemplate(tpl string, vars map[string]any) string {
	return reTemplatePlaceholder.ReplaceAllStringFunc(tpl, func(match string) string {
		m := reTemplatePlaceholder.FindStringSubmatch(match)
		if len(m) != 2 {
			return match
		}
		if v, ok := vars[m[1]]; ok && v != nil {
			return fmt.Sprint(v)
		}
		return ""
	})
}

func buildTemplatePreviewPayload(reqType string, tpl map[string]string, format string, overrides map[string]any) map[string]any {
	meta := templateCatalog[reqType]
	vars := map[string]any{
		"title":          "示例影片",
		"year":           "2026",
		"type":           "电视剧",
		"season_episode": "S01E01",
		"site_name":      "DemoPT",
		"size":           "3.18 GB",
		"resource_pix":   "2160p",
		"dest_path":      "/media/tv/示例影片",
		"total_episode":  24,
	}
	for k, v := range overrides {
		if v != nil {
			vars[k] = v
		}
	}
	titleTpl := tpl["title"]
	if strings.TrimSpace(titleTpl) == "" {
		titleTpl = meta.defaultTitle
	}
	textTpl := tpl["text"]
	if strings.TrimSpace(textTpl) == "" {
		textTpl = meta.defaultText
	}
	renderedTitle := strings.TrimSpace(renderSimpleTemplate(titleTpl, vars))
	renderedText := strings.TrimSpace(renderSimpleTemplate(textTpl, vars))
	if renderedTitle == "" {
		renderedTitle = "YOMUSE 通知预览"
	}
	msg := map[string]any{
		"format": "plain",
		"title":  renderedTitle,
		"text":   renderedText,
	}
	if format == "rich" {
		richTpl := tpl["rich_message"]
		if strings.TrimSpace(richTpl) == "" {
			richTpl = fmt.Sprintf("<b>%s</b><br>%s", renderedTitle, strings.ReplaceAll(renderedText, "\n", "<br>"))
		} else {
			richTpl = renderSimpleTemplate(richTpl, vars)
		}
		msg = map[string]any{
			"format":        "rich",
			"title":         renderedTitle,
			"text":          renderedText,
			"html":          richTpl,
			"fallback_text": renderedTitle + "\n" + renderedText,
		}
	}
	return map[string]any{
		"valid":           true,
		"empty":           false,
		"errors":          []any{},
		"message":         msg,
		"variables":       templateVarsList,
		"variable_values": vars,
	}
}

func (s *Service) handlePreviewTemplate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TemplateType string            `json:"template_type"`
		Template     map[string]string `json:"template"`
		Format       string            `json:"format"`
		Context      struct {
			Overrides map[string]any `json:"overrides"`
		} `json:"context"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的模板预览请求")
		return
	}
	httpx.OK(w, buildTemplatePreviewPayload(req.TemplateType, req.Template, req.Format, req.Context.Overrides))
}

func (s *Service) handleTestTemplate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TemplateType string            `json:"template_type"`
		Template     map[string]string `json:"template"`
		Format       string            `json:"format"`
		Context      struct {
			Overrides map[string]any `json:"overrides"`
		} `json:"context"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的模板测试请求")
		return
	}
	preview := buildTemplatePreviewPayload(req.TemplateType, req.Template, req.Format, req.Context.Overrides)
	msg, _ := preview["message"].(map[string]any)
	title, _ := msg["title"].(string)
	text, _ := msg["text"].(string)

	notifier := notify.New(s.store)
	if err := notifier.Send(r.Context(), notify.Event{
		Type:  "test",
		Title: "[YOMUSE 测试] " + title,
		Text:  text,
	}); err != nil {
		httpx.Fail(w, http.StatusBadGateway, "测试消息发送失败: "+err.Error())
		return
	}
	httpx.OK(w, map[string]any{
		"accepted": true,
		"preview":  preview,
	})
}
