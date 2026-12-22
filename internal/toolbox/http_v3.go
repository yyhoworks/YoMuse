package toolbox

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func (s *Service) handleFetchScriptPreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.URL) == "" {
		httpx.Fail(w, http.StatusBadRequest, "请提供有效的远端脚本 URL")
		return
	}
	preview, err := s.FetchScriptPreview(r.Context(), body.URL)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OK(w, preview)
}

func (s *Service) handleCheckScriptUpdates(w http.ResponseWriter, r *http.Request) {
	items := s.CheckAllScriptUpdates(r.Context())
	httpx.OK(w, map[string]any{"items": items})
}

func (s *Service) handleGetScriptSources(w http.ResponseWriter, r *http.Request) {
	browse := r.URL.Query().Get("browse") == "1" || strings.EqualFold(r.URL.Query().Get("browse"), "true")
	urls := s.ListScriptSourceURLs(r.Context())
	if !browse {
		httpx.OK(w, map[string]any{"urls": urls, "feeds": []ScriptSourceFeed{}, "items": []ScriptSourceItem{}})
		return
	}
	feeds, items := s.BrowseScriptSources(r.Context())
	httpx.OK(w, map[string]any{"urls": urls, "feeds": feeds, "items": items})
}

func (s *Service) handleSaveScriptSources(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URLs []string `json:"urls"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的脚本源地址列表")
		return
	}
	saved, err := s.SaveScriptSourceURLs(r.Context(), body.URLs)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	feeds, items := s.BrowseScriptSources(r.Context())
	httpx.OKMessage(w, "脚本源列表已更新", map[string]any{"urls": saved, "feeds": feeds, "items": items})
}

func (s *Service) handleGetScriptView(w http.ResponseWriter, r *http.Request) {
	view, err := s.LoadScriptView(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OK(w, view)
}

func (s *Service) handleExecuteScriptAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ActionID string `json:"action_id"`
		Payload  any    `json:"payload"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的面板动作请求")
		return
	}
	res, err := s.ExecuteScriptAction(r.Context(), r.PathValue("id"), body.ActionID, body.Payload)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	view, _ := s.LoadScriptView(r.Context(), r.PathValue("id"))
	httpx.OKMessage(w, res.Summary, map[string]any{"result": res, "view": view})
}
