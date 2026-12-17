package migrate

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/pkg/cloud"
	"github.com/yyhoworks/YoMuse/pkg/playback"
	_ "modernc.org/sqlite"
)

// YoLinkImportOptions controls dry-run preview and playback.key inheritance.
type YoLinkImportOptions struct {
	DryRun         bool   `json:"dry_run"`
	InheritPlayKey bool   `json:"inherit_play_key"`
	BaseURL        string `json:"base_url,omitempty"`
}

// YoLinkImportReport summarizes a YoLink migration or dry-run preview.
type YoLinkImportReport struct {
	DryRun            bool     `json:"dry_run"`
	Accounts          int      `json:"accounts"`
	DecryptedAccounts int      `json:"decrypted_accounts"`
	Rules             int      `json:"rules"`
	Media             int      `json:"media"`
	Jobs              int      `json:"jobs"`
	ActivityEvents    int      `json:"activity_events"`
	PlayKeyInherited  bool     `json:"play_key_inherited"`
	Warnings          []string `json:"warnings,omitempty"`
}

type yoLinkRulePayload struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Account       string `json:"account"`
	Folder        string `json:"folder"`
	SourcePath    string `json:"source_path"`
	Output        string `json:"output"`
	CopySubtitles bool   `json:"copy_subtitles"`
	CopyNonMedia  bool   `json:"copy_non_media"`
	Enabled       bool   `json:"enabled"`
	LastRun       int64  `json:"last_run"`
}

