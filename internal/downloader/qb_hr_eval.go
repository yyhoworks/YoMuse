package downloader

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type singleRuleEval struct {
	passed      bool
	passedBy    string
	requiredSec float64
	remSec      float64
	targetRatio *float64
	reason      string
}

func evaluateSingleRule(rule HRRule, seedingSec int64, ratio *float64, bufferHours float64, ratioMinSeedSec int) singleRuleEval {
	reqSec := math.Max(0, (rule.MinSeedHours+math.Max(0, bufferHours))*3600.0)
	seedF := float64(seedingSec)
	timePassed := seedF >= reqSec
	remSec := math.Max(0, reqSec-seedF)
	var targetRatio *float64
	if rule.TargetRatio != nil && *rule.TargetRatio > 0 {
		v := *rule.TargetRatio
		targetRatio = &v
	}
	ratioReached := targetRatio != nil && ratio != nil && *ratio >= *targetRatio
	ratioAnnounceSafe := seedingSec >= int64(ratioMinSeedSec)
	ruleLabel := rule.Label(bufferHours)

	if targetRatio == nil || rule.Mode == "time" {
		if timePassed {
			return singleRuleEval{true, "seeding_time", reqSec, 0, nil, fmt.Sprintf("已做种 %s，满足 %s", FormatDuration(&seedF), ruleLabel)}
		}
		return singleRuleEval{false, "", reqSec, remSec, nil, fmt.Sprintf("H&R 保护中：已做种 %s / 需 %s（剩余 %s）", FormatDuration(&seedF), FormatDuration(&reqSec), FormatDuration(&remSec))}
	}

	if rule.Mode == "and" {
		if timePassed && ratioReached {
			return singleRuleEval{true, "seeding_time+ratio", reqSec, 0, targetRatio, fmt.Sprintf("已做种 %s 且分享率 %.2f≥%g，满足 %s", FormatDuration(&seedF), *ratio, *targetRatio, ruleLabel)}
		}
		var missing []string
		if !timePassed {
			missing = append(missing, fmt.Sprintf("剩余做种 %s", FormatDuration(&remSec)))
		}
		if !ratioReached {
			rt := "未知"
			if ratio != nil {
				rt = fmt.Sprintf("%.2f", *ratio)
			}
			missing = append(missing, fmt.Sprintf("分享率 %s/%g", rt, *targetRatio))
		}
		return singleRuleEval{false, "", reqSec, remSec, targetRatio, fmt.Sprintf("H&R 保护中（%s）：%s", rule.Pattern, strings.Join(missing, "，"))}
	}

	// mode == "or"
	if timePassed {
		return singleRuleEval{true, "seeding_time", reqSec, 0, targetRatio, fmt.Sprintf("已做种 %s，满足 %s", FormatDuration(&seedF), ruleLabel)}
	}
	if ratioReached && ratioAnnounceSafe {
		return singleRuleEval{true, "ratio", reqSec, 0, targetRatio, fmt.Sprintf("分享率 %.2f≥%g 且已做种 %s，满足 %s", *ratio, *targetRatio, FormatDuration(&seedF), ruleLabel)}
	}
	if ratioReached && !ratioAnnounceSafe {
		waitSec := math.Max(0, float64(ratioMinSeedSec)-seedF)
		minF := float64(ratioMinSeedSec)
		return singleRuleEval{false, "", reqSec, waitSec, targetRatio, fmt.Sprintf("分享率已达 %.2f≥%g，等待做种满 %s 确认 Tracker 汇报（剩 %s）", *ratio, *targetRatio, FormatDuration(&minF), FormatDuration(&waitSec))}
	}
	rt := "未知"
	if ratio != nil {
		rt = fmt.Sprintf("%.2f", *ratio)
	}
	return singleRuleEval{false, "", reqSec, remSec, targetRatio, fmt.Sprintf("H&R 保护中（%s）：剩余做种 %s，分享率 %s/%g", rule.Pattern, FormatDuration(&remSec), rt, *targetRatio)}
}

// HREvalInput bundles all fail-closed signals for EvaluateHRStatus.
type HREvalInput struct {
	Torrent           Torrent
	Tags              map[string]bool
	TagsKnown         bool
	TrackerURLs       []string
	TrackerHosts      []string
	TrackerKnown      bool
	TrackerRPCFailed  bool
	HRRecord          *HRRecord
	Config            HRConfig
	DelaySeconds      int
	ResolvedSiteNames []string
	SiteLookupFailed  bool
}

