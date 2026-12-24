package subscribe

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yyhoworks/YoMuse/internal/auth"
	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/indexer"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// Subscription represents one tracked movie or TV season subscription.
type Subscription struct {
	ID                 string   `json:"id"`
	Type               string   `json:"type"` // "电影" | "电视剧"
	TmdbID             int      `json:"tmdbid"`
	MediaSource        string   `json:"media_source,omitempty"`
	MediaID            string   `json:"media_id,omitempty"`
	Name               string   `json:"name"`
	Year               string   `json:"year"`
	Season             int      `json:"season"`
	TotalEpisode       int      `json:"total_episode"`
	LackEpisode        int      `json:"lack_episode"`
	BestVersion        int      `json:"best_version"` // 1 = wash-upgrade enabled
	BestVersionFull    int      `json:"best_version_full,omitempty"`
	Promoted           bool     `json:"promoted,omitempty"`
	Filter             string   `json:"filter"`
	Keyword            string   `json:"keyword,omitempty"`
	Include            string   `json:"include,omitempty"`
	Exclude            string   `json:"exclude,omitempty"`
	Quality            string   `json:"quality,omitempty"`
	Resolution         string   `json:"resolution,omitempty"`
	Effect             string   `json:"effect,omitempty"`
	Sites              []any    `json:"sites,omitempty"`
	Downloader         string   `json:"downloader,omitempty"`
	SearchIMDbID       int      `json:"search_imdbid,omitempty"`
	CustomWords        string   `json:"custom_words,omitempty"`
	MediaCategory      string   `json:"media_category,omitempty"`
	FilterGroups       []string `json:"filter_groups,omitempty"`
	EpisodeGroup       string   `json:"episode_group,omitempty"`
	StartEpisode       int      `json:"start_episode,omitempty"`
	ManualTotalEpisode int      `json:"manual_total_episode,omitempty"`
	SearchInterval     *int     `json:"search_interval,omitempty"`
	EpisodeFormat      string   `json:"episode_format,omitempty"`
	SavePath           string   `json:"save_path"`
	State              string   `json:"state"` // "R" active, "S" sleeping, "P" paused
	Poster             string   `json:"poster,omitempty"`
	Backdrop           string   `json:"backdrop,omitempty"`
	Vote               float64  `json:"vote,omitempty"`
	Description        string   `json:"description,omitempty"`
	Username           string   `json:"username,omitempty"`
	UpdatedAt          string   `json:"last_update,omitempty"`
}

// Service manages movie/TV subscriptions, calendar, RSS auto-match, active search, and assistant guards.
type Service struct {
	store           *store.Store
	indexer         *indexer.Service
	dl              *downloader.Service
	scheduleFn      func(ctx context.Context, mediaType string, tmdbID, season int) (MediaSchedule, error)
	altTitleFn      func(ctx context.Context, mediaType string, tmdbID int) (origTitle, imdbID string)
	notifyFn        func(ctx context.Context, title, text string)
	onEventFn       func(ctx context.Context, eventName string, payload map[string]any)
	logFn           func(level, module, msg string)
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup
	guardMu         sync.Mutex
	rssMu           sync.Mutex
	rssRunning      atomic.Bool
	searchSem       chan struct{}
	pendingSearches atomic.Int32
	activeMu        sync.Mutex
	activeCancels   map[string]map[uint64]context.CancelFunc
	nextCancelSeq   atomic.Uint64
}

// SetScheduleProvider wires TMDB air-date & episode count lookups for Subscribe Guard v2.
func (s *Service) SetScheduleProvider(fn func(ctx context.Context, mediaType string, tmdbID, season int) (MediaSchedule, error)) {
	s.scheduleFn = fn
}

// SetAltTitleProvider wires TMDB original-title & IMDb ID lookups to enrich active subscription searches.
func (s *Service) SetAltTitleProvider(fn func(ctx context.Context, mediaType string, tmdbID int) (origTitle, imdbID string)) {
	s.altTitleFn = fn
}

// SetNotifier wires optional system notifications for guard resurrection alerts.
func (s *Service) SetNotifier(fn func(ctx context.Context, title, text string)) {
	s.notifyFn = fn
}