type yoLinkMediaPayload struct {
	ID       string `json:"id"`
	Account  string `json:"account"`
	RemoteID string `json:"remote_id"`
	PickCode string `json:"pick_code"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
}

// ImportYoLinkDir imports a YoLink data directory containing strmlink.db, credentials.key, and optional playback.key.
func ImportYoLinkDir(ctx context.Context, st *store.Store, dirPath string, opts YoLinkImportOptions, currentPlayKey []byte, reloadPlayKey func([]byte) error) (YoLinkImportReport, error) {
	dbPath := filepath.Join(dirPath, "strmlink.db")
	if _, err := os.Stat(dbPath); err != nil {
		alt := filepath.Join(dirPath, "yolink.db")
		if _, err2 := os.Stat(alt); err2 == nil {
			dbPath = alt
		} else {
			return YoLinkImportReport{}, fmt.Errorf("未找到 YoLink 数据库文件 strmlink.db: %w", err)
		}
	}
	credKey, _ := os.ReadFile(filepath.Join(dirPath, "credentials.key"))
	playKey, _ := os.ReadFile(filepath.Join(dirPath, "playback.key"))
	return ImportYoLinkFiles(ctx, st, dbPath, credKey, playKey, opts, currentPlayKey, reloadPlayKey)
}

// ImportYoLinkArchive extracts strmlink.db, credentials.key, and playback.key from a .zip or .tar.gz bundle safely.
func ImportYoLinkArchive(ctx context.Context, st *store.Store, archivePath string, opts YoLinkImportOptions, currentPlayKey []byte, reloadPlayKey func([]byte) error) (YoLinkImportReport, error) {
	tmpDir, err := os.MkdirTemp("", "yomuse-yolink-*")
	if err != nil {
		return YoLinkImportReport{}, err
	}
	defer os.RemoveAll(tmpDir)

	low := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(low, ".zip"):
		if err := extractYoLinkZip(archivePath, tmpDir); err != nil {
			return YoLinkImportReport{}, err
		}
	case strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz"):
		if err := extractYoLinkTarGz(archivePath, tmpDir); err != nil {
			return YoLinkImportReport{}, err
		}
	default:
		return YoLinkImportReport{}, errors.New("仅支持 .zip / .tar.gz 压缩包或直接上传 strmlink.db + key 文件")
	}
	return ImportYoLinkDir(ctx, st, tmpDir, opts, currentPlayKey, reloadPlayKey)
}

// ImportYoLinkFiles performs lossless import (or dry-run) of YoLink strmlink.db + AES-GCM credentials.key + playback.key.
func ImportYoLinkFiles(ctx context.Context, st *store.Store, dbPath string, credKey, playKey []byte, opts YoLinkImportOptions, currentPlayKey []byte, reloadPlayKey func([]byte) error) (YoLinkImportReport, error) {
	rep := YoLinkImportReport{DryRun: opts.DryRun}
	if st == nil {
		return rep, errors.New("store is nil")
	}

	var box cipher.AEAD
	if len(credKey) > 0 {
		if len(credKey) != 32 {
			return rep, fmt.Errorf("credentials.key 长度无效（需要 32 字节，实际 %d 字节）", len(credKey))
		}
		blk, err := aes.NewCipher(credKey)
		if err != nil {
			return rep, err
		}
		box, err = cipher.NewGCM(blk)
		if err != nil {
			return rep, err
		}
	} else {
		rep.Warnings = append(rep.Warnings, "未提供 credentials.key：将保留网盘账号信息，但需在界面补填 Cookie/Token 凭据")
	}

	if len(playKey) > 0 && len(playKey) != 32 {
		return rep, fmt.Errorf("playback.key 长度无效（需要 32 字节，实际 %d 字节）", len(playKey))
	}

	srcDB, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_busy_timeout=3000")
	if err != nil {
		return rep, fmt.Errorf("open yolink sqlite: %w", err)
	}
	defer srcDB.Close()

	// 1. Accounts (with lossless AES-GCM decryption matching YoLink store.go).
	accRows, err := srcDB.QueryContext(ctx, `SELECT id, payload, secret FROM accounts ORDER BY id`)
	if err != nil {
		return rep, fmt.Errorf("read yolink accounts (is this a YoLink strmlink.db?): %w", err)
	}
	var accounts []cloud.Account
	for accRows.Next() {
		var id, payload string
		var sec []byte
		if err := accRows.Scan(&id, &payload, &sec); err != nil {
			_ = accRows.Close()
			return rep, err
		}
		var acc cloud.Account
		if err := json.Unmarshal([]byte(payload), &acc); err != nil {
			_ = accRows.Close()
			return rep, fmt.Errorf("parse yolink account %s: %w", id, err)
		}
		if acc.ID == "" {
			acc.ID = id
		}
		if box != nil && len(sec) > 0 {
			n := box.NonceSize()
			if len(sec) < n {
				_ = accRows.Close()
				return rep, fmt.Errorf("账号 %s 密文数据损坏", acc.ID)
			}
			plain, derr := box.Open(nil, sec[:n], sec[n:], []byte(acc.ID))
			if derr != nil {
				_ = accRows.Close()
				return rep, fmt.Errorf("credentials.key 无法解密账号 %s，请核对密钥文件", acc.ID)
			}
			if err := json.Unmarshal(plain, &acc.Secrets); err != nil {
				_ = accRows.Close()
				return rep, fmt.Errorf("parse decrypted secrets for %s: %w", acc.ID, err)
			}
			rep.DecryptedAccounts++
		} else if existing, aerr := st.Account(acc.ID); aerr == nil && len(existing.Secrets) > 0 {
			// Lossless guard: preserve already stored secrets when re-importing without key.
			acc.Secrets = existing.Secrets
		}
		accounts = append(accounts, acc)
	}
	if err := accRows.Err(); err != nil {
		_ = accRows.Close()
		return rep, err
	}
	_ = accRows.Close()
	rep.Accounts = len(accounts)

	// 2. Rules (required table in YoLink).
	var rules []store.StrmRule
	ruleOutputs := map[string]string{}
	rRows, rerr := srcDB.QueryContext(ctx, `SELECT id, payload FROM rules ORDER BY id`)
	if rerr != nil {
		return rep, fmt.Errorf("read yolink rules: %w", rerr)
	}
	for rRows.Next() {
		var id, payload string
		if err := rRows.Scan(&id, &payload); err != nil {
			_ = rRows.Close()
			return rep, fmt.Errorf("scan yolink rule: %w", err)
		}
		var r yoLinkRulePayload
		if err := json.Unmarshal([]byte(payload), &r); err != nil {
			_ = rRows.Close()
			return rep, fmt.Errorf("parse yolink rule %s: %w", id, err)
		}
		if r.ID == "" {
			r.ID = id
		}
		if r.Folder == "" {
			r.Folder = "0"
		}
		if r.SourcePath == "" {
			r.SourcePath = "/"
		}
		sr := store.StrmRule{
			ID:            r.ID,
			AccountID:     r.Account,
			Name:          firstNonEmpty(r.Name, r.ID),
			RemoteDir:     r.Folder,
			RemotePath:    r.SourcePath,
			OutputDir:     r.Output,
			SyncSubtitles: r.CopySubtitles,
			SyncNFO:       r.CopyNonMedia,
			LinkedDelete:  true,
			Enabled:       r.Enabled,
			LastRunAt:     r.LastRun,
		}
		rules = append(rules, sr)
		ruleOutputs[sr.AccountID] = sr.OutputDir
	}
	if err := rRows.Err(); err != nil {
		_ = rRows.Close()
		return rep, fmt.Errorf("iterate yolink rules: %w", err)
	}
	_ = rRows.Close()
	rep.Rules = len(rules)

	// 3. Optional library_expected lookup (maps media/rule -> exact local .strm path).
	outputByMedia := map[string]struct{ path, rule string }{}
	if hasExp, err := sqliteTableExists(ctx, srcDB, "library_expected"); err != nil {
		return rep, fmt.Errorf("inspect yolink library_expected: %w", err)
	} else if hasExp {
		oRows, oerr := srcDB.QueryContext(ctx, `SELECT media, path, rule FROM library_expected`)
		if oerr != nil {
			return rep, fmt.Errorf("read yolink library_expected: %w", oerr)
		}
		for oRows.Next() {
			var mid, p, ruleID string
			if err := oRows.Scan(&mid, &p, &ruleID); err != nil {
				_ = oRows.Close()
				return rep, fmt.Errorf("scan yolink library_expected: %w", err)
			}
			if mid != "" && p != "" {
				outputByMedia[mid] = struct{ path, rule string }{path: p, rule: ruleID}
			}
		}
		if err := oRows.Err(); err != nil {
			_ = oRows.Close()
			return rep, fmt.Errorf("iterate yolink library_expected: %w", err)
		}
		_ = oRows.Close()
	} else {
		rep.Warnings = append(rep.Warnings, "YoLink 数据库未包含 library_expected 表，本地 .strm 路径按规则目录与远端路径推导")
	}

	// Choose active signing key for strm_url reconstruction.
	signingKey := currentPlayKey
	if opts.InheritPlayKey && len(playKey) == 32 {
		signingKey = playKey
		rep.PlayKeyInherited = true
	}
	baseURL := strings.TrimRight(firstNonEmpty(opts.BaseURL, "http://127.0.0.1:8798"), "/")

	// 4. Media index (required table in YoLink).
	type mediaRow struct {
		m       cloud.Media
		ruleID  string
		dest    string
		strmURL string
	}
	var mediaRows []mediaRow
	mRows, merr := srcDB.QueryContext(ctx, `SELECT id, account, remote_id, source_path, payload FROM media`)
	if merr != nil {
		return rep, fmt.Errorf("read yolink media: %w", merr)
	}
	for mRows.Next() {
		var id, accID, remID, srcPath, payload string
		if err := mRows.Scan(&id, &accID, &remID, &srcPath, &payload); err != nil {
			_ = mRows.Close()
			return rep, fmt.Errorf("scan yolink media: %w", err)
		}
		var mp yoLinkMediaPayload
		_ = json.Unmarshal([]byte(payload), &mp)
		name := firstNonEmpty(mp.Name, filepath.Base(srcPath), remID)
		remotePath := firstNonEmpty(srcPath, mp.Path, "/"+name)
		m := cloud.Media{
			ID:       firstNonEmpty(id, mp.ID),
			Account:  firstNonEmpty(accID, mp.Account),
			RemoteID: firstNonEmpty(remID, mp.RemoteID),
			PickCode: mp.PickCode,
			Name:     name,
			Path:     remotePath,
			Size:     mp.Size,
		}
		if m.ID == "" || m.Account == "" || m.RemoteID == "" {
			continue
		}
		var ruleID, dest string
		if exp, ok := outputByMedia[m.ID]; ok {
			ruleID = exp.rule
			dest = exp.path
		} else if outDir := ruleOutputs[m.Account]; outDir != "" {
			rel := strings.TrimLeft(strings.ReplaceAll(remotePath, "\\", "/"), "/")
			stem := strings.TrimSuffix(rel, filepath.Ext(rel))
			dest = filepath.Join(outDir, filepath.FromSlash(stem+".strm"))
		}
		var strmURL string
		if len(signingKey) == 32 {
			strmURL = playback.PlayURL(baseURL, m.ID, signingKey)
		}
		mediaRows = append(mediaRows, mediaRow{m: m, ruleID: ruleID, dest: dest, strmURL: strmURL})
	}
	if err := mRows.Err(); err != nil {
		_ = mRows.Close()
		return rep, fmt.Errorf("iterate yolink media: %w", err)
	}
	_ = mRows.Close()
	rep.Media = len(mediaRows)

	// 4. Optional YoLink generation logs & historical jobs (read-only best-effort).
	ruleAccounts := make(map[string]string, len(rules))
	for _, r := range rules {
		ruleAccounts[r.ID] = r.AccountID
	}
	genEvents, genJobs := readYoLinkGenerationLogs(ctx, srcDB, ruleAccounts, 2000, 50)
	rep.ActivityEvents = len(genEvents)
	rep.Jobs = len(genJobs)

	if opts.DryRun {
		return rep, nil
	}

	// Stage & activate inherited playback.key BEFORE committing media URLs signed with it;
	// on any subsequent failure, restore previous play.key on disk and in memory.
	var prevDiskKey []byte
	hadPrevKey := false
	keyActivated := false
	keyPath := filepath.Join(st.DataDir(), "play.key")
	restoreKey := func() {
		if !keyActivated {
			return
		}
		if hadPrevKey {
			_ = os.WriteFile(keyPath, prevDiskKey, 0o600)
			if reloadPlayKey != nil {
				_ = reloadPlayKey(prevDiskKey)
			}
		} else {
			_ = os.Remove(keyPath)
			if reloadPlayKey != nil && len(currentPlayKey) == 32 {
				_ = reloadPlayKey(currentPlayKey)
			}
		}
	}
	if opts.InheritPlayKey && len(playKey) == 32 {
		if old, err := os.ReadFile(keyPath); err == nil && len(old) == 32 {
			prevDiskKey = old
			hadPrevKey = true
		}
		tmpKey := keyPath + ".tmp"
		if err := os.WriteFile(tmpKey, playKey, 0o600); err != nil {
			return rep, fmt.Errorf("write inherited play.key: %w", err)
		}
		if err := os.Rename(tmpKey, keyPath); err != nil {
			_ = os.Remove(tmpKey)
			return rep, fmt.Errorf("activate inherited play.key: %w", err)
		}
		keyActivated = true
		if reloadPlayKey != nil {
			if err := reloadPlayKey(playKey); err != nil {
				restoreKey()
				return rep, fmt.Errorf("reload play.key: %w", err)
			}
		}
	}

	// Commit accounts and rules.
	for _, acc := range accounts {
		if err := st.SaveAccount(acc); err != nil {
			restoreKey()
			return rep, fmt.Errorf("save account %s: %w", acc.ID, err)
		}
	}
	for _, r := range rules {
		if err := st.SaveStrmRule(ctx, r); err != nil {
			restoreKey()
			return rep, fmt.Errorf("save strm rule %s: %w", r.ID, err)
		}
	}

	// Batch upsert cloud_media inside a single transaction.
	if len(mediaRows) > 0 {
		tx, err := st.DB().BeginTx(ctx, nil)
		if err != nil {
			restoreKey()
			return rep, err
		}
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO cloud_media(id, account_id, rule_id, remote_id, pickcode, name, remote_path, dest_path, strm_url, size, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
			ON CONFLICT(id) DO UPDATE SET
				account_id = excluded.account_id,
				rule_id = CASE WHEN excluded.rule_id != '' THEN excluded.rule_id ELSE cloud_media.rule_id END,
				remote_id = excluded.remote_id,
				pickcode = CASE WHEN excluded.pickcode != '' THEN excluded.pickcode ELSE cloud_media.pickcode END,
				name = excluded.name,
				remote_path = excluded.remote_path,
				dest_path = CASE WHEN excluded.dest_path != '' THEN excluded.dest_path ELSE cloud_media.dest_path END,
				strm_url = CASE WHEN excluded.strm_url != '' THEN excluded.strm_url ELSE cloud_media.strm_url END,
				size = excluded.size,
				updated_at = CURRENT_TIMESTAMP
		`)
		if err != nil {
			_ = tx.Rollback()
			restoreKey()
			return rep, err
		}
		for _, mr := range mediaRows {
			if _, err := stmt.ExecContext(ctx, mr.m.ID, mr.m.Account, mr.ruleID, mr.m.RemoteID, mr.m.PickCode, mr.m.Name, mr.m.Path, mr.dest, mr.strmURL, mr.m.Size); err != nil {
				_ = stmt.Close()
				_ = tx.Rollback()
				restoreKey()
				return rep, err
			}
		}
		_ = stmt.Close()
		if err := tx.Commit(); err != nil {
			restoreKey()
			return rep, err
		}
	}

	if len(genEvents) > 0 {
		_, _ = st.BatchInsertStrmActivityEvents(ctx, genEvents)
	}
	for _, j := range genJobs {
		_ = st.SaveStrmJob(ctx, j)
	}

	return rep, nil
}

