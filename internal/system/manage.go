package system

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

type manageRequest struct {
	Target string         `json:"target"`
	Action string         `json:"action"`
	Params map[string]any `json:"params"`
}

func builtInLLMProviders() []map[string]any {
	mk := func(id, name, defaultURL string, reqURL bool) map[string]any {
		return map[string]any{
			"id":                     id,
			"name":                   name,
			"runtime":                "openai_compatible",
			"default_base_url":       defaultURL,
			"base_url_editable":      true,
			"requires_base_url":      reqURL,
			"supports_api_key":       true,
			"api_key_label":          "API Key",
			"api_key_hint":           "输入兼容 OpenAI 协议的 API Key",
			"supports_model_refresh": true,
			"oauth_methods":          []any{},
			"auth_status":            map[string]any{"connected": false},
		}
	}
	return []map[string]any{
		mk("openai", "OpenAI / 兼容接口", "https://api.openai.com/v1", false),
		mk("deepseek", "DeepSeek", "https://api.deepseek.com/v1", false),
		mk("google", "Google Gemini (OpenAI 兼容)", "https://generativelanguage.googleapis.com/v1beta/openai", false),
		mk("anthropic", "Anthropic / 兼容代理", "https://api.anthropic.com/v1", false),
		mk("custom", "自定义 OpenAI 兼容服务", "", true),
	}
}

func paramString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func defaultBaseURLForLLMProvider(provider string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	for _, item := range builtInLLMProviders() {
		if id, _ := item["id"].(string); strings.EqualFold(id, p) {
			if u, _ := item["default_base_url"].(string); strings.TrimSpace(u) != "" {
				return strings.TrimRight(strings.TrimSpace(u), "/")
			}
		}
	}
	return "https://api.openai.com/v1"
}

func (s *Service) resolveLLMCredentials(ctx context.Context, params map[string]any) (baseURL, apiKey, model string) {
	savedBase, _, _ := s.store.GetSetting(ctx, "LLM_BASE_URL")
	savedBase = strings.TrimRight(strings.TrimSpace(savedBase), "/")
	if savedBase == "" {
		provider := paramString(params, "provider")
		if provider == "" {
			provider, _, _ = s.store.GetSetting(ctx, "LLM_PROVIDER")
		}
		savedBase = defaultBaseURLForLLMProvider(provider)
	}

	reqBase := strings.TrimRight(paramString(params, "base_url"), "/")
	baseURL = reqBase
	if baseURL == "" {
		baseURL = savedBase
	}
	baseChanged := reqBase != "" && !strings.EqualFold(reqBase, savedBase)

	apiKey = paramString(params, "api_key")
	if apiKey == "" || strings.Contains(apiKey, "***") || strings.HasPrefix(apiKey, "••") {
		if !baseChanged {
			apiKey, _, _ = s.store.GetSetting(ctx, "LLM_API_KEY")
		} else {
			// Refuse to forward stored API key to an unsaved custom base_url.
			apiKey = ""
		}
	}
	apiKey = strings.TrimSpace(apiKey)

	model = paramString(params, "model")
	if model == "" {
		model, _, _ = s.store.GetSetting(ctx, "LLM_MODEL")
	}
	model = strings.TrimSpace(model)
	return baseURL, apiKey, model
}

func (s *Service) handleLLMManage(w http.ResponseWriter, r *http.Request) {
	var req manageRequest
	_ = json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req)
	act := strings.ToLower(strings.TrimSpace(req.Action))
	switch act {
	case "", "list", "list_providers", "status", "get":
		httpx.OK(w, map[string]any{"providers": builtInLLMProviders()})
	case "disconnect":
		if s.store != nil {
			if err := s.store.SetSetting(r.Context(), "LLM_API_KEY", ""); err != nil {
				httpx.Fail(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
		httpx.OKMessage(w, "已断开 LLM 连接并清除 API Key", map[string]any{"disconnected": true})
	case "list_models":
		baseURL, apiKey, configuredModel := s.resolveLLMCredentials(r.Context(), req.Params)
		models := s.fetchOpenAIModels(r.Context(), baseURL, apiKey, configuredModel)
		httpx.OK(w, map[string]any{"models": models})
	case "test":
		baseURL, apiKey, model := s.resolveLLMCredentials(r.Context(), req.Params)
		if apiKey == "" {
			httpx.Fail(w, http.StatusBadRequest, "请先填写 LLM API Key")
			return
		}
		if model == "" {
			httpx.Fail(w, http.StatusBadRequest, "请先填写 LLM 模型名称")
			return
		}
		if err := s.testOpenAIConnection(r.Context(), baseURL, apiKey, model); err != nil {
			httpx.Fail(w, http.StatusBadGateway, err.Error())
			return
		}
		httpx.OKMessage(w, "LLM 连接测试成功", map[string]any{"ok": true, "model": model})
	default:
		httpx.Fail(w, http.StatusNotImplemented, "当前操作在 YOMUSE 轻量模式暂不支持")
	}
}

func (s *Service) fetchOpenAIModels(ctx context.Context, baseURL, apiKey, fallbackModel string) []map[string]any {
	seen := map[string]bool{}
	out := make([]map[string]any, 0, 16)
	addModel := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, map[string]any{"id": id, "name": id})
	}
	if apiKey != "" && baseURL != "" {
		reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, baseURL+"/models", nil)
		if err == nil {
			httpReq.Header.Set("Authorization", "Bearer "+apiKey)
			httpReq.Header.Set("Accept", "application/json")
			if resp, derr := (&http.Client{Timeout: 8 * time.Second}).Do(httpReq); derr == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					var payload struct {
						Data []struct {
							ID string `json:"id"`
						} `json:"data"`
					}
					if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload) == nil {
						for _, m := range payload.Data {
							addModel(m.ID)
						}
					}
				}
			}
		}
	}
	if fallbackModel != "" {
		addModel(fallbackModel)
	}
	return out
}

