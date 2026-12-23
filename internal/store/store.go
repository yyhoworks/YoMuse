package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS directories (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	media_type TEXT NOT NULL DEFAULT '',
	src_path TEXT NOT NULL,
	dest_path TEXT NOT NULL,
	transfer_mode TEXT NOT NULL DEFAULT 'link',
	write_nfo INTEGER NOT NULL DEFAULT 0,
	notify INTEGER NOT NULL DEFAULT 1,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS subscriptions (
	id TEXT PRIMARY KEY,
	media_type TEXT NOT NULL,
	tmdb_id INTEGER NOT NULL,
	title TEXT NOT NULL,
	year TEXT NOT NULL DEFAULT '',
	season INTEGER NOT NULL DEFAULT 0,
	total_episode INTEGER NOT NULL DEFAULT 0,
	lack_episode INTEGER NOT NULL DEFAULT 0,
	best_version INTEGER NOT NULL DEFAULT 0,
	filter_rule TEXT NOT NULL DEFAULT '',
	save_path TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'R',
	promoted INTEGER NOT NULL DEFAULT 0,
	poster TEXT NOT NULL DEFAULT '',
	backdrop TEXT NOT NULL DEFAULT '',
	vote REAL NOT NULL DEFAULT 0,
	description TEXT NOT NULL DEFAULT '',
	username TEXT NOT NULL DEFAULT '',
	extra_json TEXT NOT NULL DEFAULT '{}',
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS transfer_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	src_path TEXT NOT NULL,
	dest_path TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'link',
	media_type TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	year TEXT NOT NULL DEFAULT '',
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	season INTEGER NOT NULL DEFAULT 0,
	episode INTEGER NOT NULL DEFAULT 0,
	status INTEGER NOT NULL DEFAULT 1,
	errmsg TEXT NOT NULL DEFAULT '',
	image TEXT NOT NULL DEFAULT '',
	src_storage TEXT NOT NULL DEFAULT 'local',
	dest_storage TEXT NOT NULL DEFAULT 'local',
	file_size INTEGER NOT NULL DEFAULT 0,
	category TEXT NOT NULL DEFAULT '',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_transfer_history_tmdb ON transfer_history(tmdb_id, season, episode);
CREATE INDEX IF NOT EXISTS idx_transfer_history_created ON transfer_history(created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS sites (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'prowlarr',
	rss_url TEXT NOT NULL DEFAULT '',
	hr_hours INTEGER NOT NULL DEFAULT 0,
	min_ratio REAL NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS site_userdata (
	domain TEXT PRIMARY KEY,
	name TEXT NOT NULL DEFAULT '',
	username TEXT NOT NULL DEFAULT '',
	userid TEXT NOT NULL DEFAULT '',
	user_level TEXT NOT NULL DEFAULT '',
	join_at TEXT NOT NULL DEFAULT '',
	bonus REAL NOT NULL DEFAULT 0,
	upload INTEGER NOT NULL DEFAULT 0,
	download INTEGER NOT NULL DEFAULT 0,
	ratio REAL NOT NULL DEFAULT 0,
	seeding INTEGER NOT NULL DEFAULT 0,
	leeching INTEGER NOT NULL DEFAULT 0,
	seeding_size INTEGER NOT NULL DEFAULT 0,
	leeching_size INTEGER NOT NULL DEFAULT 0,
	message_unread INTEGER NOT NULL DEFAULT 0,
	err_msg TEXT NOT NULL DEFAULT '',
	updated_day TEXT NOT NULL DEFAULT '',
	updated_time TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS site_statistics (
	domain TEXT PRIMARY KEY,
	success INTEGER NOT NULL DEFAULT 0,
	fail INTEGER NOT NULL DEFAULT 0,
	seconds INTEGER NOT NULL DEFAULT 0,
	lst_state INTEGER NOT NULL DEFAULT 0,
	lst_mod_date TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS site_icons (
	domain TEXT PRIMARY KEY,
	name TEXT NOT NULL DEFAULT '',
	url TEXT NOT NULL DEFAULT '',
	base64 TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS cloud_accounts (
	id TEXT PRIMARY KEY,
	provider TEXT NOT NULL,
	name TEXT NOT NULL,
	root TEXT NOT NULL DEFAULT '0',
	drive TEXT NOT NULL DEFAULT '',
	credentials_enc TEXT NOT NULL DEFAULT '',
	play_mode TEXT NOT NULL DEFAULT '302',
	enabled INTEGER NOT NULL DEFAULT 1,
	revision INTEGER NOT NULL DEFAULT 1,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS strm_rules (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL,
	name TEXT NOT NULL,
	remote_dir TEXT NOT NULL,
	remote_path TEXT NOT NULL DEFAULT '/',
	output_dir TEXT NOT NULL,
	sync_subtitles INTEGER NOT NULL DEFAULT 1,
	sync_nfo INTEGER NOT NULL DEFAULT 0,
	linked_delete INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	last_run_at INTEGER NOT NULL DEFAULT 0,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS cloud_media (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL,
	rule_id TEXT NOT NULL DEFAULT '',
	remote_id TEXT NOT NULL,
	pickcode TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	remote_path TEXT NOT NULL,
	dest_path TEXT NOT NULL,
	strm_url TEXT NOT NULL,
	size INTEGER NOT NULL DEFAULT 0,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_cloud_media_rule ON cloud_media(rule_id);
CREATE INDEX IF NOT EXISTS idx_cloud_media_dest ON cloud_media(dest_path);

CREATE TABLE IF NOT EXISTS strm_jobs (
	id TEXT PRIMARY KEY,
	rule_id TEXT NOT NULL DEFAULT '',
	account_id TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL,
	dry_run INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL,
	scanned_dirs INTEGER NOT NULL DEFAULT 0,
	scanned_files INTEGER NOT NULL DEFAULT 0,
	created_count INTEGER NOT NULL DEFAULT 0,
	updated_count INTEGER NOT NULL DEFAULT 0,
	skipped_count INTEGER NOT NULL DEFAULT 0,
	subtitles_count INTEGER NOT NULL DEFAULT 0,
	errors_count INTEGER NOT NULL DEFAULT 0,
	message TEXT NOT NULL DEFAULT '',
	started_at INTEGER NOT NULL DEFAULT 0,
	finished_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS strm_activity_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source_key TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL,
	event TEXT NOT NULL DEFAULT '',
	outcome TEXT NOT NULL,
	time_ms INTEGER NOT NULL,
	account_id TEXT NOT NULL DEFAULT '',
	account_name TEXT NOT NULL DEFAULT '',
	rule_id TEXT NOT NULL DEFAULT '',
	rule_name TEXT NOT NULL DEFAULT '',
	job_id TEXT NOT NULL DEFAULT '',
	media_id TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	http_status INTEGER NOT NULL DEFAULT 0,
	millis INTEGER NOT NULL DEFAULT 0,
	cache_hit INTEGER NOT NULL DEFAULT 0,
	client_ip TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_strm_activity_time ON strm_activity_events(time_ms DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_strm_activity_kind ON strm_activity_events(kind, time_ms DESC, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_strm_activity_source_key ON strm_activity_events(source_key) WHERE source_key <> '';

CREATE TABLE IF NOT EXISTS linked_delete_queue (
	id TEXT PRIMARY KEY,
	media_id TEXT NOT NULL,
	account_id TEXT NOT NULL,
	remote_id TEXT NOT NULL,
	name TEXT NOT NULL,
	dest_path TEXT NOT NULL,
	source TEXT NOT NULL DEFAULT 'emby',
	status TEXT NOT NULL DEFAULT 'pending',
	error_msg TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	execute_after INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	email TEXT NOT NULL DEFAULT '',
	hashed_password TEXT NOT NULL DEFAULT '',
	is_active INTEGER NOT NULL DEFAULT 1,
	is_superuser INTEGER NOT NULL DEFAULT 0,
	avatar TEXT NOT NULL DEFAULT '',
	is_otp INTEGER NOT NULL DEFAULT 0,
	permissions_json TEXT NOT NULL DEFAULT '{}',
	settings_json TEXT NOT NULL DEFAULT '{}',
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS notifications_log (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	mtype TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	text TEXT NOT NULL DEFAULT '',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS user_configs (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS rss_seen (
	item_key TEXT PRIMARY KEY,
	sub_id TEXT NOT NULL DEFAULT '',
	seen_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sub_torrents (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	sub_id TEXT NOT NULL,
	title TEXT NOT NULL,
	enclosure TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'active',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sub_torrents_sub ON sub_torrents(sub_id, state);

CREATE TABLE IF NOT EXISTS revoked_tokens (
	jti TEXT PRIMARY KEY,
	exp INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_revoked_tokens_exp ON revoked_tokens(exp);

CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
`

// Store encapsulates SQLite persistence for YoMuse.
type Store struct {
	db        *sql.DB
	dataDir   string
	secretKey []byte
}

func Open(ctx context.Context, dbPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("store: mkdir: %w", err)
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: migrate: %w", err)
	}
	dir := filepath.Dir(dbPath)
	secKey, err := loadOrCreateSecretKey(filepath.Join(dir, "secret.key"))
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: secret key: %w", err)
	}
	if err := runSchemaMigrations(ctx, db, secKey); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: schema migrate: %w", err)
	}
	return &Store{db: db, dataDir: dir, secretKey: secKey}, nil
}

// runSchemaMigrations applies versioned, idempotent schema migrations tracked in schema_migrations.
func runSchemaMigrations(ctx context.Context, db *sql.DB, secretKey []byte) error {
	steps := []struct {
		version int
		name    string
		fn      func(context.Context, *sql.DB) error
	}{
		{1, "additive_columns_baseline", migrateAdditiveColumns},
		{2, "auth_revocation_and_subscription_owner", func(ctx context.Context, db *sql.DB) error {
			has, err := tableHasColumn(ctx, db, "subscriptions", "username")
			if err != nil {
				return err
			}
			if !has {
				if _, err := db.ExecContext(ctx, `ALTER TABLE subscriptions ADD COLUMN username TEXT NOT NULL DEFAULT ''`); err != nil {
					return err
				}
			}
			return nil
		}},
		{3, "seal_legacy_sensitive_settings", func(ctx context.Context, db *sql.DB) error {
			return sealLegacySensitiveSettings(ctx, db, secretKey)
		}},
		{4, "subscription_extra_json", func(ctx context.Context, db *sql.DB) error {
			has, err := tableHasColumn(ctx, db, "subscriptions", "extra_json")
			if err != nil {
				return err
			}
			if !has {
				if _, err := db.ExecContext(ctx, `ALTER TABLE subscriptions ADD COLUMN extra_json TEXT NOT NULL DEFAULT '{}'`); err != nil {
					return err
				}
			}
			return nil
		}},
	}
	for _, step := range steps {
		var exists int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, step.version).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		if err := step.fn(ctx, db); err != nil {
			return fmt.Errorf("migration v%d (%s): %w", step.version, step.name, err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations(version, name) VALUES (?, ?)`, step.version, step.name); err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion returns the highest applied migration version recorded in schema_migrations.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v)
	return v, err
}

// migrateAdditiveColumns upgrades databases created by earlier revisions (e.g. 7689214)
// where CREATE TABLE IF NOT EXISTS does not add newly introduced columns.
func migrateAdditiveColumns(ctx context.Context, db *sql.DB) error {
	migrations := []struct {
		table string
		col   string
		ddl   string
	}{
		{"cloud_accounts", "root", `ALTER TABLE cloud_accounts ADD COLUMN root TEXT NOT NULL DEFAULT '0'`},
		{"cloud_accounts", "drive", `ALTER TABLE cloud_accounts ADD COLUMN drive TEXT NOT NULL DEFAULT ''`},
		{"cloud_accounts", "revision", `ALTER TABLE cloud_accounts ADD COLUMN revision INTEGER NOT NULL DEFAULT 1`},
		{"strm_rules", "remote_path", `ALTER TABLE strm_rules ADD COLUMN remote_path TEXT NOT NULL DEFAULT '/'`},
		{"strm_rules", "last_run_at", `ALTER TABLE strm_rules ADD COLUMN last_run_at INTEGER NOT NULL DEFAULT 0`},
		{"subscriptions", "promoted", `ALTER TABLE subscriptions ADD COLUMN promoted INTEGER NOT NULL DEFAULT 0`},
		{"subscriptions", "poster", `ALTER TABLE subscriptions ADD COLUMN poster TEXT NOT NULL DEFAULT ''`},
		{"subscriptions", "backdrop", `ALTER TABLE subscriptions ADD COLUMN backdrop TEXT NOT NULL DEFAULT ''`},
		{"subscriptions", "vote", `ALTER TABLE subscriptions ADD COLUMN vote REAL NOT NULL DEFAULT 0`},
		{"subscriptions", "description", `ALTER TABLE subscriptions ADD COLUMN description TEXT NOT NULL DEFAULT ''`},
		{"subscriptions", "username", `ALTER TABLE subscriptions ADD COLUMN username TEXT NOT NULL DEFAULT ''`},
		{"subscriptions", "extra_json", `ALTER TABLE subscriptions ADD COLUMN extra_json TEXT NOT NULL DEFAULT '{}'`},
		{"transfer_history", "image", `ALTER TABLE transfer_history ADD COLUMN image TEXT NOT NULL DEFAULT ''`},
		{"transfer_history", "src_storage", `ALTER TABLE transfer_history ADD COLUMN src_storage TEXT NOT NULL DEFAULT 'local'`},
		{"transfer_history", "dest_storage", `ALTER TABLE transfer_history ADD COLUMN dest_storage TEXT NOT NULL DEFAULT 'local'`},
		{"transfer_history", "file_size", `ALTER TABLE transfer_history ADD COLUMN file_size INTEGER NOT NULL DEFAULT 0`},
		{"transfer_history", "category", `ALTER TABLE transfer_history ADD COLUMN category TEXT NOT NULL DEFAULT ''`},
	}
	for _, m := range migrations {
		has, err := tableHasColumn(ctx, db, m.table, m.col)
		if err != nil {
			return err
		}
		if !has {
			if _, err := db.ExecContext(ctx, m.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

func tableHasColumn(ctx context.Context, db *sql.DB, table, col string) (bool, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == col {
			return true, nil
		}
	}
	return false, rows.Err()
}

// DB exposes the underlying *sql.DB for domain repositories in sibling internal packages.
func (s *Store) DB() *sql.DB { return s.db }

// DataDir returns the directory holding yomuse.db and key files.
func (s *Store) DataDir() string { return s.dataDir }

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	stored, err := s.sealSettingValue(key, value)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO settings(key, value, updated_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, key, stored)
	return err
}

// SetSettingTx upserts a setting within an existing SQL transaction while applying at-rest encryption for sensitive keys.
func (s *Store) SetSettingTx(ctx context.Context, tx *sql.Tx, key, value string) error {
	stored, err := s.sealSettingValue(key, value)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO settings(key, value, updated_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, key, stored)
	return err
}

func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	plain, err := s.openSettingValue(key, val)
	if err != nil {
		return "", false, err
	}
	return plain, true, nil
}

// DeleteSetting removes a key from the settings table if present.
func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
	return err
}

// RevokeToken persists a revoked token identifier until its expiry timestamp and prunes expired rows.
func (s *Store) RevokeToken(ctx context.Context, jti string, exp, now int64) error {
	if jti == "" {
		return nil
	}
	if exp <= 0 {
		exp = now + 86400
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM revoked_tokens WHERE exp < ?`, now)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO revoked_tokens(jti, exp) VALUES (?, ?)
		ON CONFLICT(jti) DO UPDATE SET exp = excluded.exp
	`, jti, exp)
	return err
}

// IsTokenRevoked reports whether jti has been explicitly revoked and has not yet expired.
func (s *Store) IsTokenRevoked(ctx context.Context, jti string, now int64) (bool, error) {
	if jti == "" {
		return false, nil
	}
	var exp int64
	err := s.db.QueryRowContext(ctx, `SELECT exp FROM revoked_tokens WHERE jti = ?`, jti).Scan(&exp)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return exp >= now, nil
}
