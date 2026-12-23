package transfer

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/store"
)

// CreditPerson mirrors MP3 v3 TmdbScraper director/actor metadata.
type CreditPerson struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Role        string `json:"role,omitempty"`
	ProfilePath string `json:"profile_path,omitempty"`
}

// SeasonDetailFetcher fetches raw TMDB /tv/{id}/season/{season} payload for MP3-aligned episode/season scraping.
type SeasonDetailFetcher func(ctx context.Context, tmdbID, season int) (map[string]any, error)

type nfoUniqueID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr"`
	Value   string `xml:",chardata"`
}

type nfoDirector struct {
	TmdbID string `xml:"tmdbid,attr,omitempty"`
	Name   string `xml:",chardata"`
}

type nfoActor struct {
	Name    string `xml:"name"`
	Type    string `xml:"type"`
	Role    string `xml:"role,omitempty"`
	TmdbID  int    `xml:"tmdbid,omitempty"`
	Thumb   string `xml:"thumb,omitempty"`
	Profile string `xml:"profile,omitempty"`
}

type movieNFO struct {
	XMLName       xml.Name      `xml:"movie"`
	TmdbID        int           `xml:"tmdbid,omitempty"`
	IMDbID        string        `xml:"imdbid,omitempty"`
	UniqueIDs     []nfoUniqueID `xml:"uniqueid,omitempty"`
	Plot          string        `xml:"plot,omitempty"`
	Outline       string        `xml:"outline,omitempty"`
	Directors     []nfoDirector `xml:"director,omitempty"`
	Actors        []nfoActor    `xml:"actor,omitempty"`
	Genres        []string      `xml:"genre,omitempty"`
	Rating        float64       `xml:"rating,omitempty"`
	Studios       []string      `xml:"studio,omitempty"`
	Countries     []string      `xml:"country,omitempty"`
	Runtime       int           `xml:"runtime,omitempty"`
	Title         string        `xml:"title"`
	OriginalTitle string        `xml:"originaltitle,omitempty"`
	Premiered     string        `xml:"premiered,omitempty"`
	Year          string        `xml:"year,omitempty"`
}

type tvshowNFO struct {
	XMLName       xml.Name      `xml:"tvshow"`
	TmdbID        int           `xml:"tmdbid,omitempty"`
	IMDbID        string        `xml:"imdbid,omitempty"`
	UniqueIDs     []nfoUniqueID `xml:"uniqueid,omitempty"`
	Plot          string        `xml:"plot,omitempty"`
	Outline       string        `xml:"outline,omitempty"`
	Directors     []nfoDirector `xml:"director,omitempty"`
	Actors        []nfoActor    `xml:"actor,omitempty"`
	Genres        []string      `xml:"genre,omitempty"`
	Rating        float64       `xml:"rating,omitempty"`
	Studios       []string      `xml:"studio,omitempty"`
	Countries     []string      `xml:"country,omitempty"`
	Runtime       int           `xml:"runtime,omitempty"`
	Title         string        `xml:"title"`
	OriginalTitle string        `xml:"originaltitle,omitempty"`
	Premiered     string        `xml:"premiered,omitempty"`
	Year          string        `xml:"year,omitempty"`
	Season        int           `xml:"season"`
	Episode       int           `xml:"episode"`
}

type seasonNFO struct {
	XMLName      xml.Name `xml:"season"`
	Plot         string   `xml:"plot,omitempty"`
	Outline      string   `xml:"outline,omitempty"`
	Title        string   `xml:"title"`
	Premiered    string   `xml:"premiered,omitempty"`
	ReleaseDate  string   `xml:"releasedate,omitempty"`
	Year         string   `xml:"year,omitempty"`
	SeasonNumber int      `xml:"seasonnumber"`
}

type episodeNFO struct {
	XMLName   xml.Name      `xml:"episodedetails"`
	UniqueIDs []nfoUniqueID `xml:"uniqueid,omitempty"`
	TmdbID    int           `xml:"tmdbid,omitempty"`
	Title     string        `xml:"title"`
	ShowTitle string        `xml:"showtitle,omitempty"`
	Plot      string        `xml:"plot,omitempty"`
	Outline   string        `xml:"outline,omitempty"`
	Aired     string        `xml:"aired,omitempty"`
	Year      string        `xml:"year,omitempty"`
	Season    int           `xml:"season"`
	Episode   int           `xml:"episode"`
	Rating    float64       `xml:"rating,omitempty"`
	Directors []nfoDirector `xml:"director,omitempty"`
	Actors    []nfoActor    `xml:"actor,omitempty"`
}

