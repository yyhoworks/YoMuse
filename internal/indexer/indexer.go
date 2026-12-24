package indexer

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// SearchResult represents one torrent candidate returned by Prowlarr or direct RSS.
type SearchResult struct {
	Site           int     `json:"site,omitempty"`
	SiteID         string  `json:"site_id,omitempty"`
	SiteName       string  `json:"site_name"`
	Title          string   `json:"title"`
	Description    string   `json:"description,omitempty"`
	Labels         []string `json:"labels,omitempty"`
	Enclosure      string   `json:"enclosure"`
	PageURL        string  `json:"page_url,omitempty"`
	Size           int64   `json:"size"`
	Seeders        int     `json:"seeders"`
	Peers          int     `json:"peers"`
	Grabs          int     `json:"grabs"`
	PubDate        string  `json:"pubdate,omitempty"`
	DownloadVolume float64 `json:"downloadvolumefactor"`
	UploadVolume   float64 `json:"uploadvolumefactor"`
	VolumeFactor   string  `json:"volume_factor,omitempty"`
	HitAndRun      bool    `json:"hit_and_run"`
	PriOrder       int64   `json:"pri_order,omitempty"`
}

// Service aggregates Prowlarr REST/Torznab search + direct RSS feeds and filters via mpcore WASM.
type Service struct {
	store  *store.Store
	pool   *mpcore.Pool
	client *http.Client
	logFn  func(level, module, msg string)

	mu         sync.Mutex
	lastResult []SearchResult
	lastParams map[string]any
}

// SetLogger wires system log emission for filter-rule errors and diagnostics.
func (s *Service) SetLogger(fn func(level, module, msg string)) {
	s.logFn = fn
}

func (s *Service) emitLog(level, msg string) {
	if s.logFn != nil {
		s.logFn(level, "indexer", msg)
	}
}

func New(st *store.Store, pool *mpcore.Pool) *Service {
	return &Service{
		store:  st,
		pool:   pool,
		client: &http.Client{Timeout: 20 * time.Second},
	}
}

type prowlarrRelease struct {
	Title        string   `json:"title"`
	Indexer      string   `json:"indexer"`
	DownloadURL  string   `json:"downloadUrl"`
	MagnetURL    string   `json:"magnetUrl"`
	InfoURL      string   `json:"infoUrl"`
	Size         int64    `json:"size"`
	Seeders      int      `json:"seeders"`
	Leechers     int      `json:"leechers"`
	Grabs        int      `json:"grabs"`
	PublishDate  string   `json:"publishDate"`
	IndexerFlags []string `json:"indexerFlags"`
}

type torznabRSS struct {
	Channel struct {
		Items []struct {
			Title       string `xml:"title"`
			Description string `xml:"description"`
			Link        string `xml:"link"`
			PubDate     string `xml:"pubDate"`
			Size        int64  `xml:"size"`
			Enclosure   struct {
				URL string `xml:"url,attr"`
			} `xml:"enclosure"`
			Attrs []struct {
				Name  string `xml:"name,attr"`
				Value string `xml:"value,attr"`
			} `xml:"attr"`
		} `xml:"item"`
	} `xml:"channel"`
}

