package downloader

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// TrackerReplaceRule defines one orig -> new substring replacement pair.
type TrackerReplaceRule struct {
	Orig string `json:"orig"`
	New  string `json:"new"`
}

// TrackerReplaceRequest supports single pair, multi-line "orig|new" rules, downloader targeting (QB/TR/all), and dry-run preview.
type TrackerReplaceRequest struct {
	Downloader string `json:"downloader"` // "" or "all" | specific downloader name | "qbittorrent" | "transmission"
	OrigURL    string `json:"orig_url"`
	NewURL     string `json:"new_url"`
	RulesText  string `json:"rules_text"`
	DryRun     bool   `json:"dry_run"`
}

// TrackerReplaceItem records one matched tracker URL modification (or preview).
type TrackerReplaceItem struct {
	Downloader     string `json:"downloader"`
	DownloaderType string `json:"downloader_type"`
	Hash           string `json:"hash"`
	Name           string `json:"name"`
	OrigURL        string `json:"orig_url"`
	NewURL         string `json:"new_url"`
	Status         string `json:"status"` // "preview" | "updated" | "failed"
	Error          string `json:"error,omitempty"`
}

// TrackerReplaceReport summarizes a multi-downloader tracker replacement run.
type TrackerReplaceReport struct {
	Scanned     int                  `json:"scanned"`
	Matched     int                  `json:"matched"`
	Updated     int                  `json:"updated"`
	Failed      int                  `json:"failed"`
	DryRun      bool                 `json:"dry_run"`
	Downloaders []string             `json:"downloaders"`
	Errors      []string             `json:"errors,omitempty"`
	Items       []TrackerReplaceItem `json:"items"`
}

func parseTrackerReplaceRules(req TrackerReplaceRequest) ([]TrackerReplaceRule, error) {
	var rules []TrackerReplaceRule
	if strings.TrimSpace(req.RulesText) != "" {
		for idx, rawLine := range strings.Split(strings.ReplaceAll(req.RulesText, "\r\n", "\n"), "\n") {
			line := strings.TrimSpace(rawLine)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Split(line, "|")
			if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
				return nil, fmt.Errorf("第 %d 行规则格式错误，应为 原片段|新片段", idx+1)
			}
			rules = append(rules, TrackerReplaceRule{
				Orig: strings.TrimSpace(parts[0]),
				New:  strings.TrimSpace(parts[1]),
			})
		}
	}
	if len(rules) == 0 && strings.TrimSpace(req.OrigURL) != "" && strings.TrimSpace(req.NewURL) != "" {
		rules = append(rules, TrackerReplaceRule{
			Orig: strings.TrimSpace(req.OrigURL),
			New:  strings.TrimSpace(req.NewURL),
		})
	}
	if len(rules) == 0 {
		return nil, errors.New("请提供至少一条有效的 Tracker 替换规则（原片段与目标片段均不能为空）")
	}
	return rules, nil
}

func applyTrackerRules(rawURL string, rules []TrackerReplaceRule) (string, bool) {
	next := rawURL
	changed := false
	for _, r := range rules {
		if strings.Contains(next, r.Orig) {
			replaced := strings.ReplaceAll(next, r.Orig, r.New)
			if replaced != next {
				next = replaced
				changed = true
			}
		}
	}
	return next, changed
}

func maskTrackerPasskey(raw string) string {
	// Mask passkey / authkey query values for safe UI preview without exposing secrets.
	low := strings.ToLower(raw)
	for _, key := range []string{"passkey=", "authkey=", "token=", "key="} {
		idx := strings.Index(low, key)
		if idx < 0 {
			continue
		}
		start := idx + len(key)
		end := strings.IndexByte(raw[start:], '&')
		if end < 0 {
			raw = raw[:start] + "***"
		} else {
			raw = raw[:start] + "***" + raw[start+end:]
		}
		low = strings.ToLower(raw)
	}
	return raw
}

