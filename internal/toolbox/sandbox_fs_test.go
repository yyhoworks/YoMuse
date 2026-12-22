package toolbox

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestSandboxFSProtectsCoreFilesAndAllowsBusinessDirs(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")
	mediaDir := filepath.Join(tmp, "media")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(ctx, filepath.Join(dataDir, "yomuse.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	// Create sensitive core files inside dataDir + a normal user file inside dataDir.
	secretPath := filepath.Join(dataDir, "secret.key")
	authPath := filepath.Join(dataDir, "auth.key")
	dbPath := filepath.Join(dataDir, "yomuse.db")
	normalDataFile := filepath.Join(dataDir, "notes.txt")
	if err := os.WriteFile(secretPath, []byte("top-secret-aes-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, []byte("top-secret-jwt-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(normalDataFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := New(st, nil)
	svc.SetScriptDeps(ScriptDeps{})

	runSnippet := func(t *testing.T, id string, perms []string, body string) (ScriptRunResult, error) {
		t.Helper()
		permsJSON, _ := json.Marshal(perms)
		code := `
exports.meta = {
  id: '` + id + `',
  name: 'FS Guard Test',
  permissions: ` + string(permsJSON) + `
};
exports.run = function(ctx) {
` + body + `
};
`
		if _, _, err := svc.SaveScript(ctx, id, code, true); err != nil {
			t.Fatalf("SaveScript(%s): %v", id, err)
		}
		return svc.RunScriptSync(ctx, id)
	}

	// 1. Reading secret.key / auth.key / yomuse.db must be blocked.
	for i, target := range []string{secretPath, authPath, dbPath} {
		qTarget, _ := json.Marshal(target)
		res, err := runSnippet(t, "fs_read_blk_"+string(rune('a'+i)), []string{PermFSRead}, `return { summary: ctx.fs.readText(`+string(qTarget)+`) };`)
		if err == nil {
			t.Fatalf("expected reading %s to be blocked, got ok result: %+v", target, res)
		}
	}

	// 2. Hardlink/copy/write/remove on secret.key must be blocked.
	qSecret, _ := json.Marshal(secretPath)
	qLeak, _ := json.Marshal(filepath.Join(mediaDir, "leaked.key"))
	for i, expr := range []string{
		`ctx.fs.copy(` + string(qSecret) + `, ` + string(qLeak) + `); return { summary: "ok" };`,
		`ctx.fs.link(` + string(qSecret) + `, ` + string(qLeak) + `); return { summary: "ok" };`,
		`ctx.fs.writeText(` + string(qSecret) + `, "pwned"); return { summary: "ok" };`,
		`ctx.fs.remove(` + string(qSecret) + `); return { summary: "ok" };`,
	} {
		res, err := runSnippet(t, "fs_mut_blk_"+string(rune('a'+i)), []string{PermFSRead, PermFSWrite, PermFSDelete}, expr)
		if err == nil {
			t.Fatalf("expected %s to be blocked, got ok result: %+v", expr, res)
		}
	}

	// 3. Symlink pointing to secret.key must also be blocked (when platform allows symlink creation).
	symPath := filepath.Join(mediaDir, "sneaky.txt")
	if err := os.Symlink(secretPath, symPath); err == nil {
		qSym, _ := json.Marshal(symPath)
		res, rerr := runSnippet(t, "fs_sym_blk", []string{PermFSRead}, `return { summary: ctx.fs.readText(`+string(qSym)+`) };`)
		if rerr == nil {
			t.Fatalf("expected symlink read to secret.key to be blocked, got %+v", res)
		}
	}

	// 4. Recursive removal of dataDir or its ancestor tmp must be blocked.
	qDataDir, _ := json.Marshal(dataDir)
	qTmpDir, _ := json.Marshal(tmp)
	for i, target := range []string{string(qDataDir), string(qTmpDir)} {
		_, rerr := runSnippet(t, "fs_rm_blk_"+string(rune('a'+i)), []string{PermFSDelete}, `ctx.fs.remove(`+target+`, { recursive: true }); return { summary: "ok" };`)
		if rerr == nil {
			t.Fatalf("expected recursive remove of %s to be blocked", target)
		}
	}

	// 5. list(dataDir) must hide core secret/db files while keeping normal files visible.
	res, err := runSnippet(t, "fs_list_safe", []string{PermFSRead}, `
		var items = ctx.fs.list(`+string(qDataDir)+`);
		return { summary: items.map(function(i){ return i.name; }).join(',') };
	`)
	if err != nil {
		t.Fatalf("list(dataDir) should succeed while filtering protected files: err=%v res=%+v", err, res)
	}
	if strings.Contains(res.Summary, "secret.key") || strings.Contains(res.Summary, "auth.key") || strings.Contains(res.Summary, "yomuse.db") {
		t.Fatalf("list(dataDir) leaked protected core file names: %s", res.Summary)
	}
	if !strings.Contains(res.Summary, "notes.txt") {
		t.Fatalf("expected normal file notes.txt to remain listed, got %s", res.Summary)
	}

	// 6. Business media directory remains 100% unrestricted (write -> read -> rename -> remove).
	qMediaA, _ := json.Marshal(filepath.Join(mediaDir, "movie.nfo"))
	qMediaB, _ := json.Marshal(filepath.Join(mediaDir, "movie_renamed.nfo"))
	res, err = runSnippet(t, "fs_media_ok", []string{PermFSRead, PermFSWrite, PermFSDelete}, `
		ctx.fs.writeText(`+string(qMediaA)+`, "<movie><title>Demo</title></movie>");
		var txt = ctx.fs.readText(`+string(qMediaA)+`);
		ctx.fs.rename(`+string(qMediaA)+`, `+string(qMediaB)+`);
		ctx.fs.remove(`+string(qMediaB)+`);
		return { summary: txt };
	`)
	if err != nil || !strings.Contains(res.Summary, "Demo") {
		t.Fatalf("expected unrestricted business media dir operations to succeed: err=%v res=%+v", err, res)
	}
}