// SetEventDispatcher wires optional lifecycle event hooks (e.g., subscribe.completed for JS scripts).
func (s *Service) SetEventDispatcher(fn func(ctx context.Context, eventName string, payload map[string]any)) {
	s.onEventFn = fn
}

// SetLogger wires system log emission for subscription filter/rule diagnostics.
func (s *Service) SetLogger(fn func(level, module, msg string)) {
	s.logFn = fn
}

func (s *Service) emitLog(level, msg string) {
	if s.logFn != nil {
		s.logFn(level, "subscribe", msg)
	}
}

func (s *Service) emitGuardEvent(ctx context.Context, eventName string, payload map[string]any) {
	if s.onEventFn != nil {
		s.onEventFn(ctx, eventName, payload)
	}
}

const maxPendingInitialSearches = 16

func New(st *store.Store, idx *indexer.Service, dl *downloader.Service) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		store:         st,
		indexer:       idx,
		dl:            dl,
		ctx:           ctx,
		cancel:        cancel,
		searchSem:     make(chan struct{}, 2),
		activeCancels: map[string]map[uint64]context.CancelFunc{},
	}
}

// Shutdown cancels background initial-search tasks and waits for completion.
func (s *Service) Shutdown() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}

func (s *Service) List(ctx context.Context) ([]Subscription, error) {
	rows, err := s.store.DB().QueryContext(ctx, `
		SELECT id, media_type, tmdb_id, title, year, season, total_episode, lack_episode, best_version, promoted, filter_rule, save_path, state, poster, backdrop, vote, description, username, extra_json, updated_at
		FROM subscriptions ORDER BY updated_at DESC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Subscription{}
	for rows.Next() {
		var sub Subscription
		var promoted int
		var extraJSON string
		if err := rows.Scan(&sub.ID, &sub.Type, &sub.TmdbID, &sub.Name, &sub.Year, &sub.Season, &sub.TotalEpisode, &sub.LackEpisode, &sub.BestVersion, &promoted, &sub.Filter, &sub.SavePath, &sub.State, &sub.Poster, &sub.Backdrop, &sub.Vote, &sub.Description, &sub.Username, &extraJSON, &sub.UpdatedAt); err != nil {
			return nil, err
		}
		sub.Promoted = promoted == 1
		sub.applyExtraJSON(extraJSON)
		if sub.TmdbID > 0 {
			sub.MediaSource = "themoviedb"
			sub.MediaID = strconv.Itoa(sub.TmdbID)
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

func (s *Service) GetByID(ctx context.Context, id string) (Subscription, error) {
	var sub Subscription
	var promoted int
	var extraJSON string
	err := s.store.DB().QueryRowContext(ctx, `
		SELECT id, media_type, tmdb_id, title, year, season, total_episode, lack_episode, best_version, promoted, filter_rule, save_path, state, poster, backdrop, vote, description, username, extra_json, updated_at
		FROM subscriptions WHERE id = ?
	`, id).Scan(&sub.ID, &sub.Type, &sub.TmdbID, &sub.Name, &sub.Year, &sub.Season, &sub.TotalEpisode, &sub.LackEpisode, &sub.BestVersion, &promoted, &sub.Filter, &sub.SavePath, &sub.State, &sub.Poster, &sub.Backdrop, &sub.Vote, &sub.Description, &sub.Username, &extraJSON, &sub.UpdatedAt)
	if err == nil {
		sub.Promoted = promoted == 1
		sub.applyExtraJSON(extraJSON)
		if sub.TmdbID > 0 {
			sub.MediaSource = "themoviedb"
			sub.MediaID = strconv.Itoa(sub.TmdbID)
		}
	}
	return sub, err
}

func (s *Service) Save(ctx context.Context, sub Subscription) (Subscription, error) {
	saved, _, err := s.saveWithCreated(ctx, sub)
	return saved, err
}

func (s *Service) saveWithCreated(ctx context.Context, sub Subscription) (Subscription, bool, error) {
	isNew := sub.ID == ""
	if sub.ID == "" {
		sub.ID = fmt.Sprintf("sub-%d", time.Now().UnixNano())
	} else {
		var count int
		if s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM subscriptions WHERE id = ?`, sub.ID).Scan(&count) == nil && count == 0 {
			isNew = true
		}
	}
	if sub.TmdbID == 0 && sub.MediaID != "" {
		sub.TmdbID, _ = strconv.Atoi(strings.TrimPrefix(sub.MediaID, "tmdb:"))
	}
	if sub.State == "" {
		sub.State = "R"
	}
	if sub.Type == "电影" {
		sub.Season = 0
	}
	if sub.ManualTotalEpisode > 1 && sub.TotalEpisode == 0 {
		sub.TotalEpisode = sub.ManualTotalEpisode
	}
	promoted := 0
	if sub.Promoted {
		promoted = 1
	}
	extraJSON := sub.encodeExtra()
	_, err := s.store.DB().ExecContext(ctx, `
		INSERT INTO subscriptions(id, media_type, tmdb_id, title, year, season, total_episode, lack_episode, best_version, promoted, filter_rule, save_path, state, poster, backdrop, vote, description, username, extra_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(id) DO UPDATE SET
			media_type = excluded.media_type, tmdb_id = excluded.tmdb_id, title = excluded.title,
			year = excluded.year, season = excluded.season, total_episode = excluded.total_episode,
			lack_episode = excluded.lack_episode, best_version = excluded.best_version,
			promoted = excluded.promoted, filter_rule = excluded.filter_rule, save_path = excluded.save_path,
			state = excluded.state,
			poster = CASE WHEN excluded.poster != '' THEN excluded.poster ELSE subscriptions.poster END,
			backdrop = CASE WHEN excluded.backdrop != '' THEN excluded.backdrop ELSE subscriptions.backdrop END,
			vote = CASE WHEN excluded.vote > 0 THEN excluded.vote ELSE subscriptions.vote END,
			description = CASE WHEN excluded.description != '' THEN excluded.description ELSE subscriptions.description END,
			username = CASE WHEN subscriptions.username != '' THEN subscriptions.username ELSE excluded.username END,
			extra_json = excluded.extra_json,
			updated_at = CURRENT_TIMESTAMP
	`, sub.ID, sub.Type, sub.TmdbID, sub.Name, sub.Year, sub.Season, sub.TotalEpisode, sub.LackEpisode, sub.BestVersion, promoted, sub.Filter, sub.SavePath, sub.State, sub.Poster, sub.Backdrop, sub.Vote, sub.Description, sub.Username, extraJSON)
	return sub, isNew, err
}

