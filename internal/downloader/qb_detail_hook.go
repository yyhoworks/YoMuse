package downloader

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
)

func pendingRecordKey(siteDomain, torrentID string, addedAt int64) string {
	dom := NormalizeRulePattern(siteDomain)
	if dom == "" {
		dom = "unknown"
	}
	if tid := strings.TrimSpace(torrentID); tid != "" {
		return fmt.Sprintf("pending:%s:%s", dom, tid)
	}
	return fmt.Sprintf("pending:%s:%d", dom, addedAt)
}

// onTorrentAdded records newly pushed H&R / detail-verifiable torrents and spawns bounded async detail-page check.
func (s *Service) onTorrentAdded(ctx context.Context, in TorrentAddInput) {
	if s.store == nil {
		return
	}
	pol := s.LoadAutoCleanPolicy(ctx)
	pageURL := SanitizeDetailPageURL(in.PageURL)
	tid := ExtractTorrentIDFromURL(pageURL)
	if tid == "" {
		tid = ExtractTorrentIDFromURL(in.TorrentURL)
	}
	siteDomain := NormalizeRulePattern(in.SiteDomain)
	if siteDomain == "" && pageURL != "" {
		siteDomain = ExtractHostname(pageURL)
	}
	if siteDomain == "" && s.siteProvider != nil && strings.TrimSpace(in.SiteTag) != "" {
		if creds, ok := s.siteProvider.ResolveSiteCreds(ctx, "", in.SiteTag); ok && creds != nil {
			siteDomain = NormalizeRulePattern(creds.Domain)
			if siteDomain == "" {
				siteDomain = ExtractHostname(creds.URL)
			}
		}
	}

	needDetail := pol.HRDetailVerifyEnabled && pageURL != "" && ShouldVerifyDetailPage(siteDomain, in.SiteTag, pol.HRDetailVerifyDomains)
	if !in.IsHR && !needDetail {
		return
	}

	nowUnix := time.Now().Unix()
	key := pendingRecordKey(siteDomain, tid, nowUnix)
	rec := HRRecord{
		Key:             key,
		TorrentID:       tid,
		PageURL:         pageURL,
		SiteDomain:      siteDomain,
		SiteName:        strings.TrimSpace(in.SiteTag),
		Title:           strings.TrimSpace(in.Title),
		DetailVerifying: needDetail,
		ExplicitHR:      in.IsHR,
		AddedAt:         nowUnix,
		UpdatedAt:       nowUnix,
	}

	s.recordsMu.Lock()
	records := s.loadHRRecordsUnlocked(ctx)
	records[key] = rec
	s.saveHRRecordsUnlocked(ctx, records)
	s.recordsMu.Unlock()

	if !needDetail {
		return
	}

	baseCtx := s.baseCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		runCtx, cancel := context.WithTimeout(baseCtx, 35*time.Second)
		defer cancel()
		s.runAsyncDetailVerify(runCtx, key, rec, pol)
	}()
}