func (s *Service) testOpenAIConnection(ctx context.Context, baseURL, apiKey, model string) error {
	body, _ := json.Marshal(map[string]any{
		"model":      model,
		"max_tokens": 8,
		"messages": []map[string]string{
			{"role": "user", "content": "Reply OK"},
		},
	})
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(httpReq)
	if err != nil {
		return fmt.Errorf("连接 LLM 服务失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("LLM 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}

type storageEntry struct {
	Name   string         `json:"name"`
	Type   string         `json:"type"`
	Config map[string]any `json:"config"`
}

func (s *Service) loadStorages(ctx context.Context) []storageEntry {
	raw, ok, _ := s.store.GetSetting(ctx, "Storages")
	var list []storageEntry
	if ok && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &list)
	}
	return list
}

func (s *Service) matchStorageType(ctx context.Context, target string) string {
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "" || t == "local" || t == "本地" {
		return "local"
	}
	for _, st := range s.loadStorages(ctx) {
		if strings.EqualFold(st.Name, target) || strings.EqualFold(st.Type, target) {
			return strings.ToLower(strings.TrimSpace(st.Type))
		}
	}
	return t
}

func (s *Service) handleStorageManage(w http.ResponseWriter, r *http.Request) {
	var req manageRequest
	_ = json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req)
	act := strings.ToLower(strings.TrimSpace(req.Action))
	target := strings.TrimSpace(req.Target)
	stType := s.matchStorageType(r.Context(), target)

	switch act {
	case "", "list", "status", "get":
		httpx.OK(w, map[string]any{"items": s.loadStorages(r.Context())})
	case "support_transtype":
		if stType == "local" {
			httpx.OK(w, map[string]any{
				"transtype": map[string]string{
					"copy":     "复制",
					"move":     "移动",
					"link":     "硬链接",
					"softlink": "软链接",
				},
			})
			return
		}
		httpx.OK(w, map[string]any{
			"transtype": map[string]string{
				"copy": "复制",
				"move": "移动",
			},
		})
	case "usage":
		if stType == "local" {
			total, avail := localDiskUsage(s.store.DataDir())
			httpx.OK(w, map[string]any{"total": total, "available": avail})
			return
		}
		httpx.OK(w, map[string]any{"total": 0, "available": 0})
	case "save_config":
		conf, _ := req.Params["conf"].(map[string]any)
		if conf == nil {
			conf = map[string]any{}
		}
		list := s.loadStorages(r.Context())
		updated := false
		for i := range list {
			if strings.EqualFold(list[i].Name, target) || strings.EqualFold(list[i].Type, target) {
				list[i].Config = conf
				updated = true
				break
			}
		}
		if !updated && target != "" {
			list = append(list, storageEntry{Name: target, Type: stType, Config: conf})
		}
		if b, err := json.Marshal(list); err == nil {
			_ = s.store.SetSetting(r.Context(), "Storages", string(b))
		}
		httpx.OK(w, map[string]any{"saved": true})
	case "reset_config", "disconnect":
		list := s.loadStorages(r.Context())
		for i := range list {
			if strings.EqualFold(list[i].Name, target) || strings.EqualFold(list[i].Type, target) {
				list[i].Config = map[string]any{}
			}
		}
		if b, err := json.Marshal(list); err == nil {
			_ = s.store.SetSetting(r.Context(), "Storages", string(b))
		}
		httpx.OK(w, map[string]any{"reset": true})
	default:
		httpx.Fail(w, http.StatusNotImplemented, "当前操作在 YOMUSE 轻量模式暂不支持")
	}
}
