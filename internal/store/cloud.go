package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/yyhoworks/YoLink/pkg/cloud"
	"github.com/yyhoworks/YoLink/pkg/strm"
)

func loadOrCreateSecretKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil && len(b) == 32 {
		return b, nil
	} else if err == nil {
		return nil, fmt.Errorf("invalid secret.key length: %d", len(b))
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func (s *Store) sealSecrets(secrets map[string]string) (string, error) {
	if len(secrets) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(secrets)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(s.secretKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, raw, nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func (s *Store) openSecrets(enc string) (map[string]string, error) {
	if enc == "" {
		return map[string]string{}, nil
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(s.secretKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, errors.New("corrupted encrypted credentials")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Account implements cloud.AccountStore & playback.MediaLookup.
func (s *Store) Account(id string) (cloud.Account, error) {
	var a cloud.Account
	var enc, mode string
	var enabled int
	err := s.db.QueryRow(`
		SELECT id, provider, name, root, drive, credentials_enc, play_mode, enabled, revision
		FROM cloud_accounts WHERE id = ?
	`, id).Scan(&a.ID, &a.Provider, &a.Name, &a.Root, &a.Drive, &enc, &mode, &enabled, &a.Revision)
	if err != nil {
		return a, err
	}
	a.AllowProxy = mode == "proxy"
	a.Disabled = enabled == 0
	secrets, err := s.openSecrets(enc)
	if err != nil {
		return a, err
	}
	a.Secrets = secrets
	return a, nil
}

// SaveAccount implements cloud.AccountStore and persists encrypted credentials.
// When a.Secrets is empty for an existing account, existing encrypted credentials are preserved
// so metadata-only edits from the UI never wipe stored tokens/cookies.
func (s *Store) SaveAccount(a cloud.Account) error {
	var enc string
	var err error
	if len(a.Secrets) > 0 {
		enc, err = s.sealSecrets(a.Secrets)
		if err != nil {
			return err
		}
	} else {
		_ = s.db.QueryRow(`SELECT credentials_enc FROM cloud_accounts WHERE id = ?`, a.ID).Scan(&enc)
	}
	mode := "302"
	if a.AllowProxy {
		mode = "proxy"
	}
	enabled := 1
	if a.Disabled {
		enabled = 0
	}
	if a.Root == "" {
		a.Root = "0"
	}
	if a.Revision <= 0 {
		a.Revision = 1
	} else {
		a.Revision++
	}
	_, err = s.db.Exec(`
		INSERT INTO cloud_accounts(id, provider, name, root, drive, credentials_enc, play_mode, enabled, revision, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(id) DO UPDATE SET
			provider = excluded.provider,
			name = excluded.name,
			root = excluded.root,
			drive = excluded.drive,
			credentials_enc = excluded.credentials_enc,
			play_mode = excluded.play_mode,
			enabled = excluded.enabled,
			revision = excluded.revision,
			updated_at = CURRENT_TIMESTAMP
	`, a.ID, a.Provider, a.Name, a.Root, a.Drive, enc, mode, enabled, a.Revision)
	return err
}

// ListAccounts returns all configured cloud accounts with Secrets stripped for API responses.
func (s *Store) ListAccounts(ctx context.Context) ([]cloud.Account, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, provider, name, root, drive, play_mode, enabled, revision
		FROM cloud_accounts ORDER BY updated_at DESC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []cloud.Account{}
	for rows.Next() {
		var a cloud.Account
		var mode string
		var enabled int
		if err := rows.Scan(&a.ID, &a.Provider, &a.Name, &a.Root, &a.Drive, &mode, &enabled, &a.Revision); err != nil {
			return nil, err
		}
		a.AllowProxy = mode == "proxy"
		a.Disabled = enabled == 0
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteAccount removes a cloud account by ID.
func (s *Store) DeleteAccount(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM cloud_accounts WHERE id = ?`, id)
	return err
}

// StrmRule describes one cloud-to-local STRM sync rule.
type StrmRule struct {
	ID            string `json:"id"`
	AccountID     string `json:"account_id"`
	Name          string `json:"name"`
	RemoteDir     string `json:"remote_dir"`
	RemotePath    string `json:"remote_path"`
	OutputDir     string `json:"output_dir"`
	SyncSubtitles bool   `json:"sync_subtitles"`
	SyncNFO       bool   `json:"sync_nfo"`
	LinkedDelete  bool   `json:"linked_delete"`
	Enabled       bool   `json:"enabled"`
	LastRunAt     int64  `json:"last_run_at"`
}

func (s *Store) SaveStrmRule(ctx context.Context, r StrmRule) error {
	b2i := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO strm_rules(id, account_id, name, remote_dir, remote_path, output_dir, sync_subtitles, sync_nfo, linked_delete, enabled, last_run_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(id) DO UPDATE SET
			account_id = excluded.account_id,
			name = excluded.name,
			remote_dir = excluded.remote_dir,
			remote_path = excluded.remote_path,
			output_dir = excluded.output_dir,
			sync_subtitles = excluded.sync_subtitles,
			sync_nfo = excluded.sync_nfo,
			linked_delete = excluded.linked_delete,
			enabled = excluded.enabled,
			last_run_at = excluded.last_run_at,
			updated_at = CURRENT_TIMESTAMP
	`, r.ID, r.AccountID, r.Name, r.RemoteDir, r.RemotePath, r.OutputDir, b2i(r.SyncSubtitles), b2i(r.SyncNFO), b2i(r.LinkedDelete), b2i(r.Enabled), r.LastRunAt)
	return err
}

func (s *Store) ListStrmRules(ctx context.Context) ([]StrmRule, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, account_id, name, remote_dir, remote_path, output_dir, sync_subtitles, sync_nfo, linked_delete, enabled, last_run_at
		FROM strm_rules ORDER BY updated_at DESC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StrmRule{}
	for rows.Next() {
		var r StrmRule
		var sub, nfo, ld, en int
		if err := rows.Scan(&r.ID, &r.AccountID, &r.Name, &r.RemoteDir, &r.RemotePath, &r.OutputDir, &sub, &nfo, &ld, &en, &r.LastRunAt); err != nil {
			return nil, err
		}
		r.SyncSubtitles, r.SyncNFO, r.LinkedDelete, r.Enabled = sub == 1, nfo == 1, ld == 1, en == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetStrmRule(ctx context.Context, id string) (StrmRule, error) {
	var r StrmRule
	var sub, nfo, ld, en int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, account_id, name, remote_dir, remote_path, output_dir, sync_subtitles, sync_nfo, linked_delete, enabled, last_run_at
		FROM strm_rules WHERE id = ?
	`, id).Scan(&r.ID, &r.AccountID, &r.Name, &r.RemoteDir, &r.RemotePath, &r.OutputDir, &sub, &nfo, &ld, &en, &r.LastRunAt)
	if err != nil {
		return r, err
	}
	r.SyncSubtitles, r.SyncNFO, r.LinkedDelete, r.Enabled = sub == 1, nfo == 1, ld == 1, en == 1
	return r, nil
}

// UpdateStrmRuleLastRun updates only last_run_at so concurrent rule edits are never overwritten.
func (s *Store) UpdateStrmRuleLastRun(ctx context.Context, ruleID string, ts int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE strm_rules SET last_run_at = ? WHERE id = ?`, ts, ruleID)
	return err
}

// DeleteCloudMedia removes an indexed cloud_media entry (e.g. after linked delete) so repair won't recreate it.
func (s *Store) DeleteCloudMedia(ctx context.Context, mediaID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM cloud_media WHERE id = ?`, mediaID)
	return err
}

// UpdateStrmURLPrefix rewrites stored strm_url prefixes in cloud_media so subsequent repair matches migrated files.
func (s *Store) UpdateStrmURLPrefix(ctx context.Context, oldPrefix, newPrefix string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE cloud_media
		SET strm_url = ? || substr(strm_url, length(?) + 1), updated_at = CURRENT_TIMESTAMP
		WHERE strm_url LIKE ? || '%'
	`, newPrefix, oldPrefix, oldPrefix)
	return err
}

// Media implements playback.MediaLookup.
func (s *Store) Media(id string) (cloud.Media, error) {
	var m cloud.Media
	err := s.db.QueryRow(`
		SELECT id, account_id, remote_id, pickcode, name, remote_path, size
		FROM cloud_media WHERE id = ?
	`, id).Scan(&m.ID, &m.Account, &m.RemoteID, &m.PickCode, &m.Name, &m.Path, &m.Size)
	return m, err
}

// SaveCloudMedia upserts an indexed cloud media entry and its local STRM destination.
func (s *Store) SaveCloudMedia(ctx context.Context, ruleID string, m cloud.Media, destPath, strmURL string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO cloud_media(id, account_id, rule_id, remote_id, pickcode, name, remote_path, dest_path, strm_url, size, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(id) DO UPDATE SET
			account_id = excluded.account_id,
			rule_id = excluded.rule_id,
			remote_id = excluded.remote_id,
			pickcode = excluded.pickcode,
			name = excluded.name,
			remote_path = excluded.remote_path,
			dest_path = excluded.dest_path,
			strm_url = excluded.strm_url,
			size = excluded.size,
			updated_at = CURRENT_TIMESTAMP
	`, m.ID, m.Account, ruleID, m.RemoteID, m.PickCode, m.Name, m.Path, destPath, strmURL, m.Size)
	return err
}

// ExistingMediaSizes returns mediaID -> size for incremental scan skipping.
func (s *Store) ExistingMediaSizes(ctx context.Context, ruleID string) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, size FROM cloud_media WHERE rule_id = ?`, ruleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var sz int64
		if err := rows.Scan(&id, &sz); err != nil {
			return nil, err
		}
		out[id] = sz
	}
	return out, rows.Err()
}

// ExpectedStrmFiles returns all indexed STRM entries (optionally filtered by ruleID) for missing repair.
func (s *Store) ExpectedStrmFiles(ctx context.Context, ruleID string) ([]strm.ExpectedFile, error) {
	q := `SELECT id, dest_path, strm_url FROM cloud_media`
	var args []any
	if ruleID != "" {
		q += ` WHERE rule_id = ?`
		args = append(args, ruleID)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []strm.ExpectedFile{}
	for rows.Next() {
		var f strm.ExpectedFile
		if err := rows.Scan(&f.MediaID, &f.DestPath, &f.Content); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// CountCloudMedia returns total indexed STRM media files.
func (s *Store) CountCloudMedia(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM cloud_media`).Scan(&n)
	return n, err
}

// StrmJobRecord captures persisted STRM job status.
type StrmJobRecord struct {
	ID         string `json:"id"`
	RuleID     string `json:"rule_id"`
	AccountID  string `json:"account_id"`
	Mode       string `json:"mode"`
	DryRun     bool   `json:"dry_run"`
	Status     string `json:"status"`
	ScannedDir int    `json:"scanned_dirs"`
	Scanned    int    `json:"scanned_files"`
	Created    int    `json:"created"`
	Updated    int    `json:"updated"`
	Skipped    int    `json:"skipped"`
	Subtitles  int    `json:"subtitles"`
	Errors     int    `json:"errors"`
	Message    string `json:"message"`
	StartedAt  int64  `json:"started_at"`
	FinishedAt int64  `json:"finished_at"`
}

func (s *Store) SaveStrmJob(ctx context.Context, j StrmJobRecord) error {
	dry := 0
	if j.DryRun {
		dry = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO strm_jobs(id, rule_id, account_id, mode, dry_run, status, scanned_dirs, scanned_files, created_count, updated_count, skipped_count, subtitles_count, errors_count, message, started_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			status = excluded.status,
			scanned_dirs = excluded.scanned_dirs,
			scanned_files = excluded.scanned_files,
			created_count = excluded.created_count,
			updated_count = excluded.updated_count,
			skipped_count = excluded.skipped_count,
			subtitles_count = excluded.subtitles_count,
			errors_count = excluded.errors_count,
			message = excluded.message,
			finished_at = excluded.finished_at
	`, j.ID, j.RuleID, j.AccountID, j.Mode, dry, j.Status, j.ScannedDir, j.Scanned, j.Created, j.Updated, j.Skipped, j.Subtitles, j.Errors, j.Message, j.StartedAt, j.FinishedAt)
	return err
}

func (s *Store) ListStrmJobs(ctx context.Context, limit int) ([]StrmJobRecord, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, rule_id, account_id, mode, dry_run, status, scanned_dirs, scanned_files, created_count, updated_count, skipped_count, subtitles_count, errors_count, message, started_at, finished_at
		FROM strm_jobs ORDER BY started_at DESC LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StrmJobRecord{}
	for rows.Next() {
		var j StrmJobRecord
		var dry int
		if err := rows.Scan(&j.ID, &j.RuleID, &j.AccountID, &j.Mode, &dry, &j.Status, &j.ScannedDir, &j.Scanned, &j.Created, &j.Updated, &j.Skipped, &j.Subtitles, &j.Errors, &j.Message, &j.StartedAt, &j.FinishedAt); err != nil {
			return nil, err
		}
		j.DryRun = dry == 1
		out = append(out, j)
	}
	return out, rows.Err()
}

// LinkedDeleteItem represents one queued Emby/manual linked-delete entry with undo window.
type LinkedDeleteItem struct {
	ID           string `json:"id"`
	MediaID      string `json:"media_id"`
	AccountID    string `json:"account_id"`
	RemoteID     string `json:"remote_id"`
	Name         string `json:"name"`
	DestPath     string `json:"dest_path"`
	Source       string `json:"source"`
	Status       string `json:"status"`
	ErrorMsg     string `json:"error_msg,omitempty"`
	CreatedAt    int64  `json:"created_at"`
	ExecuteAfter int64  `json:"execute_after"`
}

func (s *Store) EnqueueLinkedDelete(ctx context.Context, item LinkedDeleteItem) error {
	if item.CreatedAt == 0 {
		item.CreatedAt = time.Now().Unix()
	}
	if item.Status == "" {
		item.Status = "pending"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO linked_delete_queue(id, media_id, account_id, remote_id, name, dest_path, source, status, error_msg, created_at, execute_after)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET status = excluded.status, error_msg = excluded.error_msg
	`, item.ID, item.MediaID, item.AccountID, item.RemoteID, item.Name, item.DestPath, item.Source, item.Status, item.ErrorMsg, item.CreatedAt, item.ExecuteAfter)
	return err
}

func (s *Store) ListLinkedDeletes(ctx context.Context, limit int) ([]LinkedDeleteItem, error) {
	if limit <= 0 {
		limit = 30
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, media_id, account_id, remote_id, name, dest_path, source, status, error_msg, created_at, execute_after
		FROM linked_delete_queue ORDER BY created_at DESC LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LinkedDeleteItem{}
	for rows.Next() {
		var it LinkedDeleteItem
		if err := rows.Scan(&it.ID, &it.MediaID, &it.AccountID, &it.RemoteID, &it.Name, &it.DestPath, &it.Source, &it.Status, &it.ErrorMsg, &it.CreatedAt, &it.ExecuteAfter); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Store) UndoLinkedDelete(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE linked_delete_queue SET status = 'undone' WHERE id = ? AND status = 'pending'`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
