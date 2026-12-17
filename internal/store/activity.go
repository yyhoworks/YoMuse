package store

import (
	"context"
	"strings"
	"sync/atomic"
	"time"
)

const maxPersistedActivityEvents = 15000

var activityWriteCount atomic.Uint64

// StrmActivityEvent is a persisted YoLink-compatible activity log row covering
// STRM generation, 302 playback/direct redirects, and maintenance/linked-delete events.
type StrmActivityEvent struct {
	ID          int64  `json:"id"`
	SourceKey   string `json:"source_key,omitempty"`
	Kind        string `json:"kind"`    // "generation" | "playback" | "direct" | "maintenance"
	Event       string `json:"event"`   // "play" | "head" | "proxy" | "generate" | "repair" | "migrate" | "delete"
	Outcome     string `json:"outcome"` // "redirected" | "proxied" | "created" | "updated" | "skipped" | "completed" | "failed" | "cancelled" | "deleted"
	TimeMs      int64  `json:"time"`
	AccountID   string `json:"account_id,omitempty"`
	AccountName string `json:"account_name,omitempty"`
	RuleID      string `json:"rule_id,omitempty"`
	RuleName    string `json:"rule_name,omitempty"`
	JobID       string `json:"job_id,omitempty"`
	MediaID     string `json:"media_id,omitempty"`
	Name        string `json:"name,omitempty"`
	Path        string `json:"path,omitempty"`
	HTTPStatus  int    `json:"http_status,omitempty"`
	Millis      int64  `json:"millis,omitempty"`
	CacheHit    bool   `json:"cache_hit,omitempty"`
	ClientIP     string `json:"client_ip,omitempty"`
	UserAgent    string `json:"user_agent,omitempty"`
	Message      string `json:"message,omitempty"`
	RequestCount int    `json:"request_count,omitempty"`
	CacheHits    int    `json:"cache_hits,omitempty"`
	ResolveCount int    `json:"resolve_count,omitempty"`
}

// StrmActivityFilter filters persisted STRM activity logs.
type StrmActivityFilter struct {
	Kind      string
	Outcome   string
	AccountID string
	RuleID    string
	JobID     string
	Query     string
	Limit     int
	Offset    int
}

// StrmActivityCounts summarizes persisted events by category.
type StrmActivityCounts struct {
	Total       int `json:"total"`
	Generation  int `json:"generation"`
	Playback    int `json:"playback"`
	Maintenance int `json:"maintenance"`
	Issues      int `json:"issues"`
}