// triggerAsyncInitialSearch dispatches a bounded background SearchOne on newly created active subscriptions.
func (s *Service) triggerAsyncInitialSearch(sub Subscription) {
	if s.indexer == nil || sub.State != "R" || sub.ID == "" {
		return
	}
	if s.isAutoSearchModeDisabled(s.ctx) {
		return
	}
	if s.pendingSearches.Add(1) > maxPendingInitialSearches {
		s.pendingSearches.Add(-1)
		return
	}
	subID := sub.ID
	ctx, cancel := context.WithTimeout(s.ctx, 90*time.Second)
	unregister := s.registerSubCancel(subID, cancel)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.pendingSearches.Add(-1)
		defer unregister()
		defer cancel()
		select {
		case s.searchSem <- struct{}{}:
			defer func() { <-s.searchSem }()
		case <-ctx.Done():
			return
		}
		fresh, err := s.GetByID(ctx, subID)
		if err != nil || fresh.State != "R" {
			return
		}
		_, _, _ = s.searchOne(ctx, fresh, true)
	}()
}

// SearchOne queries Prowlarr with primary title + optional TMDB original title / IMDb ID,
// applies WASM filters AND priority sorting, verifies season & duplicate state, and pushes non-overlapping episodes.
func (s *Service) SearchOne(ctx context.Context, sub Subscription) (matched int, submitted int, err error) {
	return s.searchOne(ctx, sub, false)
}