func (s *Service) runAsyncDetailVerify(ctx context.Context, recordKey string, rec HRRecord, pol AutoCleanPolicy) {
	res := s.siteVerifier().VerifyDetailPage(ctx, rec.PageURL, rec.SiteDomain, rec.SiteName)
	log.Printf("qb butler detail verify: site=%s tid=%s status=%s marker=%s reason=%s",
		rec.SiteName, rec.TorrentID, res.Status, res.Marker, res.Reason)

	// Try briefly to discover the real torrent hash in qBittorrent so HR tags can be attached immediately.
	matchedHash := s.findRecentlyAddedTorrentHash(ctx, rec)

	s.recordsMu.Lock()
	records := s.loadHRRecordsUnlocked(ctx)
	cur, exists := records[recordKey]
	if !exists && matchedHash != "" {
		cur, exists = records[matchedHash]
	}
	if !exists {
		cur = rec
	}
	cur.DetailVerifying = false
	cur.DetailStatus = res.Status
	cur.DetailMarker = res.Marker
	cur.DetailReason = res.Reason
	if res.HRPageMode != "" {
		cur.HRPageMode = res.HRPageMode
	}
	cur.UpdatedAt = time.Now().Unix()
	if matchedHash != "" {
		cur.Hash = matchedHash
	}

	finalKey := recordKey
	if matchedHash != "" {
		delete(records, recordKey)
		finalKey = matchedHash
		cur.Key = matchedHash
	}

	shouldAutoTag := false
	switch res.Status {
	case "non_hr":
		if cur.ExplicitHR {
			// Explicit indexer HR flag takes precedence unless user cleared it; keep tracking record.
			records[finalKey] = cur
		} else {
			// Verified clean non-H&R torrent -> lift temporary protection lock.
			delete(records, recordKey)
			if matchedHash != "" {
				delete(records, matchedHash)
			}
		}
	case "hr":
		if res.SeedHours != nil && *res.SeedHours > 0 {
			h := *res.SeedHours
			cur.RequiredSeedHours = &h
		}
		records[finalKey] = cur
		shouldAutoTag = boolPtrVal(pol.HRAutoTag, true)
	default:
		// Fail-closed: error/CF/login/timeout retains protective record.
		records[finalKey] = cur
	}
	s.saveHRRecordsUnlocked(ctx, records)
	s.recordsMu.Unlock()

	if shouldAutoTag && matchedHash != "" {
		hrCfg, _ := s.compileHRConfig(pol, nil)
		if err := s.AddTorrentTags(ctx, []string{matchedHash}, []string{hrCfg.PrimaryTag()}); err != nil {
			log.Printf("qb butler detail verify auto-tag failed: hash=%s err=%v", matchedHash, err)
		}
	}
}

func (s *Service) findRecentlyAddedTorrentHash(ctx context.Context, rec HRRecord) string {
	select {
	case <-ctx.Done():
		return ""
	case <-time.After(1500 * time.Millisecond):
	}
	torrents, err := s.ListTorrents(ctx)
	if err != nil {
		return ""
	}
	return matchPendingRecordToTorrent(rec, torrents)
}

func matchPendingRecordToTorrent(rec HRRecord, torrents []Torrent) string {
	titleLow := strings.ToLower(strings.TrimSpace(rec.Title))
	if titleLow == "" {
		// Fail-closed: never bind a hash from site domain alone when title is absent.
		return ""
	}
	siteDom := NormalizeRulePattern(rec.SiteDomain)
	siteNameLow := strings.ToLower(strings.TrimSpace(rec.SiteName))

	var bestHash string
	var bestScore int
	tied := false

	for _, tr := range torrents {
		h := strings.ToLower(strings.TrimSpace(tr.Hash))
		if h == "" {
			continue
		}
		// Must be added near rec.AddedAt (within [-60s, +600s]).
		if rec.AddedAt > 0 && tr.AddedOn > 0 {
			diff := tr.AddedOn - rec.AddedAt
			if diff < -60 || diff > 600 {
				continue
			}
		}
		// Reject explicit tracker domain mismatch when both are known.
		trackerHost := ExtractHostname(tr.Tracker)
		siteMatched := false
		if siteDom != "" && trackerHost != "" {
			if !DomainMatches(trackerHost, siteDom) {
				continue
			}
			siteMatched = true
		}

		nameLow := strings.ToLower(strings.TrimSpace(tr.Name))
		if nameLow == "" {
			continue
		}
		titleScore := 0
		switch {
		case nameLow == titleLow:
			titleScore = 6
		case len(nameLow) >= 6 && len(titleLow) >= 6 && (strings.Contains(titleLow, nameLow) || strings.Contains(nameLow, titleLow)):
			titleScore = 4
		default:
			continue
		}

		score := titleScore
		if siteMatched {
			score += 3
		}
		tagSet := parseTorrentTagSet(tr.Tags)
		if siteNameLow != "" && tagSet[siteNameLow] {
			score += 2
		}

		if score > bestScore {
			bestScore = score
			bestHash = h
			tied = false
		} else if score == bestScore && bestHash != "" && bestHash != h {
			tied = true
		}
	}
	if tied || bestHash == "" {
		return ""
	}
	// Require either exact title match or title+site corroboration.
	if bestScore >= 6 {
		return bestHash
	}
	return ""
}
