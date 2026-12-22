package store

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
)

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

// ClaimLinkedDelete atomically transitions a pending entry to 'processing' so concurrent
// UndoLinkedDelete and ProcessDueLinkedDeletes calls cannot race.
func (s *Store) ClaimLinkedDelete(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE linked_delete_queue SET status = 'processing' WHERE id = ? AND status = 'pending'`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// FinishLinkedDelete records the terminal status ('trashed' or 'failed') of a claimed item.
func (s *Store) FinishLinkedDelete(ctx context.Context, id, status, errMsg string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE linked_delete_queue SET status = ?, error_msg = ? WHERE id = ? AND status = 'processing'`, status, errMsg, id)
	return err
}

// DeleteLinkedDelete removes one non-processing record from linked_delete_queue history.
func (s *Store) DeleteLinkedDelete(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM linked_delete_queue WHERE id = ? AND status != 'processing'`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CloudMediaRecord pairs indexed cloud_media metadata with its STRM rule and local output path.
type CloudMediaRecord struct {
	Media    cloud.Media
	RuleID   string
	DestPath string
	StrmURL  string
}

// FindCloudMediaByPath locates cloud_media entries matching an Emby deleted item path.
// Exact-case matches take priority over case-insensitive matches, and fallback tiers fail closed
// (returning nil) whenever multiple distinct records match ambiguously across libraries.
func (s *Store) FindCloudMediaByPath(ctx context.Context, targetPath string) ([]CloudMediaRecord, error) {
	cleanTarget := strings.ReplaceAll(strings.TrimSpace(targetPath), "\\", "/")
	lowTarget := strings.ToLower(cleanTarget)
	if cleanTarget == "" {
		return nil, nil
	}
	ruleDirsExact := map[string]string{}
	ruleDirsLow := map[string]string{}
	if rrows, rerr := s.db.QueryContext(ctx, `SELECT id, output_dir FROM strm_rules`); rerr == nil {
		for rrows.Next() {
			var id, dir string
			if rrows.Scan(&id, &dir) == nil {
				norm := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(dir), "\\", "/"), "/")
				ruleDirsExact[id] = norm
				ruleDirsLow[id] = strings.ToLower(norm)
			}
		}
		_ = rrows.Close()
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, account_id, rule_id, remote_id, pickcode, name, remote_path, dest_path, strm_url, size
		FROM cloud_media
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var exactCase, exactFold []CloudMediaRecord
	var mountedCase, mountedFold []CloudMediaRecord
	var nestedCase, nestedFold []CloudMediaRecord
	for rows.Next() {
		var rec CloudMediaRecord
		if err := rows.Scan(
			&rec.Media.ID, &rec.Media.Account, &rec.RuleID, &rec.Media.RemoteID,
			&rec.Media.PickCode, &rec.Media.Name, &rec.Media.Path, &rec.DestPath,
			&rec.StrmURL, &rec.Media.Size,
		); err != nil {
			return nil, err
		}
		cleanDest := strings.ReplaceAll(strings.TrimSpace(rec.DestPath), "\\", "/")
		lowDest := strings.ToLower(cleanDest)
		if cleanDest == cleanTarget {
			exactCase = append(exactCase, rec)
			continue
		}
		if lowDest == lowTarget {
			exactFold = append(exactFold, rec)
			continue
		}
		if ruleOut := ruleDirsExact[rec.RuleID]; ruleOut != "" && strings.HasPrefix(cleanDest, ruleOut+"/") {
			relDest := strings.TrimPrefix(cleanDest, ruleOut+"/")
			baseFolder := path.Base(ruleOut)
			if baseFolder != "" && strings.HasSuffix(cleanTarget, "/"+baseFolder+"/"+relDest) {
				mountedCase = append(mountedCase, rec)
				continue
			}
			if strings.Contains(relDest, "/") && strings.HasSuffix(cleanTarget, "/"+relDest) {
				nestedCase = append(nestedCase, rec)
				continue
			}
		}
		if ruleOutLow := ruleDirsLow[rec.RuleID]; ruleOutLow != "" && strings.HasPrefix(lowDest, ruleOutLow+"/") {
			relDest := strings.TrimPrefix(lowDest, ruleOutLow+"/")
			baseFolder := path.Base(ruleOutLow)
			if baseFolder != "" && strings.HasSuffix(lowTarget, "/"+baseFolder+"/"+relDest) {
				mountedFold = append(mountedFold, rec)
				continue
			}
			if strings.Contains(relDest, "/") && strings.HasSuffix(lowTarget, "/"+relDest) {
				nestedFold = append(nestedFold, rec)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(exactCase) > 0 {
		return exactCase, nil
	}
	// Case-insensitive exact match & fallback tiers fail closed if ambiguous (> 1 candidate).
	for _, tier := range [][]CloudMediaRecord{exactFold, mountedCase, mountedFold, nestedCase, nestedFold} {
		if len(tier) == 1 {
			return tier, nil
		}
		if len(tier) > 1 {
			return nil, nil
		}
	}
	return nil, nil
}

// ListDueLinkedDeletes returns pending linked-delete items whose grace delay has elapsed.
func (s *Store) ListDueLinkedDeletes(ctx context.Context, nowUnix int64, limit int) ([]LinkedDeleteItem, error) {
	return s.listDueLinkedDeletes(ctx, nowUnix, limit, false)
}

// ListDueLocalLinkedDeletes returns pending local-only linked-delete items so paused cloud rows
// can never starve local Emby deletes when the STRM module is disabled.
func (s *Store) ListDueLocalLinkedDeletes(ctx context.Context, nowUnix int64, limit int) ([]LinkedDeleteItem, error) {
	return s.listDueLinkedDeletes(ctx, nowUnix, limit, true)
}

func (s *Store) listDueLinkedDeletes(ctx context.Context, nowUnix int64, limit int, localOnly bool) ([]LinkedDeleteItem, error) {
	if limit <= 0 {
		limit = 50
	}
	query := `
		SELECT id, media_id, account_id, remote_id, name, dest_path, source, status, error_msg, created_at, execute_after
		FROM linked_delete_queue
		WHERE status = 'pending' AND execute_after <= ?
		ORDER BY execute_after ASC LIMIT ?
	`
	if localOnly {
		query = `
		SELECT id, media_id, account_id, remote_id, name, dest_path, source, status, error_msg, created_at, execute_after
		FROM linked_delete_queue
		WHERE status = 'pending' AND execute_after <= ? AND account_id = 'local' AND remote_id = '' AND media_id = ''
		ORDER BY execute_after ASC LIMIT ?
	`
	}
	rows, err := s.db.QueryContext(ctx, query, nowUnix, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LinkedDeleteItem
	for rows.Next() {
		var it LinkedDeleteItem
		if err := rows.Scan(&it.ID, &it.MediaID, &it.AccountID, &it.RemoteID, &it.Name, &it.DestPath, &it.Source, &it.Status, &it.ErrorMsg, &it.CreatedAt, &it.ExecuteAfter); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
