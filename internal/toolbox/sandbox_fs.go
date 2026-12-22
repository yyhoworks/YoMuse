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
		clean, err := sanitizeFSPath(dirPath)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		entries, err := os.ReadDir(clean)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		out := make([]SandboxFSEntry, 0, len(entries))
		for _, de := range entries {
			info, ierr := de.Info()
			var size, mod int64
			if ierr == nil {
				size = info.Size()
				mod = info.ModTime().Unix()
			}
			out = append(out, SandboxFSEntry{
				Exists:  true,
				Name:    de.Name(),
				Path:    filepath.Join(clean, de.Name()),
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
		clean, err := sanitizeFSPath(rawPath)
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
		clean, err := sanitizeFSPath(rawPath)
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
		clean, err := sanitizeFSPath(rawPath)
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
		clean, err := sanitizeFSPath(rawPath)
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
		oldPath, err := sanitizeFSPath(rawOld)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		newPath, err := sanitizeFSPath(rawNew)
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
		src, err := sanitizeFSPath(rawSrc)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		dst, err := sanitizeFSPath(rawDst)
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
		src, err := sanitizeFSPath(rawSrc)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		dst, err := sanitizeFSPath(rawDst)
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
		clean, err := sanitizeFSPath(call.Argument(0).String())
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if isFilesystemRoot(clean) {
			panic(vm.NewGoError(errors.New("防呆保护：禁止删除文件系统根目录")))
		}
		recursive := false
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			if opts, ok := call.Argument(1).Export().(map[string]any); ok {
				recursive = toBool(opts["recursive"])
			}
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