// SearchProwlarr queries Prowlarr's real aggregate /api/v1/search JSON API (or explicit Torznab URL if configured).
func (s *Service) SearchProwlarr(ctx context.Context, query, mediaType string, tmdbID int) ([]SearchResult, error) {
	host, ok, _ := s.store.GetSetting(ctx, "PROWLARR_HOST")
	apiKey, _, _ := s.store.GetSetting(ctx, "PROWLARR_API_KEY")
	if !ok || strings.TrimSpace(host) == "" || strings.TrimSpace(apiKey) == "" {
		return nil, nil
	}
	base := strings.TrimRight(strings.TrimSpace(host), "/")
	key := strings.TrimSpace(apiKey)

	// Only use Torznab XML when the user explicitly configured a per-indexer Torznab/Newznab URL.
	if strings.Contains(strings.ToLower(base), "newznab") || strings.Contains(strings.ToLower(base), "torznab") {
		return s.searchTorznabXML(ctx, base, key, query, mediaType, tmdbID)
	}

	q := url.Values{"query": {query}, "type": {"search"}}
	switch mediaType {
	case "电影", "movie":
		q.Set("type", "movie")
	case "电视剧", "tv":
		q.Set("type", "tvsearch")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/search?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Prowlarr /api/v1/search HTTP %d", resp.StatusCode)
	}
	var releases []prowlarrRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&releases); err != nil {
		return nil, err
	}
	out := make([]SearchResult, 0, len(releases))
	for _, rel := range releases {
		dl := rel.DownloadURL
		if dl == "" {
			dl = rel.MagnetURL
		}
		dlVol := 1.0
		upVol := 1.0
		hr := false
		for _, fl := range rel.IndexerFlags {
			lf := strings.ToLower(fl)
			if strings.Contains(lf, "freeleech") {
				dlVol = 0
			} else if strings.Contains(lf, "halfleech") {
				dlVol = 0.5
			}
			if strings.Contains(lf, "doubleupload") {
				upVol = 2.0
			}
			if strings.Contains(lf, "h&r") || strings.Contains(lf, "hitandrun") {
				hr = true
			}
		}
		siteName := rel.Indexer
		if siteName == "" {
			siteName = "Prowlarr"
		}
		out = append(out, SearchResult{
			SiteName:       siteName,
			Title:          strings.TrimSpace(rel.Title),
			Enclosure:      dl,
			PageURL:        rel.InfoURL,
			Size:           rel.Size,
			Seeders:        rel.Seeders,
			Peers:          rel.Leechers,
			Grabs:          rel.Grabs,
			PubDate:        rel.PublishDate,
			DownloadVolume: dlVol,
			UploadVolume:   upVol,
			HitAndRun:      hr,
		})
	}
	return out, nil
}

