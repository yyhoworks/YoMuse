package indexer

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// SearchResult represents one torrent candidate returned by Prowlarr or direct RSS.
type SearchResult struct {
	Site           int     `json:"site,omitempty"`
	SiteName       string  `json:"site_name"`
	Title          string  `json:"title"`
	Description    string  `json:"description,omitempty"`
	Enclosure      string  `json:"enclosure"`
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
}

// Service aggregates Prowlarr REST/Torznab search + direct RSS feeds and filters via mpcore WASM.
type Service struct {
	store  *store.Store
	pool   *mpcore.Pool
	client *http.Client

	mu         sync.Mutex
	lastResult []SearchResult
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

// FetchDirectRSS fetches enabled RSS sites from SQLite and parses them using mpcore WASM ParseRSS.
func (s *Service) FetchDirectRSS(ctx context.Context) ([]SearchResult, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT name, rss_url, hr_hours FROM sites WHERE enabled = 1 AND rss_url != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type rssSite struct {
		name string
		url  string
		hr   int
	}
	var sites []rssSite
	for rows.Next() {
		var rs rssSite
		if err := rows.Scan(&rs.name, &rs.url, &rs.hr); err == nil {
			sites = append(sites, rs)
		}
	}
	var all []SearchResult
	for _, rs := range sites {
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

// FilterWithWASM applies priority/filter rules via mpcore WASM and fails closed on errors or zero matches.
func (s *Service) FilterWithWASM(ctx context.Context, results []SearchResult, rules []string) ([]SearchResult, error) {
	if len(results) == 0 || len(rules) == 0 {
		return results, nil
	}
	if s.pool == nil {
		return nil, fmt.Errorf("WASM 过滤引擎未加载，已拒绝放行未过滤种子")
	}
	ruleSpecs := s.loadRuleSpecs(ctx)
	torrents := make([]mpcore.TorrentInput, len(results))
	for i, r := range results {
		dlFactor := r.DownloadVolume
		torrents[i] = mpcore.TorrentInput{
			Title:                r.Title,
			Description:          r.Description,
			SiteName:             r.SiteName,
			Size:                 float64(r.Size),
			Seeders:              int64(r.Seeders),
			DownloadVolumeFactor: &dlFactor,
		}
	}
	out, err := s.pool.FilterTorrents(
		ctx,
		[]mpcore.FilterGroup{{Name: "default", RuleString: strings.Join(rules, " > ")}},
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
			filtered = append(filtered, results[m.Index])
		}
	}
	return filtered, nil
}

func (s *Service) loadRuleSpecs(ctx context.Context) map[string]mpcore.RuleSpec {
	zero := 0.0
	specs := map[string]mpcore.RuleSpec{
		"4K":         {Includes: []string{`2160p|4K|UHD`}},
		"2160P":      {Includes: []string{`2160p|4K`}},
		"1080P":      {Includes: []string{`1080p|1080i`}},
		"720P":       {Includes: []string{`720p`}},
		"H265":       {Includes: []string{`H\.?265|HEVC|x265`}},
		"H264":       {Includes: []string{`H\.?264|AVC|x264`}},
		"HDR":        {Includes: []string{`HDR|HDR10`}},
		"DV":         {Includes: []string{`Dolby\.?Vision|\bDV\b|DoVi`}},
		"REMUX":      {Includes: []string{`REMUX`}},
		"CHINESE":    {Includes: []string{`CHS|CHT|中字|简繁|国语`}},
		"FREE":       {DownloadFactor: &zero},
		"FULLSEASON": {Includes: []string{`全集|Complete|S\d{2}(?:\s|$|\.)`}, Excludes: []string{`S\d{2}E\d{2}\b`}},
	}
	if s.store == nil {
		return specs
	}
	for _, key := range []string{"CustomFilterRules", "FilterRules"} {
		if raw, ok, _ := s.store.GetSetting(ctx, key); ok && strings.TrimSpace(raw) != "" {
			var custom map[string]mpcore.RuleSpec
			if json.Unmarshal([]byte(raw), &custom) == nil {
				for k, v := range custom {
					specs[k] = v
				}
			}
		}
	}
	return specs
}

// Pool exposes the WASM pool for downstream title/season verification in subscribe.
func (s *Service) Pool() *mpcore.Pool { return s.pool }

var (
	reMetaPix    = regexp.MustCompile(`(?i)\b(2160p|4k|1080p|1080i|720p|480p)\b`)
	reMetaType   = regexp.MustCompile(`(?i)\b(REMUX|Blu-?Ray|WEB-?DL|WEBRip|HDTV|DVDRip|BDRip)\b`)
	reMetaCodec  = regexp.MustCompile(`(?i)\b(H\.?265|x265|HEVC|H\.?264|x264|AVC|AV1|VP9)\b`)
	reMetaSE     = regexp.MustCompile(`(?i)\b(S\d{1,2}(?:E\d{1,3}(?:-E?\d{1,3})?)?|E\d{1,3}(?:-E?\d{1,3})?)\b`)
	reMetaTeam   = regexp.MustCompile(`-([A-Za-z0-9@]{2,20})(?:\.[a-z0-9]{2,4})?$`)
	reCleanSplit = regexp.MustCompile(`(?i)\b(S\d{1,2}(?:E\d{1,3})?|(?:19|20)\d{2}|2160p|4k|1080p|720p|WEB-?DL|Blu-?Ray|REMUX|HDTV)\b`)
)

func fallbackCleanTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if loc := reCleanSplit.FindStringIndex(s); loc != nil && loc[0] > 0 {
		s = s[:loc[0]]
	}
	s = strings.NewReplacer(".", " ", "_", " ").Replace(s)
	s = strings.Trim(strings.TrimSpace(s), "-–—:|/()[]")
	if s == "" {
		return strings.TrimSpace(raw)
	}
	return strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
}

func formatMetaSeasonEpisode(mr mpcore.MetaResult) string {
	var parts []string
	if mr.BeginSeason != nil && *mr.BeginSeason > 0 {
		if mr.EndSeason != nil && *mr.EndSeason > *mr.BeginSeason {
			parts = append(parts, fmt.Sprintf("S%02d-S%02d", *mr.BeginSeason, *mr.EndSeason))
		} else {
			parts = append(parts, fmt.Sprintf("S%02d", *mr.BeginSeason))
		}
	}
	if mr.BeginEpisode != nil && *mr.BeginEpisode > 0 {
		if mr.EndEpisode != nil && *mr.EndEpisode > *mr.BeginEpisode {
			parts = append(parts, fmt.Sprintf("E%02d-E%02d", *mr.BeginEpisode, *mr.EndEpisode))
		} else {
			parts = append(parts, fmt.Sprintf("E%02d", *mr.BeginEpisode))
		}
	}
	return strings.Join(parts, " ")
}

func buildMetaInfo(r SearchResult, parsed *mpcore.MetaResult) map[string]any {
	pix := ""
	resType := ""
	edition := ""
	codec := ""
	audio := ""
	webSrc := ""
	se := ""
	team := ""
	year := ""
	mtype := ""
	cnName := ""
	enName := ""
	cleanName := ""

	if parsed != nil {
		cnName = strings.TrimSpace(parsed.CNName)
		enName = strings.TrimSpace(parsed.ENName)
		cleanName = cnName
		if cleanName == "" {
			cleanName = enName
		}
		year = strings.TrimSpace(parsed.Year)
		mtype = strings.TrimSpace(parsed.MediaType)
		pix = strings.TrimSpace(parsed.ResourcePix)
		resType = strings.TrimSpace(parsed.ResourceType)
		if eff := strings.TrimSpace(parsed.ResourceEffect); eff != "" && resType != "" {
			edition = resType + " " + eff
		} else if resType != "" {
			edition = resType
		} else {
			edition = eff
		}
		codec = strings.TrimSpace(parsed.VideoEncode)
		audio = strings.TrimSpace(parsed.AudioEncode)
		webSrc = strings.TrimSpace(parsed.WebSource)
		team = strings.TrimSpace(parsed.ResourceTeam)
		se = formatMetaSeasonEpisode(*parsed)
	}

	if cleanName == "" {
		cleanName = fallbackCleanTitle(r.Title)
	}
	if pix == "" {
		if m := reMetaPix.FindStringSubmatch(r.Title); len(m) == 2 {
			pix = strings.ToLower(m[1])
			if pix == "4k" {
				pix = "2160p"
			}
		}
	}
	if resType == "" {
		if m := reMetaType.FindStringSubmatch(r.Title); len(m) == 2 {
			resType = m[1]
		}
	}
	if edition == "" {
		edition = resType
	}
	if codec == "" {
		if m := reMetaCodec.FindStringSubmatch(r.Title); len(m) == 2 {
			codec = strings.ToUpper(m[1])
		}
	}
	if se == "" {
		if m := reMetaSE.FindStringSubmatch(r.Title); len(m) == 2 {
			se = strings.ToUpper(m[1])
		}
	}
	if team == "" {
		if m := reMetaTeam.FindStringSubmatch(strings.TrimSpace(r.Title)); len(m) == 2 {
			team = m[1]
		}
	}

	return map[string]any{
		"isfile":         false,
		"org_string":     r.Title,
		"name":           cleanName,
		"title":          cleanName,
		"cn_name":        cnName,
		"en_name":        enName,
		"year":           year,
		"type":           mtype,
		"subtitle":       r.Description,
		"resource_pix":   pix,
		"resource_type":  resType,
		"video_encode":   codec,
		"audio_encode":   audio,
		"web_source":     webSrc,
		"season_episode": se,
		"resource_team":  team,
		"edition":        edition,
	}
}

func (s *Service) toContextCards(ctx context.Context, list []SearchResult) []map[string]any {
	var parsedBatch []mpcore.MetaResult
	if s.pool != nil && len(list) > 0 {
		items := make([]mpcore.MetaItem, len(list))
		for i, r := range list {
			items[i] = mpcore.MetaItem{
				Title:    r.Title,
				Subtitle: r.Description,
				IsFile:   false,
			}
		}
		if batch, err := s.pool.ParseMetaBatch(ctx, items); err == nil && len(batch) == len(list) {
			parsedBatch = batch
		}
	}

	out := make([]map[string]any, 0, len(list))
	for i, r := range list {
		if r.VolumeFactor == "" {
			r.VolumeFactor = formatVolumeFactor(r.DownloadVolume, r.UploadVolume)
		}
		var parsed *mpcore.MetaResult
		if i < len(parsedBatch) {
			parsed = &parsedBatch[i]
		}
		out = append(out, map[string]any{
			"torrent_info": r,
			"meta_info":    buildMetaInfo(r, parsed),
			"media_info":   map[string]any{},
		})
	}
	return out
}

// RegisterRoutes mounts /api/v1/search/* endpoints (JSON + SSE stream).
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/search/title", s.handleSearchTitle)
	mux.HandleFunc("GET /api/v1/search/title/stream", s.handleSearchTitleStream)
	mux.HandleFunc("GET /api/v1/search/media/{id}", s.handleSearchMedia)
	mux.HandleFunc("GET /api/v1/search/media/{id}/stream", s.handleSearchMediaStream)
	mux.HandleFunc("GET /api/v1/search/last", s.handleSearchLast)
	mux.HandleFunc("GET /api/v1/site/resource/{id}", s.handleBrowseSiteResources)
}

