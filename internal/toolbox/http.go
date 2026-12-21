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
