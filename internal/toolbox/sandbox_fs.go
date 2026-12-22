package toolbox

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/dop251/goja"
)

const (
	// Keep readText bounded to prevent accidental OOM if a script tries to read a huge video binary as a string.
	maxScriptFSReadTextBytes = 16 << 20 // 16 MiB
)

// SandboxFSEntry is the file/directory metadata returned by ctx.fs.list and ctx.fs.stat.
type SandboxFSEntry struct {
	Exists  bool   `json:"exists"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

func sanitizeFSPath(rawPath string) (string, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" || strings.ContainsRune(p, '\x00') {
		return "", errors.New("文件路径不能为空")
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("仅允许绝对路径：%q", p)
	}
	return filepath.Clean(p), nil
}

func isFilesystemRoot(cleaned string) bool {
	return cleaned == "" || cleaned == "." || filepath.Dir(cleaned) == cleaned
}

var protectedCoreFiles = map[string]bool{
	"secret.key":       true,
	"auth.key":         true,
	"play.key":         true,
	"yomuse.db":        true,
	"yomuse.db-wal":    true,
	"yomuse.db-shm":    true,
	"yomuse.db-journal": true,
	"muvyo.db":         true,
	"muvyo.db-wal":     true,
	"muvyo.db-shm":     true,
	"yolink.db":        true,
	"yolink.db-wal":    true,
	"yolink.db-shm":    true,
}

func resolveCanonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(realPath)
	}
	// Walk up to the nearest existing ancestor to catch symlinked parent directories for not-yet-created files.
	cur := abs
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs)
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if realParent, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{realParent}, tail...)
			return filepath.Clean(filepath.Join(parts...))
		}
	}
}

func pathContains(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))
}

func protectedDataDirs(env *scriptExecEnv) []string {
	rawDirs := []string{"/data"}
	if envDir := strings.TrimSpace(os.Getenv("YOMUSE_DATA_DIR")); envDir != "" {
		rawDirs = append(rawDirs, envDir)
	}
	if env != nil && env.svc != nil && env.svc.store != nil {
		if d := strings.TrimSpace(env.svc.store.DataDir()); d != "" {
			rawDirs = append(rawDirs, d)
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(rawDirs))
	for _, d := range rawDirs {
		c := resolveCanonicalPath(d)
		key := strings.ToLower(c)
		if c != "" && !seen[key] {
			seen[key] = true
			out = append(out, c)
		}
	}
	return out
}

func isProtectedCoreTarget(canonical string, dataDirs []string) bool {
	base := strings.ToLower(filepath.Base(canonical))
	if !protectedCoreFiles[base] {
		return false
	}
	dir := filepath.Clean(filepath.Dir(canonical))
	for _, dd := range dataDirs {
		if strings.EqualFold(dir, dd) {
			return true
		}
	}
	return false
}

func guardFSPath(env *scriptExecEnv, rawPath string, isDelete, recursive bool) (string, error) {
	clean, err := sanitizeFSPath(rawPath)
	if err != nil {
		return "", err
	}
	canonical := resolveCanonicalPath(clean)
	dataDirs := protectedDataDirs(env)
	if isProtectedCoreTarget(canonical, dataDirs) {
		return "", errors.New("安全保护：禁止脚本访问 YoMuse 核心密钥或数据库文件")
	}
	if isDelete {
		for _, dd := range dataDirs {
			if strings.EqualFold(canonical, dd) || (recursive && pathContains(canonical, dd)) {
				return "", errors.New("安全保护：禁止脚本删除 YoMuse 核心数据目录")
			}
		}
	}
	return clean, nil
}

// attachJSContextFSBindings exposes full practical filesystem operations under permission tiers:
// - fs.read: list, stat, readText
// - fs.write: writeText, mkdir, rename, link, copy
// - fs.delete (high-risk): remove(path, { recursive })
// Follows Tampermonkey trust-after-consent model: only blocks empty/relative paths and filesystem root ("/").
func attachJSContextFSBindings(vm *goja.Runtime, obj *goja.Object, env *scriptExecEnv) {
	fsObj := vm.NewObject()

	_ = fsObj.Set("list", func(dirPath string) []SandboxFSEntry {
		if err := env.requirePerm(PermFSRead); err != nil {
			panic(vm.NewGoError(err))
		}
		clean, err := guardFSPath(env, dirPath, false, false)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		entries, err := os.ReadDir(clean)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		dataDirs := protectedDataDirs(env)
		out := make([]SandboxFSEntry, 0, len(entries))
		for _, de := range entries {
			full := filepath.Join(clean, de.Name())
			if isProtectedCoreTarget(resolveCanonicalPath(full), dataDirs) {
				continue
			}
			info, ierr := de.Info()
			var size, mod int64
			if ierr == nil {
				size = info.Size()
				mod = info.ModTime().Unix()
			}
			out = append(out, SandboxFSEntry{
				Exists:  true,
				Name:    de.Name(),
				Path:    full,
				IsDir:   de.IsDir(),
				Size:    size,
				ModTime: mod,
			})
		}
		return out
	})

	_ = fsObj.Set("stat", func(rawPath string) SandboxFSEntry {
		if err := env.requirePerm(PermFSRead); err != nil {
			panic(vm.NewGoError(err))
		}
		clean, err := guardFSPath(env, rawPath, false, false)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		info, serr := os.Stat(clean)
		if serr != nil {
			if os.IsNotExist(serr) {
				return SandboxFSEntry{Exists: false, Name: filepath.Base(clean), Path: clean}
			}
			panic(vm.NewGoError(serr))
		}
		return SandboxFSEntry{
			Exists:  true,
			Name:    info.Name(),
			Path:    clean,
			IsDir:   info.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime().Unix(),
		}
	})

	_ = fsObj.Set("readText", func(rawPath string) string {
		if err := env.requirePerm(PermFSRead); err != nil {
			panic(vm.NewGoError(err))
		}
		clean, err := guardFSPath(env, rawPath, false, false)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		info, err := os.Stat(clean)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if info.IsDir() {
			panic(vm.NewGoError(errors.New("ctx.fs.readText 不支持读取目录")))
		}
		if info.Size() > maxScriptFSReadTextBytes {
			panic(vm.NewGoError(fmt.Errorf("文本文件超过 16MB 内存读取保护上限 (%d bytes)", info.Size())))
		}
		f, err := os.Open(clean)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, maxScriptFSReadTextBytes+1))
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if len(raw) > maxScriptFSReadTextBytes {
			panic(vm.NewGoError(errors.New("文本文件超过 16MB 内存读取保护上限")))
		}
		return string(raw)
	})

	_ = fsObj.Set("writeText", func(rawPath, content string) bool {
		if err := env.requirePerm(PermFSWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		clean, err := guardFSPath(env, rawPath, false, false)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if isFilesystemRoot(clean) {
			panic(vm.NewGoError(errors.New("禁止对根目录执行写入")))
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.fs.writeText(%q, bytes=%d)", clean, len(content)))
			return true
		}
		if err := os.MkdirAll(filepath.Dir(clean), 0o755); err != nil {
			panic(vm.NewGoError(err))
		}
		if err := os.WriteFile(clean, []byte(content), 0o644); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})

	_ = fsObj.Set("mkdir", func(rawPath string) bool {
		if err := env.requirePerm(PermFSWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		clean, err := guardFSPath(env, rawPath, false, false)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if isFilesystemRoot(clean) {
			panic(vm.NewGoError(errors.New("根目录无需创建")))
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.fs.mkdir(%q)", clean))
			return true
		}
		if err := os.MkdirAll(clean, 0o755); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})

	_ = fsObj.Set("rename", func(rawOld, rawNew string) bool {
		if err := env.requirePerm(PermFSWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		oldPath, err := guardFSPath(env, rawOld, true, true)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		newPath, err := guardFSPath(env, rawNew, true, true)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if isFilesystemRoot(oldPath) || isFilesystemRoot(newPath) {
			panic(vm.NewGoError(errors.New("禁止对根目录执行重命名")))
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.fs.rename(%q -> %q)", oldPath, newPath))
			return true
		}
		if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
			panic(vm.NewGoError(err))
		}
		if err := os.Rename(oldPath, newPath); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})

	_ = fsObj.Set("link", func(rawSrc, rawDst string) bool {
		if err := env.requirePerm(PermFSWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		src, err := guardFSPath(env, rawSrc, false, false)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		dst, err := guardFSPath(env, rawDst, false, false)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if isFilesystemRoot(src) || isFilesystemRoot(dst) {
			panic(vm.NewGoError(errors.New("禁止对根目录执行硬链接")))
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.fs.link(%q -> %q)", src, dst))
			return true
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			panic(vm.NewGoError(err))
		}
		if err := os.Link(src, dst); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})

	_ = fsObj.Set("copy", func(rawSrc, rawDst string) bool {
		if err := env.requirePerm(PermFSWrite); err != nil {
			panic(vm.NewGoError(err))
		}
		src, err := guardFSPath(env, rawSrc, false, false)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		dst, err := guardFSPath(env, rawDst, false, false)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if isFilesystemRoot(src) || isFilesystemRoot(dst) {
			panic(vm.NewGoError(errors.New("禁止对根目录执行复制")))
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.fs.copy(%q -> %q)", src, dst))
			return true
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			panic(vm.NewGoError(err))
		}
		if err := copyFileStream(src, dst); err != nil {
			panic(vm.NewGoError(err))
		}
		return true
	})

	_ = fsObj.Set("remove", func(call goja.FunctionCall) goja.Value {
		if err := env.requirePerm(PermFSDelete); err != nil {
			panic(vm.NewGoError(err))
		}
		if len(call.Arguments) == 0 || goja.IsUndefined(call.Arguments[0]) || goja.IsNull(call.Arguments[0]) {
			panic(vm.NewGoError(errors.New("文件路径不能为空")))
		}
		recursive := false
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			if opts, ok := call.Argument(1).Export().(map[string]any); ok {
				recursive = toBool(opts["recursive"])
			}
		}
		clean, err := guardFSPath(env, call.Argument(0).String(), true, recursive)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if isFilesystemRoot(clean) {
			panic(vm.NewGoError(errors.New("防呆保护：禁止删除文件系统根目录")))
		}
		if env.dryRun {
			env.appendLog("info", fmt.Sprintf("[DRY-RUN] ctx.fs.remove(%q, recursive=%v)", clean, recursive))
			return vm.ToValue(true)
		}
		if recursive {
			if err := os.RemoveAll(clean); err != nil {
				panic(vm.NewGoError(err))
			}
		} else {
			if err := os.Remove(clean); err != nil {
				panic(vm.NewGoError(err))
			}
		}
		log.Printf("sandbox audit [%s]: fs.remove path=%q recursive=%v", env.scriptID, clean, recursive)
		env.appendLog("warn", fmt.Sprintf("[AUDIT] ctx.fs.remove(%q, recursive=%v)", clean, recursive))
		return vm.ToValue(true)
	})

	_ = obj.Set("fs", fsObj)
}

func copyFileStream(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("ctx.fs.copy 不支持直接复制目录")
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	return nil
}