func (s *Service) searchOne(ctx context.Context, sub Subscription, requireActive bool) (matched int, submitted int, err error) {
	if s.indexer == nil {
		return 0, 0, nil
	}
	searchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	unregister := s.registerSubCancel(sub.ID, cancel)
	defer unregister()

	if !s.isSubAllowedToPush(searchCtx, sub.ID, requireActive) {
		return 0, 0, nil
	}
	formatQuery := func(name string) string {
		n := strings.TrimSpace(name)
		if n == "" {
			return ""
		}
		if sub.Type == "电视剧" && sub.Season > 0 {
			return fmt.Sprintf("%s S%02d", n, sub.Season)
		}
		return n
	}

	queries := make([]string, 0, 4)
	seenQuery := map[string]bool{}
	addQuery := func(q string) {
		q = strings.TrimSpace(q)
		if q == "" {
			return
		}
		k := strings.ToLower(q)
		if !seenQuery[k] {
			seenQuery[k] = true
			queries = append(queries, q)
		}
	}
	if kw := strings.TrimSpace(sub.Keyword); kw != "" {
		addQuery(formatQuery(kw))
	}
	addQuery(formatQuery(sub.Name))
	searchStrategy := "smart"
	if s.store != nil {
		if rawStrat, ok, _ := s.store.GetSetting(searchCtx, "SubscribeSearchStrategy"); ok {
			trimmed := strings.ToLower(strings.Trim(strings.TrimSpace(rawStrat), `"`))
			if trimmed != "" {
				searchStrategy = trimmed
			}
		}
	}
	if s.altTitleFn != nil && sub.TmdbID > 0 && searchStrategy != "single_page" {
		origTitle, imdbID := s.altTitleFn(searchCtx, sub.Type, sub.TmdbID)
		trimmedIMDb := strings.TrimSpace(imdbID)
		if sub.SearchIMDbID == 1 && trimmedIMDb != "" {
			// Prioritize IMDb ID query when explicitly requested by the subscription.
			k := strings.ToLower(trimmedIMDb)
			if !seenQuery[k] {
				seenQuery[k] = true
				queries = append([]string{trimmedIMDb}, queries...)
			}
		}
		addQuery(formatQuery(origTitle))
		addQuery(trimmedIMDb)
		if searchStrategy == "full" && sub.Type == "电视剧" && sub.Season > 0 {
			// Full strategy also queries unseasoned titles to capture complete-season packs without Sxx tags.
			addQuery(sub.Name)
			addQuery(origTitle)
		}
	} else if searchStrategy == "full" && sub.Type == "电视剧" && sub.Season > 0 {
		addQuery(sub.Name)
	}

	sitesParam := strings.Join(sub.SiteIDStrings(), ",")
	var merged []indexer.SearchResult
	seenRes := map[string]bool{}
	var firstErr error
	var anyOK bool
	for _, q := range queries {
		if q == "" {
			continue
		}
		if searchCtx.Err() != nil {
			return 0, 0, nil
		}
		res, serr := s.indexer.SearchAll(searchCtx, q, sub.Type, sub.TmdbID, sitesParam, nil)
		if serr != nil {
			if searchCtx.Err() != nil {
				return 0, 0, nil
			}
			if firstErr == nil {
				firstErr = serr
			}
			continue
		}
		anyOK = true
		for _, item := range res {
			key := strings.ToLower(strings.TrimSpace(firstNonEmpty(item.Enclosure, item.PageURL, item.Title)))
			if key == "" || !seenRes[key] {
				seenRes[key] = true
				merged = append(merged, item)
			}
		}
	}
	if !anyOK && firstErr != nil {
		return 0, 0, firstErr
	}
	if !s.isSubAllowedToPush(searchCtx, sub.ID, requireActive) {
		return 0, 0, nil
	}
	results, err := s.filterAndSortCandidates(searchCtx, sub, merged)
	if err != nil {
		s.emitLog("WARN", fmt.Sprintf("订阅「%s」过滤失败（返回 0 条）: %v", formatSubDisplayName(sub), err))
		return 0, 0, err
	}
	candidates := s.filterBySeasonAndDuplicates(searchCtx, sub, results)
	matched = len(candidates)
	if matched == 0 || s.dl == nil {
		return matched, 0, nil
	}
	batch := s.selectNonOverlappingBatch(searchCtx, sub, candidates, maxTVPushPerCycle)
	pushCategory := firstNonEmpty(sub.MediaCategory, sub.Type)
	for _, cand := range batch {
		if !s.isSubAllowedToPush(searchCtx, sub.ID, requireActive) {
			break
		}
		targetURL := firstNonEmpty(cand.Enclosure, cand.PageURL)
		if targetURL == "" {
			continue
		}
		if err := s.dl.AddTorrentWithMeta(searchCtx, downloader.TorrentAddInput{
			TorrentURL: targetURL,
			PageURL:    cand.PageURL,
			Title:      cand.Title,
			SavePath:   sub.SavePath,
			Category:   pushCategory,
			Downloader: sub.Downloader,
			SiteTag:    cand.SiteName,
			MediaTag:   sub.Type,
			IsHR:       cand.HitAndRun,
		}); err != nil {
			if searchCtx.Err() != nil {
				return matched, submitted, nil
			}
			return matched, submitted, fmt.Errorf("推送下载器失败: %w", err)
		}
		s.recordSubmittedTorrent(searchCtx, sub.ID, cand.Title, targetURL)
		submitted++
	}
	return matched, submitted, nil
}

