package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSettingsEncryptionAtRestAndLegacyRead(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "enc.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	// Sensitive keys must be stored encrypted with enc:v1: prefix in raw SQLite.
	sensitiveCases := map[string]string{
		"QB_PASSWORD":                "s3cr3t-pass!",
		"TMDB_API_KEY":               "tmdb-demo-key-1234",
		"site_meta:demo":             `{"cookie":"uid=1; pass=xyz"}`,
		"Downloaders":                `[{"name":"qb","password":"demo"}]`,
		"MediaServerAccountBindings": `{"token":"emby-tok-123"}`,
		"CUSTOM_WEBHOOK_TOKEN":       "tok-demo-999",
	}
	for k, plain := range sensitiveCases {
		if err := st.SetSetting(ctx, k, plain); err != nil {
			t.Fatalf("SetSetting(%s): %v", k, err)
		}
		var rawStored string
		if err := st.DB().QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, k).Scan(&rawStored); err != nil {
			t.Fatalf("raw query %s: %v", k, err)
		}
		if !strings.HasPrefix(rawStored, encryptedSettingPrefix) {
			t.Fatalf("expected %s to be encrypted at rest, got %q", k, rawStored)
		}
		if strings.Contains(rawStored, plain) {
			t.Fatalf("expected ciphertext for %s not to contain plaintext", k)
		}
		got, ok, err := st.GetSetting(ctx, k)
		if err != nil || !ok || got != plain {
			t.Fatalf("GetSetting(%s): got=%q ok=%v err=%v want=%q", k, got, ok, err, plain)
		}
	}

	// Non-sensitive keys remain plaintext for direct inspection.
	if err := st.SetSetting(ctx, "TORRENT_TAG", "YOMUSE"); err != nil {
		t.Fatalf("SetSetting non-sensitive: %v", err)
	}
	var rawTag string
	if err := st.DB().QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'TORRENT_TAG'`).Scan(&rawTag); err != nil {
		t.Fatalf("raw query TORRENT_TAG: %v", err)
	}
	if rawTag != "YOMUSE" {
		t.Fatalf("expected non-sensitive key plaintext, got %q", rawTag)
	}

	// Legacy plaintext rows written before v0.2.7 must still decrypt transparently.
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO settings(key, value) VALUES ('EMBY_API_KEY', 'legacy-plain-key')`); err != nil {
		t.Fatalf("insert legacy plaintext row: %v", err)
	}
	legacyVal, ok, err := st.GetSetting(ctx, "EMBY_API_KEY")
	if err != nil || !ok || legacyVal != "legacy-plain-key" {
		t.Fatalf("legacy plaintext read failed: got=%q ok=%v err=%v", legacyVal, ok, err)
	}

	// SetSettingTx must encrypt sensitive keys inside a caller-managed transaction.
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	if err := st.SetSettingTx(ctx, tx, "PROWLARR_API_KEY", "prowlarr-secret"); err != nil {
		_ = tx.Rollback()
		t.Fatalf("SetSettingTx: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	var rawProwlarr string
	if err := st.DB().QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'PROWLARR_API_KEY'`).Scan(&rawProwlarr); err != nil {
		t.Fatalf("raw query PROWLARR_API_KEY: %v", err)
	}
	if !strings.HasPrefix(rawProwlarr, encryptedSettingPrefix) {
		t.Fatalf("expected SetSettingTx to encrypt PROWLARR_API_KEY, got %q", rawProwlarr)
	}

	// Simulate an upgrade from schema v2 with legacy plaintext rows: migration v3 must seal them in place.
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM schema_migrations WHERE version = 3`); err != nil {
		t.Fatalf("reset migration v3: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close before upgrade: %v", err)
	}
	st, err = Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Re-open for v3 upgrade: %v", err)
	}
	defer st.Close()
	var sealedEmby string
	if err := st.DB().QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'EMBY_API_KEY'`).Scan(&sealedEmby); err != nil {
		t.Fatalf("raw query EMBY_API_KEY after v3: %v", err)
	}
	if !strings.HasPrefix(sealedEmby, encryptedSettingPrefix) {
		t.Fatalf("expected v3 migration to encrypt legacy EMBY_API_KEY, got %q", sealedEmby)
	}
	gotEmby, ok, err := st.GetSetting(ctx, "EMBY_API_KEY")
	if err != nil || !ok || gotEmby != "legacy-plain-key" {
		t.Fatalf("decrypt EMBY_API_KEY after v3 failed: got=%q ok=%v err=%v", gotEmby, ok, err)
	}

	// Tampered ciphertext must fail cleanly instead of returning garbage.
	if _, err := st.DB().ExecContext(ctx, `UPDATE settings SET value = 'enc:v1:dGFtcGVyZWQ=' WHERE key = 'QB_PASSWORD'`); err != nil {
		t.Fatalf("tamper row: %v", err)
	}
	if _, _, err := st.GetSetting(ctx, "QB_PASSWORD"); err == nil {
		t.Fatalf("expected error decrypting tampered ciphertext")
	}
}

func TestSchemaVersionIdempotencyAndTypedQueries(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "queries.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open #1: %v", err)
	}
	ver, err := st.SchemaVersion(ctx)
	if err != nil || ver != 4 {
		t.Fatalf("SchemaVersion #1: got=%d err=%v want=4", ver, err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close #1: %v", err)
	}

	// Reopening must be idempotent and retain schema version 4.
	st, err = Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open #2: %v", err)
	}
	defer st.Close()
	ver, err = st.SchemaVersion(ctx)
	if err != nil || ver != 4 {
		t.Fatalf("SchemaVersion #2: got=%d err=%v want=4", ver, err)
	}

	// Seed transfer_history, subscriptions, directories, and user_configs.
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	today := now.Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")

	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status, created_at) VALUES
		('/dl/m1.mkv', '/media/m1.mkv', 'link', '电影', 'Demo Movie', '2026', 101, 0, 0, 1, ?),
		('/dl/t1e1.mkv', '/media/t1e1.mkv', 'link', '电视剧', 'Demo Show', '2026', 202, 1, 1, 1, ?),
		('/dl/t1e2.mkv', '/media/t1e2.mkv', 'link', '电视剧', 'Demo Show', '2026', 202, 1, 2, 1, ?),
		('/dl/bad.mkv', '', 'link', '电影', 'Broken', '2025', 303, 0, 0, 0, ?)
	`, today+" 09:00:00", today+" 08:00:00", yesterday+" 20:00:00", yesterday+" 18:00:00")
	if err != nil {
		t.Fatalf("seed transfer_history: %v", err)
	}
	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO subscriptions(id, media_type, tmdb_id, title, state, username) VALUES
		('sub1', '电视剧', 202, 'Demo Show', 'R', 'demo_user'),
		('sub2', '电影', 101, 'Demo Movie', 'P', 'admin')
	`)
	if err != nil {
		t.Fatalf("seed subscriptions: %v", err)
	}
	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO directories(id, name, media_type, src_path, dest_path, transfer_mode, write_nfo, notify, enabled) VALUES
		('d1', 'Alpha', '电影', '/downloads/movies', '/media/movies', 'link', 1, 1, 1),
		('d2', 'Beta', '电视剧', '/downloads/tv', '/media/tv', 'move', 0, 0, 0)
	`)
	if err != nil {
		t.Fatalf("seed directories: %v", err)
	}

	counts := st.GetDashboardCounts(ctx, now)
	if counts.Movies != 1 || counts.TVShows != 1 || counts.Episodes != 2 ||
		counts.ActiveSubs != 1 || counts.TotalSubs != 2 || counts.PausedSubs != 1 ||
		counts.FailedTrans != 1 || counts.TodayImports != 2 {
		t.Fatalf("unexpected DashboardCounts: %+v", counts)
	}

	byDay, err := st.GetTransferCountsByDay(ctx, yesterday)
	if err != nil || byDay[today] != 2 || byDay[yesterday] != 1 {
		t.Fatalf("GetTransferCountsByDay: got=%v err=%v", byDay, err)
	}

	recent, err := st.ListRecentTransfers(ctx, 2)
	if err != nil || len(recent) != 2 || recent[0].Title != "Demo Movie" {
		t.Fatalf("ListRecentTransfers: got=%+v err=%v", recent, err)
	}

	if err := st.SetUserConfig(ctx, "demo_user:dashboard", `["storage","strm"]`); err != nil {
		t.Fatalf("SetUserConfig: %v", err)
	}
	rawCfg, ok, err := st.GetUserConfig(ctx, "demo_user:dashboard")
	if err != nil || !ok || rawCfg != `["storage","strm"]` {
		t.Fatalf("GetUserConfig: got=%q ok=%v err=%v", rawCfg, ok, err)
	}

	dirs, err := st.ListEnabledDirectories(ctx)
	if err != nil || len(dirs) != 1 || dirs[0].Name != "Alpha" || !dirs[0].WriteNFO {
		t.Fatalf("ListEnabledDirectories: got=%+v err=%v", dirs, err)
	}
	paths, err := st.ListDownloadSourcePaths(ctx)
	if err != nil || len(paths) != 2 {
		t.Fatalf("ListDownloadSourcePaths: got=%v err=%v", paths, err)
	}
}
