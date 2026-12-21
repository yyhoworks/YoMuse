package downloader

import (
	"fmt"
	"strings"
	"time"
)

// EvaluateAutoClean evaluates torrents at current wall time without transferred-history filtering.
func EvaluateAutoClean(torrents []Torrent, siteRules map[string]SiteHRRule, pol AutoCleanPolicy) AutoCleanReport {
	return EvaluateAutoCleanAt(torrents, siteRules, nil, pol, time.Now())
}

// EvaluateAutoCleanAt evaluates torrents against fail-closed H&R rules & non-HR fast-clean rules.
func EvaluateAutoCleanAt(
	torrents []Torrent,
	siteRules map[string]SiteHRRule,
	transferred []TransferRecord,
	pol AutoCleanPolicy,
	now time.Time,
) AutoCleanReport {
	dummy := &Service{}
	hrCfg, warnings := dummy.compileHRConfig(NormalizeAutoCleanPolicy(pol), siteRules)
	// Preserve caller-specified 0 buffer when caller constructed AutoCleanPolicy struct directly in unit tests.
	hrCfg.BufferHours = pol.HRBufferHours
	if pol.DefaultHRHours > 0 {
		hrCfg.DefaultSeedHours = float64(pol.DefaultHRHours)
	} else {
		hrCfg.DefaultSeedHours = 72
	}
	hrCfg.RatioMinSeedingSeconds = 0
	if pol.AfterCompleteMinutes > 0 {
		hrCfg.RatioMinSeedingSeconds = pol.AfterCompleteMinutes * 60
	}
	rep, _, _ := evaluateButlerBatch(butlerEvalParams{
		torrents:         torrents,
		pol:              pol,
		hrCfg:            hrCfg,
		warnings:         warnings,
		transferred:      transferred,
		now:              now,
		collectWatch:     false,
		enforceRatioFl:   false,
		allowTagOnlySite: strings.TrimSpace(pol.HRSiteRules) == "",
	})
	return rep
}

type butlerEvalParams struct {
	torrents         []Torrent
	pol              AutoCleanPolicy
	hrCfg            HRConfig
	warnings         []string
	transferred      []TransferRecord
	hrRecords        map[string]HRRecord
	siteIdx          siteNameIndex
	trackerByHash    map[string]trackerLookupResult
	now              time.Time
	collectWatch     bool
	enforceRatioFl   bool
	allowTagOnlySite bool
}

type trackerLookupResult struct {
	urls      []string
	hosts     []string
	known     bool
	rpcFailed bool
}

type pendingTagOps struct {
	hrTagHashes   []string
	siteTagByHash map[string]string
}

