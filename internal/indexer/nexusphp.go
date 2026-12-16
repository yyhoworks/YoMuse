package indexer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type searchSiteTarget struct {
	ID      string
	NumID   string
	Name    string
	BaseURL string
	RSSURL  string
	Cookie  string
	UA      string
	APIKey  string
	Proxy   bool
	Pri     int
}

var (
	directSiteClient = &http.Client{
		Timeout: 12 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        32,
			MaxIdleConnsPerHost: 6,
			IdleConnTimeout:     30 * time.Second,
		},
	}
	proxyClientMu    sync.Mutex
	proxyClientCache = map[string]*http.Client{}
)

func numericSiteID(id string) string {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(id, "mp3-site-") {
		return strings.TrimPrefix(id, "mp3-site-")
	}
	if rePlainInt.MatchString(id) {
		return id
	}
	return ""
}

func (s *Service) parseSelectedSiteFilter(ctx context.Context, requestedSites string) map[string]bool {
	want := map[string]bool{}
	add := func(raw string) {
		v := strings.TrimSpace(raw)
		if v == "" {
			return
		}
		want[strings.ToLower(v)] = true
		if n := numericSiteID(v); n != "" {
			want[n] = true
			want["mp3-site-"+n] = true
		}
	}
	if strings.TrimSpace(requestedSites) != "" {
		for _, p := range strings.Split(requestedSites, ",") {
			add(p)
		}
		return want
	}
	if raw, ok, _ := s.store.GetSetting(ctx, "IndexerSites"); ok && strings.TrimSpace(raw) != "" {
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
	}
	return want
}

