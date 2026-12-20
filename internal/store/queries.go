package store

import (
	"context"
	"database/sql"
	"time"
)

// DashboardCounts holds aggregate media, subscription, and transfer counters for the dashboard.
type DashboardCounts struct {
	Movies        int
	TVShows       int
	Episodes      int
	MoviesMonth   int
	TVMonth       int
	EpisodesMonth int
	ActiveSubs    int
	TotalSubs     int
	PausedSubs    int
	FailedTrans   int
	TodayImports  int
}

// RecentTransferRow represents one recent transfer_history record for dashboard display.
type RecentTransferRow struct {
	ID          int
	Title       string
	Year        string
	MediaType   string
	Season      int
	Episode     int
	Mode        string
	DestPath    string
	Status      int
	Image       string
	SrcStorage  string
	DestStorage string
	FileSize    int64
	Category    string
	CreatedAt   string
}

// EnabledDirectoryRow represents one enabled local transfer directory rule.
type EnabledDirectoryRow struct {
	Name         string
	MediaType    string
	SrcPath      string
	DestPath     string
	TransferMode string
	WriteNFO     bool
	Notify       bool
}

// GetDashboardCounts executes the consolidated dashboard counters query set.
func (s *Store) GetDashboardCounts(ctx context.Context, now time.Time) DashboardCounts {
	var c DashboardCounts
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND media_type = '电影'`).Scan(&c.Movies)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT tmdb_id) FROM transfer_history WHERE status = 1 AND media_type = '电视剧'`).Scan(&c.TVShows)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND media_type = '电视剧'`).Scan(&c.Episodes)
	monthAgo := now.AddDate(0, 0, -30).Format("2006-01-02")
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND media_type = '电影' AND created_at >= ?`, monthAgo).Scan(&c.MoviesMonth)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT tmdb_id) FROM transfer_history WHERE status = 1 AND media_type = '电视剧' AND created_at >= ?`, monthAgo).Scan(&c.TVMonth)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND media_type = '电视剧' AND created_at >= ?`, monthAgo).Scan(&c.EpisodesMonth)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM subscriptions WHERE state = 'R'`).Scan(&c.ActiveSubs)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM subscriptions`).Scan(&c.TotalSubs)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM subscriptions WHERE state IN ('P', 'S')`).Scan(&c.PausedSubs)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 0`).Scan(&c.FailedTrans)
	todayPrefix := now.Format("2006-01-02") + "%"
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND created_at LIKE ?`, todayPrefix).Scan(&c.TodayImports)
	return c
}

// GetTransferCountsByDay returns successful transfer counts keyed by YYYY-MM-DD since startDay.
func (s *Store) GetTransferCountsByDay(ctx context.Context, startDay string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT substr(created_at, 1, 10) AS day, COUNT(*) FROM transfer_history
		WHERE status = 1 AND substr(created_at, 1, 10) >= ?
		GROUP BY day
	`, startDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int, 7)
	for rows.Next() {
		var day string
		var cnt int
		if rows.Scan(&day, &cnt) == nil {
			out[day] = cnt
		}
	}
	return out, rows.Err()
}

// ListRecentTransfers returns the most recent transfer_history entries up to limit.
func (s *Store) ListRecentTransfers(ctx context.Context, limit int) ([]RecentTransferRow, error) {
	if limit <= 0 {
		limit = 24
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, title, year, media_type, season, episode, mode, dest_path, status,
		       image, src_storage, dest_storage, file_size, category, created_at
		FROM transfer_history ORDER BY created_at DESC, id DESC LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RecentTransferRow, 0, limit)
	for rows.Next() {
		var r RecentTransferRow
		if rows.Scan(&r.ID, &r.Title, &r.Year, &r.MediaType, &r.Season, &r.Episode, &r.Mode, &r.DestPath, &r.Status,
			&r.Image, &r.SrcStorage, &r.DestStorage, &r.FileSize, &r.Category, &r.CreatedAt) == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// GetUserConfig reads a raw JSON/string value from user_configs by storage key.
func (s *Store) GetUserConfig(ctx context.Context, storageKey string) (string, bool, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM user_configs WHERE key = ?`, storageKey).Scan(&raw)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return raw, true, nil
}

// SetUserConfig upserts a raw JSON/string value into user_configs.
func (s *Store) SetUserConfig(ctx context.Context, storageKey, raw string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO user_configs(key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, storageKey, raw)
	return err
}

// ListEnabledDirectories returns enabled local transfer directories ordered by name.
func (s *Store) ListEnabledDirectories(ctx context.Context) ([]EnabledDirectoryRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT name, media_type, src_path, dest_path, transfer_mode, write_nfo, notify
		FROM directories WHERE enabled = 1 ORDER BY name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EnabledDirectoryRow{}
	for rows.Next() {
		var r EnabledDirectoryRow
		var nfo, not int
		if rows.Scan(&r.Name, &r.MediaType, &r.SrcPath, &r.DestPath, &r.TransferMode, &nfo, &not) == nil {
			r.WriteNFO = nfo == 1
			r.Notify = not == 1
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// ListDownloadSourcePaths returns distinct non-empty src_path entries from directories.
func (s *Store) ListDownloadSourcePaths(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT src_path FROM directories WHERE src_path != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	paths := []string{}
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil {
			paths = append(paths, p)
		}
	}
	return paths, rows.Err()
}