func (s *Service) filterBySeasonAndDuplicates(ctx context.Context, sub Subscription, results []indexer.SearchResult) []indexer.SearchResult {
	if len(results) == 0 {
		return nil
	}
	activeNames := map[string]bool{}
	if s.dl != nil {
		if torrents, err := s.dl.ListAllTorrents(ctx); err == nil {
			for _, tr := range torrents {
				activeNames[strings.ToLower(strings.TrimSpace(tr.Name))] = true
			}
		}
	}
	collectedEps := map[int]bool{}
	hasActiveMovieTorrent := false
	if sub.TmdbID > 0 {
		if rows, err := s.store.DB().QueryContext(ctx, `SELECT episode FROM transfer_history WHERE status = 1 AND tmdb_id = ? AND season = ?`, sub.TmdbID, sub.Season); err == nil {
			var eps []int
			for rows.Next() {
				var ep int
				if rows.Scan(&ep) == nil && ep > 0 {
					eps = append(eps, ep)
				}
			}
			_ = rows.Close()
			for _, ep := range eps {
				collectedEps[ep] = true
			}
		}
	}
	if sub.BestVersion == 0 {
		localMovieExists, localEps := s.scanLocalExistingMedia(ctx, sub)
		if sub.Type == "电影" && localMovieExists {
			return nil
		}
		for ep := range localEps {
			collectedEps[ep] = true
		}
	}
	if rows, err := s.store.DB().QueryContext(ctx, `SELECT title FROM sub_torrents WHERE sub_id = ? AND state = 'active'`, sub.ID); err == nil {
		var submittedTitles []string
		for rows.Next() {
			var t string
			if rows.Scan(&t) == nil && t != "" {
				submittedTitles = append(submittedTitles, t)
				activeNames[strings.ToLower(strings.TrimSpace(t))] = true
			}
		}
		_ = rows.Close()
		if len(submittedTitles) > 0 {
			hasActiveMovieTorrent = true
			if pool := s.indexer.Pool(); pool != nil {
				items := make([]mpcore.MetaItem, len(submittedTitles))
				for i, t := range submittedTitles {
					items[i] = mpcore.MetaItem{Title: t}
				}
				if sMetas, merr := pool.ParseMetaBatch(ctx, items); merr == nil {
					for _, sm := range sMetas {
						for _, ep := range metaEpisodes(sm) {
							collectedEps[ep] = true
						}
					}
				}
			}
		}
	}
	if sub.Type == "电影" && sub.BestVersion == 0 && hasActiveMovieTorrent {
		return nil
	}

	var metas []mpcore.MetaResult
	if pool := s.indexer.Pool(); pool != nil {
		items := make([]mpcore.MetaItem, len(results))
		for i, r := range results {
			items[i] = mpcore.MetaItem{
				Title:    applySubscriptionCustomWords(r.Title, sub.CustomWords),
				Subtitle: r.Description,
			}
		}
		metas, _ = pool.ParseMetaBatch(ctx, items)
	}

	// Preserve incoming WASM/priority order while filtering blacklisted, duplicate, wrong-season, start_episode, and non-full-season releases.
	blacklisted := s.activeBlacklistSet(ctx, time.Now())
	effectiveTotal := sub.EffectiveTotalEpisode()
	filtered := make([]indexer.SearchResult, 0, len(results))
	for i, r := range results {
		if activeNames[strings.ToLower(strings.TrimSpace(r.Title))] {
			continue
		}
		if norm := normalizeMatchKey(r.Title); norm != "" && blacklisted[norm] {
			continue
		}
		isFullSeason := sub.Type == "电视剧"
		var m mpcore.MetaResult
		hasMeta := i < len(metas)
		if hasMeta {
			m = metas[i]
		}
		if !matchesSubscribedSeason(sub, m, hasMeta, r.Title) {
			continue
		}
		if hasMeta {
			eps := metaEpisodes(m)
			if len(eps) > 0 {
				if sub.StartEpisode > 1 && maxIntSlice(eps) < sub.StartEpisode {
					continue
				}
				coversWholeSeason := effectiveTotal > 0 && len(eps) >= effectiveTotal
				isFullSeason = coversWholeSeason
				if sub.BestVersion == 0 && allEpisodesCollected(eps, collectedEps) {
					continue
				}
			}
		}
		if ((sub.Promoted && sub.LackEpisode == 0) || (sub.BestVersion == 1 && sub.BestVersionFull == 1)) && sub.Type == "电视剧" && !isFullSeason {
			continue
		}
		filtered = append(filtered, r)
	}
	return filtered
}

