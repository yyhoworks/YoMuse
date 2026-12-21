package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	maxScriptFileBytes        = 256 << 10 // 256 KiB
	settingPrefixScriptConfig = "ToolScriptConfig:"
	settingPrefixScriptKV     = "ToolScriptKV:"
)

type scriptEntry struct {
	ID         string
	Path       string
	ModTimeNS  int64
	Size       int64
	Code       string
	Descriptor ToolDescriptor
	TimeoutSec int
	Schedule   cron.Schedule
	LoadError  string

	Deleted    bool
	Running    bool
	ExecToken  uint64
	Cancel     context.CancelFunc
	NextRun    time.Time
	LastRun    time.Time
	LastErr    string
	LastResult *ScriptRunResult
}

// ScriptDetailPayload is returned by GET /api/v1/toolbox/scripts/{id}.
type ScriptDetailPayload struct {
	ID                   string         `json:"id"`
	Code                 string         `json:"code"`
	Descriptor           ToolDescriptor `json:"descriptor"`
	LoadError            string         `json:"load_error,omitempty"`
	Config               map[string]any `json:"config"`
	ConfiguredSecretKeys []string       `json:"configured_secret_keys"`
	WebhookToken         string         `json:"webhook_token,omitempty"`
}

// ToolsDir returns the on-disk directory where single-file .js script tools live (<dataDir>/tools).
func (s *Service) ToolsDir() string {
	if s == nil || s.store == nil || strings.TrimSpace(s.store.DataDir()) == "" {
		return ""
	}
	return filepath.Join(s.store.DataDir(), "tools")
}

// SetScriptDeps wires the whitelisted host capabilities exposed to sandboxed JS tools.
func (s *Service) SetScriptDeps(deps ScriptDeps) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scriptDeps = deps
}

// SetBaseContext binds the service-lifetime context used to cancel all executions on shutdown.
func (s *Service) SetBaseContext(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.svcCtx = ctx
}

// readRegularBoundedFile reads a verified regular file inside dir up to maxScriptFileBytes.
// Symlinks, FIFOs, directories, and oversized files are rejected without unbounded allocation.
func readRegularBoundedFile(path string, expectedInfo os.FileInfo) (string, error) {
	if !expectedInfo.Mode().IsRegular() {
		return "", fmt.Errorf("拒绝加载非普通文件")
	}
	if expectedInfo.Size() > maxScriptFileBytes {
		return "", fmt.Errorf("脚本大小超过 256KB 上限")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	openedInfo, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !openedInfo.Mode().IsRegular() || !os.SameFile(expectedInfo, openedInfo) {
		return "", fmt.Errorf("拒绝加载符号链接或已变更目标文件")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxScriptFileBytes+1))
	if err != nil {
		return "", err
	}
	if len(raw) > maxScriptFileBytes {
		return "", fmt.Errorf("脚本大小超过 256KB 上限")
	}
	return string(raw), nil
}

// ReloadScripts serializes disk scans via fileMu so stale reloads can never overwrite newer saves/deletes.
func (s *Service) ReloadScripts() {
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	s.reloadScriptsLocked()
}

