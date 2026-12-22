package toolbox

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

// RegisterRoutes mounts /api/v1/toolbox/* endpoints onto mux.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/toolbox/registry", s.handleGetRegistry)
	mux.HandleFunc("POST /api/v1/toolbox/preferences", s.handleUpdatePreferences)
	mux.HandleFunc("POST /api/v1/toolbox/preset", s.handleApplyPreset)
	mux.HandleFunc("GET /api/v1/toolbox/templates", s.handleGetTemplates)
	mux.HandleFunc("POST /api/v1/toolbox/templates", s.handleSaveTemplate)
	mux.HandleFunc("POST /api/v1/toolbox/templates/restore", s.handleRestoreTemplates)
	mux.HandleFunc("DELETE /api/v1/toolbox/templates/{id}", s.handleDeleteTemplate)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/reload", s.handleReloadScripts)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/test", s.handleTestScript)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/simulate", s.handleSimulateScript)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/fetch-preview", s.handleFetchScriptPreview)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/check-updates", s.handleCheckScriptUpdates)
	mux.HandleFunc("GET /api/v1/toolbox/scripts/sources", s.handleGetScriptSources)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/sources", s.handleSaveScriptSources)
	mux.HandleFunc("POST /api/v1/toolbox/scripts", s.handleSaveScript)
	mux.HandleFunc("GET /api/v1/toolbox/scripts/{id}", s.handleGetScript)
	mux.HandleFunc("DELETE /api/v1/toolbox/scripts/{id}", s.handleDeleteScript)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/{id}/config", s.handleSaveScriptConfig)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/{id}/run", s.handleRunScript)
	mux.HandleFunc("GET /api/v1/toolbox/scripts/{id}/view", s.handleGetScriptView)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/{id}/action", s.handleExecuteScriptAction)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/{id}/webhook/rotate", s.handleRotateWebhookToken)
	mux.HandleFunc("POST /api/v1/toolbox/scripts/{id}/hook", s.handleScriptWebhook)
	mux.HandleFunc("GET /api/v1/toolbox/scripts/{id}/hook", s.handleScriptWebhook)
}

func (s *Service) handleGetRegistry(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, s.Snapshot(r.Context()))
}

func (s *Service) handleUpdatePreferences(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID      string `json:"id"`
		Enabled *bool  `json:"enabled"`
		Visible *bool  `json:"visible"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的工具箱偏好载荷")
		return
	}
	toolID := strings.TrimSpace(body.ID)
	if toolID == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少工具 ID")
		return
	}
	if body.Enabled == nil && body.Visible == nil {
		httpx.Fail(w, http.StatusBadRequest, "缺少 enabled 或 visible 更新字段")
		return
	}
	snap, err := s.UpdatePreference(r.Context(), toolID, body.Enabled, body.Visible)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OK(w, snap)
}

func (s *Service) handleApplyPreset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Preset string `json:"preset"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的预设请求载荷")
		return
	}
	snap, err := s.ApplyPreset(r.Context(), body.Preset)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OK(w, snap)
}

func (s *Service) handleGetTemplates(w http.ResponseWriter, r *http.Request) {
	list, hiddenCnt := s.ListTemplates(r.Context())
	httpx.OK(w, map[string]any{
		"tools_dir":            "/data/tools",
		"templates":            list,
		"hidden_builtin_count": hiddenCnt,
	})
}

func (s *Service) handleReloadScripts(w http.ResponseWriter, r *http.Request) {
	s.ReloadScripts()
	httpx.OK(w, s.Snapshot(r.Context()))
}

func (s *Service) handleGetScript(w http.ResponseWriter, r *http.Request) {
	detail, err := s.GetScript(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, err.Error())
		return
	}
	httpx.OK(w, detail)
}

func (s *Service) handleSaveScript(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID        string `json:"id"`
		Code      string `json:"code"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxScriptFileBytes+8192)).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的脚本保存载荷（单文件不超过 256KB）")
		return
	}
	desc, snap, err := s.SaveScript(r.Context(), body.ID, body.Code, body.Overwrite)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, "脚本工具已保存并加载", map[string]any{
		"descriptor": desc,
		"registry":   snap,
	})
}

func (s *Service) handleDeleteScript(w http.ResponseWriter, r *http.Request) {
	snap, err := s.DeleteScript(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, "脚本工具已删除", snap)
}

func (s *Service) handleSaveScriptConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Config == nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的脚本配置载荷")
		return
	}
	detail, err := s.SaveScriptConfig(r.Context(), r.PathValue("id"), body.Config)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, "配置已保存", detail)
}

func (s *Service) handleRunScript(w http.ResponseWriter, r *http.Request) {
	res, err := s.RunScriptSync(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, res.Summary, res)
}

func (s *Service) handleTestScript(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID     string         `json:"id"`
		Code   string         `json:"code"`
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxScriptFileBytes+8192)).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的脚本试跑载荷")
		return
	}
	desc, res, err := s.TestUnsavedScript(r.Context(), body.ID, body.Code, body.Config)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, res.Summary, map[string]any{
		"descriptor": desc,
		"result":     res,
	})
}

func (s *Service) handleSimulateScript(w http.ResponseWriter, r *http.Request) {
	var body SimulateScriptRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxScriptFileBytes+65536)).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的脚本模拟试跑载荷")
		return
	}
	desc, res, wh, err := s.SimulateScript(r.Context(), body)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, res.Summary, map[string]any{
		"descriptor": desc,
		"result":     res,
		"webhook":    wh,
	})
}

func (s *Service) handleRotateWebhookToken(w http.ResponseWriter, r *http.Request) {
	tok, err := s.RotateWebhookToken(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, "Webhook 密钥已重置", map[string]any{"webhook_token": tok})
}