func maxIntSlice(vals []int) int {
	m := 0
	for _, v := range vals {
		if v > m {
			m = v
		}
	}
	return m
}

func metaEpisodes(m mpcore.MetaResult) []int {
	if m.BeginEpisode == nil || *m.BeginEpisode <= 0 {
		return nil
	}
	start := int(*m.BeginEpisode)
	end := start
	if m.EndEpisode != nil && int(*m.EndEpisode) >= start {
		end = int(*m.EndEpisode)
	}
	if end-start > 200 {
		end = start + 200
	}
	eps := make([]int, 0, end-start+1)
	for ep := start; ep <= end; ep++ {
		eps = append(eps, ep)
	}
	return eps
}

func allEpisodesCollected(eps []int, collected map[int]bool) bool {
	if len(eps) == 0 {
		return false
	}
	for _, ep := range eps {
		if !collected[ep] {
			return false
		}
	}
	return true
}

func (s *Service) recordSubmittedTorrent(ctx context.Context, subID, title, enclosure string) {
	if s.store == nil || strings.TrimSpace(title) == "" {
		return
	}
	_, _ = s.store.DB().ExecContext(ctx, `
		INSERT INTO sub_torrents(sub_id, title, enclosure, state, created_at)
		SELECT ?, ?, ?, 'active', ?
		WHERE EXISTS (SELECT 1 FROM subscriptions WHERE id = ?)
	`, subID, strings.TrimSpace(title), enclosure, time.Now().Unix(), subID)
}

// RegisterRoutes mounts /api/v1/subscribe/* endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/subscribe/{$}", s.handleList)
	mux.HandleFunc("GET /api/v1/subscribe", s.handleList)
	mux.HandleFunc("POST /api/v1/subscribe/{$}", s.handleSave)
	mux.HandleFunc("POST /api/v1/subscribe", s.handleSave)
	mux.HandleFunc("PUT /api/v1/subscribe/{$}", s.handleSave)
	mux.HandleFunc("PUT /api/v1/subscribe", s.handleSave)
	mux.HandleFunc("GET /api/v1/subscribe/calendar", s.handleCalendar)
	mux.HandleFunc("GET /api/v1/subscribe/execution/batches", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/subscribe/ownership/accounts", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/subscribe/media/{id}", s.handleGetByMedia)
	mux.HandleFunc("DELETE /api/v1/subscribe/media/{id}", s.handleDeleteByMedia)
	mux.HandleFunc("PUT /api/v1/subscribe/status/{id}", s.handleUpdateStatus)
	mux.HandleFunc("POST /api/v1/subscribe/search/{id}", s.handleSearch)
	mux.HandleFunc("POST /api/v1/subscribe/rss-match", s.handleRSSMatch)
	s.registerActionRoutes(mux)
	mux.HandleFunc("GET /api/v1/subscribe/{id}", s.handleGetOne)
	mux.HandleFunc("DELETE /api/v1/subscribe/{id}", s.handleDelete)
	s.registerGuardRoutes(mux)
}