// EvaluateHRStatus performs strict fail-closed H&R identification and maturity evaluation.
func EvaluateHRStatus(in HREvalInput) HRDecision {
	recordSiteName := ""
	siteDomain := ""
	if in.HRRecord != nil {
		recordSiteName = strings.TrimSpace(in.HRRecord.SiteName)
		siteDomain = strings.ToLower(strings.TrimSpace(in.HRRecord.SiteDomain))
	}

	var siteNames []string
	seenSN := map[string]bool{}
	for _, n := range append([]string{recordSiteName}, in.ResolvedSiteNames...) {
		if c := strings.TrimSpace(n); c != "" && !seenSN[strings.ToLower(c)] {
			seenSN[strings.ToLower(c)] = true
			siteNames = append(siteNames, c)
		}
	}

	siteDisplay := "未知站点"
	if len(siteNames) > 0 {
		siteDisplay = siteNames[0]
	} else if len(in.TrackerHosts) > 0 {
		siteDisplay = in.TrackerHosts[0]
	} else if siteDomain != "" {
		siteDisplay = siteDomain
	}

	var seedingSec *int64
	if !in.Torrent.SeedingTimeMissing && in.Torrent.SeedingTime >= 0 {
		v := in.Torrent.SeedingTime
		seedingSec = &v
	}
	var ratio *float64
	if !in.Torrent.RatioMissing && !math.IsNaN(in.Torrent.Ratio) && !math.IsInf(in.Torrent.Ratio, 0) && in.Torrent.Ratio >= 0 {
		v := in.Torrent.Ratio
		ratio = &v
	}

	// 0. Unscoped invalid site rule -> global fail-closed protection.
	if in.Config.HasUnscopedInvalidRules {
		return HRDecision{
			IsHR: true, AllowDelete: false, Status: "blocked_invalid_rule",
			Sources: []string{"规则配置异常"}, RuleLabel: "存在无法解析的规则行",
			SeedingSeconds: seedingSec, Ratio: ratio, SiteDisplay: siteDisplay,
			Reason: "站点 H&R 规则存在无法确定站点的格式错误，已全局暂停自动删除直至修正",
		}
	}

	// 1. Merge three H&R identification signals (always active regardless of hr_enabled).
	var sources []string
	if in.HRRecord != nil {
		switch {
		case in.HRRecord.DetailStatus == "hr":
			sources = append(sources, "详情页核验")
		case in.HRRecord.DetailVerifying:
			sources = append(sources, "详情页核验中")
		case in.HRRecord.DetailStatus == "error":
			sources = append(sources, "详情页核验异常")
		default:
			sources = append(sources, "推种识别")
		}
	}
	hrLower := in.Config.TagsLower()
	if in.TagsKnown && hasAnyTag(in.Tags, hrLower) {
		sources = append(sources, "HR标签")
	}

	var matchedInvalid []string
	for _, pat := range in.Config.InvalidPatterns {
		if PatternMatchesTorrent(pat, in.TrackerHosts, in.TrackerURLs, siteNames, siteDomain) {
			matchedInvalid = append(matchedInvalid, pat)
		}
	}
	var matchedRules []HRRule
	for _, rule := range in.Config.SiteRules {
		if PatternMatchesTorrent(rule.Pattern, in.TrackerHosts, in.TrackerURLs, siteNames, siteDomain) {
			matchedRules = append(matchedRules, rule)
		}
	}
	if len(matchedInvalid) > 0 {
		sources = append(sources, "站点规则(异常)")
	} else if len(matchedRules) > 0 {
		sources = append(sources, "站点规则")
	}

	// 2. Missing qB tags field while HR tags are configured -> fail-closed.
	if !in.TagsKnown && len(hrLower) > 0 {
		src := sources
		if len(src) == 0 {
			src = []string{"标签未知"}
		}
		return HRDecision{
			IsHR: true, AllowDelete: false, Status: "blocked_unknown_tags",
			Sources: src, SeedingSeconds: seedingSec, Ratio: ratio, SiteDisplay: siteDisplay,
			Reason: "qB 未返回有效 tags 字段，无法确认是否带 H&R 标签，保守跳过",
		}
	}

	// 3. Site rules exist but tracker is unknown or RPC failed -> fail-closed.
	if in.Config.HasSiteConstraints() && (!in.TrackerKnown || in.TrackerRPCFailed) {
		reason := "无法解析有效 Tracker 域名，存在站点 H&R 规则，保守跳过"
		if in.TrackerRPCFailed {
			reason = "获取任务完整 Tracker 列表失败，存在站点 H&R 规则，保守跳过"
		}
		src := sources
		if len(src) == 0 {
			src = []string{"Tracker未知"}
		}
		return HRDecision{
			IsHR: true, AllowDelete: false, Status: "blocked_unknown_tracker",
			Sources: src, SeedingSeconds: seedingSec, Ratio: ratio, SiteDisplay: siteDisplay,
			Reason: reason,
		}
	}

	// 3.5 Site-name rules exist while site directory lookup failed -> fail-closed.
	if in.Config.HasSiteNameRules() && in.SiteLookupFailed {
		src := sources
		if len(src) == 0 {
			src = []string{"站名反查异常"}
		}
		return HRDecision{
			IsHR: true, AllowDelete: false, Status: "blocked_site_lookup_failed",
			Sources: src, SeedingSeconds: seedingSec, Ratio: ratio, SiteDisplay: siteDisplay,
			Reason: "站点目录反查异常，存在按站名配置的 H&R 规则，保守跳过",
		}
	}

	if len(sources) == 0 {
		return HRDecision{IsHR: false, AllowDelete: true, Status: "non_hr", SiteDisplay: siteDisplay}
	}

	// 4. Matched site rule itself is malformed -> fail-closed.
	if len(matchedInvalid) > 0 {
		return HRDecision{
			IsHR: true, AllowDelete: false, Status: "blocked_invalid_rule",
			Sources: sources, RuleLabel: fmt.Sprintf("%s(规则格式错误)", matchedInvalid[0]),
			SeedingSeconds: seedingSec, Ratio: ratio, SiteDisplay: siteDisplay,
			Reason: fmt.Sprintf("站点 %s 的 H&R 规则格式有误，保守跳过", matchedInvalid[0]),
		}
	}

	// 4.5 Temporary lock while async detail-page verification is in flight.
	if in.HRRecord != nil && in.HRRecord.DetailVerifying {
		return HRDecision{
			IsHR: true, AllowDelete: false, Status: "blocked_detail_verifying",
			Sources: sources, RuleLabel: "正在核验详情页",
			SeedingSeconds: seedingSec, Ratio: ratio, SiteDisplay: siteDisplay,
			Reason: "正在核验种子详情页 H&R 标记，暂缓清理",
		}
	}

	// 5. H&R auto-cleanup switch disabled -> keep protected forever.
	if !in.Config.Enabled {
		return HRDecision{
			IsHR: true, AllowDelete: false, Status: "blocked_hr_cleanup_disabled",
			Sources: sources, RuleLabel: "满期清理已关闭",
			SeedingSeconds: seedingSec, Ratio: ratio, SiteDisplay: siteDisplay,
			Reason: "已关闭 H&R 满期自动清理，保持保护不删除",
		}
	}

	// 6. Resolve active rules (per-torrent detail hours + all matched site rules must pass).
	var activeRules []HRRule
	if in.HRRecord != nil && in.HRRecord.RequiredSeedHours != nil && *in.HRRecord.RequiredSeedHours > 0 {
		activeRules = append(activeRules, HRRule{
			Pattern:      "单种详情",
			MinSeedHours: *in.HRRecord.RequiredSeedHours,
			Mode:         "time",
		})
	}
	activeRules = append(activeRules, matchedRules...)

	if len(activeRules) == 0 {
		if in.Config.UnknownSitePolicy == "never_delete" {
			return HRDecision{
				IsHR: true, AllowDelete: false, Status: "blocked_unknown_site",
				Sources: sources, RuleLabel: "未配置站点规则",
				SeedingSeconds: seedingSec, Ratio: ratio, SiteDisplay: siteDisplay,
				Reason: fmt.Sprintf("站点 %s 未配置单站 H&R 规则（策略：永不自动清理）", siteDisplay),
			}
		}
		var defRatio *float64
		defMode := "time"
		if in.Config.DefaultRatio > 0 {
			v := in.Config.DefaultRatio
			defRatio = &v
			defMode = "or"
			if in.Config.RatioMode == "and" || in.Config.RatioMode == "all" {
				defMode = "and"
			}
		}
		activeRules = []HRRule{{
			Pattern:      "全局默认",
			MinSeedHours: math.Max(0, in.Config.DefaultSeedHours),
			TargetRatio:  defRatio,
			Mode:         defMode,
		}}
	}

	labels := make([]string, 0, len(activeRules))
	maxReqSec := 0.0
	var displayTargetRatio *float64
	for _, r := range activeRules {
		labels = append(labels, r.Label(in.Config.BufferHours))
		req := math.Max(0, (r.MinSeedHours+math.Max(0, in.Config.BufferHours))*3600.0)
		if req > maxReqSec {
			maxReqSec = req
		}
		if r.TargetRatio != nil && *r.TargetRatio > 0 {
			if displayTargetRatio == nil || *r.TargetRatio > *displayTargetRatio {
				v := *r.TargetRatio
				displayTargetRatio = &v
			}
		}
	}
	ruleLabel := strings.Join(labels, " + ")

	// 7. Require authoritative qB seeding_time (never fall back to completion_on for HR).
	if seedingSec == nil {
		rem := maxReqSec
		return HRDecision{
			IsHR: true, AllowDelete: false, Status: "blocked_no_seeding_time",
			Sources: sources, RuleLabel: ruleLabel,
			RequiredSeedingSeconds: &maxReqSec, RemainingSeconds: &rem,
			Ratio: ratio, TargetRatio: displayTargetRatio, SiteDisplay: siteDisplay,
			Reason: "qB 未返回真实做种时长(seeding_time)，保守跳过",
		}
	}

	ratioMinSeed := in.Config.RatioMinSeedingSeconds
	if ratioMinSeed <= 0 {
		ratioMinSeed = DefaultRatioMinSeedingSeconds
	}
	if in.DelaySeconds > ratioMinSeed {
		ratioMinSeed = in.DelaySeconds
	}

	results := make([]singleRuleEval, 0, len(activeRules))
	allPassed := true
	passedModes := map[string]bool{}
	for _, r := range activeRules {
		res := evaluateSingleRule(r, *seedingSec, ratio, in.Config.BufferHours, ratioMinSeed)
		results = append(results, res)
		if !res.passed {
			allPassed = false
		} else if res.passedBy != "" {
			passedModes[res.passedBy] = true
		}
	}

	if allPassed {
		modes := make([]string, 0, len(passedModes))
		for m := range passedModes {
			modes = append(modes, m)
		}
		sort.Strings(modes)
		passedBy := strings.Join(modes, "+")
		if passedBy == "" {
			passedBy = "seeding_time"
		}
		reason := results[0].reason
		if len(results) > 1 {
			reason = fmt.Sprintf("已满足全部 %d 条 H&R 规则：%s", len(results), ruleLabel)
		}
		zero := 0.0
		return HRDecision{
			IsHR: true, AllowDelete: true, Status: "passed",
			Sources: sources, RuleLabel: ruleLabel,
			SeedingSeconds: seedingSec, RequiredSeedingSeconds: &maxReqSec, RemainingSeconds: &zero,
			Ratio: ratio, TargetRatio: displayTargetRatio, PassedBy: passedBy,
			Reason: reason, SiteDisplay: siteDisplay,
		}
	}

	var failing []singleRuleEval
	worstIdx := 0
	for _, res := range results {
		if !res.passed {
			failing = append(failing, res)
		}
	}
	for i := 1; i < len(failing); i++ {
		if failing[i].remSec > failing[worstIdx].remSec {
			worstIdx = i
		}
	}
	reason := failing[worstIdx].reason
	if len(failing) > 1 {
		parts := make([]string, 0, len(failing))
		for _, f := range failing {
			parts = append(parts, f.reason)
		}
		reason = strings.Join(parts, "；")
	}
	rem := failing[worstIdx].remSec
	return HRDecision{
		IsHR: true, AllowDelete: false, Status: "seeding",
		Sources: sources, RuleLabel: ruleLabel,
		SeedingSeconds: seedingSec, RequiredSeedingSeconds: &maxReqSec, RemainingSeconds: &rem,
		Ratio: ratio, TargetRatio: displayTargetRatio,
		Reason: reason, SiteDisplay: siteDisplay,
	}
}
