package cloudstrm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
)

const SettingLinkedDeleteConfig = "ToolLinkedDelete"

// LinkedPathMapping maps an Emby server media path prefix to the YoMuse container path prefix.
type LinkedPathMapping struct {
	EmbyPath  string `json:"emby_path"`
	LocalPath string `json:"local_path"`
}

// LocalLinkedDeleteConfig controls the local media library & downloader (QB+TR) track.
type LocalLinkedDeleteConfig struct {
	Enabled        bool                `json:"enabled"`
	DelSource      bool                `json:"del_source"`
	LinkDownloader bool                `json:"link_downloader"`
	RespectHR      bool                `json:"respect_hr"`
	AntiReorg      bool                `json:"anti_reorg"`
	Notify         bool                `json:"notify"`
	DelaySeconds   int64               `json:"delay_seconds"`
	PathMappings   []LinkedPathMapping `json:"path_mappings"`
	ExcludePaths   []string            `json:"exclude_paths"`
}

// CloudLinkedDeleteConfig controls the cloud STRM delayed recycle-bin track.
type CloudLinkedDeleteConfig struct {
	Enabled      bool  `json:"enabled"`
	DelaySeconds int64 `json:"delay_seconds"`
	Notify       bool  `json:"notify"`
}

// LinkedDeleteConfig holds both independent tracks for Emby linked deletion.
type LinkedDeleteConfig struct {
	Local LocalLinkedDeleteConfig `json:"local"`
	Cloud CloudLinkedDeleteConfig `json:"cloud"`
}

// LinkedTorrentCleaner abstracts downloader-side H&R protection check and QB+TR stop/remove ops.
type LinkedTorrentCleaner interface {
	ListConfiguredDownloaders(ctx context.Context) []downloader.DownloaderEndpoint
	InspectLinkedFileHRProtection(ctx context.Context, srcPath string) (bool, string)
	HandleLinkedFileDeleted(ctx context.Context, srcPath string, respectHR bool) downloader.LinkedTorrentActionResult
}

func defaultLinkedDeleteConfig(legacyDelay int64) LinkedDeleteConfig {
	cloudDelay := legacyDelay
	if cloudDelay < 0 {
		cloudDelay = 600
	}
	return LinkedDeleteConfig{
		Local: LocalLinkedDeleteConfig{
			Enabled:        true,
			DelSource:      false,
			LinkDownloader: true,
			RespectHR:      true,
			AntiReorg:      true,
			Notify:         true,
			DelaySeconds:   0,
			PathMappings:   []LinkedPathMapping{},
			ExcludePaths:   []string{},
		},
		Cloud: CloudLinkedDeleteConfig{
			Enabled:      true,
			DelaySeconds: cloudDelay,
			Notify:       true,
		},
	}
}

func normalizeLinkedDeleteConfig(cfg LinkedDeleteConfig) LinkedDeleteConfig {
	if cfg.Local.DelaySeconds < 0 {
		cfg.Local.DelaySeconds = 0
	}
	if cfg.Cloud.DelaySeconds < 0 {
		cfg.Cloud.DelaySeconds = 0
	}
	cleanMappings := make([]LinkedPathMapping, 0, len(cfg.Local.PathMappings))
	for _, m := range cfg.Local.PathMappings {
		ep := strings.TrimSpace(m.EmbyPath)
		lp := strings.TrimSpace(m.LocalPath)
		if ep != "" && lp != "" {
			cleanMappings = append(cleanMappings, LinkedPathMapping{EmbyPath: ep, LocalPath: lp})
		}
	}
	cfg.Local.PathMappings = cleanMappings

	cleanExcludes := make([]string, 0, len(cfg.Local.ExcludePaths))
	seen := map[string]bool{}
	for _, raw := range cfg.Local.ExcludePaths {
		p := strings.TrimSpace(raw)
		if p != "" && !seen[strings.ToLower(p)] {
			seen[strings.ToLower(p)] = true
			cleanExcludes = append(cleanExcludes, p)
		}
	}
	cfg.Local.ExcludePaths = cleanExcludes
	return cfg
}

// LoadLinkedDeleteConfig reads ToolLinkedDelete with seamless fallback to legacy LINKED_DELETE_DELAY_SECONDS.
func (s *Service) LoadLinkedDeleteConfig(ctx context.Context) LinkedDeleteConfig {
	legacyDelay := int64(600)
	hasLegacyDelay := false
	if s.store != nil {
		if raw, ok, _ := s.store.GetSetting(ctx, "LINKED_DELETE_DELAY_SECONDS"); ok && strings.TrimSpace(raw) != "" {
			if v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && v >= 0 {
				legacyDelay = v
				hasLegacyDelay = true
			}
		}
		if raw, ok, err := s.store.GetSetting(ctx, SettingLinkedDeleteConfig); err == nil && ok && strings.TrimSpace(raw) != "" {
			var saved LinkedDeleteConfig
			if json.Unmarshal([]byte(raw), &saved) == nil {
				return normalizeLinkedDeleteConfig(saved)
			}
		}
	}
	cfg := defaultLinkedDeleteConfig(legacyDelay)
	if hasLegacyDelay {
		cfg.Local.DelaySeconds = legacyDelay
		cfg.Cloud.DelaySeconds = legacyDelay
	}
	return normalizeLinkedDeleteConfig(cfg)
}