func (s *Service) loadSearchSites(ctx context.Context, requestedSites string) []searchSiteTarget {
	// Close SQLite rows before calling GetSetting to avoid deadlocking the single-connection pool.
	rows, err := s.store.DB().QueryContext(ctx, `
		SELECT id, name, rss_url FROM sites WHERE enabled = 1 ORDER BY name ASC
	`)
	if err != nil {
		return nil
	}
	type rawSite struct {
		id     string
		name   string
		rssURL string
	}
	var rawSites []rawSite
	for rows.Next() {
		var rs rawSite
		if rows.Scan(&rs.id, &rs.name, &rs.rssURL) == nil {
			rawSites = append(rawSites, rs)
		}
	}
	_ = rows.Close()

	filter := s.parseSelectedSiteFilter(ctx, requestedSites)
	var out []searchSiteTarget
	for _, rs := range rawSites {
		id, name, rssURL := rs.id, rs.name, rs.rssURL
		numID := numericSiteID(id)
		if len(filter) > 0 && !filter[strings.ToLower(id)] && !filter[numID] && !filter[strings.ToLower(name)] {
			continue
		}
		var meta struct {
			URL    string `json:"url"`
			UA     string `json:"ua"`
			Proxy  bool   `json:"proxy"`
			APIKey string `json:"apikey"`
			Token  string `json:"token"`
			Pri    int    `json:"pri"`
		}
		if rawMeta, ok, _ := s.store.GetSetting(ctx, "site_meta:"+id); ok && strings.TrimSpace(rawMeta) != "" {
			_ = json.Unmarshal([]byte(rawMeta), &meta)
		}
		siteURL, _, _ := s.store.GetSetting(ctx, "SITE_URL_"+id)
		if strings.TrimSpace(siteURL) == "" {
			siteURL = meta.URL
		}
		siteURL = strings.TrimRight(strings.TrimSpace(siteURL), "/")
		cookie, _, _ := s.store.GetSetting(ctx, "SITE_COOKIE_"+id)
		cookie = strings.TrimSpace(cookie)
		apiKey := strings.TrimSpace(meta.APIKey)
		if apiKey == "" {
			apiKey = strings.TrimSpace(meta.Token)
		}
		if siteURL == "" || (cookie == "" && apiKey == "") {
			continue
		}
		out = append(out, searchSiteTarget{
			ID:      id,
			NumID:   numID,
			Name:    name,
			BaseURL: siteURL,
			RSSURL:  strings.TrimSpace(rssURL),
			Cookie:  cookie,
			UA:      strings.TrimSpace(meta.UA),
			APIKey:  apiKey,
			Proxy:   meta.Proxy,
			Pri:     meta.Pri,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		pi, pj := out[i].Pri, out[j].Pri
		if pi == 0 {
			pi = 999
		}
		if pj == 0 {
			pj = 999
		}
		if pi != pj {
			return pi < pj
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (s *Service) siteHTTPClient(ctx context.Context, useProxy bool) *http.Client {
	if !useProxy {
		return directSiteClient
	}
	proxyHost, _, _ := s.store.GetSetting(ctx, "PROXY_HOST")
	raw := strings.TrimSpace(proxyHost)
	if raw == "" {
		return directSiteClient
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	pu, err := url.Parse(raw)
	if err != nil || pu.Host == "" {
		return directSiteClient
	}
	key := pu.String()
	proxyClientMu.Lock()
	defer proxyClientMu.Unlock()
	if cl, ok := proxyClientCache[key]; ok {
		return cl
	}
	cl := &http.Client{
		Timeout: 12 * time.Second,
		Transport: &http.Transport{
			Proxy:               http.ProxyURL(pu),
			MaxIdleConns:        32,
			MaxIdleConnsPerHost: 6,
			IdleConnTimeout:     30 * time.Second,
		},
	}
	proxyClientCache[key] = cl
	return cl
}

func (s *Service) searchOneSite(ctx context.Context, site searchSiteTarget, query, mediaType string) ([]SearchResult, error) {
	if site.APIKey != "" && strings.Contains(strings.ToLower(site.BaseURL), "api.") {
		if res, err := s.searchJSONTorrentAPI(ctx, site, query, mediaType); err == nil {
			return res, nil
		}
	}
	return s.searchNexusPHPSite(ctx, site, query)
}

func (s *Service) searchJSONTorrentAPI(ctx context.Context, site searchSiteTarget, query, mediaType string) ([]SearchResult, error) {
	mode := "normal"
	switch mediaType {
	case "电影", "movie":
		mode = "movie"
	case "电视剧", "tv":
		mode = "tvshow"
	}
	payload, _ := json.Marshal(map[string]any{
		"mode":       mode,
		"keyword":    query,
		"pageNumber": 1,
		"pageSize":   50,
	})
	endpoint := strings.TrimRight(site.BaseURL, "/") + "/api/torrent/search"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", site.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := s.siteHTTPClient(ctx, site.Proxy)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s api http %d", site.Name, resp.StatusCode)
	}
	var body struct {
		Data struct {
			Data []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				SmallDescr  string `json:"smallDescr"`
				DownloadURL string `json:"downloadUrl"`
				Size        string `json:"size"`
				CreatedDate string `json:"createdDate"`
				Status      struct {
					Seeders  string `json:"seeders"`
					Leechers string `json:"leechers"`
					Times    string `json:"timesCompleted"`
					Discount string `json:"discount"`
				} `json:"status"`
			} `json:"data"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return nil, err
	}
	out := make([]SearchResult, 0, len(body.Data.Data))
	siteNumID, _ := strconv.Atoi(site.NumID)
	for _, it := range body.Data.Data {
		sizeVal, _ := strconv.ParseInt(strings.TrimSpace(it.Size), 10, 64)
		seeders, _ := strconv.Atoi(strings.TrimSpace(it.Status.Seeders))
		peers, _ := strconv.Atoi(strings.TrimSpace(it.Status.Leechers))
		grabs, _ := strconv.Atoi(strings.TrimSpace(it.Status.Times))
		dlVol, upVol := 1.0, 1.0
		switch strings.ToUpper(strings.TrimSpace(it.Status.Discount)) {
		case "FREE":
			dlVol = 0
		case "_2X_FREE":
			dlVol, upVol = 0, 2
		case "PERCENT_50":
			dlVol = 0.5
		case "PERCENT_30":
			dlVol = 0.3
		case "_2X":
			upVol = 2
		}
		out = append(out, SearchResult{
			Site:           siteNumID,
			SiteName:       site.Name,
			Title:          strings.TrimSpace(it.Name),
			Description:    strings.TrimSpace(it.SmallDescr),
			PageURL:        strings.TrimRight(site.BaseURL, "/") + "/detail/" + it.ID,
			Enclosure:      strings.TrimSpace(it.DownloadURL),
			Size:           sizeVal,
			Seeders:        seeders,
			Peers:          peers,
			Grabs:          grabs,
			PubDate:        strings.TrimSpace(it.CreatedDate),
			DownloadVolume: dlVol,
			UploadVolume:   upVol,
		})
	}
	return out, nil
}

func (s *Service) searchNexusPHPSite(ctx context.Context, site searchSiteTarget, query string) ([]SearchResult, error) {
	q := url.Values{
		"incldead":    {"1"},
		"search_area": {"0"},
		"notnewword":  {"1"},
	}
	if strings.TrimSpace(query) != "" {
		q.Set("search", strings.TrimSpace(query))
	}
	searchURL := site.BaseURL + "/torrents.php?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, searchURL, nil)
	if err != nil {
		return nil, err
	}
	ua := site.UA
	if ua == "" {
		ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Referer", site.BaseURL+"/torrents.php")
	if site.Cookie != "" {
		req.Header.Set("Cookie", site.Cookie)
	}
	client := s.siteHTTPClient(ctx, site.Proxy)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s http %d", site.Name, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	passkey := ""
	if m := rePasskeyParam.FindStringSubmatch(site.RSSURL); len(m) == 2 {
		passkey = m[1]
	}
	items := parseNexusPHPTorrentsHTML(string(raw), site.Name, site.BaseURL, passkey)
	if siteNumID, err := strconv.Atoi(site.NumID); err == nil && siteNumID > 0 {
		for i := range items {
			items[i].Site = siteNumID
		}
	}
	return items, nil
}

// SearchAll queries configured Prowlarr (if any) and enabled NexusPHP/PT sites concurrently.
func (s *Service) SearchAll(ctx context.Context, query, mediaType string, tmdbID int, requestedSites string, onBatch func(siteName string, doneCount, totalCount int, batch []SearchResult)) ([]SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	sites := s.loadSearchSites(ctx, requestedSites)
	hasProwlarr := false
	if host, ok, _ := s.store.GetSetting(ctx, "PROWLARR_HOST"); ok && strings.TrimSpace(host) != "" {
		if key, _, _ := s.store.GetSetting(ctx, "PROWLARR_API_KEY"); strings.TrimSpace(key) != "" {
			hasProwlarr = true
		}
	}

	totalTasks := len(sites)
	if hasProwlarr {
		totalTasks++
	}
	if totalTasks == 0 {
		return nil, nil
	}

	var (
		mu        sync.Mutex
		wg        sync.WaitGroup
		combined  []SearchResult
		doneCnt   int
		succeeded int
		firstErr  error
		sem       = make(chan struct{}, 6)
	)

	record := func(name string, items []SearchResult, err error) {
		mu.Lock()
		doneCnt++
		curDone := doneCnt
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
		} else {
			succeeded++
		}
		combined = append(combined, items...)
		cb := onBatch
		mu.Unlock()
		if cb != nil {
			cb(name, curDone, totalTasks, items)
		}
	}

	if hasProwlarr {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := s.SearchProwlarr(ctx, query, mediaType, tmdbID)
			record("Prowlarr", items, err)
		}()
	}

	for _, site := range sites {
		wg.Add(1)
		go func(st searchSiteTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			siteCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			items, err := s.searchOneSite(siteCtx, st, query, mediaType)
			record(st.Name, items, err)
		}(site)
	}
	wg.Wait()

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	// Deduplicate by enclosure/page_url and sort by seeders desc.
	seen := make(map[string]bool, len(combined))
	dedup := make([]SearchResult, 0, len(combined))
	for _, r := range combined {
		key := r.Enclosure
		if key == "" {
			key = r.SiteName + "|" + r.Title
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		dedup = append(dedup, r)
	}
	sort.SliceStable(dedup, func(i, j int) bool {
		if dedup[i].Seeders != dedup[j].Seeders {
			return dedup[i].Seeders > dedup[j].Seeders
		}
		return dedup[i].Size > dedup[j].Size
	})
	if succeeded == 0 && firstErr != nil {
		return nil, firstErr
	}
	return dedup, nil
}
