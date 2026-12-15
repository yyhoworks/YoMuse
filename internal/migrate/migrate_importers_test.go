package migrate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/pkg/cloud"
	"github.com/yyhoworks/YoMuse/pkg/playback"
	_ "modernc.org/sqlite"
)

func TestMP3SQLiteAppEnvAndCategoryYAMLLosslessImport(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open yomuse store: %v", err)
	}
	defer st.Close()

	// Build a realistic MoviePilot V3 user.db fixture.
	mp3Path := filepath.Join(tmp, "user.db")
	mp3DB, err := sql.Open("sqlite", mp3Path)
	if err != nil {
		t.Fatalf("open mp3 db: %v", err)
	}
	_, err = mp3DB.Exec(`
		CREATE TABLE systemconfig (id INTEGER PRIMARY KEY, "key" TEXT, value TEXT);
		CREATE TABLE subscribe (id INTEGER PRIMARY KEY, type TEXT, tmdbid INTEGER, name TEXT, year TEXT, season INTEGER, total_episode INTEGER, lack_episode INTEGER, best_version INTEGER, filter TEXT, save_path TEXT, state TEXT);
		CREATE TABLE site (id INTEGER PRIMARY KEY, name TEXT, url TEXT, rss TEXT, cookie TEXT, ua TEXT, proxy INTEGER, is_active BOOLEAN);
		CREATE TABLE transferhistory (id INTEGER PRIMARY KEY, src TEXT, dest TEXT, mode TEXT, type TEXT, title TEXT, year TEXT, tmdbid INTEGER, seasons TEXT, episodes TEXT, status BOOLEAN, errmsg TEXT);
	`)
	if err != nil {
		t.Fatalf("create mp3 schema: %v", err)
	}
	_, _ = mp3DB.Exec(`INSERT INTO systemconfig("key", value) VALUES
		('CustomIdentifiers', '["DemoRaw => DemoClean"]'),
		('TorrentsPriority', '["seeder","upload"]'),
		('Downloaders', '[{"type":"qbittorrent","enabled":true,"config":{"host":"http://192.0.2.10:8080","username":"demo_user","password":"demo_pass"}}]'),
		('MediaServers', '[{"type":"emby","enabled":true,"config":{"host":"http://192.0.2.10:8096","apikey":"emby-demo-key"}}]'),
		('Directories', '[{"name":"剧集","media_type":"电视剧","download_path":"/downloads/tv","library_path":"/media/tv","transfer_type":"link","scraping":true,"notify":true}]')
	`)
	_, _ = mp3DB.Exec(`INSERT INTO subscribe VALUES (1, '电视剧', 2025, 'DemoSeries', '2025', 1, 10, 2, 1, '4K', '/downloads/tv', 'R')`)
	_, _ = mp3DB.Exec(`INSERT INTO site VALUES (1, 'DemoPT', 'https://example.test', 'https://example.test/rss', 'uid=1', 'DemoUA', 0, 1)`)
	_, _ = mp3DB.Exec(`INSERT INTO transferhistory VALUES (1, '/downloads/tv/s01e01.mkv', '/media/tv/DemoSeries/S01E01.mkv', 'link', '电视剧', 'DemoSeries', '2025', 2025, 'S01', 'E01', 1, '')`)
	_ = mp3DB.Close()

	snap, err := LoadMP3SQLiteSnapshot(ctx, mp3Path)
	if err != nil {
		t.Fatalf("LoadMP3SQLiteSnapshot: %v", err)
	}
	snap.AppEnv = "MOVIE_RENAME_FORMAT={{title}} ({{year}})\nTMDB_API_KEY=demo-tmdb-key\n# comment\n"
	snap.CategoryYAML = "movie:\n  科幻电影:\n    keywords: sci-fi\n"

	// 1. Dry-run MUST NOT mutate database.
	dryRep, err := ImportSnapshotWithOptions(ctx, st, snap, MP3ImportOptions{DryRun: true})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dryRep.DryRun || dryRep.Subscriptions != 1 || dryRep.Sites != 1 || dryRep.TransferHistory != 1 || !dryRep.CategoryYAML {
		t.Fatalf("unexpected dry-run report: %+v", dryRep)
	}
	if _, ok, _ := st.GetSetting(ctx, "QB_HOST"); ok {
		t.Fatalf("dry-run must not write settings")
	}

	// 2. Live import extracts flat QB/Emby settings, app.env, category.yaml, and deduplicates history on re-import.
	liveRep, err := ImportSnapshotWithOptions(ctx, st, snap, MP3ImportOptions{DryRun: false})
	if err != nil {
		t.Fatalf("live import: %v", err)
	}
	if liveRep.Directories != 1 || liveRep.Subscriptions != 1 || liveRep.Sites != 1 || liveRep.TransferHistory != 1 {
		t.Fatalf("unexpected live report: %+v", liveRep)
	}
	if qbHost, ok, _ := st.GetSetting(ctx, "QB_HOST"); !ok || qbHost != "http://192.0.2.10:8080" {
		t.Fatalf("expected extracted QB_HOST, got %q ok=%v", qbHost, ok)
	}
	if embyKey, ok, _ := st.GetSetting(ctx, "EMBY_API_KEY"); !ok || embyKey != "emby-demo-key" {
		t.Fatalf("expected extracted EMBY_API_KEY, got %q ok=%v", embyKey, ok)
	}
	if tmdbKey, ok, _ := st.GetSetting(ctx, "TMDB_API_KEY"); !ok || tmdbKey != "demo-tmdb-key" {
		t.Fatalf("expected app.env TMDB_API_KEY, got %q ok=%v", tmdbKey, ok)
	}

	// Second import must not duplicate transfer_history row.
	_, err = ImportSnapshotWithOptions(ctx, st, snap, MP3ImportOptions{DryRun: false})
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	var thCount int
	_ = st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history`).Scan(&thCount)
	if thCount != 1 {
		t.Fatalf("expected deduplicated transfer_history count=1, got %d", thCount)
	}
}

func TestYoLinkArchiveDecryptAndPlayKeyInheritance(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open yomuse store: %v", err)
	}
	defer st.Close()

	// Create YoLink credentials.key, playback.key, and strmlink.db matching YoLink store.go.
	credKey := make([]byte, 32)
	playKey := make([]byte, 32)
	_, _ = rand.Read(credKey)
	_, _ = rand.Read(playKey)

	blk, _ := aes.NewCipher(credKey)
	gcm, _ := cipher.NewGCM(blk)
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce)
	secPlain, _ := json.Marshal(map[string]string{"cookie": "UID=demo; CID=1"})
	sealed := gcm.Seal(nonce, nonce, secPlain, []byte("acc-115"))

	ylDBPath := filepath.Join(tmp, "strmlink.db")
	ylDB, err := sql.Open("sqlite", ylDBPath)
	if err != nil {
		t.Fatalf("open yolink db: %v", err)
	}
	_, _ = ylDB.Exec(`
		CREATE TABLE accounts(id TEXT PRIMARY KEY, payload TEXT NOT NULL, secret BLOB NOT NULL);
		CREATE TABLE rules(id TEXT PRIMARY KEY, payload TEXT NOT NULL);
		CREATE TABLE media(id TEXT PRIMARY KEY, account TEXT NOT NULL, remote_id TEXT NOT NULL, source_path TEXT NOT NULL, payload TEXT NOT NULL);
		CREATE TABLE library_expected(media TEXT NOT NULL, path TEXT NOT NULL, rule TEXT NOT NULL, hash TEXT NOT NULL, payload TEXT NOT NULL, created INTEGER NOT NULL);
	`)
	accPayload, _ := json.Marshal(cloud.Account{ID: "acc-115", Provider: "115", Name: "Demo115", Root: "0"})
	rulePayload, _ := json.Marshal(yoLinkRulePayload{
		ID: "rule-1", Name: "Movies", Account: "acc-115", Folder: "100", SourcePath: "/Movies", Output: "/strm/movies", CopySubtitles: true, Enabled: true,
	})
	mid := playback.MediaID("acc-115", "115", "", "fid-99")
	mediaPayload, _ := json.Marshal(yoLinkMediaPayload{ID: mid, Account: "acc-115", RemoteID: "fid-99", PickCode: "pc99", Name: "Demo.mkv", Path: "/Movies/Demo.mkv", Size: 12345})
	_, _ = ylDB.Exec(`INSERT INTO accounts VALUES(?,?,?)`, "acc-115", string(accPayload), sealed)
	_, _ = ylDB.Exec(`INSERT INTO rules VALUES(?,?)`, "rule-1", string(rulePayload))
	_, _ = ylDB.Exec(`INSERT INTO media VALUES(?,?,?,?,?)`, mid, "acc-115", "fid-99", "/Movies/Demo.mkv", string(mediaPayload))
	_, _ = ylDB.Exec(`INSERT INTO library_expected VALUES(?,?,?,?,?,?)`, mid, "/strm/movies/Demo.strm", "rule-1", "h1", "{}", 1)
	_ = ylDB.Close()

	// Pack into a .zip bundle (testing archive upload path as well).
	zipPath := filepath.Join(tmp, "yolink-backup.zip")
	zf, _ := os.Create(zipPath)
	zw := zip.NewWriter(zf)
	for name, data := range map[string][]byte{
		"data/strmlink.db":     mustRead(t, ylDBPath),
		"data/credentials.key": credKey,
		"data/playback.key":    playKey,
	} {
		w, _ := zw.Create(name)
		_, _ = w.Write(data)
	}
	_ = zw.Close()
	_ = zf.Close()

	var reloadedKey []byte
	rep, err := ImportYoLinkArchive(ctx, st, zipPath, YoLinkImportOptions{
		DryRun:         false,
		InheritPlayKey: true,
		BaseURL:        "http://192.0.2.10:8798",
	}, nil, func(k []byte) error {
		reloadedKey = append([]byte(nil), k...)
		return nil
	})
	if err != nil {
		t.Fatalf("ImportYoLinkArchive: %v", err)
	}
	if rep.Accounts != 1 || rep.DecryptedAccounts != 1 || rep.Rules != 1 || rep.Media != 1 || !rep.PlayKeyInherited {
		t.Fatalf("unexpected yolink report: %+v", rep)
	}
	if !bytes.Equal(reloadedKey, playKey) {
		t.Fatalf("expected play.key hot-reloaded")
	}
	acc, err := st.Account("acc-115")
	if err != nil || acc.Secrets["cookie"] != "UID=demo; CID=1" {
		t.Fatalf("expected decrypted cookie preserved, got err=%v secrets=%v", err, acc.Secrets)
	}
	if diskKey, err := os.ReadFile(filepath.Join(st.DataDir(), "play.key")); err != nil || !bytes.Equal(diskKey, playKey) {
		t.Fatalf("expected inherited play.key persisted on disk")
	}

	// Regression: if reloadPlayKey fails, previous play.key is restored and DB media is NOT overwritten.
	badKey := bytes.Repeat([]byte{0x42}, 32)
	_, err = ImportYoLinkFiles(ctx, st, ylDBPath, credKey, badKey, YoLinkImportOptions{
		DryRun:         false,
		InheritPlayKey: true,
		BaseURL:        "http://192.0.2.10:8798",
	}, playKey, func(k []byte) error {
		if bytes.Equal(k, badKey) {
			return os.ErrPermission
		}
		return nil
	})
	if err == nil {
		t.Fatalf("expected error when reloadPlayKey fails")
	}
	if diskKeyAfter, _ := os.ReadFile(filepath.Join(st.DataDir(), "play.key")); !bytes.Equal(diskKeyAfter, playKey) {
		t.Fatalf("expected previous play.key restored after reload failure")
	}
}

func TestMuvyoSQLiteImportAndInplaceStrmConversion(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open yomuse store: %v", err)
	}
	defer st.Close()

	playKey := make([]byte, 32)
	_, _ = rand.Read(playKey)
	strmDir := filepath.Join(tmp, "strm-out")
	_ = os.MkdirAll(filepath.Join(strmDir, "Series"), 0o755)
	strmFile := filepath.Join(strmDir, "Series", "Ep01.strm")
	_ = os.WriteFile(strmFile, []byte("http://demo-muvyo.local:7811/redirect?storage=quark-1&path=%2FSeries%2FEp01.mkv\n"), 0o644)

	mvPath := filepath.Join(tmp, "115_files.db")
	mvDB, err := sql.Open("sqlite", mvPath)
	if err != nil {
		t.Fatalf("open muvyo db: %v", err)
	}
	_, _ = mvDB.Exec(`
		CREATE TABLE app_configs (section TEXT, "key" TEXT, value TEXT);
		CREATE TABLE strm_records (id INTEGER PRIMARY KEY, strm_path TEXT, strm_content TEXT, source_path TEXT, source TEXT, storage_slug TEXT, storage_type TEXT, created_at TEXT, pick_code TEXT, strm_name TEXT, content_hash TEXT);
		CREATE TABLE file_info (id TEXT PRIMARY KEY, storage_slug TEXT, storage_type TEXT, remote_file_id TEXT, remote_parent_id TEXT, name TEXT, parent_id TEXT, path TEXT, pickcode TEXT, sha1 TEXT, stem TEXT, suffix TEXT, is_dir INTEGER, size INTEGER, media_type TEXT);
	`)
	_, _ = mvDB.Exec(`INSERT INTO app_configs VALUES
		('cloud_drive:quark-1', 'name', 'QuarkMain'),
		('cloud_drive:quark-1', 'enabled', 'true'),
		('strm', 'copy_subtitles', 'true')
	`)
	_, _ = mvDB.Exec(`INSERT INTO file_info VALUES ('f1', 'quark-1', 'quark', 'qk-fid-1', '0', 'Ep01.mkv', '0', '/Series/Ep01.mkv', 'qk-pc-1', '', 'Ep01', '.mkv', 0, 4096, 'video')`)
	_, _ = mvDB.Exec(`INSERT INTO strm_records VALUES (1, ?, '', '/Series/Ep01.mkv', 'sync', 'quark-1', 'quark', '2026-01-01', 'qk-pc-1', 'Ep01.mkv', '')`, strmFile)
	_, _ = mvDB.Exec(`INSERT INTO strm_records VALUES (2, '/strm/ol/A.strm', '', '/A.mkv', 'sync', 'openlist-1', 'openlist', '2026-01-01', '', 'A.mkv', '')`)
	_ = mvDB.Close()

	// 1. Import Muvyo DB via HTTP multipart endpoint.
	svc := NewService(st, func(context.Context) string { return "http://192.0.2.10:8798" }, func() []byte { return playKey }, nil, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("db", "115_files.db")
	_, _ = fw.Write(mustRead(t, mvPath))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/migrate/muvyo", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Success bool          `json:"success"`
		Data    MuvyoDBReport `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	if !env.Success || env.Data.Accounts != 1 || env.Data.Rules != 1 || env.Data.Media != 1 || env.Data.SkippedByType["openlist"] != 1 {
		t.Fatalf("unexpected muvyo DB report: %+v", env)
	}

	// 2. In-place Muvyo .strm conversion (dry-run then apply).
	dryInplace, err := MigrateMuvyoStrmInplace(ctx, st, MuvyoInplaceRequest{OutputDir: strmDir, DryRun: true}, "http://192.0.2.10:8798", playKey)
	if err != nil || dryInplace.Scanned != 1 || dryInplace.Matched != 1 || dryInplace.Converted != 1 {
		t.Fatalf("unexpected dry inplace report: %+v err=%v", dryInplace, err)
	}
	if raw, _ := os.ReadFile(strmFile); !strings.Contains(string(raw), "/redirect?") {
		t.Fatalf("dry-run must not modify .strm file")
	}

	liveInplace, err := MigrateMuvyoStrmInplace(ctx, st, MuvyoInplaceRequest{OutputDir: strmDir, DryRun: false}, "http://192.0.2.10:8798", playKey)
	if err != nil || liveInplace.Converted != 1 {
		t.Fatalf("unexpected live inplace report: %+v err=%v", liveInplace, err)
	}
	rewritten, _ := os.ReadFile(strmFile)
	if !strings.HasPrefix(string(rewritten), "http://192.0.2.10:8798/play/") || !strings.Contains(string(rewritten), "?k=") {
		t.Fatalf("expected signed YoMuse /play/ URL, got %q", string(rewritten))
	}

	// Re-running inplace migration recognizes already-converted YoMuse STRM idempotently.
	rerun, err := MigrateMuvyoStrmInplace(ctx, st, MuvyoInplaceRequest{OutputDir: strmDir, DryRun: false}, "http://192.0.2.10:8798", playKey)
	if err != nil || rerun.AlreadyYoMuse != 1 || rerun.Converted != 0 {
		t.Fatalf("expected idempotent rerun, got %+v err=%v", rerun, err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}
