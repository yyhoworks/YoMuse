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
	if err := readMP3Users(ctx, db, &snap); err != nil {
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
	hasTmdbCol := sqliteColumnExists(ctx, db, "subscribe", "tmdbid")
	hasMediaIDCol := sqliteColumnExists(ctx, db, "subscribe", "media_id")
	hasMediaSrcCol := sqliteColumnExists(ctx, db, "subscribe", "media_source")
	tmdbExpr := "0"
	if hasTmdbCol {
		tmdbExpr = "COALESCE(tmdbid,0)"
	} else if hasMediaIDCol && hasMediaSrcCol {
		tmdbExpr = "CASE WHEN lower(COALESCE(media_source,'')) IN ('','themoviedb','tmdb') THEN CAST(COALESCE(media_id,'0') AS INTEGER) ELSE 0 END"
	} else if hasMediaIDCol {
		tmdbExpr = "CAST(COALESCE(media_id,'0') AS INTEGER)"
	}
	posterExpr := "''"
	if sqliteColumnExists(ctx, db, "subscribe", "poster") {
		posterExpr = "COALESCE(poster,'')"
	}
	backdropExpr := "''"
	if sqliteColumnExists(ctx, db, "subscribe", "backdrop") {
		backdropExpr = "COALESCE(backdrop,'')"
	}
	voteExpr := "0"
	if sqliteColumnExists(ctx, db, "subscribe", "vote") {
		voteExpr = "COALESCE(vote,0)"
	}
	descExpr := "''"
	if sqliteColumnExists(ctx, db, "subscribe", "description") {
		descExpr = "COALESCE(description,'')"
	}
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, COALESCE(type,''), %s, COALESCE(name,''), COALESCE(year,''),
		       COALESCE(season,0), COALESCE(total_episode,0), COALESCE(lack_episode,0),
		       COALESCE(best_version,0), COALESCE(filter,''), COALESCE(save_path,''), COALESCE(state,'R'),
		       %s, %s, %s, %s
		FROM subscribe
	`, tmdbExpr, posterExpr, backdropExpr, voteExpr, descExpr))
	if err != nil {
		return fmt.Errorf("read mp3 subscribe table: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var sub MP3Subscription
		if err := rows.Scan(&id, &sub.Type, &sub.TmdbID, &sub.Name, &sub.Year, &sub.Season,
			&sub.TotalEpisode, &sub.LackEpisode, &sub.BestVersion, &sub.Filter, &sub.SavePath, &sub.State,
			&sub.Poster, &sub.Backdrop, &sub.Vote, &sub.Description); err != nil {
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
	hasTmdbCol := sqliteColumnExists(ctx, db, "transferhistory", "tmdbid")
	hasMediaIDCol := sqliteColumnExists(ctx, db, "transferhistory", "media_id")
	hasMediaSrcCol := sqliteColumnExists(ctx, db, "transferhistory", "media_source")
	tmdbExpr := "0"
	if hasTmdbCol {
		tmdbExpr = "COALESCE(tmdbid,0)"
	} else if hasMediaIDCol && hasMediaSrcCol {
		tmdbExpr = "CASE WHEN lower(COALESCE(media_source,'')) IN ('','themoviedb','tmdb') THEN CAST(COALESCE(media_id,'0') AS INTEGER) ELSE 0 END"
	} else if hasMediaIDCol {
		tmdbExpr = "CAST(COALESCE(media_id,'0') AS INTEGER)"
	}
	colOrEmpty := func(col string) string {
		if sqliteColumnExists(ctx, db, "transferhistory", col) {
			return "COALESCE(" + col + ",'')"
		}
		return "''"
	}
	imageExpr := colOrEmpty("image")
	dateExpr := colOrEmpty("date")
	srcStExpr := colOrEmpty("src_storage")
	destStExpr := colOrEmpty("dest_storage")
	catExpr := colOrEmpty("category")
	srcItemExpr := colOrEmpty("src_fileitem")
	destItemExpr := colOrEmpty("dest_fileitem")
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT COALESCE(src,''), COALESCE(dest,''), COALESCE(mode,'link'), COALESCE(type,''),
		       COALESCE(title,''), COALESCE(year,''), %s, COALESCE(seasons,''),
		       COALESCE(episodes,''), COALESCE(status,1), COALESCE(errmsg,''), %s,
		       %s, %s, %s, %s, %s, %s
		FROM transferhistory
	`, tmdbExpr, imageExpr, dateExpr, srcStExpr, destStExpr, catExpr, srcItemExpr, destItemExpr))
	if err != nil {
		return fmt.Errorf("read mp3 transferhistory table: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var th MP3TransferHistory
		var seasonsRaw, episodesRaw, srcItemRaw, destItemRaw string
		if err := rows.Scan(&th.SrcPath, &th.DestPath, &th.Mode, &th.MediaType, &th.Title, &th.Year,
			&th.TmdbID, &seasonsRaw, &episodesRaw, &th.Status, &th.ErrMsg, &th.Image,
			&th.Date, &th.SrcStorage, &th.DestStorage, &th.Category, &srcItemRaw, &destItemRaw); err != nil {
			return fmt.Errorf("scan mp3 transferhistory row: %w", err)
		}
		th.Season = parseFirstInt(seasonsRaw)
		th.Episode = parseFirstInt(episodesRaw)
		th.FileSize = extractFileItemSize(srcItemRaw, destItemRaw)
		snap.TransferHistory = append(snap.TransferHistory, th)
	}
	return rows.Err()
}