type yoLinkActivityPayload struct {
	Time        int64  `json:"time"`
	Kind        string `json:"kind"`
	Event       string `json:"event"`
	Outcome     string `json:"outcome"`
	Media       string `json:"media"`
	Account     string `json:"account"`
	AccountName string `json:"account_name"`
	Rule        string `json:"rule"`
	RuleName    string `json:"rule_name"`
	Job         string `json:"job"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	Output      string `json:"output"`
	HTTP        int    `json:"http"`
	Millis      int64  `json:"millis"`
	Cache       bool   `json:"cache"`
	IP          string `json:"ip"`
	UserAgent   string `json:"user_agent"`
	Error       string `json:"error"`
	Note        string `json:"note"`
}

type yoLinkJobPayload struct {
	Rule          string `json:"rule"`
	Account       string `json:"account"`
	Started       int64  `json:"started"`
	Finished      int64  `json:"finished"`
	Seen          int    `json:"seen"`
	CreatedFiles  int    `json:"created_files"`
	Updated       int    `json:"updated"`
	Skipped       int    `json:"skipped"`
	NonMediaFiles int    `json:"non_media_files"`
	Errors        int    `json:"errors"`
	DryRun        bool   `json:"dry_run"`
	Message       string `json:"message"`
	Error         string `json:"error"`
	Snapshot      struct {
		Incremental bool `json:"incremental"`
		DryRun      bool `json:"dry_run"`
	} `json:"snapshot"`
}

func readYoLinkGenerationLogs(ctx context.Context, srcDB *sql.DB, ruleAccounts map[string]string, maxEvents, maxJobs int) ([]store.StrmActivityEvent, []store.StrmJobRecord) {
	var events []store.StrmActivityEvent
	if rows, err := srcDB.QueryContext(ctx, `
		SELECT id, kind, time, account, media, outcome, payload
		FROM activity_events
		WHERE kind = 'generation'
		ORDER BY time DESC, id DESC
		LIMIT ?
	`, maxEvents); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, ts int64
			var kind, acc, media, outcome, raw string
			if rows.Scan(&id, &kind, &ts, &acc, &media, &outcome, &raw) != nil {
				continue
			}
			var p yoLinkActivityPayload
			_ = json.Unmarshal([]byte(raw), &p)
			if ts < 1e12 && ts > 0 {
				ts *= 1000
			}
			if p.Time > 0 && p.Time >= 1e12 {
				ts = p.Time
			}
			msg := strings.TrimSpace(p.Error)
			if msg == "" {
				msg = strings.TrimSpace(p.Note)
			}
			if msg == "" {
				msg = strings.TrimSpace(p.Output)
			}
			name := strings.TrimSpace(p.Name)
			if name == "" && p.Path != "" {
				name = filepath.Base(strings.ReplaceAll(p.Path, "\\", "/"))
			}
			events = append(events, store.StrmActivityEvent{
				SourceKey:   fmt.Sprintf("yolink:ev:%d", id),
				Kind:        "generation",
				Event:       firstNonEmpty(p.Event, "generate"),
				Outcome:     firstNonEmpty(outcome, p.Outcome, "completed"),
				TimeMs:      ts,
				AccountID:   firstNonEmpty(acc, p.Account),
				AccountName: p.AccountName,
				RuleID:      p.Rule,
				RuleName:    p.RuleName,
				JobID:       p.Job,
				MediaID:     firstNonEmpty(media, p.Media),
				Name:        name,
				Path:        p.Path,
				HTTPStatus:  p.HTTP,
				Millis:      p.Millis,
				CacheHit:    p.Cache,
				ClientIP:    p.IP,
				UserAgent:   p.UserAgent,
				Message:     msg,
			})
		}
	}

	var jobs []store.StrmJobRecord
	if jrows, err := srcDB.QueryContext(ctx, `
		SELECT id, created, status, payload
		FROM jobs
		ORDER BY created DESC
		LIMIT ?
	`, maxJobs); err == nil {
		defer jrows.Close()
		for jrows.Next() {
			var id, status, raw string
			var created int64
			if jrows.Scan(&id, &created, &status, &raw) != nil {
				continue
			}
			var p yoLinkJobPayload
			_ = json.Unmarshal([]byte(raw), &p)
			mode := "full"
			if p.Snapshot.Incremental {
				mode = "incremental"
			}
			started := p.Started
			if started <= 0 {
				started = created
			}
			accountID := firstNonEmpty(p.Account, ruleAccounts[p.Rule])
			dryRun := p.DryRun || p.Snapshot.DryRun
			msg := strings.TrimSpace(p.Message)
			if msg == "" {
				msg = strings.TrimSpace(p.Error)
			}
			if msg == "" {
				msg = fmt.Sprintf("新增 %d · 跳过 %d · 失败 %d", p.CreatedFiles, p.Skipped, p.Errors)
			}
			normStatus := strings.ToLower(strings.TrimSpace(status))
			finishedAt := p.Finished
			if normStatus == "" || normStatus == "running" || normStatus == "pending" || normStatus == "queued" {
				normStatus = "cancelled"
				if finishedAt <= 0 {
					finishedAt = started
					if finishedAt <= 0 {
						finishedAt = time.Now().Unix()
					}
				}
				if msg == "" {
					msg = "从 YoLink 导入时原任务未结束，已标记为中断"
				} else if !strings.Contains(msg, "已标记为中断") {
					msg = msg + "（从 YoLink 导入时原任务未结束，已标记为中断）"
				}
			}
			jobs = append(jobs, store.StrmJobRecord{
				ID:         "yolink-" + id,
				RuleID:     p.Rule,
				AccountID:  accountID,
				Mode:       mode,
				DryRun:     dryRun,
				Status:     normStatus,
				Scanned:    p.Seen,
				Created:    p.CreatedFiles,
				Updated:    p.Updated,
				Skipped:    p.Skipped,
				Subtitles:  p.NonMediaFiles,
				Errors:     p.Errors,
				Message:    msg,
				StartedAt:  started,
				FinishedAt: finishedAt,
			})
		}
	}
	return events, jobs
}

func isWantedYoLinkFile(base string) bool {
	switch base {
	case "strmlink.db", "yolink.db", "credentials.key", "playback.key":
		return true
	default:
		return false
	}
}

func extractYoLinkZip(zipPath, dstDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		if !isWantedYoLinkFile(base) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		outPath := filepath.Join(dstDir, base)
		err = writeLimitedFile(outPath, rc, 512<<20)
		_ = rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func extractYoLinkTarGz(tgzPath, dstDir string) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(strings.ReplaceAll(hdr.Name, "\\", "/"))
		if !isWantedYoLinkFile(base) {
			continue
		}
		if err := writeLimitedFile(filepath.Join(dstDir, base), tr, 512<<20); err != nil {
			return err
		}
	}
	return nil
}

func writeLimitedFile(dst string, r io.Reader, maxBytes int64) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	n, err := io.Copy(out, io.LimitReader(r, maxBytes+1))
	if err != nil {
		return err
	}
	if n > maxBytes {
		return errors.New("压缩包内文件超过 512 MiB 上限")
	}
	return nil
}
