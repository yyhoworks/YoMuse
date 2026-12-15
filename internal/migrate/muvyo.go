package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/pkg/cloud"
	"github.com/yyhoworks/YoMuse/pkg/playback"
	_ "modernc.org/sqlite"
)

// MuvyoDBOptions controls Muvyo 115_files.db lossless import.
type MuvyoDBOptions struct {
	DryRun  bool   `json:"dry_run"`
	BaseURL string `json:"base_url,omitempty"`
	PlayKey []byte `json:"-"`
}

// MuvyoDBReport summarizes a Muvyo database migration or dry-run preview.
type MuvyoDBReport struct {
	DryRun                bool           `json:"dry_run"`
	Accounts              int            `json:"accounts"`
	Rules                 int            `json:"rules"`
	Media                 int            `json:"media"`
	SkippedByType         map[string]int `json:"skipped_by_type,omitempty"`
	PendingSecretAccounts []string       `json:"pending_secret_accounts,omitempty"`
	Warnings              []string       `json:"warnings,omitempty"`
}

// mapMuvyoProvider normalizes Muvyo storage_type / storage_slug to YoMuse native cloud providers.
func mapMuvyoProvider(storageType, slug string) string {
	candidates := []string{strings.ToLower(strings.TrimSpace(storageType)), strings.ToLower(strings.TrimSpace(slug))}
	for _, v := range candidates {
		switch {
		case v == "115" || strings.HasPrefix(v, "115-") || strings.HasPrefix(v, "pan115"):
			return "115"
		case v == "yun139" || strings.HasPrefix(v, "yun139") || strings.HasPrefix(v, "139") || strings.HasPrefix(v, "cloud139"):
			return "139"
		case v == "quarktv" || strings.HasPrefix(v, "quarktv"):
			return "quarktv"
		case v == "quark" || strings.HasPrefix(v, "quark"):
			return "quark"
		case v == "ali" || strings.HasPrefix(v, "ali"):
			return "ali"
		}
	}
	return ""
}

