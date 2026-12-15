package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

var seasonEpDigitsRe = regexp.MustCompile(`\d+`)

// LoadMP3SQLiteSnapshot reads a MoviePilot V3 SQLite user.db in read-only mode
// and converts systemconfig, subscribe, site, transferhistory, and userconfig into an MP3Snapshot.
func LoadMP3SQLiteSnapshot(ctx context.Context, dbPath string) (MP3Snapshot, error) {
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_busy_timeout=3000")
	if err != nil {
		return MP3Snapshot{}, fmt.Errorf("open mp3 sqlite: %w", err)
	}
	defer db.Close()

	snap := MP3Snapshot{
		SystemSettings: map[string]any{},
		PluginConfigs:  map[string]any{},
	}

	if err := readMP3SystemConfig(ctx, db, &snap); err != nil {
		return snap, err
	}
	if err := readMP3Subscribes(ctx, db, &snap); err != nil {
		return snap, err
	}
	if err := readMP3Sites(ctx, db, &snap); err != nil {
		return snap, err
	}
	if err := readMP3TransferHistory(ctx, db, &snap); err != nil {
		return snap, err
	}
	return snap, nil
}

func readMP3SystemConfig(ctx context.Context, db *sql.DB, snap *MP3Snapshot) error {
	rows, err := db.QueryContext(ctx, `SELECT "key", value FROM systemconfig`)
	if err != nil {
		return fmt.Errorf("read mp3 systemconfig (is this a MoviePilot user.db?): %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var k string
		var rawVal sql.NullString
		if rows.Scan(&k, &rawVal) != nil || !rawVal.Valid || strings.TrimSpace(rawVal.String) == "" {
			continue
		}
		valStr := strings.TrimSpace(rawVal.String)
		switch k {
		case "CustomIdentifiers":
			_ = json.Unmarshal([]byte(valStr), &snap.CustomIdentifiers)
		case "CustomReleaseGroups":
			_ = json.Unmarshal([]byte(valStr), &snap.CustomReleaseGroups)
		case "Customization":
			_ = json.Unmarshal([]byte(valStr), &snap.Customization)
		case "TorrentsPriority":
			_ = json.Unmarshal([]byte(valStr), &snap.TorrentsPriority)
		case "Directories":
			_ = json.Unmarshal([]byte(valStr), &snap.Directories)
			snap.SystemSettings[k] = rawJSONOrString(valStr)
		default:
			if strings.HasPrefix(k, "plugin.") {
				snap.PluginConfigs[strings.TrimPrefix(k, "plugin.")] = rawJSONOrString(valStr)
			} else {
				snap.SystemSettings[k] = rawJSONOrString(valStr)
			}
		}
	}
	return rows.Err()
}

func readMP3Subscribes(ctx context.Context, db *sql.DB, snap *MP3Snapshot) error {
	exists, err := sqliteTableExists(ctx, db, "subscribe")
	if err != nil {
		return fmt.Errorf("inspect mp3 subscribe table: %w", err)
	}
	if !exists {
		snap.Warnings = append(snap.Warnings, "MP3 数据库缺少 subscribe 表，已跳过订阅迁移")
		return nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, COALESCE(type,''), COALESCE(tmdbid,0), COALESCE(name,''), COALESCE(year,''),
		       COALESCE(season,0), COALESCE(total_episode,0), COALESCE(lack_episode,0),
		       COALESCE(best_version,0), COALESCE(filter,''), COALESCE(save_path,''), COALESCE(state,'R')
		FROM subscribe
	`)
	if err != nil {
		return fmt.Errorf("read mp3 subscribe table: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var sub MP3Subscription
		if err := rows.Scan(&id, &sub.Type, &sub.TmdbID, &sub.Name, &sub.Year, &sub.Season,
			&sub.TotalEpisode, &sub.LackEpisode, &sub.BestVersion, &sub.Filter, &sub.SavePath, &sub.State); err != nil {
			return fmt.Errorf("scan mp3 subscribe row: %w", err)
		}
		sub.ID = fmt.Sprintf("mp3-%d", id)
		snap.Subscriptions = append(snap.Subscriptions, sub)
	}
	return rows.Err()
}

func readMP3Sites(ctx context.Context, db *sql.DB, snap *MP3Snapshot) error {
	exists, err := sqliteTableExists(ctx, db, "site")
	if err != nil {
		return fmt.Errorf("inspect mp3 site table: %w", err)
	}
	if !exists {
		snap.Warnings = append(snap.Warnings, "MP3 数据库缺少 site 表，已跳过站点迁移")
		return nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, COALESCE(name,''), COALESCE(url,''), COALESCE(rss,''), COALESCE(cookie,''),
		       COALESCE(ua,''), COALESCE(proxy,0), COALESCE(is_active,1)
		FROM site
	`)
	if err != nil {
		return fmt.Errorf("read mp3 site table: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, proxyInt int
		var active bool
		var site MP3Site
		if err := rows.Scan(&id, &site.Name, &site.URL, &site.RSS, &site.Cookie, &site.UA, &proxyInt, &active); err != nil {
			return fmt.Errorf("scan mp3 site row: %w", err)
		}
		site.ID = fmt.Sprintf("mp3-site-%d", id)
		site.Proxy = proxyInt != 0
		site.Enabled = active
		if site.RSS != "" {
			site.Kind = "rss"
		} else {
			site.Kind = "prowlarr"
		}
		snap.Sites = append(snap.Sites, site)
	}
	return rows.Err()
}

func readMP3TransferHistory(ctx context.Context, db *sql.DB, snap *MP3Snapshot) error {
	exists, err := sqliteTableExists(ctx, db, "transferhistory")
	if err != nil {
		return fmt.Errorf("inspect mp3 transferhistory table: %w", err)
	}
	if !exists {
		snap.Warnings = append(snap.Warnings, "MP3 数据库缺少 transferhistory 表，已跳过整理历史迁移")
		return nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT COALESCE(src,''), COALESCE(dest,''), COALESCE(mode,'link'), COALESCE(type,''),
		       COALESCE(title,''), COALESCE(year,''), COALESCE(tmdbid,0), COALESCE(seasons,''),
		       COALESCE(episodes,''), COALESCE(status,1), COALESCE(errmsg,'')
		FROM transferhistory
	`)
	if err != nil {
		return fmt.Errorf("read mp3 transferhistory table: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var th MP3TransferHistory
		var seasonsRaw, episodesRaw string
		if err := rows.Scan(&th.SrcPath, &th.DestPath, &th.Mode, &th.MediaType, &th.Title, &th.Year,
			&th.TmdbID, &seasonsRaw, &episodesRaw, &th.Status, &th.ErrMsg); err != nil {
			return fmt.Errorf("scan mp3 transferhistory row: %w", err)
		}
		th.Season = parseFirstInt(seasonsRaw)
		th.Episode = parseFirstInt(episodesRaw)
		snap.TransferHistory = append(snap.TransferHistory, th)
	}
	return rows.Err()
}

// ParseAppEnv extracts safe, relevant configuration keys from a MoviePilot app.env file.
func ParseAppEnv(raw string) map[string]string {
	allowed := map[string]string{
		"MOVIE_RENAME_FORMAT":       "MOVIE_RENAME_FORMAT",
		"TV_RENAME_FORMAT":          "TV_RENAME_FORMAT",
		"TMDB_API_KEY":              "TMDB_API_KEY",
		"COOKIECLOUD_HOST":          "COOKIECLOUD_HOST",
		"COOKIECLOUD_KEY":           "COOKIECLOUD_KEY",
		"COOKIECLOUD_PASSWORD":      "COOKIECLOUD_PASSWORD",
		"COOKIECLOUD_ENABLE_LOCAL":  "COOKIECLOUD_ENABLE_LOCAL",
		"LLM_PROVIDER":              "LLM_PROVIDER",
		"LLM_MODEL":                 "LLM_MODEL",
		"LLM_API_KEY":               "LLM_API_KEY",
		"LLM_BASE_URL":              "LLM_BASE_URL",
		"SUBSCRIBE_MODE":            "SUBSCRIBE_MODE",
		"SUBSCRIBE_RSS_INTERVAL":    "SUBSCRIBE_RSS_INTERVAL",
		"SUBSCRIBE_SEARCH_INTERVAL": "SUBSCRIBE_SEARCH_INTERVAL",
		"DOWNLOAD_SUBTITLE":         "DOWNLOAD_SUBTITLE",
	}
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		idx := strings.IndexByte(s, '=')
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(s[:idx])
		v := strings.TrimSpace(s[idx+1:])
		v = strings.Trim(v, `"'`)
		if mapped, ok := allowed[k]; ok && v != "" {
			out[mapped] = v
		}
	}
	return out
}

func rawJSONOrString(s string) any {
	var parsed any
	if json.Unmarshal([]byte(s), &parsed) == nil {
		return parsed
	}
	return s
}

func parseFirstInt(s string) int {
	m := seasonEpDigitsRe.FindString(s)
	if m == "" {
		return 0
	}
	n, _ := strconv.Atoi(m)
	return n
}