func (s *Service) reloadScriptsLocked() {
	dir := s.ToolsDir()
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			s.mu.Lock()
			for id, cur := range s.scripts {
				cur.Deleted = true
				if cur.Cancel != nil {
					cur.Cancel()
				}
				delete(s.scripts, id)
			}
			s.scriptOrder = nil
			s.mu.Unlock()
		}
		return
	}

	type diskFile struct {
		id      string
		path    string
		modTime int64
		size    int64
		info    os.FileInfo
	}
	var found []diskFile
	seen := map[string]bool{}
	for _, de := range entries {
		name := de.Name()
		// Accept strictly lowercase .js to prevent case-variant duplicates on Linux.
		if !strings.HasSuffix(name, ".js") {
			continue
		}
		id := strings.TrimSuffix(name, ".js")
		if err := validateScriptID(id); err != nil {
			continue
		}
		s.mu.RLock()
		_, collidesBuiltin := s.byID[id]
		s.mu.RUnlock()
		if collidesBuiltin || seen[id] {
			continue
		}
		fullPath := filepath.Join(dir, name)
		linfo, lerr := os.Lstat(fullPath)
		if lerr != nil || !linfo.Mode().IsRegular() {
			continue
		}
		seen[id] = true
		found = append(found, diskFile{
			id:      id,
			path:    fullPath,
			modTime: linfo.ModTime().UnixNano(),
			size:    linfo.Size(),
			info:    linfo,
		})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].id < found[j].id })

	type cachedSig struct {
		modTime int64
		size    int64
	}
	s.mu.RLock()
	sigs := make(map[string]cachedSig, len(s.scripts))
	for id, cur := range s.scripts {
		sigs[id] = cachedSig{modTime: cur.ModTimeNS, size: cur.Size}
	}
	s.mu.RUnlock()

	type parsedDiskItem struct {
		df      diskFile
		changed bool
		code    string
		parsed  parsedScriptMeta
		loadErr string
	}
	items := make([]parsedDiskItem, 0, len(found))
	for _, df := range found {
		sig, exists := sigs[df.id]
		if exists && sig.modTime == df.modTime && sig.size == df.size {
			items = append(items, parsedDiskItem{df: df, changed: false})
			continue
		}
		code, rerr := readRegularBoundedFile(df.path, df.info)
		if rerr != nil {
			items = append(items, parsedDiskItem{df: df, changed: true, loadErr: rerr.Error()})
			continue
		}
		parsed, perr := parseScriptMetadata(df.id, code)
		item := parsedDiskItem{df: df, changed: true, code: code, parsed: parsed}
		if perr != nil {
			item.loadErr = perr.Error()
		}
		items = append(items, item)
	}

	now := time.Now()
	s.mu.Lock()
	for id, cur := range s.scripts {
		if !seen[id] {
			cur.Deleted = true
			if cur.Cancel != nil {
				cur.Cancel()
			}
			delete(s.scripts, id)
		}
	}
	nextOrder := make([]string, 0, len(items))
	for _, it := range items {
		nextOrder = append(nextOrder, it.df.id)
		if !it.changed {
			continue
		}
		cur, exists := s.scripts[it.df.id]
		if !exists {
			cur = &scriptEntry{ID: it.df.id, Path: it.df.path}
			s.scripts[it.df.id] = cur
		}
		cur.Path = it.df.path
		cur.ModTimeNS = it.df.modTime
		cur.Size = it.df.size
		cur.Code = it.code
		if it.loadErr != "" {
			cur.LoadError = it.loadErr
			cur.Schedule = nil
			cur.NextRun = time.Time{}
			cur.Descriptor = ToolDescriptor{
				ID:           it.df.id,
				Origin:       OriginScript,
				Name:         it.df.id,
				Meta:         "脚本加载异常 · /data/tools",
				Description:  it.loadErr,
				Icon:         "mdi-alert-circle-outline",
				Tone:         "rose",
				ScheduleText: "语法错误",
				HasSchedule:  false,
				ConfigMode:   ConfigModeNone,
			}
		} else {
			cur.LoadError = ""
			cur.Descriptor = it.parsed.Descriptor
			cur.TimeoutSec = it.parsed.TimeoutSec
			cur.Schedule = it.parsed.Schedule
			if cur.Schedule != nil {
				cur.NextRun = cur.Schedule.Next(now)
			} else {
				cur.NextRun = time.Time{}
			}
		}
	}
	s.scriptOrder = nextOrder
	s.mu.Unlock()
}

// SaveScript validates a JS tool script in a 2s sandbox and writes it atomically via an exclusive
// unique temp file to <dataDir>/tools/<id>.js. When overwrite is false, existing IDs are rejected.
func (s *Service) SaveScript(ctx context.Context, rawID, code string, overwrite bool) (ToolDescriptor, RegistrySnapshot, error) {
	parsed, err := parseScriptMetadata(strings.TrimSpace(rawID), code)
	if err != nil {
		return ToolDescriptor{}, RegistrySnapshot{}, err
	}
	id := parsed.Descriptor.ID

	s.mu.RLock()
	_, isBuiltin := s.byID[id]
	s.mu.RUnlock()
	if isBuiltin {
		return ToolDescriptor{}, RegistrySnapshot{}, fmt.Errorf("脚本 ID %q 与内置工具冲突，请更换名称", id)
	}

	dir := s.ToolsDir()
	if dir == "" {
		return ToolDescriptor{}, RegistrySnapshot{}, errors.New("未配置数据目录，无法保存脚本")
	}

	s.fileMu.Lock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.fileMu.Unlock()
		return ToolDescriptor{}, RegistrySnapshot{}, fmt.Errorf("创建脚本目录失败: %w", err)
	}
	targetPath := filepath.Join(dir, id+".js")
	if !overwrite {
		if _, statErr := os.Lstat(targetPath); statErr == nil {
			s.fileMu.Unlock()
			return ToolDescriptor{}, RegistrySnapshot{}, fmt.Errorf("脚本 ID %q 已存在，请更换名称或从工具箱卡片点击「代码」编辑", id)
		}
	}

	tmpFile, err := os.CreateTemp(dir, "."+id+".*.tmp")
	if err != nil {
		s.fileMu.Unlock()
		return ToolDescriptor{}, RegistrySnapshot{}, fmt.Errorf("创建临时脚本文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.WriteString(code); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		s.fileMu.Unlock()
		return ToolDescriptor{}, RegistrySnapshot{}, fmt.Errorf("写入脚本临时文件失败: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		s.fileMu.Unlock()
		return ToolDescriptor{}, RegistrySnapshot{}, fmt.Errorf("关闭脚本临时文件失败: %w", err)
	}
	_ = os.Chmod(tmpPath, 0o644)
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		s.fileMu.Unlock()
		return ToolDescriptor{}, RegistrySnapshot{}, fmt.Errorf("保存脚本文件失败: %w", err)
	}

	s.mu.Lock()
	if cur, ok := s.scripts[id]; ok {
		cur.ModTimeNS = 0
		cur.Size = -1
	}
	s.mu.Unlock()
	s.reloadScriptsLocked()
	s.fileMu.Unlock()

	if parsed.Descriptor.Webhook {
		_ = s.ensureWebhookToken(ctx, id)
	}
	return parsed.Descriptor, s.Snapshot(ctx), nil
}

