package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
)

// SandboxRemoveOptions configures optional behavior for ctx.qb.remove / ctx.tr.remove.
type SandboxRemoveOptions struct {
	DeleteFiles bool `json:"delete_files"`
	RespectHR   bool `json:"respect_hr"`
}

// SandboxRemoveResult summarizes one sandbox torrent removal call.
type SandboxRemoveResult struct {
	Deleted       []string `json:"deleted"`
	SkippedHR     []string `json:"skipped_hr"`
	SkippedExempt []string `json:"skipped_exempt"`
	NotFound      []string `json:"not_found"`
	DeleteFiles   bool     `json:"delete_files"`
	RespectHR     bool     `json:"respect_hr"`
	DryRun        bool     `json:"dry_run"`
}

// DownloaderClientSummary is a non-secret summary of a configured downloader for JS scripts.
type DownloaderClientSummary struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
	Default bool   `json:"default"`
}

// ListDownloaderClientSummaries returns non-secret summaries of all enabled QB/TR endpoints.
func (s *Service) ListDownloaderClientSummaries(ctx context.Context) []DownloaderClientSummary {
	eps := s.ListConfiguredDownloaders(ctx)
	out := make([]DownloaderClientSummary, 0, len(eps))
	for _, ep := range eps {
		out = append(out, DownloaderClientSummary{
			Name:    ep.Name,
			Type:    ep.Type,
			Enabled: true,
			Default: ep.Default,
		})
	}
	return out
}

func (s *Service) resolveDownloaderEndpoint(ctx context.Context, target string) (DownloaderEndpoint, error) {
	want := strings.TrimSpace(target)
	endpoints := s.ListConfiguredDownloaders(ctx)
	var chosen *DownloaderEndpoint
	for i := range endpoints {
		ep := &endpoints[i]
		if want == "" {
			if ep.Default || chosen == nil {
				chosen = ep
			}
			continue
		}
		if strings.EqualFold(ep.Name, want) || strings.EqualFold(ep.Type, want) {
			chosen = ep
			break
		}
	}
	if chosen == nil {
		return DownloaderEndpoint{}, fmt.Errorf("未找到匹配的已启用下载器 %q", want)
	}
	return *chosen, nil
}

type sandboxGuardPolicy struct {
	hrHashes       map[string]string
	hrTitles       map[string]bool
	hrTags         []string
	exemptTags     []string
	excludeDomains []string
	siteHRRules    []HRRule
}

