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
	ID               string        `json:"id"`
	Origin           string        `json:"origin"`
	Name             string        `json:"name"`
	Meta             string        `json:"meta"`
	Description      string        `json:"description"`
	Icon             string        `json:"icon"`
	Tone             string        `json:"tone"`
	Version          string        `json:"version,omitempty"`
	Author           string        `json:"author,omitempty"`
	Category         string        `json:"category,omitempty"`
	Homepage         string        `json:"homepage,omitempty"`
	UpdateURL        string        `json:"update_url,omitempty"`
	MinYomuseVersion string        `json:"min_yomuse_version,omitempty"`
	JobID            string        `json:"job_id,omitempty"`
	ScheduleCron     string        `json:"schedule_cron,omitempty"`
	ScheduleText     string        `json:"schedule_text"`
	HasSchedule      bool          `json:"has_schedule"`
	HasRun           bool          `json:"has_run"`
	HasView          bool          `json:"has_view,omitempty"`
	HasAction        bool          `json:"has_action,omitempty"`
	Events           []string      `json:"events,omitempty"`
	Webhook          bool          `json:"webhook,omitempty"`
	Permissions      []string      `json:"permissions,omitempty"`
	ConfigMode       string        `json:"config_mode"`
	RequiresStrm     bool          `json:"requires_strm,omitempty"`
	Schema           []FieldSchema `json:"schema,omitempty"`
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
	Enabled    bool             `json:"enabled"`
	Visible    bool             `json:"visible"`
	Running    bool             `json:"running,omitempty"`
	LoadError  string           `json:"load_error,omitempty"`
	JobStatus  string           `json:"job_status,omitempty"`
	NextRun    string           `json:"next_run,omitempty"`
	LastRun    string           `json:"last_run,omitempty"`
	LastErr    string           `json:"last_err,omitempty"`
	LastResult *ScriptRunResult `json:"last_result,omitempty"`
}

// RegistrySnapshot is returned by GET/POST toolbox management endpoints.
type RegistrySnapshot struct {
	Preset      string          `json:"preset"`
	StrmEnabled bool            `json:"strm_enabled"`
	ToolsDir    string          `json:"tools_dir,omitempty"`
	Tools       []ToolStateView `json:"tools"`
}

// SystemBridge decouples toolbox from concrete system.Service for clean testability.
type SystemBridge interface {
	StrmEnabled(ctx context.Context) bool
	SetStrmEnabled(ctx context.Context, enabled bool) error
	ListJobs() []map[string]any
	CancelJob(id string) bool
}

// Service manages the unified toolbox registry, user preferences, scene presets, and script tools.
// Strict lock order: fileMu -> prefMu -> mu.
type Service struct {
	store *store.Store
	sys   SystemBridge

	fileMu        sync.Mutex
	prefMu        sync.Mutex
	mu            sync.RWMutex
	svcCtx        context.Context
	shuttingDown  bool
	runSeq        uint64
	activeCancels map[uint64]context.CancelFunc
	catalog       []ToolDescriptor
	byID          map[string]ToolDescriptor
	byJobID       map[string]string
	scripts       map[string]*scriptEntry
	scriptOrder   []string
	scriptDeps    ScriptDeps
	wg            sync.WaitGroup
	eventSem      chan struct{}
}

