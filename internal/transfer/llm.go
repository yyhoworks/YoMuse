package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
)

// LLMResult is the structured JSON payload returned by single-shot OpenAI-compatible fallback.
type LLMResult struct {
	Title   string `json:"title"`
	Year    string `json:"year"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
}

func defaultLLMBaseURL(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "openai":
		return "https://api.openai.com/v1"
	case "deepseek":
		return "https://api.deepseek.com/v1"
	case "google":
		return "https://generativelanguage.googleapis.com/v1beta/openai"
	case "anthropic":
		return "https://api.anthropic.com/v1"
	default:
		return ""
	}
}

// FallbackRecognize invokes a single OpenAI-compatible JSON completion ONLY when WASM + custom words + TMDB all fail.
func FallbackRecognize(ctx context.Context, st *store.Store, rawName string) (title, year string, season int, err error) {
	baseURL, _, _ := st.GetSetting(ctx, "LLM_BASE_URL")
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		provider, _, _ := st.GetSetting(ctx, "LLM_PROVIDER")
		baseURL = defaultLLMBaseURL(provider)
	}
	apiKey, ok2, _ := st.GetSetting(ctx, "LLM_API_KEY")
	model, _, _ := st.GetSetting(ctx, "LLM_MODEL")
	if baseURL == "" || !ok2 || strings.TrimSpace(apiKey) == "" {
		return "", "", 0, errors.New("LLM 兜底未配置")
	}
	if strings.TrimSpace(model) == "" {
		model = "gpt-4o-mini"
	}
	payload := map[string]any{
		"model":       strings.TrimSpace(model),
		"temperature": 0,
		"response_format": map[string]string{
			"type": "json_object",
		},
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": `你是影视文件名解析器。仅输出 JSON: {"title":"","year":"","season":0,"episode":0}，不要输出任何解释文字。`,
			},
			{
				"role":    "user",
				"content": rawName,
			},
		},
	}
	body, _ := json.Marshal(payload)
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", "", 0, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", 0, fmt.Errorf("LLM HTTP %d", resp.StatusCode)
	}
	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&completion); err != nil {
		return "", "", 0, err
	}
	if len(completion.Choices) == 0 {
		return "", "", 0, errors.New("LLM 返回空内容")
	}
	var parsed LLMResult
	if err := json.Unmarshal([]byte(completion.Choices[0].Message.Content), &parsed); err != nil {
		return "", "", 0, err
	}
	return strings.TrimSpace(parsed.Title), strings.TrimSpace(parsed.Year), parsed.Season, nil
}