// buildUniqueIDs matches MP3 scraper.py::__gen_common_nfo: IMDb takes default="true" when present.
func buildUniqueIDs(tmdbID int, imdbID string) []nfoUniqueID {
	hasIMDb := strings.TrimSpace(imdbID) != ""
	var ids []nfoUniqueID
	if tmdbID > 0 {
		ids = append(ids, nfoUniqueID{Type: "tmdb", Default: !hasIMDb, Value: strconv.Itoa(tmdbID)})
	}
	if hasIMDb {
		ids = append(ids, nfoUniqueID{Type: "imdb", Default: true, Value: strings.TrimSpace(imdbID)})
	}
	return ids
}

func toNFODirectors(list []CreditPerson) []nfoDirector {
	out := make([]nfoDirector, 0, len(list))
	for _, d := range list {
		if strings.TrimSpace(d.Name) == "" {
			continue
		}
		idStr := ""
		if d.ID > 0 {
			idStr = strconv.Itoa(d.ID)
		}
		out = append(out, nfoDirector{TmdbID: idStr, Name: d.Name})
	}
	return out
}

func toNFOActors(list []CreditPerson) []nfoActor {
	out := make([]nfoActor, 0, len(list))
	for _, a := range list {
		if strings.TrimSpace(a.Name) == "" {
			continue
		}
		profURL := ""
		if a.ID > 0 {
			profURL = fmt.Sprintf("https://www.themoviedb.org/person/%d", a.ID)
		}
		out = append(out, nfoActor{
			Name:    a.Name,
			Type:    "Actor",
			Role:    a.Role,
			TmdbID:  a.ID,
			Thumb:   a.ProfilePath,
			Profile: profURL,
		})
	}
	return out
}

func writeXMLFile(path string, doc any) bool {
	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return false
	}
	payload := append([]byte(xml.Header), raw...)
	return os.WriteFile(path, payload, 0o644) == nil
}

func loadScrapingPolicies(ctx context.Context, st *store.Store) map[string]string {
	if st == nil {
		return nil
	}
	raw, ok, _ := st.GetSetting(ctx, "ScrapingSwitchs")
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" || raw == "{}" || raw == "null" {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		switch tv := v.(type) {
		case bool:
			if tv {
				out[k] = "missingOnly"
			} else {
				out[k] = "skip"
			}
		case string:
			if s := strings.TrimSpace(tv); s != "" {
				out[k] = s
			}
		}
	}
	return out
}

func shouldWriteScrapedAsset(policies map[string]string, key, destPath string) bool {
	pol := ""
	if policies != nil {
		pol = strings.ToLower(strings.TrimSpace(policies[key]))
	}
	switch pol {
	case "skip", "false", "off":
		return false
	case "overwrite", "upgrade":
		return true
	default: // missingOnly or unset
		_, err := os.Stat(destPath)
		return os.IsNotExist(err)
	}
}

