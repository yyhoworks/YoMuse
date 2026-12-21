package toolbox

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/yyhoworks/YoMuse/internal/store"
)

const settingKeyToolboxPreferences = "ToolboxPreferences"

// ToolOrigin distinguishes built-in Go tools from future sandboxed script extensions.
const (
	OriginBuiltin = "builtin"
	OriginScript  = "script"
)

// ConfigMode defines how the frontend renders a tool's settings modal.
const (
	ConfigModeCustom = "custom"
	ConfigModeSchema = "schema"
	ConfigModeNone   = "none"
)

// FieldSchema describes one declarative configuration field for auto-rendered tool forms.
type FieldSchema struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // "text" | "number" | "switch" | "select" | "textarea"
	Default     any      `json:"default,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Hint        string   `json:"hint,omitempty"`
	Options     []string `json:"options,omitempty"`
}

// ToolDescriptor declares static metadata and extension contract for one registered tool.
type ToolDescriptor struct {
	ID           string        `json:"id"`
	Origin       string        `json:"origin"`
	Name         string        `json:"name"`
	Meta         string        `json:"meta"`
	Description  string        `json:"description"`
	Icon         string        `json:"icon"`
	Tone         string        `json:"tone"`
	JobID        string        `json:"job_id,omitempty"`
	ScheduleText string        `json:"schedule_text"`
	HasSchedule  bool          `json:"has_schedule"`
	ConfigMode   string        `json:"config_mode"`
	RequiresStrm bool          `json:"requires_strm,omitempty"`
	Schema       []FieldSchema `json:"schema,omitempty"`
}

// ToolPreference stores per-tool runtime enablement and card visibility.
type ToolPreference struct {
	Enabled bool `json:"enabled"`
	Visible bool `json:"visible"`
}

// PreferencesDoc is persisted in system_settings under ToolboxPreferences.
type PreferencesDoc struct {
	Preset string                    `json:"preset"`
	Items  map[string]ToolPreference `json:"items"`
}

// ToolStateView merges static descriptor, user preference, and live scheduler telemetry.
type ToolStateView struct {
	ToolDescriptor
	Enabled   bool   `json:"enabled"`
	Visible   bool   `json:"visible"`
	JobStatus string `json:"job_status,omitempty"`
	LastRun   string `json:"last_run,omitempty"`
	LastErr   string `json:"last_err,omitempty"`
}

// RegistrySnapshot is returned by GET/POST toolbox management endpoints.
type RegistrySnapshot struct {
	Preset      string          `json:"preset"`
	StrmEnabled bool            `json:"strm_enabled"`
	Tools       []ToolStateView `json:"tools"`
}

// SystemBridge decouples toolbox from concrete system.Service for clean testability.
type SystemBridge interface {
	StrmEnabled(ctx context.Context) bool
	SetStrmEnabled(ctx context.Context, enabled bool) error
	ListJobs() []map[string]any
	CancelJob(id string) bool
}

// Service manages the unified toolbox registry, user preferences, and scene presets.
type Service struct {
	store *store.Store
	sys   SystemBridge

	prefMu  sync.Mutex
	mu      sync.RWMutex
	catalog []ToolDescriptor
	byID    map[string]ToolDescriptor
	byJobID map[string]string
}

// New creates a toolbox registry pre-populated with YoMuse's built-in Go tools.
func New(st *store.Store, sys SystemBridge) *Service {
	s := &Service{
		store:   st,
		sys:     sys,
		byID:    make(map[string]ToolDescriptor),
		byJobID: make(map[string]string),
	}
	for _, d := range defaultBuiltinDescriptors() {
		s.Register(d)
	}
	return s
}

// Register adds or updates a tool descriptor (used for built-in Go tools and future script tools).
func (s *Service) Register(desc ToolDescriptor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if desc.Origin == "" {
		desc.Origin = OriginBuiltin
	}
	if desc.ConfigMode == "" {
		desc.ConfigMode = ConfigModeNone
	}
	if _, exists := s.byID[desc.ID]; exists {
		for i := range s.catalog {
			if s.catalog[i].ID == desc.ID {
				s.catalog[i] = desc
				break
			}
		}
	} else {
		s.catalog = append(s.catalog, desc)
	}
	s.byID[desc.ID] = desc
	if desc.JobID != "" {
		s.byJobID[desc.JobID] = desc.ID
	}
}

func defaultBuiltinDescriptors() []ToolDescriptor {
	return []ToolDescriptor{
		{
			ID:           "qb_clean",
			Origin:       OriginBuiltin,
			Name:         "QB 任务管家",
			Meta:         "qBittorrent · H&R 核验与安全清理",
			Description:  "三路 H&R 精准保护、单种详情页与站方状态页双重核验、非 H&R 自动快清、站点补标与孤儿空标签回收。",
			Icon:         "mdi-broom",
			Tone:         "sky",
			JobID:        "qb_auto_clean",
			ScheduleText: "每 10 分钟巡检",
			HasSchedule:  true,
			ConfigMode:   ConfigModeCustom,
		},
		{
			ID:           "tracker_replace",
			Origin:       OriginBuiltin,
			Name:         "批量替换 Tracker",
			Meta:         "种子维护 · 替代 TrackerEditor",
			Description:  "一键批量查找并替换 qBittorrent 队列中匹配种子的 Tracker 域名或 Passkey，站点换域名免逐条手改。",
			Icon:         "mdi-swap-horizontal-circle-outline",
			Tone:         "amber",
			ScheduleText: "按需执行",
			HasSchedule:  false,
			ConfigMode:   ConfigModeCustom,
		},
		{
			ID:           "linked_delete",
			Origin:       OriginBuiltin,
			Name:         "Emby 联动删除",
			Meta:         "延迟回收站 · 替代 LinkedMediaDel",
			Description:  "接收 Emby 删片 Webhook，同步清理本地整理文件或延迟移入云端回收站，倒计时结束前支持一键撤销。",
			Icon:         "mdi-delete-restore",
			Tone:         "rose",
			JobID:        "linked_delete_queue",
			ScheduleText: "每 1 分钟巡检",
			HasSchedule:  true,
			ConfigMode:   ConfigModeCustom,
		},
		{
			ID:           "subscribe_guard",
			Origin:       OriginBuiltin,
			Name:         "追剧保护助手",
			Meta:         "订阅守护 · 替代 SubscribeAssistant",
			Description:  "自动执行长期无更新休眠、洗版单集提升全季、卡死种子超时换源以及手动删种后自动补搜。",
			Icon:         "mdi-shield-check-outline",
			Tone:         "emerald",
			JobID:        "subscribe_guards",
			ScheduleText: "每 30 分钟",
			HasSchedule:  true,
			ConfigMode:   ConfigModeCustom,
		},
		{
			ID:           "site_signin",
			Origin:       OriginBuiltin,
			Name:         "站点自动签到",
			Meta:         "NexusPHP · 替代 AutoSignIn",
			Description:  "纯轻量 HTTP 自动为已启用的标准 NexusPHP 站点执行每日签到，自动识别无签到页站点并支持一键忽略。",
			Icon:         "mdi-calendar-check-outline",
			Tone:         "sky",
			JobID:        "site_signin",
			ScheduleText: "每 12 小时",
			HasSchedule:  true,
			ConfigMode:   ConfigModeNone,
		},
		{
			ID:           "remote_identifiers",
			Origin:       OriginBuiltin,
			Name:         "远程识别词同步",
			Meta:         "WASM 识别核 · 替代 RemoteIdentifiers",
			Description:  "定时同步远端共享自定义识别词并实时热加载到内置 Rust WASM 识别引擎，提升冷门番剧命中率。",
			Icon:         "mdi-cloud-sync-outline",
			Tone:         "slate",
			JobID:        "remote_identifiers",
			ScheduleText: "每 24 小时",
			HasSchedule:  true,
			ConfigMode:   ConfigModeNone,
		},
	}
}

func (s *Service) defaultPreferences() PreferencesDoc {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make(map[string]ToolPreference, len(s.catalog))
	for _, d := range s.catalog {
		items[d.ID] = ToolPreference{Enabled: true, Visible: true}
	}
	return PreferencesDoc{Preset: "full", Items: items}
}

// LoadPreferences reads persisted ToolboxPreferences and merges defaults for any newly registered tools.
func (s *Service) LoadPreferences(ctx context.Context) PreferencesDoc {
	doc := s.defaultPreferences()
	if s == nil || s.store == nil {
		return doc
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyToolboxPreferences)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return doc
	}
	var saved PreferencesDoc
	if json.Unmarshal([]byte(raw), &saved) != nil {
		return doc
	}
	if strings.TrimSpace(saved.Preset) != "" {
		doc.Preset = strings.TrimSpace(saved.Preset)
	}
	for id, pref := range saved.Items {
		if _, known := doc.Items[id]; known {
			doc.Items[id] = pref
		}
	}
	return doc
}

func (s *Service) savePreferences(ctx context.Context, doc PreferencesDoc) error {
	b, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return s.store.SetSetting(ctx, settingKeyToolboxPreferences, string(b))
}

// IsToolEnabled reports whether a registered tool is enabled in ToolboxPreferences.
func (s *Service) IsToolEnabled(ctx context.Context, toolID string) bool {
	if s == nil {
		return true
	}
	doc := s.LoadPreferences(ctx)
	pref, ok := doc.Items[toolID]
	if !ok {
		return true
	}
	return pref.Enabled
}

// IsJobEnabled maps a scheduler job ID to its owning tool and reports whether it is enabled.
// Non-toolbox core jobs (rss_poll, auto_transfer, etc.) are always enabled here.
func (s *Service) IsJobEnabled(ctx context.Context, jobID string) bool {
	if s == nil {
		return true
	}
	s.mu.RLock()
	toolID, mapped := s.byJobID[jobID]
	s.mu.RUnlock()
	if !mapped {
		return true
	}
	return s.IsToolEnabled(ctx, toolID)
}

// Snapshot returns the full merged registry state for the toolbox UI and manager modal.
func (s *Service) Snapshot(ctx context.Context) RegistrySnapshot {
	doc := s.LoadPreferences(ctx)
	strmOn := true
	jobMap := map[string]map[string]any{}
	if s.sys != nil {
		strmOn = s.sys.StrmEnabled(ctx)
		for _, j := range s.sys.ListJobs() {
			if id, ok := j["id"].(string); ok && id != "" {
				jobMap[id] = j
			}
		}
	}

	s.mu.RLock()
	catalog := append([]ToolDescriptor(nil), s.catalog...)
	s.mu.RUnlock()

	tools := make([]ToolStateView, 0, len(catalog))
	for _, desc := range catalog {
		pref, ok := doc.Items[desc.ID]
		if !ok {
			pref = ToolPreference{Enabled: true, Visible: true}
		}
		view := ToolStateView{
			ToolDescriptor: desc,
			Enabled:        pref.Enabled,
			Visible:        pref.Visible,
		}
		if desc.JobID != "" {
			if j, found := jobMap[desc.JobID]; found {
				if st, ok := j["status"].(string); ok {
					view.JobStatus = st
				}
				if lr, ok := j["last_run"].(string); ok {
					view.LastRun = lr
				}
				if le, ok := j["last_err"].(string); ok {
					view.LastErr = le
				}
			}
		}
		tools = append(tools, view)
	}
	return RegistrySnapshot{
		Preset:      doc.Preset,
		StrmEnabled: strmOn,
		Tools:       tools,
	}
}

// UpdatePreference updates enabled and/or visible flags for one tool and switches preset to "custom".
func (s *Service) UpdatePreference(ctx context.Context, toolID string, enabled, visible *bool) (RegistrySnapshot, error) {
	s.mu.RLock()
	desc, exists := s.byID[toolID]
	s.mu.RUnlock()
	if !exists {
		return RegistrySnapshot{}, fmt.Errorf("未找到工具 %s", toolID)
	}
	s.prefMu.Lock()
	doc := s.LoadPreferences(ctx)
	cur := doc.Items[toolID]
	wasEnabled := cur.Enabled
	if enabled != nil {
		cur.Enabled = *enabled
	}
	if visible != nil {
		cur.Visible = *visible
	}
	doc.Items[toolID] = cur
	doc.Preset = "custom"
	err := s.savePreferences(ctx, doc)
	s.prefMu.Unlock()
	if err != nil {
		return RegistrySnapshot{}, err
	}
	if wasEnabled && !cur.Enabled && desc.JobID != "" && s.sys != nil {
		s.sys.CancelJob(desc.JobID)
	}
	return s.Snapshot(ctx), nil
}

// ApplyPreset applies one of the curated scene presets ("full", "local", "lite").
// Safety invariant: presets never flip ToolQBAutoClean.enabled to true.
func (s *Service) ApplyPreset(ctx context.Context, preset string) (RegistrySnapshot, error) {
	p := strings.TrimSpace(strings.ToLower(preset))
	s.prefMu.Lock()
	prev := s.LoadPreferences(ctx)
	doc := s.defaultPreferences()
	switch p {
	case "full":
		doc.Preset = "full"
		for id := range doc.Items {
			doc.Items[id] = ToolPreference{Enabled: true, Visible: true}
		}
		if s.sys != nil {
			if err := s.sys.SetStrmEnabled(ctx, true); err != nil {
				s.prefMu.Unlock()
				return RegistrySnapshot{}, err
			}
		}
	case "local":
		doc.Preset = "local"
		for id := range doc.Items {
			doc.Items[id] = ToolPreference{Enabled: true, Visible: true}
		}
		if s.sys != nil {
			if err := s.sys.SetStrmEnabled(ctx, false); err != nil {
				s.prefMu.Unlock()
				return RegistrySnapshot{}, err
			}
		}
	case "lite":
		doc.Preset = "lite"
		for id := range doc.Items {
			keep := id == "qb_clean" || id == "subscribe_guard"
			doc.Items[id] = ToolPreference{Enabled: keep, Visible: keep}
		}
	default:
		s.prefMu.Unlock()
		return RegistrySnapshot{}, fmt.Errorf("不支持的工具箱预设: %s", preset)
	}
	err := s.savePreferences(ctx, doc)
	s.prefMu.Unlock()
	if err != nil {
		return RegistrySnapshot{}, err
	}
	if s.sys != nil {
		s.mu.RLock()
		catalog := append([]ToolDescriptor(nil), s.catalog...)
		s.mu.RUnlock()
		for _, desc := range catalog {
			if desc.JobID != "" && prev.Items[desc.ID].Enabled && !doc.Items[desc.ID].Enabled {
				s.sys.CancelJob(desc.JobID)
			}
		}
	}
	return s.Snapshot(ctx), nil
}