// SaveStrmActivityEvent inserts one persisted activity event and periodically trims old rows.
func (s *Store) SaveStrmActivityEvent(ctx context.Context, ev StrmActivityEvent) error {
	if s == nil || s.db == nil {
		return nil
	}
	if ev.TimeMs <= 0 {
		ev.TimeMs = time.Now().UnixMilli()
	}
	cacheInt := 0
	if ev.CacheHit {
		cacheInt = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO strm_activity_events (
			source_key, kind, event, outcome, time_ms,
			account_id, account_name, rule_id, rule_name, job_id,
			media_id, name, path, http_status, millis, cache_hit,
			client_ip, user_agent, message
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		ev.SourceKey, ev.Kind, ev.Event, ev.Outcome, ev.TimeMs,
		ev.AccountID, ev.AccountName, ev.RuleID, ev.RuleName, ev.JobID,
		ev.MediaID, ev.Name, ev.Path, ev.HTTPStatus, ev.Millis, cacheInt,
		ev.ClientIP, ev.UserAgent, ev.Message,
	)
	if err != nil {
		return err
	}
	if activityWriteCount.Add(1)%250 == 0 {
		_, _ = s.db.ExecContext(ctx, `
			DELETE FROM strm_activity_events
			WHERE id NOT IN (
				SELECT id FROM strm_activity_events ORDER BY time_ms DESC, id DESC LIMIT ?
			)
		`, maxPersistedActivityEvents)
	}
	return nil
}

// BatchInsertStrmActivityEvents inserts imported activity rows inside a single transaction (idempotent via source_key).
func (s *Store) BatchInsertStrmActivityEvents(ctx context.Context, events []StrmActivityEvent) (int, error) {
	if s == nil || s.db == nil || len(events) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT OR IGNORE INTO strm_activity_events (
			source_key, kind, event, outcome, time_ms,
			account_id, account_name, rule_id, rule_name, job_id,
			media_id, name, path, http_status, millis, cache_hit,
			client_ip, user_agent, message
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	inserted := 0
	for _, ev := range events {
		cacheInt := 0
		if ev.CacheHit {
			cacheInt = 1
		}
		res, err := stmt.ExecContext(ctx,
			ev.SourceKey, ev.Kind, ev.Event, ev.Outcome, ev.TimeMs,
			ev.AccountID, ev.AccountName, ev.RuleID, ev.RuleName, ev.JobID,
			ev.MediaID, ev.Name, ev.Path, ev.HTTPStatus, ev.Millis, cacheInt,
			ev.ClientIP, ev.UserAgent, ev.Message,
		)
		if err != nil {
			_ = stmt.Close()
			_ = tx.Rollback()
			return inserted, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			inserted++
		}
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		return inserted, err
	}
	return inserted, nil
}

// ListStrmActivityEvents queries persisted activity logs ordered newest-first.
func (s *Store) ListStrmActivityEvents(ctx context.Context, f StrmActivityFilter) ([]StrmActivityEvent, int, error) {
	if s == nil || s.db == nil {
		return []StrmActivityEvent{}, 0, nil
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 80
	}
	if limit > 500 {
		limit = 500
	}
	offset := max(0, f.Offset)

	where := make([]string, 0, 5)
	args := make([]any, 0, 8)

	switch strings.ToLower(strings.TrimSpace(f.Kind)) {
	case "", "all":
	case "playback":
		where = append(where, "kind IN ('playback', 'direct')")
	case "generation", "maintenance":
		where = append(where, "kind = ?")
		args = append(args, strings.ToLower(strings.TrimSpace(f.Kind)))
	default:
		where = append(where, "kind = ?")
		args = append(args, strings.ToLower(strings.TrimSpace(f.Kind)))
	}

	switch strings.ToLower(strings.TrimSpace(f.Outcome)) {
	case "", "all":
	case "issues":
		where = append(where, "outcome IN ('failed', 'partial', 'partial_failed', 'cancelled')")
	default:
		where = append(where, "outcome = ?")
		args = append(args, strings.ToLower(strings.TrimSpace(f.Outcome)))
	}

	if acc := strings.TrimSpace(f.AccountID); acc != "" {
		where = append(where, "account_id = ?")
		args = append(args, acc)
	}
	if rule := strings.TrimSpace(f.RuleID); rule != "" {
		where = append(where, "rule_id = ?")
		args = append(args, rule)
	}
	if job := strings.TrimSpace(f.JobID); job != "" {
		where = append(where, "job_id = ?")
		args = append(args, job)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where = append(where, "(name LIKE ? OR path LIKE ? OR message LIKE ? OR rule_name LIKE ? OR account_name LIKE ? OR user_agent LIKE ?)")
		args = append(args, like, like, like, like, like, like)
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM strm_activity_events"+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, source_key, kind, event, outcome, time_ms,
			account_id, account_name, rule_id, rule_name, job_id,
			media_id, name, path, http_status, millis, cache_hit,
			client_ip, user_agent, message
		FROM strm_activity_events`+whereSQL+`
		ORDER BY time_ms DESC, id DESC
		LIMIT ? OFFSET ?
	`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]StrmActivityEvent, 0, min(limit, max(0, total)))
	for rows.Next() {
		var ev StrmActivityEvent
		var cacheInt int
		if err := rows.Scan(
			&ev.ID, &ev.SourceKey, &ev.Kind, &ev.Event, &ev.Outcome, &ev.TimeMs,
			&ev.AccountID, &ev.AccountName, &ev.RuleID, &ev.RuleName, &ev.JobID,
			&ev.MediaID, &ev.Name, &ev.Path, &ev.HTTPStatus, &ev.Millis, &cacheInt,
			&ev.ClientIP, &ev.UserAgent, &ev.Message,
		); err != nil {
			return nil, 0, err
		}
		ev.CacheHit = cacheInt == 1
		out = append(out, ev)
	}
	return out, total, rows.Err()
}

// AggregatePlaybackEvents folds burst requests (HEAD / Range / GET within 90s)
// for the same media+account+client into a single summary row like YoLink's summary=1 view.
func AggregatePlaybackEvents(events []StrmActivityEvent) []StrmActivityEvent {
	if len(events) <= 1 {
		return events
	}
	const windowMs = int64(90 * 1000)
	out := make([]StrmActivityEvent, 0, len(events))
	for _, ev := range events {
		merged := false
		if ev.MediaID != "" {
			for i := len(out) - 1; i >= 0; i-- {
				cur := &out[i]
				if cur.TimeMs-ev.TimeMs > windowMs {
					break
				}
				if cur.MediaID == ev.MediaID && cur.AccountID == ev.AccountID && cur.ClientIP == ev.ClientIP {
					if cur.RequestCount == 0 {
						cur.RequestCount = 1
						if cur.CacheHit {
							cur.CacheHits = 1
						} else {
							cur.ResolveCount = 1
						}
					}
					cur.RequestCount++
					if ev.CacheHit {
						cur.CacheHits++
					} else {
						cur.ResolveCount++
					}
					if ev.Outcome == "failed" && cur.Outcome != "failed" {
						cur.Outcome = "failed"
						if ev.Message != "" {
							cur.Message = ev.Message
						}
					}
					if ev.Millis > cur.Millis {
						cur.Millis = ev.Millis
					}
					merged = true
					break
				}
			}
		}
		if !merged {
			item := ev
			item.RequestCount = 1
			if item.CacheHit {
				item.CacheHits = 1
			} else {
				item.ResolveCount = 1
			}
			out = append(out, item)
		}
	}
	return out
}

// CountStrmActivityEvents returns category totals for UI tab pills.
func (s *Store) CountStrmActivityEvents(ctx context.Context) (StrmActivityCounts, error) {
	var c StrmActivityCounts
	if s == nil || s.db == nil {
		return c, nil
	}
	err := s.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN kind = 'generation' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN kind IN ('playback', 'direct') THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN kind = 'maintenance' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN outcome IN ('failed', 'partial', 'partial_failed', 'cancelled') THEN 1 ELSE 0 END), 0)
		FROM strm_activity_events
	`).Scan(&c.Total, &c.Generation, &c.Playback, &c.Maintenance, &c.Issues)
	return c, err
}
