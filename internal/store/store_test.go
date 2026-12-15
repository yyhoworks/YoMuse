package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoLink/pkg/cloud"
)

func TestStoreOpenAndSettings(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "yomovie.db")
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