func readMP3Users(ctx context.Context, db *sql.DB, snap *MP3Snapshot) error {
	if exists, err := sqliteTableExists(ctx, db, "user"); err != nil || !exists {
		return err
	}
	hasSettings := sqliteColumnExists(ctx, db, "user", "settings")
	hasPerms := sqliteColumnExists(ctx, db, "user", "permissions")
	hasOTP := sqliteColumnExists(ctx, db, "user", "is_otp")
	q := `SELECT id, name, COALESCE(email,''), COALESCE(hashed_password,''), COALESCE(is_active,1), COALESCE(is_superuser,0), COALESCE(avatar,'')`
	if hasOTP {
		q += `, COALESCE(is_otp,0)`
	} else {
		q += `, 0`
	}
	if hasPerms {
		q += `, COALESCE(permissions,'{}')`
	} else {
		q += `, '{}'`
	}
	if hasSettings {
		q += `, COALESCE(settings,'{}')`
	} else {
		q += `, '{}'`
	}
	q += ` FROM "user" ORDER BY id ASC`
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return fmt.Errorf("read mp3 users: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var u MP3User
		var active, super, otp int
		var permsRaw, settingsRaw string
		if rows.Scan(&u.ID, &u.Name, &u.Email, &u.HashedPassword, &active, &super, &u.Avatar, &otp, &permsRaw, &settingsRaw) != nil {
			continue
		}
		u.IsActive = active != 0
		u.IsSuperuser = super != 0
		u.IsOTP = otp != 0
		_ = json.Unmarshal([]byte(permsRaw), &u.Permissions)
		_ = json.Unmarshal([]byte(settingsRaw), &u.Settings)
		if strings.TrimSpace(u.Name) != "" {
			snap.Users = append(snap.Users, u)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate mp3 users: %w", err)
	}
	_ = rows.Close()
	if exists, _ := sqliteTableExists(ctx, db, "userconfig"); exists {
		crows, err := db.QueryContext(ctx, `SELECT COALESCE(username,''), COALESCE("key",''), COALESCE(value,'') FROM userconfig`)
		if err != nil {
			return fmt.Errorf("read mp3 userconfig: %w", err)
		}
		defer crows.Close()
		for crows.Next() {
			var uname, k, raw string
			if crows.Scan(&uname, &k, &raw) != nil || strings.TrimSpace(uname) == "" || strings.TrimSpace(k) == "" {
				continue
			}
			snap.UserConfigs = append(snap.UserConfigs, MP3UserConfig{
				Username: strings.TrimSpace(uname),
				Key:      strings.TrimSpace(k),
				Value:    rawJSONOrString(raw),
			})
		}
		if err := crows.Err(); err != nil {
			return fmt.Errorf("iterate mp3 userconfig: %w", err)
		}
	}
	return nil
}

func extractFileItemSize(raws ...string) int64 {
	for _, raw := range raws {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var item struct {
			Size int64 `json:"size"`
		}
		if json.Unmarshal([]byte(raw), &item) == nil && item.Size > 0 {
			return item.Size
		}
	}
	return 0
}

func sqliteColumnExists(ctx context.Context, db *sql.DB, table, col string) bool {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk) == nil && strings.EqualFold(name, col) {
			return true
		}
	}
	return false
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