// writeMediaMetadata translates MP3 v3 TmdbScraper (scraper.py) 1:1:
// writes movie.nfo / tvshow.nfo / season.nfo / episode.nfo (with episode's own TMDB ID when fetched)
// and scrapes poster.jpg, backdrop.jpg, seasonXX-poster.jpg, and <episode>-thumb.jpg, honoring ScrapingSwitchs.
func writeMediaMetadata(ctx context.Context, st *store.Store, client *http.Client, seasonFn SeasonDetailFetcher, dest string, req ManualRequest) (nfoWrote bool, posterWrote bool) {
	policies := loadScrapingPolicies(ctx, st)
	nfoPath := strings.TrimSuffix(dest, filepath.Ext(dest)) + ".nfo"
	year := sanitizeYear(req.Year)
	uids := buildUniqueIDs(req.TmdbID, req.IMDbID)
	dirs := toNFODirectors(req.Directors)
	actors := toNFOActors(req.Actors)
	plot := strings.TrimSpace(req.Overview)

	isTV := req.MediaType == "电视剧" || req.Season > 0 || req.Episode > 0
	var mainArtDir string
	if isTV {
		season := max(1, req.Season)
		ep := max(1, req.Episode)
		seasonDir := filepath.Dir(dest)
		showDir := filepath.Dir(seasonDir)
		mainArtDir = showDir

		var seasonRaw map[string]any
		var epInfo map[string]any
		if seasonFn != nil && req.TmdbID > 0 {
			if sr, err := seasonFn(ctx, req.TmdbID, season); err == nil && sr != nil {
				seasonRaw = sr
				epInfo = findEpisodeInSeason(sr, ep)
			}
		}

		// 1. Episode NFO (translated 1:1 from scraper.py::__gen_tv_episode_nfo_file).
		if shouldWriteScrapedAsset(policies, "episode_nfo", nfoPath) {
			epDoc := buildEpisodeNFO(epInfo, req, year, season, ep)
			nfoWrote = writeXMLFile(nfoPath, epDoc)
		}

		// 2. Episode thumb image (<video>-thumb.jpg).
		if still, _ := epInfo["still_path"].(string); still != "" {
			stillURL := tmdbImgURL("w780", still)
			thumbPath := strings.TrimSuffix(dest, filepath.Ext(dest)) + "-thumb" + imageExtOrJPG(still)
			if shouldWriteScrapedAsset(policies, "episode_thumb", thumbPath) {
				_ = downloadPosterImage(ctx, client, stillURL, thumbPath)
			}
		}

		// 3. Season NFO & seasonXX-poster.jpg (translated 1:1 from scraper.py::get_season_poster & __gen_tv_season_nfo_file).
		seasonNFOPath := filepath.Join(seasonDir, "season.nfo")
		if shouldWriteScrapedAsset(policies, "season_nfo", seasonNFOPath) {
			sTitle, _ := seasonRaw["name"].(string)
			if strings.TrimSpace(sTitle) == "" {
				sTitle = fmt.Sprintf("季 %d", season)
			}
			sAir, _ := seasonRaw["air_date"].(string)
			sYear := year
			if len(sAir) >= 4 {
				sYear = sAir[:4]
			}
			sPlot, _ := seasonRaw["overview"].(string)
			_ = writeXMLFile(seasonNFOPath, seasonNFO{
				Plot:         sPlot,
				Outline:      sPlot,
				Title:        sTitle,
				Premiered:    sAir,
				ReleaseDate:  sAir,
				Year:         sYear,
				SeasonNumber: season,
			})
		}
		if sPoster, _ := seasonRaw["poster_path"].(string); sPoster != "" {
			var sPosterName string
			if season == 0 {
				sPosterName = "season-specials-poster" + imageExtOrJPG(sPoster)
			} else {
				sPosterName = fmt.Sprintf("season%02d-poster%s", season, imageExtOrJPG(sPoster))
			}
			sPosterPath := filepath.Join(showDir, sPosterName)
			if shouldWriteScrapedAsset(policies, "season_poster", sPosterPath) {
				_ = downloadPosterImage(ctx, client, tmdbImgURL("w500", sPoster), sPosterPath)
			}
		}

		// 4. tvshow.nfo in series root folder (translated 1:1 from scraper.py::__gen_tv_nfo_file).
		tvshowPath := filepath.Join(showDir, "tvshow.nfo")
		if shouldWriteScrapedAsset(policies, "tv_nfo", tvshowPath) {
			_ = writeXMLFile(tvshowPath, tvshowNFO{
				TmdbID:        req.TmdbID,
				IMDbID:        strings.TrimSpace(req.IMDbID),
				UniqueIDs:     uids,
				Plot:          plot,
				Outline:       plot,
				Directors:     dirs,
				Actors:        actors,
				Genres:        req.Genres,
				Rating:        req.VoteAverage,
				Studios:       req.Studios,
				Countries:     req.OriginCountries,
				Runtime:       req.Runtime,
				Title:         req.Title,
				OriginalTitle: strings.TrimSpace(req.OriginalTitle),
				Premiered:     req.ReleaseDate,
				Year:          year,
				Season:        -1,
				Episode:       -1,
			})
		}
	} else {
		mainArtDir = filepath.Dir(dest)
		if shouldWriteScrapedAsset(policies, "movie_nfo", nfoPath) {
			mDoc := movieNFO{
				TmdbID:        req.TmdbID,
				IMDbID:        strings.TrimSpace(req.IMDbID),
				UniqueIDs:     uids,
				Plot:          plot,
				Outline:       plot,
				Directors:     dirs,
				Actors:        actors,
				Genres:        req.Genres,
				Rating:        req.VoteAverage,
				Studios:       req.Studios,
				Countries:     req.OriginCountries,
				Runtime:       req.Runtime,
				Title:         req.Title,
				OriginalTitle: strings.TrimSpace(req.OriginalTitle),
				Premiered:     req.ReleaseDate,
				Year:          year,
			}
			nfoWrote = writeXMLFile(nfoPath, mDoc)
		}
	}

	// 5. Main artwork: poster.jpg & backdrop.jpg (translated 1:1 from scraper.py::get_metadata_img).
	if mainArtDir != "" {
		posterKey := "movie_poster"
		backdropKey := "movie_backdrop"
		if isTV {
			posterKey = "tv_poster"
			backdropKey = "tv_backdrop"
		}
		if strings.HasPrefix(strings.TrimSpace(req.PosterPath), "http") {
			posterFile := filepath.Join(mainArtDir, "poster"+imageExtOrJPG(req.PosterPath))
			if shouldWriteScrapedAsset(policies, posterKey, posterFile) {
				posterWrote = downloadPosterImage(ctx, client, strings.TrimSpace(req.PosterPath), posterFile)
			}
		}
		if strings.HasPrefix(strings.TrimSpace(req.BackdropPath), "http") {
			backdropFile := filepath.Join(mainArtDir, "backdrop"+imageExtOrJPG(req.BackdropPath))
			if shouldWriteScrapedAsset(policies, backdropKey, backdropFile) {
				_ = downloadPosterImage(ctx, client, strings.TrimSpace(req.BackdropPath), backdropFile)
			}
		}
	}
	return nfoWrote, posterWrote
}