func (s *Service) handleSearchTitle(w http.ResponseWriter, r *http.Request) {
	kw := strings.TrimSpace(r.URL.Query().Get("keyword"))
	if kw == "" {
		httpx.OK(w, []any{})
		return
	}
	mt := strings.TrimSpace(r.URL.Query().Get("mtype"))
	sites := strings.TrimSpace(r.URL.Query().Get("sites"))
	res, err := s.SearchAll(r.Context(), kw, mt, 0, sites, nil)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.setLast(res)
	httpx.OK(w, s.toContextCards(r.Context(), res))
}

func (s *Service) handleSearchMedia(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.PathValue("id"), "tmdb:")
	tmdbID, _ := strconv.Atoi(idStr)
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	mt := r.URL.Query().Get("mtype")
	sites := strings.TrimSpace(r.URL.Query().Get("sites"))
	if season := strings.TrimSpace(r.URL.Query().Get("season")); season != "" && season != "0" {
		if n, err := strconv.Atoi(season); err == nil && n > 0 {
			title = fmt.Sprintf("%s S%02d", title, n)
		}
	}
	res, err := s.SearchAll(r.Context(), title, mt, tmdbID, sites, nil)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.setLast(res)
	httpx.OK(w, s.toContextCards(r.Context(), res))
}

func (s *Service) handleSearchLast(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cp := make([]SearchResult, len(s.lastResult))
	copy(cp, s.lastResult)
	s.mu.Unlock()
	httpx.OK(w, s.toContextCards(r.Context(), cp))
}

func (s *Service) handleBrowseSiteResources(w http.ResponseWriter, r *http.Request) {
	siteID := strings.TrimSpace(r.PathValue("id"))
	kw := strings.TrimSpace(r.URL.Query().Get("keyword"))
	if siteID == "" {
		httpx.OK(w, []any{})
		return
	}
	sites := s.loadSearchSites(r.Context(), siteID)
	if len(sites) == 0 {
		httpx.OK(w, []any{})
		return
	}
	siteCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	items, err := s.searchOneSite(siteCtx, sites[0], kw, "")
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	for i := range items {
		if items[i].VolumeFactor == "" {
			items[i].VolumeFactor = formatVolumeFactor(items[i].DownloadVolume, items[i].UploadVolume)
		}
	}
	httpx.OK(w, items)
}

func (s *Service) setLast(res []SearchResult) {
	s.mu.Lock()
	s.lastResult = res
	s.mu.Unlock()
}
