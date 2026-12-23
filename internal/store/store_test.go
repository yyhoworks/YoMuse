package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
)

func TestStoreOpenAndSettings(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "yomuse.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	if err := st.SetSetting(ctx, "demo_key", "demo_val"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	val, ok, err := st.GetSetting(ctx, "demo_key")
	if err != nil || !ok || val != "demo_val" {
		t.Fatalf("GetSetting mismatch: val=%q ok=%v err=%v", val, ok, err)
	}
}

// TestUpgradeFromInitialSchema reproduces Codex P1 #8: DB created by commit 7689214
// must upgrade cleanly via additive ALTER TABLE migrations.
func TestUpgradeFromInitialSchema(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy.db")

	rawDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	_, err = rawDB.ExecContext(ctx, `
		CREATE TABLE cloud_accounts (
			id TEXT PRIMARY KEY,
			provider TEXT NOT NULL,
			name TEXT NOT NULL,
			credentials_enc TEXT NOT NULL DEFAULT '',
			play_mode TEXT NOT NULL DEFAULT '302',
			enabled INTEGER NOT NULL DEFAULT 1,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE strm_rules (
			id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL,
			name TEXT NOT NULL,
			remote_dir TEXT NOT NULL,
			output_dir TEXT NOT NULL,
			sync_subtitles INTEGER NOT NULL DEFAULT 1,
			sync_nfo INTEGER NOT NULL DEFAULT 0,
			linked_delete INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
	`)
	_ = rawDB.Close()
	if err != nil {
		t.Fatalf("seed legacy schema: %v", err)
	}

	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open upgraded db: %v", err)
	}
	defer st.Close()

	// SaveAccount with secrets, then update metadata with nil Secrets (must preserve credentials).
	if err := st.SaveAccount(cloud.Account{
		ID:       "acc1",
		Provider: "115",
		Name:     "OldName",
		Root:     "0",
		Secrets:  map[string]string{"cookie": "UID=1; CID=2; SEID=3"},
	}); err != nil {
		t.Fatalf("SaveAccount initial: %v", err)
	}
	if err := st.SaveAccount(cloud.Account{
		ID:       "acc1",
		Provider: "115",
		Name:     "NewName",
		Root:     "0",
	}); err != nil {
		t.Fatalf("SaveAccount metadata edit: %v", err)
	}
	got, err := st.Account("acc1")
	if err != nil || got.Name != "NewName" || got.Secrets["cookie"] != "UID=1; CID=2; SEID=3" {
		t.Fatalf("expected preserved cookie after metadata edit, got %+v err=%v", got, err)
	}
	if err := st.SaveStrmRule(ctx, StrmRule{ID: "r1", AccountID: "acc1", Name: "Rule1", RemoteDir: "0", RemotePath: "/Movies", OutputDir: "/strm", Enabled: true}); err != nil {
		t.Fatalf("SaveStrmRule on upgraded db: %v", err)
	}
}

func TestUpgradeFromV3AddsSubscriptionExtraJSON(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v071.db")

	rawDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("open v3 db: %v", err)
	}
	_, err = rawDB.ExecContext(ctx, `
		CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at DATETIME DEFAULT CURRENT_TIMESTAMP);
		INSERT INTO schema_migrations(version, name) VALUES (1,'additive_columns_baseline'),(2,'auth_revocation_and_subscription_owner'),(3,'seal_legacy_sensitive_settings');
		CREATE TABLE subscriptions (
			id TEXT PRIMARY KEY, media_type TEXT NOT NULL, tmdb_id INTEGER NOT NULL, title TEXT NOT NULL,
			year TEXT NOT NULL DEFAULT '', season INTEGER NOT NULL DEFAULT 0, total_episode INTEGER NOT NULL DEFAULT 0,
			lack_episode INTEGER NOT NULL DEFAULT 0, best_version INTEGER NOT NULL DEFAULT 0, filter_rule TEXT NOT NULL DEFAULT '',
			save_path TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT 'R', promoted INTEGER NOT NULL DEFAULT 0,
			poster TEXT NOT NULL DEFAULT '', backdrop TEXT NOT NULL DEFAULT '', vote REAL NOT NULL DEFAULT 0,
			description TEXT NOT NULL DEFAULT '', username TEXT NOT NULL DEFAULT '', updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO subscriptions(id, media_type, tmdb_id, title) VALUES ('sub-old', '电影', 100, 'OldMovie');
	`)
	_ = rawDB.Close()
	if err != nil {
		t.Fatalf("seed v3 db: %v", err)
	}

	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open v3 db: %v", err)
	}
	defer st.Close()

	ver, err := st.SchemaVersion(ctx)
	if err != nil || ver != 4 {
		t.Fatalf("expected upgraded schema version 4, got %d err=%v", ver, err)
	}
	var extra string
	if err := st.DB().QueryRowContext(ctx, `SELECT extra_json FROM subscriptions WHERE id = 'sub-old'`).Scan(&extra); err != nil || extra != "{}" {
		t.Fatalf("expected extra_json='{}' on upgraded v0.7.1 row, got %q err=%v", extra, err)
	}
}