func evaluateButlerBatch(p butlerEvalParams) (AutoCleanReport, []ButlerWatchItem, pendingTagOps) {
	rep := AutoCleanReport{DryRun: p.pol.DryRun, Warnings: p.warnings}
	exclude := buildTagSet(p.pol.ExcludeTags)
	managedSet := buildManagedTagSet(p.pol.ManagedTags)
	maxDel := p.pol.MaxDeletePerRun
	if maxDel <= 0 {
		maxDel = 10
	}
	validTransfers := buildValidTransferIndex(p.transferred, p.pol.DeleteFiles, p.pol.VerifyDestExists)

	var watchlist []ButlerWatchItem
	tagOps := pendingTagOps{siteTagByHash: map[string]string{}}
	delaySec := p.pol.AfterCompleteMinutes * 60
	if !p.enforceRatioFl {
		delaySec = 0
	}
	hrTagLower := p.hrCfg.TagsLower()

	for _, tr := range p.torrents {
		rep.Scanned++
		hLower := strings.ToLower(strings.TrimSpace(tr.Hash))
		tagSet := parseTorrentTagSet(tr.Tags)
		tagsKnown := !tr.TagsMissing

		var trURLs, trHosts []string
		trKnown, trRPCFailed := false, false
		if tl, ok := p.trackerByHash[hLower]; ok {
			trURLs, trHosts, trKnown, trRPCFailed = tl.urls, tl.hosts, tl.known, tl.rpcFailed
		} else if h := ExtractHostname(tr.Tracker); h != "" {
			trURLs = []string{tr.Tracker}
			trHosts = []string{h}
			trKnown = true
		} else if p.allowTagOnlySite {
			trKnown = true
		}

		var recPtr *HRRecord
		if rec, ok := p.hrRecords[hLower]; ok {
			r := rec
			recPtr = &r
		}
		recDomain := ""
		if recPtr != nil {
			recDomain = recPtr.SiteDomain
		}
		resolvedNames, lookupFailed := p.siteIdx.resolveAll(trHosts, recDomain)
		for t := range tagSet {
			if t != "" {
				resolvedNames = append(resolvedNames, t)
			}
		}

		permExcluded := (tagsKnown && hasAnyTag(tagSet, exclude)) ||
			MatchesExcludeDomains(trURLs, trHosts, p.pol.ExcludeDomains, recDomain, resolvedNames)

		dec := EvaluateHRStatus(HREvalInput{
			Torrent:           tr,
			Tags:              tagSet,
			TagsKnown:         tagsKnown,
			TrackerURLs:       trURLs,
			TrackerHosts:      trHosts,
			TrackerKnown:      trKnown,
			TrackerRPCFailed:  trRPCFailed,
			HRRecord:          recPtr,
			Config:            p.hrCfg,
			DelaySeconds:      delaySec,
			ResolvedSiteNames: resolvedNames,
			SiteLookupFailed:  lookupFailed,
		})

		if p.collectWatch && dec.IsHR {
			watchlist = append(watchlist, buildWatchlistItem(tr, permExcluded, dec))
		}

		skipByManaged := p.pol.MPOnly && (!tagsKnown || !hasAnyTag(tagSet, managedSet))
		skipByState := tr.Progress < 0.999 || isUnsafeTorrentState(tr.State) || (p.pol.SkipPaused && isPausedOrStoppedState(tr.State))

		queueBackfillTags := func() {
			if !tagsKnown {
				return
			}
			if dec.IsHR && p.hrCfg.AutoTag && !hasAnyTag(tagSet, hrTagLower) {
				tagOps.hrTagHashes = append(tagOps.hrTagHashes, tr.Hash)
			}
			if p.pol.SiteTagEnabled && len(resolvedNames) > 0 {
				realNames, _ := p.siteIdx.resolveAll(trHosts, recDomain)
				if len(realNames) > 0 {
					siteTag := FormatSiteTag(realNames[0], p.pol.SiteTagPrefix)
					if siteTag != "" && !tagSet[strings.ToLower(siteTag)] {
						tagOps.siteTagByHash[tr.Hash] = siteTag
					}
				}
			}
		}

		if skipByState || skipByManaged || permExcluded {
			if !skipByManaged && !permExcluded {
				queueBackfillTags()
			}
			continue
		}

		if dec.IsHR {
			if !dec.AllowDelete {
				rep.SkippedHR++
				if len(rep.HRProtected) < 20 {
					rep.HRProtected = append(rep.HRProtected, CleanItemSummary{
						Hash: tr.Hash, Name: tr.Name, Site: dec.SiteDisplay, IsHR: true, Reason: dec.Reason,
					})
				}
				queueBackfillTags()
				continue
			}
			if p.pol.RequireTransferred && !isTorrentTransferred(tr, validTransfers) {
				rep.SkippedUntransferred++
				queueBackfillTags()
				continue
			}
			if len(rep.Candidates) < maxDel {
				rep.Candidates = append(rep.Candidates, tr.Hash)
				rep.HRReleased = append(rep.HRReleased, CleanItemSummary{
					Hash: tr.Hash, Name: tr.Name, Site: dec.SiteDisplay, IsHR: true, Reason: dec.Reason,
				})
			} else {
				queueBackfillTags()
			}
			continue
		}

		if p.pol.RequireTransferred && !isTorrentTransferred(tr, validTransfers) {
			rep.SkippedUntransferred++
			queueBackfillTags()
			continue
		}
		eligible := false
		reason := ""
		if p.pol.AfterCompleteMinutes > 0 {
			elapsedSec := tr.SeedingTime
			if tr.CompletionOn > 0 {
				if diff := p.now.Unix() - tr.CompletionOn; diff >= 0 {
					elapsedSec = diff
				}
			}
			if elapsedSec >= int64(p.pol.AfterCompleteMinutes*60) && (p.pol.MinRatio <= 0 || tr.Ratio >= p.pol.MinRatio) {
				eligible = true
				reason = fmt.Sprintf("非 HR 已完成 %d 分钟（阈值 %d 分钟）", elapsedSec/60, p.pol.AfterCompleteMinutes)
			}
		} else {
			if (p.pol.MinSeedingHours <= 0 || tr.SeedingTime >= int64(p.pol.MinSeedingHours*3600)) &&
				(p.pol.MinRatio <= 0 || tr.Ratio >= p.pol.MinRatio) {
				eligible = true
				reason = fmt.Sprintf("满足保种条件（做种 %.1fh / 分享率 %.2f）", float64(tr.SeedingTime)/3600.0, tr.Ratio)
			}
		}
		if !eligible {
			queueBackfillTags()
			continue
		}
		if len(rep.Candidates) < maxDel {
			rep.Candidates = append(rep.Candidates, tr.Hash)
			rep.NormalCandidates = append(rep.NormalCandidates, CleanItemSummary{
				Hash: tr.Hash, Name: tr.Name, Site: dec.SiteDisplay, IsHR: false, Reason: reason,
			})
		} else {
			queueBackfillTags()
		}
	}

	sortWatchlistItems(watchlist)
	return rep, watchlist, tagOps
}