func findEpisodeInSeason(seasonRaw map[string]any, episode int) map[string]any {
	if seasonRaw == nil {
		return nil
	}
	eps, _ := seasonRaw["episodes"].([]any)
	for _, item := range eps {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if num, ok := m["episode_number"].(float64); ok && int(num) == episode {
			return m
		}
	}
	return nil
}

func buildEpisodeNFO(epInfo map[string]any, req ManualRequest, year string, season, ep int) episodeNFO {
	doc := episodeNFO{
		Title:     req.Title,
		ShowTitle: req.Title,
		Plot:      strings.TrimSpace(req.Overview),
		Outline:   strings.TrimSpace(req.Overview),
		Year:      year,
		Season:    season,
		Episode:   ep,
		Rating:    req.VoteAverage,
	}
	if epInfo == nil {
		if req.TmdbID > 0 {
			doc.TmdbID = req.TmdbID
			doc.UniqueIDs = buildUniqueIDs(req.TmdbID, req.IMDbID)
		}
		return doc
	}
	// Exact MP3 scraper.py behavior: use episode's own TMDB id so Emby/Jellyfin never overwrite episode identity.
	if epID, ok := epInfo["id"].(float64); ok && int(epID) > 0 {
		doc.TmdbID = int(epID)
		doc.UniqueIDs = []nfoUniqueID{{Type: "tmdb", Default: true, Value: strconv.Itoa(int(epID))}}
	}
	if name, _ := epInfo["name"].(string); strings.TrimSpace(name) != "" {
		doc.Title = strings.TrimSpace(name)
	} else {
		doc.Title = fmt.Sprintf("第 %d 集", ep)
	}
	if ov, _ := epInfo["overview"].(string); strings.TrimSpace(ov) != "" {
		doc.Plot = strings.TrimSpace(ov)
		doc.Outline = strings.TrimSpace(ov)
	}
	if aired, _ := epInfo["air_date"].(string); strings.TrimSpace(aired) != "" {
		doc.Aired = strings.TrimSpace(aired)
		if len(doc.Aired) >= 4 {
			doc.Year = doc.Aired[:4]
		}
	}
	if v, ok := epInfo["vote_average"].(float64); ok && v > 0 {
		doc.Rating = v
	}
	if crew, ok := epInfo["crew"].([]any); ok {
		for _, c := range crew {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			if dept, _ := cm["known_for_department"].(string); dept == "Directing" {
				name, _ := cm["name"].(string)
				idF, _ := cm["id"].(float64)
				if name != "" {
					doc.Directors = append(doc.Directors, nfoDirector{TmdbID: strconv.Itoa(int(idF)), Name: name})
				}
			}
		}
	}
	if guests, ok := epInfo["guest_stars"].([]any); ok {
		for _, g := range guests {
			gm, ok := g.(map[string]any)
			if !ok {
				continue
			}
			if dept, _ := gm["known_for_department"].(string); dept == "Acting" {
				name, _ := gm["name"].(string)
				idF, _ := gm["id"].(float64)
				prof, _ := gm["profile_path"].(string)
				if name != "" {
					doc.Actors = append(doc.Actors, nfoActor{
						Name:    name,
						Type:    "Actor",
						TmdbID:  int(idF),
						Thumb:   tmdbImgURL("w500", prof),
						Profile: fmt.Sprintf("https://www.themoviedb.org/person/%d", int(idF)),
					})
				}
			}
		}
	}
	return doc
}

func tmdbImgURL(size, p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "http") {
		return p
	}
	return "https://image.tmdb.org/t/p/" + size + p
}

func imageExtOrJPG(p string) string {
	ext := strings.ToLower(filepath.Ext(strings.Split(p, "?")[0]))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp":
		return ext
	default:
		return ".jpg"
	}
}

func downloadPosterImage(ctx context.Context, client *http.Client, imageURL, destPath string) bool {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	const maxPosterBytes = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPosterBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxPosterBytes {
		return false
	}
	return os.WriteFile(destPath, data, 0o644) == nil
}