// ReplaceTracker keeps backward compatibility for single-pair replacement across all enabled QB + TR downloaders.
func (s *Service) ReplaceTracker(ctx context.Context, origSubstring, newSubstring string) (int, error) {
	rep, err := s.ReplaceTrackersDetailed(ctx, TrackerReplaceRequest{
		OrigURL: origSubstring,
		NewURL:  newSubstring,
	})
	if err != nil {
		return 0, err
	}
	return rep.Updated, nil
}

// ReplaceTrackersDetailed scans all matching enabled qBittorrent and Transmission instances,
// inspecting full tracker lists (including paused/offline/multi-tracker torrents) and applying replacements.
func (s *Service) ReplaceTrackersDetailed(ctx context.Context, req TrackerReplaceRequest) (TrackerReplaceReport, error) {
	rules, err := parseTrackerReplaceRules(req)
	if err != nil {
		return TrackerReplaceReport{}, err
	}
	endpoints := s.ListConfiguredDownloaders(ctx)
	target := strings.TrimSpace(req.Downloader)
	var selected []DownloaderEndpoint
	for _, ep := range endpoints {
		if target == "" || strings.EqualFold(target, "all") ||
			strings.EqualFold(ep.Name, target) || strings.EqualFold(ep.Type, target) {
			selected = append(selected, ep)
		}
	}
	if len(selected) == 0 {
		return TrackerReplaceReport{}, errors.New("未找到已启用的匹配下载器（请在设定中配置 qBittorrent 或 Transmission）")
	}

	rep := TrackerReplaceReport{
		DryRun:      req.DryRun,
		Downloaders: make([]string, 0, len(selected)),
		Items:       []TrackerReplaceItem{},
	}

	for _, ep := range selected {
		rep.Downloaders = append(rep.Downloaders, ep.Name)
		switch ep.Type {
		case "qbittorrent":
			s.replaceTrackersOnQB(ctx, ep, rules, req.DryRun, &rep)
		case "transmission":
			s.replaceTrackersOnTR(ctx, ep, rules, req.DryRun, &rep)
		}
	}
	return rep, nil
}

func (s *Service) replaceTrackersOnQB(ctx context.Context, ep DownloaderEndpoint, rules []TrackerReplaceRule, dryRun bool, rep *TrackerReplaceReport) {
	qc := newQBEndpointClient(ep, s.client.Transport)
	if err := qc.login(ctx); err != nil {
		rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", ep.Name, err))
		return
	}
	torrents, err := qc.listTorrents(ctx)
	if err != nil {
		rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", ep.Name, err))
		return
	}
	rep.Scanned += len(torrents)
	for _, tr := range torrents {
		if ctx.Err() != nil {
			return
		}
		// Query full /torrents/trackers so paused, stopped, offline, and multi-tracker torrents are all covered.
		trackers, terr := qc.listTrackers(ctx, tr.Hash)
		if terr != nil {
			if strings.TrimSpace(tr.Tracker) != "" {
				trackers = []TrackerDetail{{URL: strings.TrimSpace(tr.Tracker)}}
			} else {
				continue
			}
		}
		seenOrig := map[string]bool{}
		for _, tk := range trackers {
			orig := strings.TrimSpace(tk.URL)
			if orig == "" || seenOrig[orig] {
				continue
			}
			seenOrig[orig] = true
			next, changed := applyTrackerRules(orig, rules)
			if !changed {
				continue
			}
			rep.Matched++
			item := TrackerReplaceItem{
				Downloader:     ep.Name,
				DownloaderType: "qbittorrent",
				Hash:           tr.Hash,
				Name:           tr.Name,
				OrigURL:        maskTrackerPasskey(orig),
				NewURL:         maskTrackerPasskey(next),
			}
			if dryRun {
				item.Status = "preview"
			} else if eerr := qc.editTracker(ctx, tr.Hash, orig, next); eerr != nil {
				item.Status = "failed"
				item.Error = eerr.Error()
				rep.Failed++
			} else {
				item.Status = "updated"
				rep.Updated++
			}
			if len(rep.Items) < 200 {
				rep.Items = append(rep.Items, item)
			}
		}
	}
}