// SaveLinkedDeleteConfig persists dual-track linked-delete config and optionally updates WEBHOOK_SECRET.
func (s *Service) SaveLinkedDeleteConfig(ctx context.Context, cfg LinkedDeleteConfig, webhookSecret string) (LinkedDeleteConfig, error) {
	cfg = normalizeLinkedDeleteConfig(cfg)
	b, err := json.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	if err := s.store.SetSetting(ctx, SettingLinkedDeleteConfig, string(b)); err != nil {
		return cfg, err
	}
	_ = s.store.SetSetting(ctx, "LINKED_DELETE_DELAY_SECONDS", strconv.FormatInt(cfg.Cloud.DelaySeconds, 10))
	if strings.TrimSpace(webhookSecret) != "" {
		_ = s.store.SetSetting(ctx, "WEBHOOK_SECRET", strings.TrimSpace(webhookSecret))
	}
	return cfg, nil
}

func applyLinkedPathMappings(itemPath string, mappings []LinkedPathMapping) string {
	clean := strings.ReplaceAll(strings.TrimSpace(itemPath), "\\", "/")
	if clean == "" {
		return ""
	}
	for _, m := range mappings {
		from := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(m.EmbyPath), "\\", "/"), "/")
		to := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(m.LocalPath), "\\", "/"), "/")
		if from == "" || to == "" {
			continue
		}
		if strings.EqualFold(clean, from) {
			return to
		}
		if len(clean) > len(from) && strings.EqualFold(clean[:len(from)], from) && clean[len(from)] == '/' {
			return to + clean[len(from):]
		}
	}
	return clean
}

func isLinkedPathExcluded(itemPath string, excludes []string) bool {
	clean := strings.ToLower(strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(itemPath), "\\", "/"), "/"))
	if clean == "" {
		return false
	}
	for _, ex := range excludes {
		prefix := strings.ToLower(strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(ex), "\\", "/"), "/"))
		if prefix == "" {
			continue
		}
		if clean == prefix || strings.HasPrefix(clean, prefix+"/") {
			return true
		}
	}
	return false
}

func (s *Service) handleLinkedDeleteWorkbench(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg := s.LoadLinkedDeleteConfig(ctx)
	strmOn := s.isStrmEnabled(ctx)
	items, _ := s.store.ListLinkedDeletes(ctx, 100)

	var queue, history []store.LinkedDeleteItem
	var localDone, cloudPending, protectedCnt int
	for _, it := range items {
		isLocal := it.AccountID == "local" && it.RemoteID == "" && it.MediaID == ""
		if !strmOn && !isLocal {
			continue
		}
		if it.Status == "pending" {
			queue = append(queue, it)
			if !isLocal {
				cloudPending++
			}
		}
		history = append(history, it)
		if isLocal && (it.Status == "trashed" || it.Status == "protected") {
			localDone++
		}
		if it.Status == "protected" || strings.Contains(it.ErrorMsg, "H&R") {
			protectedCnt++
		}
	}
	if queue == nil {
		queue = []store.LinkedDeleteItem{}
	}
	if history == nil {
		history = []store.LinkedDeleteItem{}
	}

	type ruleBrief struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		OutputDir    string `json:"output_dir"`
		LinkedDelete bool   `json:"linked_delete"`
		Enabled      bool   `json:"enabled"`
	}
	rulesBrief := []ruleBrief{}
	enabledCloudRules := 0
	if strmOn {
		if rules, err := s.store.ListStrmRules(ctx); err == nil {
			for _, rl := range rules {
				rulesBrief = append(rulesBrief, ruleBrief{
					ID:           rl.ID,
					Name:         rl.Name,
					OutputDir:    rl.OutputDir,
					LinkedDelete: rl.LinkedDelete,
					Enabled:      rl.Enabled,
				})
				if rl.LinkedDelete && rl.Enabled {
					enabledCloudRules++
				}
			}
		}
	}

	secretConfigured := false
	if raw, ok, _ := s.store.GetSetting(ctx, "WEBHOOK_SECRET"); ok && strings.TrimSpace(raw) != "" {
		secretConfigured = true
	}

	s.mu.Lock()
	cleaner := s.torrentCleaner
	s.mu.Unlock()
	downloaders := []downloader.DownloaderEndpoint{}
	if cleaner != nil {
		downloaders = cleaner.ListConfiguredDownloaders(ctx)
	}

	httpx.OK(w, map[string]any{
		"config":                    cfg,
		"strm_enabled":              strmOn,
		"webhook_secret_configured": secretConfigured,
		"strm_rules":                rulesBrief,
		"queue":                     queue,
		"history":                   history,
		"downloaders":               downloaders,
		"stats": map[string]int{
			"local_cleaned":       localDone,
			"cloud_pending":       cloudPending,
			"protected_count":     protectedCnt,
			"cloud_rules_enabled": enabledCloudRules,
			"cloud_rules_total":   len(rulesBrief),
		},
	})
}

func (s *Service) handleSaveLinkedDeleteConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Config        LinkedDeleteConfig `json:"config"`
		WebhookSecret string             `json:"webhook_secret"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的联动删除配置 JSON")
		return
	}
	saved, err := s.SaveLinkedDeleteConfig(r.Context(), body.Config, body.WebhookSecret)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "Emby 联动删除配置已保存", map[string]any{"config": saved})
}

func (s *Service) handleDeleteLinkedDeleteRecord(w http.ResponseWriter, r *http.Request) {
	deleted, err := s.store.DeleteLinkedDelete(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": deleted})
}
