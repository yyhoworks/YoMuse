package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/yyhoworks/YoMuse/internal/migrate"
	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/pkg/playback"
)

func readOrCreatePlayKey(dataDir string, dryRun bool) ([]byte, error) {
	keyPath := filepath.Join(dataDir, "play.key")
	if dryRun {
		b, err := os.ReadFile(keyPath)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
		return b, nil
	}
	return playback.LoadOrCreateKey(keyPath)
}

func runImportYoLink(ctx context.Context, dataDir string, args []string) {
	fs := flag.NewFlagSet("import-yolink", flag.ExitOnError)
	dirPath := fs.String("dir", "", "Path to YoLink data directory containing strmlink.db and credentials.key")
	archivePath := fs.String("archive", "", "Path to YoLink .zip or .tar.gz archive")
	inheritKey := fs.Bool("inherit-play-key", true, "Inherit YoLink playback.key so existing STRM signatures keep working")
	dryRun := fs.Bool("dry-run", false, "Preview migration counts without writing to database")
	baseURL := fs.String("base-url", envOr("YOMUSE_BASE_URL", "http://127.0.0.1:8798"), "YoMuse external playback base URL")
	_ = fs.Parse(args)
	if *dirPath == "" && *archivePath == "" {
		log.Fatalf("usage: yomuse import-yolink -dir <yolink/data> [-inherit-play-key=true] [-dry-run=false]")
	}
	if err := migrateLegacyDB(dataDir); err != nil {
		log.Fatalf("migrate legacy sqlite db: %v", err)
	}
	st, err := store.Open(ctx, filepath.Join(dataDir, "yomuse.db"))
	if err != nil {
		log.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()
	playKey, err := readOrCreatePlayKey(st.DataDir(), *dryRun)
	if err != nil {
		log.Fatalf("read play.key: %v", err)
	}
	opts := migrate.YoLinkImportOptions{DryRun: *dryRun, InheritPlayKey: *inheritKey, BaseURL: *baseURL}
	var rep migrate.YoLinkImportReport
	if *archivePath != "" {
		rep, err = migrate.ImportYoLinkArchive(ctx, st, *archivePath, opts, playKey, nil)
	} else {
		rep, err = migrate.ImportYoLinkDir(ctx, st, *dirPath, opts, playKey, nil)
	}
	if err != nil {
		log.Fatalf("import-yolink failed: %v", err)
	}
	out, _ := json.MarshalIndent(rep, "", "  ")
	log.Printf("import-yolink completed:\n%s", string(out))
}

func runImportMuvyo(ctx context.Context, dataDir string, args []string) {
	fs := flag.NewFlagSet("import-muvyo", flag.ExitOnError)
	dbPath := fs.String("db", "", "Path to Muvyo 115_files.db")
	strmDir := fs.String("strm-dir", "", "Optional STRM directory for in-place Muvyo /redirect conversion")
	dryRun := fs.Bool("dry-run", false, "Preview migration counts without modifying DB or files")
	baseURL := fs.String("base-url", envOr("YOMUSE_BASE_URL", "http://127.0.0.1:8798"), "YoMuse external playback base URL")
	_ = fs.Parse(args)
	if *dbPath == "" && *strmDir == "" {
		log.Fatalf("usage: yomuse import-muvyo -db <115_files.db> [-strm-dir </strm>] [-dry-run=false]")
	}
	if err := migrateLegacyDB(dataDir); err != nil {
		log.Fatalf("migrate legacy sqlite db: %v", err)
	}
	st, err := store.Open(ctx, filepath.Join(dataDir, "yomuse.db"))
	if err != nil {
		log.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()
	playKey, err := readOrCreatePlayKey(st.DataDir(), *dryRun)
	if err != nil {
		log.Fatalf("load play.key: %v", err)
	}
	if *dbPath != "" {
		rep, err := migrate.ImportMuvyoSQLite(ctx, st, *dbPath, migrate.MuvyoDBOptions{
			DryRun: *dryRun, BaseURL: *baseURL, PlayKey: playKey,
		})
		if err != nil {
			log.Fatalf("import-muvyo db failed: %v", err)
		}
		out, _ := json.MarshalIndent(rep, "", "  ")
		log.Printf("import-muvyo db completed:\n%s", string(out))
	}
	if *strmDir != "" {
		rep, err := migrate.MigrateMuvyoStrmInplace(ctx, st, migrate.MuvyoInplaceRequest{
			OutputDir: *strmDir, DryRun: *dryRun,
		}, *baseURL, playKey)
		if err != nil {
			log.Fatalf("import-muvyo strm inplace failed: %v", err)
		}
		out, _ := json.MarshalIndent(rep, "", "  ")
		log.Printf("import-muvyo strm inplace completed:\n%s", string(out))
	}
}