func (s *Service) searchTorznabXML(ctx context.Context, endpoint, key, query, mediaType string, tmdbID int) ([]SearchResult, error) {
	q := url.Values{"apikey": {key}, "t": {"search"}, "q": {query}}
	switch mediaType {
	case "电影", "movie":
		q.Set("t", "movie")
		if tmdbID > 0 {
			q.Set("tmdbid", strconv.Itoa(tmdbID))
		}
	case "电视剧", "tv":
		q.Set("t", "tvsearch")
		if tmdbID > 0 {
			q.Set("tmdbid", strconv.Itoa(tmdbID))
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Torznab HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var feed torznabRSS
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, err
	}
	out := make([]SearchResult, 0, len(feed.Channel.Items))
	for _, it := range feed.Channel.Items {
		r := SearchResult{
			SiteName:       "Torznab",
			Title:          strings.TrimSpace(it.Title),
			Description:    strings.TrimSpace(it.Description),
			Enclosure:      it.Enclosure.URL,
			PageURL:        it.Link,
			Size:           it.Size,
			PubDate:        it.PubDate,
			DownloadVolume: 1,
			UploadVolume:   1,
		}
		if r.Enclosure == "" {
			r.Enclosure = it.Link
		}
		for _, a := range it.Attrs {
			switch strings.ToLower(a.Name) {
			case "seeders":
				r.Seeders, _ = strconv.Atoi(a.Value)
			case "peers":
				r.Peers, _ = strconv.Atoi(a.Value)
			case "grabs":
				r.Grabs, _ = strconv.Atoi(a.Value)
			case "size":
				if r.Size == 0 {
					r.Size, _ = strconv.ParseInt(a.Value, 10, 64)
				}
			case "downloadvolumefactor":
				r.DownloadVolume, _ = strconv.ParseFloat(a.Value, 64)
			case "uploadvolumefactor":
				r.UploadVolume, _ = strconv.ParseFloat(a.Value, 64)
			case "minimumratio", "minimumseedtime":
				if a.Value != "" && a.Value != "0" {
					r.HitAndRun = true
				}
			case "prowlarrindexer":
				if a.Value != "" {
					r.SiteName = a.Value
				}
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// FetchDirectRSS fetches enabled RSS sites from SQLite (filtered by RssSites when configured)
// and parses them using mpcore WASM ParseRSS.
func (s *Service) FetchDirectRSS(ctx context.Context) ([]SearchResult, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, name, rss_url, hr_hours FROM sites WHERE enabled = 1 AND rss_url != ''`)
	if err != nil {
		return nil, err
	}
	type rssSite struct {
		id   string
		name string
		url  string
		hr   int
	}
	var sites []rssSite
	for rows.Next() {
		var rs rssSite
		if err := rows.Scan(&rs.id, &rs.name, &rs.url, &rs.hr); err == nil {
			sites = append(sites, rs)
		}
	}
	_ = rows.Close()

	// Honor RssSites setting when non-empty (closes rows first to avoid single-connection SQLite deadlock).
	rssFilter := s.parseSettingSiteFilter(ctx, "RssSites")

	var all []SearchResult
	for _, rs := range sites {
		if len(rssFilter) > 0 && !rssFilter[strings.ToLower(rs.id)] && !rssFilter[numericSiteID(rs.id)] && !rssFilter[strings.ToLower(rs.name)] {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rs.url, nil)
		if err != nil {
			continue
		}
		resp, err := s.client.Do(req)
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if s.pool == nil {
			continue
		}
		items, err := s.pool.ParseRSS(ctx, string(raw), 100)
		if err != nil {
			continue
		}
		for _, it := range items {
			all = append(all, SearchResult{
				SiteID:         rs.id,
				SiteName:       rs.name,
				Title:          it.Title,
				Description:    it.Description,
				Enclosure:      it.Enclosure,
				PageURL:        it.Link,
				Size:           it.Size,
				PubDate:        it.PubDate,
				DownloadVolume: 1,
				UploadVolume:   1,
				HitAndRun:      rs.hr > 0,
			})
		}
	}
	return all, nil
}

func (s *Service) parseSettingSiteFilter(ctx context.Context, settingKey string) map[string]bool {
	if s.store == nil {
		return nil
	}
	raw, ok, _ := s.store.GetSetting(ctx, settingKey)
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" || raw == "[]" || raw == "null" {
		return nil
	}
	want := map[string]bool{}
	add := func(v string) {
		t := strings.TrimSpace(v)
		if t == "" {
			return
		}
		want[strings.ToLower(t)] = true
		if n := numericSiteID(t); n != "" {
			want[n] = true
			want["mp3-site-"+n] = true
		}
	}
	var list []any
	if json.Unmarshal([]byte(raw), &list) == nil {
		for _, item := range list {
			switch tv := item.(type) {
			case float64:
				add(strconv.Itoa(int(tv)))
			case string:
				add(tv)
			}
		}
	}
	return want
}

// ApplySearchRules filters and sorts manual search candidates using SearchFilterRuleGroups
// (with legacy SearchFilterRules fallback) and TorrentsPriority.
// When search rules are configured, WASM filtering fails closed rather than leaking unfiltered results.
func (s *Service) ApplySearchRules(ctx context.Context, results []SearchResult) ([]SearchResult, error) {
	if len(results) == 0 || s.store == nil {
		return results, nil
	}
	readList := func(key string) []string {
		raw, ok, _ := s.store.GetSetting(ctx, key)
		raw = strings.TrimSpace(raw)
		if !ok || raw == "" || raw == "[]" || raw == "null" {
			return nil
		}
		var list []string
		if json.Unmarshal([]byte(raw), &list) == nil {
			out := make([]string, 0, len(list))
			for _, item := range list {
				if t := strings.TrimSpace(item); t != "" {
					out = append(out, t)
				}
			}
			return out
		}
		return []string{raw}
	}

	rules := readList("SearchFilterRuleGroups")
	if len(rules) == 0 {
		rules = readList("SearchFilterRules")
	}
	out := results
	if len(rules) > 0 {
		filtered, err := s.FilterWithWASM(ctx, out, rules)
		if err != nil {
			return nil, err
		}
		out = filtered
	}
	sortKeys := readList("TorrentsPriority")
	if len(sortKeys) > 0 && len(out) > 1 {
		out = SortByPriorityKeys(out, sortKeys)
	}
	return out, nil
}

// SortByPriorityKeys stably sorts torrent candidates by MP3/YoMuse TorrentsPriority keys.
// "torrent" compares WASM filter rule priority (PriOrder) rather than raw byte size so large
// multi-season packs never jump ahead when rule priority is tied or unset.
func SortByPriorityKeys(items []SearchResult, keys []string) []SearchResult {
	if len(items) <= 1 || len(keys) == 0 {
		return items
	}
	sorted := append([]SearchResult(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		for _, rawKey := range keys {
			switch strings.ToLower(strings.TrimSpace(rawKey)) {
			case "torrent":
				if a.PriOrder != b.PriOrder {
					return a.PriOrder > b.PriOrder
				}
			case "seeder":
				if a.Seeders != b.Seeders {
					return a.Seeders > b.Seeders
				}
			case "upload":
				if a.DownloadVolume != b.DownloadVolume {
					return a.DownloadVolume < b.DownloadVolume
				}
				if a.UploadVolume != b.UploadVolume {
					return a.UploadVolume > b.UploadVolume
				}
			case "size":
				if a.Size != b.Size {
					return a.Size > b.Size
				}
			case "site":
				if a.SiteName != b.SiteName {
					return a.SiteName < b.SiteName
				}
			}
		}
		return false
	})
	return sorted
}

// FilterWithWASM applies priority/filter rules via mpcore WASM and fails closed on errors or zero matches.
func (s *Service) FilterWithWASM(ctx context.Context, results []SearchResult, rules []string) ([]SearchResult, error) {
	if len(results) == 0 || len(rules) == 0 {
		return results, nil
	}
	if s.pool == nil {
		return nil, fmt.Errorf("WASM 过滤引擎未加载，已拒绝放行未过滤种子")
	}
	ruleSpecs := s.loadRuleSpecs(ctx)
	expandedRules := rules
	if s.store != nil {
		if rawGroups, ok, _ := s.store.GetSetting(ctx, "FilterRuleGroups"); ok && strings.TrimSpace(rawGroups) != "" {
			expandedRules = mpcore.ExpandFilterRuleGroups(rules, rawGroups)
		}
	}
	for _, expr := range expandedRules {
		if err := mpcore.ValidateRuleExpression(expr, ruleSpecs); err != nil {
			msg := fmt.Sprintf("过滤规则校验失败（已拦截，返回 0 条）: %v", err)
			s.emitLog("WARN", msg)
			return nil, fmt.Errorf("%s", msg)
		}
	}
	torrents := make([]mpcore.TorrentInput, len(results))
	for i, r := range results {
		dlFactor := r.DownloadVolume
		torrents[i] = mpcore.TorrentInput{
			Title:                r.Title,
			Description:          r.Description,
			Labels:               r.Labels,
			SiteName:             r.SiteName,
			Size:                 float64(r.Size),
			Seeders:              int64(r.Seeders),
			DownloadVolumeFactor: &dlFactor,
		}
	}
	out, err := s.pool.FilterTorrents(
		ctx,
		[]mpcore.FilterGroup{{Name: "default", RuleString: strings.Join(expandedRules, " > ")}},
		ruleSpecs,
		torrents,
		nil,
		false,
	)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(out.Matches, func(i, j int) bool {
		return out.Matches[i].Priority > out.Matches[j].Priority
	})
	filtered := make([]SearchResult, 0, len(out.Matches))
	for _, m := range out.Matches {
		if m.Index >= 0 && m.Index < len(results) {
			item := results[m.Index]
			item.PriOrder = m.Priority
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

func (s *Service) loadRuleSpecs(ctx context.Context) map[string]mpcore.RuleSpec {
	if s.store == nil {
		return mpcore.BuiltinRuleSpecs()
	}
	rawCustom, _, _ := s.store.GetSetting(ctx, "CustomFilterRules")
	rawLegacy, _, _ := s.store.GetSetting(ctx, "FilterRules")
	return mpcore.LoadEffectiveRuleSpecs(rawCustom, rawLegacy)
}

// Pool exposes the WASM pool for downstream title/season verification in subscribe.
func (s *Service) Pool() *mpcore.Pool { return s.pool }