func (s *Service) handleSave(w http.ResponseWriter, r *http.Request) {
	var sub Subscription
	if err := json.NewDecoder(r.Body).Decode(&sub); err != nil {
		httpx.Fail(w, http.StatusBadRequest, fmt.Sprintf("订阅参数格式无效: %v", err))
		return
	}
	if strings.TrimSpace(sub.Name) == "" {
		httpx.Fail(w, http.StatusBadRequest, "订阅标题不能为空")
		return
	}
	actor := strings.TrimSpace(auth.UserFromContext(r.Context()))
	if sub.ID != "" {
		existing, err := s.GetByID(r.Context(), sub.ID)
		if err == nil {
			if !canAccessSubscription(r.Context(), existing.Username) {
				httpx.Fail(w, http.StatusForbidden, "仅订阅创建者或管理员可修改该订阅")
				return
			}
			sub.Username = existing.Username
		} else if !errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if actor != "" && (!auth.IsSuperuserFromContext(r.Context()) || strings.TrimSpace(sub.Username) == "") {
		sub.Username = actor
	}
	// Auto-backfill total_episode & lack_episode for brand-new standard TV season subscriptions when omitted by caller.
	if sub.ID == "" && sub.Type == "电视剧" && sub.Season > 0 && strings.TrimSpace(sub.EpisodeGroup) == "" && sub.TotalEpisode == 0 && sub.ManualTotalEpisode == 0 && s.scheduleFn != nil {
		tmdbID := sub.TmdbID
		if tmdbID == 0 && sub.MediaID != "" {
			tmdbID, _ = strconv.Atoi(strings.TrimPrefix(sub.MediaID, "tmdb:"))
		}
		if tmdbID > 0 {
			schedCtx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
			if sched, serr := s.scheduleFn(schedCtx, sub.Type, tmdbID, sub.Season); serr == nil && sched.TotalEpisodes > 0 {
				sub.TotalEpisode = sched.TotalEpisodes
				if sub.LackEpisode == 0 {
					target := sub.TargetEpisodeCount()
					if target <= 0 {
						target = sched.TotalEpisodes
					}
					sub.LackEpisode = target
				}
			}
			cancel()
		}
	}
	saved, isNew, err := s.saveWithCreated(r.Context(), sub)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if isNew && saved.State == "R" {
		s.triggerAsyncInitialSearch(saved)
	} else if !isNew && saved.State != "R" {
		s.cancelActiveSearches(saved.ID)
	}
	httpx.OKMessage(w, "订阅已保存", saved)
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, err := s.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.cancelActiveSearches(id)
			httpx.OK(w, map[string]any{"deleted": true})
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !canAccessSubscription(r.Context(), existing.Username) {
		httpx.Fail(w, http.StatusForbidden, "仅订阅创建者或管理员可删除该订阅")
		return
	}
	if _, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM subscriptions WHERE id = ?`, id); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = s.store.DB().ExecContext(r.Context(), `DELETE FROM sub_torrents WHERE sub_id = ?`, id)
	s.cancelActiveSearches(id)
	httpx.OK(w, map[string]any{"deleted": true})
}

func (s *Service) handleSearch(w http.ResponseWriter, r *http.Request) {
	sub, err := s.GetByID(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, http.StatusNotFound, "未找到该订阅")
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !canAccessSubscription(r.Context(), sub.Username) {
		httpx.Fail(w, http.StatusForbidden, "仅订阅创建者或管理员可手动触发搜索")
		return
	}
	matched, submitted, err := s.SearchOne(r.Context(), sub)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"matched": matched, "submitted": submitted})
}

func (s *Service) handleRSSMatch(w http.ResponseWriter, r *http.Request) {
	pushed, err := s.RunRSSMatchCycle(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"pushed": pushed})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