// New creates a toolbox registry pre-populated with YoMuse's built-in Go tools.
func New(st *store.Store, sys SystemBridge) *Service {
	s := &Service{
		store:         st,
		sys:           sys,
		activeCancels: make(map[uint64]context.CancelFunc),
		byID:          make(map[string]ToolDescriptor),
		byJobID:       make(map[string]string),
		scripts:       make(map[string]*scriptEntry),
		eventSem:      make(chan struct{}, 4),
	}
	for _, d := range defaultBuiltinDescriptors() {
		s.Register(d)
	}
	s.ReloadScripts()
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

// defaultBuiltinDescriptors lives in registry_defaults.go.

func (s *Service) defaultPreferences() PreferencesDoc {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make(map[string]ToolPreference, len(s.catalog)+len(s.scriptOrder))
	for _, d := range s.catalog {
		items[d.ID] = ToolPreference{Enabled: true, Visible: true}
	}
	for _, sid := range s.scriptOrder {
		items[sid] = ToolPreference{Enabled: true, Visible: true}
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
	s.ReloadScripts()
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
	scriptViews := make([]ToolStateView, 0, len(s.scriptOrder))
	for _, sid := range s.scriptOrder {
		ent := s.scripts[sid]
		if ent == nil {
			continue
		}
		pref, ok := doc.Items[sid]
		if !ok {
			pref = ToolPreference{Enabled: true, Visible: true}
		}
		status := "等待"
		if ent.LoadError != "" {
			status = "语法错误"
		} else if ent.Running {
			if !pref.Enabled {
				status = "正在停止"
			} else {
				status = "正在运行"
			}
		} else if !pref.Enabled {
			status = "已停用"
		} else if !ent.Descriptor.HasSchedule {
			status = "按需执行"
		}
		nextRun := ""
		if pref.Enabled && !ent.NextRun.IsZero() {
			nextRun = ent.NextRun.Format("2006-01-02 15:04:05")
		}
		lastRun := ""
		if !ent.LastRun.IsZero() {
			lastRun = ent.LastRun.Format("2006-01-02 15:04:05")
		}
		var lastRes *ScriptRunResult
		if ent.LastResult != nil {
			copied := *ent.LastResult
			lastRes = &copied
		}
		scriptViews = append(scriptViews, ToolStateView{
			ToolDescriptor: ent.Descriptor,
			Enabled:        pref.Enabled,
			Visible:        pref.Visible,
			Running:        ent.Running,
			LoadError:      ent.LoadError,
			JobStatus:      status,
			NextRun:        nextRun,
			LastRun:        lastRun,
			LastErr:        ent.LastErr,
			LastResult:     lastRes,
		})
	}
	s.mu.RUnlock()

	tools := make([]ToolStateView, 0, len(catalog)+len(scriptViews))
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
	tools = append(tools, scriptViews...)

	return RegistrySnapshot{
		Preset:      doc.Preset,
		StrmEnabled: strmOn,
		ToolsDir:    "/data/tools",
		Tools:       tools,
	}
}

// UpdatePreference updates enabled and/or visible flags for one tool and switches preset to "custom".
func (s *Service) UpdatePreference(ctx context.Context, toolID string, enabled, visible *bool) (RegistrySnapshot, error) {
	s.ReloadScripts()
	s.mu.RLock()
	desc, isBuiltin := s.byID[toolID]
	_, isScript := s.scripts[toolID]
	s.mu.RUnlock()
	if !isBuiltin && !isScript {
		return RegistrySnapshot{}, fmt.Errorf("未找到工具 %s", toolID)
	}
	var scriptCancel context.CancelFunc
	s.prefMu.Lock()
	doc := s.LoadPreferences(ctx)
	cur, ok := doc.Items[toolID]
	if !ok {
		cur = ToolPreference{Enabled: true, Visible: true}
	}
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
	if err == nil && wasEnabled && !cur.Enabled && isScript {
		// Read cancel function while still holding prefMu so RunScriptSync admission cannot race past disable.
		s.mu.Lock()
		if ent, ok := s.scripts[toolID]; ok && ent.Running && ent.Cancel != nil {
			scriptCancel = ent.Cancel
		}
		s.mu.Unlock()
	}
	s.prefMu.Unlock()
	if err != nil {
		return RegistrySnapshot{}, err
	}
	if wasEnabled && !cur.Enabled {
		if isBuiltin && desc.JobID != "" && s.sys != nil {
			s.sys.CancelJob(desc.JobID)
		}
		if scriptCancel != nil {
			scriptCancel()
		}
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
	var scriptCancels []context.CancelFunc
	if err == nil {
		s.mu.Lock()
		for _, sid := range s.scriptOrder {
			if prev.Items[sid].Enabled && !doc.Items[sid].Enabled {
				if ent := s.scripts[sid]; ent != nil && ent.Running && ent.Cancel != nil {
					scriptCancels = append(scriptCancels, ent.Cancel)
				}
			}
		}
		s.mu.Unlock()
	}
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
	for _, fn := range scriptCancels {
		fn()
	}
	return s.Snapshot(ctx), nil
}