// GetScript returns source code, schema, and redacted config for one loaded script tool.
func (s *Service) GetScript(ctx context.Context, id string) (ScriptDetailPayload, error) {
	id = strings.TrimSpace(id)
	if err := validateScriptID(id); err != nil {
		return ScriptDetailPayload{}, err
	}
	s.ReloadScripts()

	s.mu.RLock()
	ent, ok := s.scripts[id]
	if !ok {
		s.mu.RUnlock()
		return ScriptDetailPayload{}, fmt.Errorf("未找到脚本工具 %s", id)
	}
	desc := ent.Descriptor
	code := ent.Code
	loadErr := ent.LoadError
	s.mu.RUnlock()

	rawCfg := s.loadScriptConfigRaw(ctx, id)
	redacted, configuredSecrets := buildRedactedConfig(desc.Schema, rawCfg)
	whToken := ""
	if desc.Webhook {
		whToken = s.ensureWebhookToken(ctx, id)
	}
	return ScriptDetailPayload{
		ID:                   id,
		Code:                 code,
		Descriptor:           desc,
		LoadError:            loadErr,
		Config:               redacted,
		ConfiguredSecretKeys: configuredSecrets,
		WebhookToken:         whToken,
	}, nil
}

// SaveScriptConfig persists user-edited Schema config while preserving blank password secrets.
func (s *Service) SaveScriptConfig(ctx context.Context, id string, incoming map[string]any) (ScriptDetailPayload, error) {
	id = strings.TrimSpace(id)
	if err := validateScriptID(id); err != nil {
		return ScriptDetailPayload{}, err
	}
	s.ReloadScripts()

	s.mu.RLock()
	ent, ok := s.scripts[id]
	if !ok {
		s.mu.RUnlock()
		return ScriptDetailPayload{}, fmt.Errorf("未找到脚本工具 %s", id)
	}
	schema := append([]FieldSchema(nil), ent.Descriptor.Schema...)
	s.mu.RUnlock()

	s.prefMu.Lock()
	existing := s.loadScriptConfigRaw(ctx, id)
	merged := make(map[string]any, len(schema))
	for _, f := range schema {
		val, provided := incoming[f.Key]
		if f.Type == "password" {
			strVal := ""
			if provided && val != nil {
				strVal = strings.TrimSpace(fmt.Sprint(val))
			}
			if strVal == "" {
				if prev, ok := existing[f.Key]; ok {
					merged[f.Key] = prev
				} else {
					merged[f.Key] = ""
				}
			} else {
				merged[f.Key] = strVal
			}
			continue
		}
		if provided {
			merged[f.Key] = val
		} else if prev, ok := existing[f.Key]; ok {
			merged[f.Key] = prev
		} else if f.Default != nil {
			merged[f.Key] = f.Default
		}
	}
	b, err := json.Marshal(merged)
	if err == nil {
		err = s.store.SetSetting(ctx, settingPrefixScriptConfig+id, string(b))
	}
	s.prefMu.Unlock()
	if err != nil {
		return ScriptDetailPayload{}, err
	}
	return s.GetScript(ctx, id)
}

// DeleteScript stops any running execution, deletes <id>.js, and cleans persisted config/KV/preferences.
// Lock order: fileMu -> prefMu -> mu.
func (s *Service) DeleteScript(ctx context.Context, id string) (RegistrySnapshot, error) {
	id = strings.TrimSpace(id)
	if err := validateScriptID(id); err != nil {
		return RegistrySnapshot{}, err
	}

	s.fileMu.Lock()
	var target string
	var cancel context.CancelFunc
	s.mu.Lock()
	if cur, ok := s.scripts[id]; ok {
		cur.Deleted = true
		target = cur.Path
		if cur.Running && cur.Cancel != nil {
			cancel = cur.Cancel
		}
		delete(s.scripts, id)
		filtered := s.scriptOrder[:0]
		for _, sid := range s.scriptOrder {
			if sid != id {
				filtered = append(filtered, sid)
			}
		}
		s.scriptOrder = filtered
	}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}

	if target == "" && s.ToolsDir() != "" {
		target = filepath.Join(s.ToolsDir(), id+".js")
	}
	if target != "" {
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			s.fileMu.Unlock()
			return RegistrySnapshot{}, fmt.Errorf("删除脚本文件失败: %w", err)
		}
	}
	if s.store != nil {
		_ = s.store.DeleteSetting(ctx, settingPrefixScriptConfig+id)
		_ = s.store.DeleteSetting(ctx, settingPrefixScriptKV+id)
		_ = s.store.DeleteSetting(ctx, settingPrefixScriptWebhookToken+id)
	}

	s.prefMu.Lock()
	doc := s.LoadPreferences(ctx)
	delete(doc.Items, id)
	_ = s.savePreferences(ctx, doc)
	s.prefMu.Unlock()
	s.fileMu.Unlock()

	return s.Snapshot(ctx), nil
}