func (s *Service) loadSandboxGuardPolicy(ctx context.Context) (sandboxGuardPolicy, error) {
	pol := s.LoadAutoCleanPolicy(ctx)
	hrHashes := map[string]string{}
	var hrTags []string
	var siteRules []HRRule

	if s.store != nil {
		// Fail-closed: surface store or JSON corruption when loading persisted H&R records.
		rawRecs, ok, err := s.store.GetSetting(ctx, settingKeyHRRecords)
		if err != nil {
			return sandboxGuardPolicy{}, fmt.Errorf("读取持久化 H&R 记录失败: %w", err)
		}
		if ok && strings.TrimSpace(rawRecs) != "" {
			var recs map[string]map[string]any
			if err := json.Unmarshal([]byte(rawRecs), &recs); err != nil {
				return sandboxGuardPolicy{}, fmt.Errorf("解析持久化 H&R 记录失败: %w", err)
			}
			for h := range recs {
				if lh := strings.ToLower(strings.TrimSpace(h)); lh != "" {
					hrHashes[lh] = "命中 QB 任务管家 H&R 持久化记录"
				}
			}
		}

		rawWL, ok, err := s.store.GetSetting(ctx, settingKeyWatchlist)
		if err != nil {
			return sandboxGuardPolicy{}, fmt.Errorf("读取 H&R 守护队列失败: %w", err)
		}
		if ok && strings.TrimSpace(rawWL) != "" {
			var wl ButlerWatchlist
			if err := json.Unmarshal([]byte(rawWL), &wl); err != nil {
				return sandboxGuardPolicy{}, fmt.Errorf("解析 H&R 守护队列失败: %w", err)
			}
			for _, it := range wl.Items {
				if it.StatusKey == "seeding" || it.StatusKey == "site_block" || it.StatusKey == "downloading" || it.StatusKey == "error" {
					if lh := strings.ToLower(strings.TrimSpace(it.Hash)); lh != "" {
						reason := strings.TrimSpace(it.Reason)
						if reason == "" {
							reason = "命中 H&R 守护队列（" + it.StatusLabel + "）"
						}
						hrHashes[lh] = reason
					}
				}
			}
		}

		// Verify sites table query succeeds and reuse exact columns when compiling DB site H&R rules.
		if s.store.DB() != nil {
			rows, qerr := s.store.DB().QueryContext(ctx, `SELECT name, hr_hours, min_ratio FROM sites WHERE hr_hours > 0 OR min_ratio > 0`)
			if qerr != nil {
				return sandboxGuardPolicy{}, fmt.Errorf("读取站点 H&R 规则失败: %w", qerr)
			}
			_ = rows.Close()
		}
	}

	dbSiteRules := s.loadSiteTableHRRules(ctx)
	hrCfg, _ := s.compileHRConfig(pol, dbSiteRules)
	siteRules = hrCfg.SiteRules

	hrTagSet := map[string]bool{}
	var mergedHRTags []string
	for _, t := range append(append(pol.HRTags, pol.HRTag), hrCfg.Tags...) {
		if lo := strings.ToLower(strings.TrimSpace(t)); lo != "" && !hrTagSet[lo] {
			hrTagSet[lo] = true
			mergedHRTags = append(mergedHRTags, lo)
		}
	}
	hrTags = mergedHRTags

	hrTitles := map[string]bool{}
	s.recordsMu.Lock()
	records := s.loadHRRecordsUnlocked(ctx)
	s.recordsMu.Unlock()
	for _, rec := range records {
		if !rec.ExplicitHR && rec.DetailStatus != "hr" && rec.DetailStatus != "error" && !rec.DetailVerifying {
			continue
		}
		if h := strings.ToLower(strings.TrimSpace(rec.Hash)); h != "" {
			hrHashes[h] = "持久化 H&R 记录"
		}
		if name := strings.ToLower(strings.TrimSpace(rec.Title)); name != "" {
			hrTitles[name] = true
		}
	}

	var exemptTags []string
	for _, t := range pol.ExcludeTags {
		if lo := strings.ToLower(strings.TrimSpace(t)); lo != "" {
			exemptTags = append(exemptTags, lo)
		}
	}

	var excludeDomains []string
	for _, d := range pol.ExcludeDomains {
		if lo := strings.ToLower(strings.TrimSpace(d)); lo != "" {
			excludeDomains = append(excludeDomains, lo)
		}
	}

	return sandboxGuardPolicy{
		hrHashes:       hrHashes,
		hrTitles:       hrTitles,
		hrTags:         hrTags,
		exemptTags:     exemptTags,
		excludeDomains: excludeDomains,
		siteHRRules:    siteRules,
	}, nil
}

func (g sandboxGuardPolicy) classify(hash, name string, tags, trackerHosts []string) (skipKind, reason string) {
	lh := strings.ToLower(strings.TrimSpace(hash))
	ln := strings.ToLower(strings.TrimSpace(name))
	if r, ok := g.hrHashes[lh]; ok {
		return "hr", r
	}
	if ln != "" && g.hrTitles[ln] {
		return "hr", "命中持久化 H&R 标题记录"
	}
	if hit := tagsContainAny(tags, g.hrTags); hit != "" {
		return "hr", "命中 H&R 标签 [" + hit + "]"
	}
	if hit := tagsContainAny(tags, g.exemptTags); hit != "" {
		return "exempt", "命中排除标签 [" + hit + "]"
	}
	for _, host := range trackerHosts {
		lo := strings.ToLower(strings.TrimSpace(host))
		if lo == "" {
			continue
		}
		for _, rule := range g.siteHRRules {
			if rule.Pattern != "" && (lo == rule.Pattern || strings.HasSuffix(lo, "."+rule.Pattern)) {
				return "hr", "命中站方 H&R 规则 " + rule.Pattern
			}
		}
		for _, dom := range g.excludeDomains {
			if lo == dom || strings.HasSuffix(lo, "."+dom) {
				return "exempt", "命中排除域名 " + dom
			}
		}
	}
	return "", ""
}