// ImportMuvyoSQLite imports cloud account skeletons, STRM directory rules, and strm_records+file_info
// media index losslessly from Muvyo's 115_files.db (never cracking encrypted app_secrets).
func ImportMuvyoSQLite(ctx context.Context, st *store.Store, dbPath string, opts MuvyoDBOptions) (MuvyoDBReport, error) {
	rep := MuvyoDBReport{
		DryRun:        opts.DryRun,
		SkippedByType: map[string]int{},
	}
	if st == nil {
		return rep, errors.New("store is nil")
	}

	srcDB, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_busy_timeout=3000")
	if err != nil {
		return rep, fmt.Errorf("open muvyo sqlite: %w", err)
	}
	defer srcDB.Close()

	// 1. Parse app_configs sections (cloud_drive:<slug>, strm, scheduler).
	driveCfg := map[string]map[string]string{}
	strmCfg := map[string]string{}
	schedCfg := map[string]string{}
	cfgRows, err := srcDB.QueryContext(ctx, `SELECT section, "key", value FROM app_configs`)
	if err != nil {
		return rep, fmt.Errorf("read muvyo app_configs (is this a Muvyo 115_files.db?): %w", err)
	}
	for cfgRows.Next() {
		var sec, k, v string
		if cfgRows.Scan(&sec, &k, &v) != nil {
			continue
		}
		switch {
		case strings.HasPrefix(sec, "cloud_drive:"):
			slug := strings.TrimPrefix(sec, "cloud_drive:")
			if driveCfg[slug] == nil {
				driveCfg[slug] = map[string]string{}
			}
			driveCfg[slug][k] = strings.TrimSpace(v)
		case sec == "strm":
			strmCfg[k] = strings.TrimSpace(v)
		case sec == "scheduler":
			schedCfg[k] = strings.TrimSpace(v)
		}
	}
	_ = cfgRows.Close()

	// 2. Discover distinct storage slugs from strm_records (required table).
	hasStrmRecords, err := sqliteTableExists(ctx, srcDB, "strm_records")
	if err != nil {
		return rep, fmt.Errorf("inspect muvyo strm_records: %w", err)
	}
	slugTypes := map[string]string{}
	if hasStrmRecords {
		sRows, serr := srcDB.QueryContext(ctx, `SELECT DISTINCT storage_slug, storage_type FROM strm_records`)
		if serr != nil {
			return rep, fmt.Errorf("read muvyo strm_records slugs: %w", serr)
		}
		for sRows.Next() {
			var slug, stype string
			if err := sRows.Scan(&slug, &stype); err != nil {
				_ = sRows.Close()
				return rep, fmt.Errorf("scan muvyo strm_records slug: %w", err)
			}
			if strings.TrimSpace(slug) != "" {
				slugTypes[strings.TrimSpace(slug)] = strings.TrimSpace(stype)
			}
		}
		if err := sRows.Err(); err != nil {
			_ = sRows.Close()
			return rep, fmt.Errorf("iterate muvyo strm_records slugs: %w", err)
		}
		_ = sRows.Close()
	} else {
		rep.Warnings = append(rep.Warnings, "Muvyo 数据库缺少 strm_records 表，仅导入 app_configs 中的网盘账号骨架")
	}

	// Build YoMuse cloud account skeletons for supported providers.
	allSlugs := map[string]bool{}
	for slug := range driveCfg {
		allSlugs[slug] = true
	}
	for slug := range slugTypes {
		allSlugs[slug] = true
	}
	sortedSlugs := make([]string, 0, len(allSlugs))
	for slug := range allSlugs {
		sortedSlugs = append(sortedSlugs, slug)
	}
	sort.Strings(sortedSlugs)

	accBySlug := map[string]cloud.Account{}
	var accounts []cloud.Account
	for _, slug := range sortedSlugs {
		cfg := driveCfg[slug]
		stype := firstNonEmpty(slugTypes[slug], cfg["type"], cfg["storage_type"], slug)
		provider := mapMuvyoProvider(stype, slug)
		if provider == "" {
			continue
		}
		accID := "muvyo-" + slug
		name := firstNonEmpty(cfg["name"], slug)
		root := firstNonEmpty(cfg["root_folder_id"], cfg["root_id"], "0")
		if provider == "139" && root == "0" {
			root = "/"
		}
		enabled := !strings.EqualFold(cfg["enabled"], "false") && cfg["enabled"] != "0"
		allowProxy := strings.EqualFold(cfg["aliyundrive_proxy_play"], "true") || strings.EqualFold(cfg["redirect_mode"], "proxy")
		acc := cloud.Account{
			ID:         accID,
			Provider:   provider,
			Name:       name,
			Root:       root,
			AllowProxy: allowProxy,
			Disabled:   !enabled,
		}
		// Lossless guard: preserve credentials if user already filled them in YoMuse.
		if existing, aerr := st.Account(accID); aerr == nil && len(existing.Secrets) > 0 {
			acc.Secrets = existing.Secrets
		} else {
			rep.PendingSecretAccounts = append(rep.PendingSecretAccounts, name+" ("+provider+")")
		}
		accBySlug[slug] = acc
		accounts = append(accounts, acc)
	}
	rep.Accounts = len(accounts)

	// 3. Read strm_records LEFT JOIN file_info to recover full media index & derive STRM rules.
	baseURL := strings.TrimRight(firstNonEmpty(opts.BaseURL, "http://127.0.0.1:8798"), "/")
	syncSubtitles := !strings.EqualFold(strmCfg["copy_subtitles"], "false")
	syncNFO := strings.EqualFold(strmCfg["copy_non_media"], "true")

	type muvyoMediaItem struct {
		m       cloud.Media
		ruleID  string
		dest    string
		strmURL string
	}
	var mediaItems []muvyoMediaItem
	ruleOutDirs := map[string]string{}
	ruleSrcDirs := map[string]string{}

	if hasStrmRecords {
		hasFileInfo, ferr := sqliteTableExists(ctx, srcDB, "file_info")
		if ferr != nil {
			return rep, fmt.Errorf("inspect muvyo file_info: %w", ferr)
		}
		query := `
			SELECT r.strm_path, COALESCE(r.source_path,''), r.storage_slug, r.storage_type,
			       COALESCE(r.pick_code,''), COALESCE(r.strm_name,''),
			       '', '', 0
			FROM strm_records r
		`
		if hasFileInfo {
			query = `
				SELECT r.strm_path, COALESCE(r.source_path,''), r.storage_slug, r.storage_type,
				       COALESCE(r.pick_code,''), COALESCE(r.strm_name,''),
				       COALESCE(f.remote_file_id,''), COALESCE(f.pickcode,''), COALESCE(f.size,0)
				FROM strm_records r
				LEFT JOIN file_info f
				  ON f.storage_slug = r.storage_slug
				 AND (
				       (r.pick_code != '' AND f.pickcode = r.pick_code)
				    OR (r.source_path != '' AND f.path = r.source_path)
				 )
			`
		} else {
			rep.Warnings = append(rep.Warnings, "Muvyo 数据库未包含 file_info 表，已回退使用 strm_records 内的 pick_code / source_path 构建索引")
		}
		mRows, merr := srcDB.QueryContext(ctx, query)
		if merr != nil {
			return rep, fmt.Errorf("read muvyo strm_records: %w", merr)
		}
		seenID := map[string]bool{}
		for mRows.Next() {
			var strmPath, srcPath, slug, stype, rPick, strmName, fRemoteID, fPick string
			var fSize int64
			if err := mRows.Scan(&strmPath, &srcPath, &slug, &stype, &rPick, &strmName, &fRemoteID, &fPick, &fSize); err != nil {
				_ = mRows.Close()
				return rep, fmt.Errorf("scan muvyo strm_records: %w", err)
			}
			acc, ok := accBySlug[slug]
			if !ok {
				key := firstNonEmpty(stype, slug)
				rep.SkippedByType[key]++
				continue
			}
			remoteID := firstNonEmpty(fRemoteID, rPick, fPick, srcPath)
			if remoteID == "" {
				continue
			}
			mediaID := playback.MediaID(acc.ID, acc.Provider, acc.Drive, remoteID)
			if seenID[mediaID] {
				continue
			}
			seenID[mediaID] = true

			ruleID := "muvyo-rule-" + slug
			if outDir := filepath.Dir(strmPath); outDir != "" && outDir != "." {
				if prev, exists := ruleOutDirs[slug]; !exists {
					ruleOutDirs[slug] = outDir
				} else {
					ruleOutDirs[slug] = commonDirPrefix(prev, outDir)
				}
			}
			if srcPath != "" {
				srcDir := path.Dir(strings.ReplaceAll(srcPath, "\\", "/"))
				if prev, exists := ruleSrcDirs[slug]; !exists {
					ruleSrcDirs[slug] = srcDir
				} else {
					ruleSrcDirs[slug] = commonSlashPrefix(prev, srcDir)
				}
			}

			name := firstNonEmpty(strmName, path.Base(strings.ReplaceAll(srcPath, "\\", "/")), filepath.Base(strmPath))
			var strmURL string
			if len(opts.PlayKey) == 32 {
				strmURL = playback.PlayURL(baseURL, mediaID, opts.PlayKey)
			}
			mediaItems = append(mediaItems, muvyoMediaItem{
				m: cloud.Media{
					ID:       mediaID,
					Account:  acc.ID,
					RemoteID: remoteID,
					PickCode: firstNonEmpty(rPick, fPick),
					Name:     name,
					Path:     firstNonEmpty(srcPath, "/"+name),
					Size:     fSize,
				},
				ruleID:  ruleID,
				dest:    strmPath,
				strmURL: strmURL,
			})
		}
		if err := mRows.Err(); err != nil {
			_ = mRows.Close()
			return rep, fmt.Errorf("iterate muvyo strm_records: %w", err)
		}
		_ = mRows.Close()
	}
	rep.Media = len(mediaItems)

	// Synthesize STRM rules per supported Muvyo storage slug.
	var rules []store.StrmRule
	for _, acc := range accounts {
		slug := strings.TrimPrefix(acc.ID, "muvyo-")
		outDir := firstNonEmpty(ruleOutDirs[slug], schedCfg["strm_sync_target_dir"])
		if outDir == "" {
			continue
		}
		srcPath := firstNonEmpty(ruleSrcDirs[slug], schedCfg["strm_sync_source_dir"], "/")
		rules = append(rules, store.StrmRule{
			ID:            "muvyo-rule-" + slug,
			AccountID:     acc.ID,
			Name:          "Muvyo · " + acc.Name,
			RemoteDir:     acc.Root,
			RemotePath:    srcPath,
			OutputDir:     outDir,
			SyncSubtitles: syncSubtitles,
			SyncNFO:       syncNFO,
			LinkedDelete:  true,
			Enabled:       !acc.Disabled,
		})
	}
	rep.Rules = len(rules)

	for stype, cnt := range rep.SkippedByType {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("已跳过 YoMuse 暂不支持的 Muvyo 存储通道 %s（%d 条记录）", stype, cnt))
	}
	if len(rep.PendingSecretAccounts) > 0 {
		rep.Warnings = append(rep.Warnings, "Muvyo 凭据为设备绑定密文，不破解其加密；请在「网盘账号」中为导入账号补填一次 Cookie/Token 即可启用 302 播放")
	}

	if opts.DryRun {
		return rep, nil
	}

	for _, acc := range accounts {
		if err := st.SaveAccount(acc); err != nil {
			return rep, fmt.Errorf("save muvyo account %s: %w", acc.ID, err)
		}
	}
	for _, r := range rules {
		if err := st.SaveStrmRule(ctx, r); err != nil {
			return rep, fmt.Errorf("save muvyo rule %s: %w", r.ID, err)
		}
	}

	if len(mediaItems) > 0 {
		tx, err := st.DB().BeginTx(ctx, nil)
		if err != nil {
			return rep, err
		}
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO cloud_media(id, account_id, rule_id, remote_id, pickcode, name, remote_path, dest_path, strm_url, size, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
			ON CONFLICT(id) DO UPDATE SET
				account_id = excluded.account_id,
				rule_id = excluded.rule_id,
				remote_id = excluded.remote_id,
				pickcode = CASE WHEN excluded.pickcode != '' THEN excluded.pickcode ELSE cloud_media.pickcode END,
				name = excluded.name,
				remote_path = excluded.remote_path,
				dest_path = CASE WHEN excluded.dest_path != '' THEN excluded.dest_path ELSE cloud_media.dest_path END,
				strm_url = CASE WHEN excluded.strm_url != '' THEN excluded.strm_url ELSE cloud_media.strm_url END,
				size = CASE WHEN excluded.size > 0 THEN excluded.size ELSE cloud_media.size END,
				updated_at = CURRENT_TIMESTAMP
		`)
		if err != nil {
			_ = tx.Rollback()
			return rep, err
		}
		for _, item := range mediaItems {
			if _, err := stmt.ExecContext(ctx, item.m.ID, item.m.Account, item.ruleID, item.m.RemoteID, item.m.PickCode, item.m.Name, item.m.Path, item.dest, item.strmURL, item.m.Size); err != nil {
				_ = stmt.Close()
				_ = tx.Rollback()
				return rep, err
			}
		}
		_ = stmt.Close()
		if err := tx.Commit(); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

func commonDirPrefix(a, b string) string {
	ap := strings.Split(filepath.Clean(a), string(filepath.Separator))
	bp := strings.Split(filepath.Clean(b), string(filepath.Separator))
	n := min(len(ap), len(bp))
	i := 0
	for i < n && ap[i] == bp[i] {
		i++
	}
	if i == 0 {
		return a
	}
	joined := strings.Join(ap[:i], string(filepath.Separator))
	if joined == "" && strings.HasPrefix(a, string(filepath.Separator)) {
		return string(filepath.Separator)
	}
	return joined
}

func commonSlashPrefix(a, b string) string {
	ap := strings.Split(path.Clean(a), "/")
	bp := strings.Split(path.Clean(b), "/")
	n := min(len(ap), len(bp))
	i := 0
	for i < n && ap[i] == bp[i] {
		i++
	}
	if i <= 1 {
		return "/"
	}
	return strings.Join(ap[:i], "/")
}
