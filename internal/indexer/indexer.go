package indexer

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMovie/internal/mpcore"
	"github.com/yyhoworks/YoMovie/internal/store"
)

// SearchResult represents one torrent candidate returned by Prowlarr Torznab or direct RSS.
type SearchResult struct {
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
	HitAndRun      bool    `json:"hit_and_run"`
}

// Service aggregates Prowlarr Torznab search + direct RSS feeds and filters via mpcore WASM.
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

// SearchProwlarr queries Prowlarr's aggregated Torznab endpoint (/1/api or configured URL).
func (s *Service) SearchProwlarr(ctx context.Context, query, mediaType string, tmdbID int) ([]SearchResult, error) {
	host, ok, _ := s.store.GetSetting(ctx, "PROWLARR_HOST")
	apiKey, _, _ := s.store.GetSetting(ctx, "PROWLARR_API_KEY")
	if !ok || strings.TrimSpace(host) == "" || strings.TrimSpace(apiKey) == "" {
		return nil, nil
	}
	base := strings.TrimRight(strings.TrimSpace(host), "/")
	q := url.Values{"apikey": {strings.TrimSpace(apiKey)}, "t": {"search"}, "q": {query}}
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
	// Prowlarr exposes aggregate Torznab at /9696/api/v1/indexer/0/newznab or /api/v1/search; support standard Torznab URL directly.
	endpoint := base
	if !strings.Contains(base, "/api") {
		endpoint = base + "/api/v1/indexer/0/newznab"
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
		return nil, fmt.Errorf("Prowlarr HTTP %d", resp.StatusCode)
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
			SiteName:       "Prowlarr",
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

// FilterWithWASM applies user priority rule groups via mpcore WASM FilterTorrents.
func (s *Service) FilterWithWASM(ctx context.Context, results []SearchResult, rules []string) []SearchResult {
	if s.pool == nil || len(results) == 0 || len(rules) == 0 {
		return results
	}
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
		nil,
		torrents,
		nil,
		false,
	)
	if err != nil || len(out.Matches) == 0 {
		return results
	}
	filtered := make([]SearchResult, 0, len(out.Matches))
	for _, m := range out.Matches {
		if m.Index >= 0 && m.Index < len(results) {
			filtered = append(filtered, results[m.Index])
		}
	}
	return filtered
}

// RegisterRoutes mounts /api/v1/search/* endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/search/title", s.handleSearchTitle)
	mux.HandleFunc("GET /api/v1/search/media/{id}", s.handleSearchMedia)
	mux.HandleFunc("GET /api/v1/search/last", s.handleSearchLast)
}

func (s *Service) handleSearchTitle(w http.ResponseWriter, r *http.Request) {
	kw := strings.TrimSpace(r.URL.Query().Get("keyword"))
	if kw == "" {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": []SearchResult{}})
		return
	}
	res, err := s.SearchProwlarr(r.Context(), kw, "", 0)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": err.Error(), "data": []SearchResult{}})
		return
	}
	s.setLast(res)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": res})
}

func (s *Service) handleSearchMedia(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.PathValue("id"), "tmdb:")
	tmdbID, _ := strconv.Atoi(idStr)
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	mt := r.URL.Query().Get("mtype")
	res, err := s.SearchProwlarr(r.Context(), title, mt, tmdbID)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": err.Error(), "data": []SearchResult{}})
		return
	}
	s.setLast(res)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": res})
}

func (s *Service) handleSearchLast(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	cp := make([]SearchResult, len(s.lastResult))
	copy(cp, s.lastResult)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, cp)
}

func (s *Service) setLast(res []SearchResult) {
	s.mu.Lock()
	s.lastResult = res
	s.mu.Unlock()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