func trackerHostsFromURLs(urls []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		h := strings.ToLower(strings.TrimSpace(u.Hostname()))
		if h != "" && !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// SandboxCheckHRProtected lets scripts optionally query whether a torrent hash is under H&R / exempt protection.
func (s *Service) SandboxCheckHRProtected(ctx context.Context, downloaderTarget, hash string) (bool, string, error) {
	h := strings.ToLower(strings.TrimSpace(hash))
	if h == "" {
		return false, "", errors.New("种子 hash 不能为空")
	}
	guard, err := s.loadSandboxGuardPolicy(ctx)
	if err != nil {
		return false, "", err
	}
	if r, ok := guard.hrHashes[h]; ok {
		return true, r, nil
	}
	ep, err := s.resolveDownloaderEndpoint(ctx, downloaderTarget)
	if err != nil {
		return false, "", err
	}
	switch ep.Type {
	case "qbittorrent":
		qc := newQBEndpointClient(ep, s.client.Transport)
		if err := qc.login(ctx); err != nil {
			return false, "", err
		}
		torrents, err := qc.listTorrents(ctx)
		if err != nil {
			return false, "", err
		}
		for _, tr := range torrents {
			if strings.EqualFold(strings.TrimSpace(tr.Hash), h) {
				var turls []string
				if strings.TrimSpace(tr.Tracker) != "" {
					turls = append(turls, tr.Tracker)
				}
				// Always inspect full tracker list when tracker-based rules exist so secondary H&R trackers are not missed.
				if len(guard.siteHRRules) > 0 || len(guard.excludeDomains) > 0 {
					details, terr := qc.listTrackers(ctx, tr.Hash)
					if terr != nil {
						return false, "", fmt.Errorf("查询完整 Tracker 列表失败: %w", terr)
					}
					for _, d := range details {
						turls = append(turls, d.URL)
					}
				}
				kind, reason := guard.classify(tr.Hash, tr.Name, strings.Split(tr.Tags, ","), trackerHostsFromURLs(turls))
				return kind != "", reason, nil
			}
		}
		return false, "", nil
	case "transmission":
		tc := newTRClient(ep, s.client.Transport)
		torrents, err := tc.listTorrents(ctx, false)
		if err != nil {
			return false, "", err
		}
		for _, tr := range torrents {
			if strings.EqualFold(strings.TrimSpace(tr.HashString), h) {
				var turls []string
				for _, tk := range tr.Trackers {
					turls = append(turls, tk.Announce)
				}
				kind, reason := guard.classify(tr.HashString, tr.Name, tr.Labels, trackerHostsFromURLs(turls))
				return kind != "", reason, nil
			}
		}
		return false, "", nil
	default:
		return false, "", errors.New("不支持的下载器类型: " + ep.Type)
	}
}

// SandboxRemoveTorrents deletes torrents from QB or TR on behalf of a downloader.delete-authorized script.
// When opts.RespectHR is true, H&R/exempt torrents are inspected first and skipped (fail-closed on query error);
// when opts.RespectHR is false, the script's requested hashes are deleted directly.
func (s *Service) SandboxRemoveTorrents(ctx context.Context, downloaderTarget string, hashes []string, opts SandboxRemoveOptions, scriptID string) (SandboxRemoveResult, error) {
	res := SandboxRemoveResult{
		Deleted:       []string{},
		SkippedHR:     []string{},
		SkippedExempt: []string{},
		NotFound:      []string{},
		DeleteFiles:   opts.DeleteFiles,
		RespectHR:     opts.RespectHR,
	}
	clean := normalizeHashes(hashes)
	if len(clean) == 0 {
		return res, nil
	}
	ep, err := s.resolveDownloaderEndpoint(ctx, downloaderTarget)
	if err != nil {
		return res, err
	}

	var allowed []string
	switch ep.Type {
	case "qbittorrent":
		qc := newQBEndpointClient(ep, s.client.Transport)
		if err := qc.login(ctx); err != nil {
			return res, fmt.Errorf("qBittorrent 登录失败: %w", err)
		}
		if !opts.RespectHR {
			allowed = clean
		} else {
			guard, gerr := s.loadSandboxGuardPolicy(ctx)
			if gerr != nil {
				return res, fmt.Errorf("H&R 保护策略读取失败（respectHR 模式已拒绝删种）: %w", gerr)
			}
			torrents, err := qc.listTorrents(ctx)
			if err != nil {
				return res, fmt.Errorf("qBittorrent 任务查询失败（respectHR 模式已拦截删种）: %w", err)
			}
			byHash := make(map[string]Torrent, len(torrents))
			for _, t := range torrents {
				byHash[strings.ToLower(strings.TrimSpace(t.Hash))] = t
			}
			for _, h := range clean {
				tr, ok := byHash[strings.ToLower(h)]
				if !ok {
					res.NotFound = append(res.NotFound, h)
					continue
				}
				var trackerURLs []string
				if strings.TrimSpace(tr.Tracker) != "" {
					trackerURLs = append(trackerURLs, tr.Tracker)
				}
				// Always inspect complete tracker set when tracker-based H&R or exclude_domains rules are configured.
				if len(guard.siteHRRules) > 0 || len(guard.excludeDomains) > 0 {
					details, terr := qc.listTrackers(ctx, tr.Hash)
					if terr != nil {
						res.SkippedHR = append(res.SkippedHR, tr.Hash)
						continue
					}
					for _, d := range details {
						trackerURLs = append(trackerURLs, d.URL)
					}
				}
				kind, _ := guard.classify(tr.Hash, tr.Name, strings.Split(tr.Tags, ","), trackerHostsFromURLs(trackerURLs))
				switch kind {
				case "hr":
					res.SkippedHR = append(res.SkippedHR, tr.Hash)
				case "exempt":
					res.SkippedExempt = append(res.SkippedExempt, tr.Hash)
				default:
					allowed = append(allowed, tr.Hash)
				}
			}
		}
		if len(allowed) > 0 {
			if err := qc.deleteTorrents(ctx, allowed, opts.DeleteFiles); err != nil {
				return res, err
			}
			res.Deleted = append(res.Deleted, allowed...)
		}

	case "transmission":
		tc := newTRClient(ep, s.client.Transport)
		if !opts.RespectHR {
			allowed = clean
		} else {
			guard, gerr := s.loadSandboxGuardPolicy(ctx)
			if gerr != nil {
				return res, fmt.Errorf("H&R 保护策略读取失败（respectHR 模式已拒绝删种）: %w", gerr)
			}
			torrents, err := tc.listTorrents(ctx, false)
			if err != nil {
				return res, fmt.Errorf("Transmission 任务查询失败（respectHR 模式已拦截删种）: %w", err)
			}
			byHash := make(map[string]trTorrent, len(torrents))
			for _, t := range torrents {
				byHash[strings.ToLower(strings.TrimSpace(t.HashString))] = t
			}
			for _, h := range clean {
				tr, ok := byHash[strings.ToLower(h)]
				if !ok {
					res.NotFound = append(res.NotFound, h)
					continue
				}
				var trackerURLs []string
				for _, tk := range tr.Trackers {
					trackerURLs = append(trackerURLs, tk.Announce)
				}
				kind, _ := guard.classify(tr.HashString, tr.Name, tr.Labels, trackerHostsFromURLs(trackerURLs))
				switch kind {
				case "hr":
					res.SkippedHR = append(res.SkippedHR, tr.HashString)
				case "exempt":
					res.SkippedExempt = append(res.SkippedExempt, tr.HashString)
				default:
					allowed = append(allowed, tr.HashString)
				}
			}
		}
		if len(allowed) > 0 {
			if err := tc.removeTorrents(ctx, allowed, opts.DeleteFiles); err != nil {
				return res, err
			}
			res.Deleted = append(res.Deleted, allowed...)
		}

	default:
		return res, errors.New("不支持的下载器类型: " + ep.Type)
	}

	log.Printf("sandbox audit [%s]: remove downloader=%s (%s) delete_files=%v respect_hr=%v deleted=%d skipped_hr=%d skipped_exempt=%d not_found=%d",
		scriptID, ep.Name, ep.Type, opts.DeleteFiles, opts.RespectHR, len(res.Deleted), len(res.SkippedHR), len(res.SkippedExempt), len(res.NotFound))
	return res, nil
}