func (s *Service) replaceTrackersOnTR(ctx context.Context, ep DownloaderEndpoint, rules []TrackerReplaceRule, dryRun bool, rep *TrackerReplaceReport) {
	tc := newTRClient(ep, s.client.Transport)
	rpcVer := tc.sessionRPCVersion(ctx)
	torrents, err := tc.listTorrents(ctx, false)
	if err != nil {
		rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", ep.Name, err))
		return
	}
	rep.Scanned += len(torrents)
	for _, tr := range torrents {
		if ctx.Err() != nil {
			return
		}
		type matchedChange struct {
			trackerID int
			orig      string
			next      string
		}
		var changes []matchedChange
		// Build updated tier-grouped trackerList for Transmission RPC >= 17 (4.0+).
		tierOrder := []int{}
		tierMap := map[int][]string{}
		for _, tk := range tr.Trackers {
			orig := strings.TrimSpace(tk.Announce)
			if orig == "" {
				continue
			}
			finalURL := orig
			if next, changed := applyTrackerRules(orig, rules); changed {
				finalURL = next
				changes = append(changes, matchedChange{trackerID: tk.ID, orig: orig, next: next})
			}
			if _, seen := tierMap[tk.Tier]; !seen {
				tierOrder = append(tierOrder, tk.Tier)
			}
			tierMap[tk.Tier] = append(tierMap[tk.Tier], finalURL)
		}
		if len(changes) == 0 {
			continue
		}
		rep.Matched += len(changes)

		if dryRun {
			for _, ch := range changes {
				if len(rep.Items) < 200 {
					rep.Items = append(rep.Items, TrackerReplaceItem{
						Downloader: ep.Name, DownloaderType: "transmission",
						Hash: tr.HashString, Name: tr.Name,
						OrigURL: maskTrackerPasskey(ch.orig), NewURL: maskTrackerPasskey(ch.next),
						Status: "preview",
					})
				}
			}
			continue
		}

		if rpcVer >= 17 {
			tierBlocks := make([]string, 0, len(tierOrder))
			for _, tier := range tierOrder {
				tierBlocks = append(tierBlocks, strings.Join(tierMap[tier], "\n"))
			}
			fullList := strings.Join(tierBlocks, "\n\n")
			eerr := tc.setTrackerList(ctx, tr.ID, fullList)
			for _, ch := range changes {
				item := TrackerReplaceItem{
					Downloader: ep.Name, DownloaderType: "transmission",
					Hash: tr.HashString, Name: tr.Name,
					OrigURL: maskTrackerPasskey(ch.orig), NewURL: maskTrackerPasskey(ch.next),
				}
				if eerr != nil {
					item.Status = "failed"
					item.Error = eerr.Error()
					rep.Failed++
				} else {
					item.Status = "updated"
					rep.Updated++
				}
				if len(rep.Items) < 200 {
					rep.Items = append(rep.Items, item)
				}
			}
			continue
		}

		// Transmission RPC < 17 fallback using [[trackerID, newURL]] pairs.
		for _, ch := range changes {
			item := TrackerReplaceItem{
				Downloader: ep.Name, DownloaderType: "transmission",
				Hash: tr.HashString, Name: tr.Name,
				OrigURL: maskTrackerPasskey(ch.orig), NewURL: maskTrackerPasskey(ch.next),
			}
			if eerr := tc.replaceTracker(ctx, tr.ID, ch.trackerID, ch.next); eerr != nil {
				item.Status = "failed"
				item.Error = eerr.Error()
				rep.Failed++
			} else {
				item.Status = "updated"
				rep.Updated++
			}
			if len(rep.Items) < 200 {
				rep.Items = append(rep.Items, item)
			}
		}
	}
}
