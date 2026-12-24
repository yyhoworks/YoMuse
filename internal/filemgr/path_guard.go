package filemgr

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type pathPolicy struct {
	dataDir     string   // Layer 1: absolute deny (YOMUSE_DATA_DIR)
	hardDeny    []string // Layer 1: kernel virtual filesystems (/proc, /sys, /dev)
	envRoots    []string // Layer 2 (explicit env override: YOMUSE_FILEMGR_ROOTS)
	allowRoots  []string // Layer 2: envRoots + configured local Directories
	systemDenys []string // Layer 3: OS system paths (overridden by Layer 2)
}

type pathAccessError struct {
	status int
	msg    string
}

func (e *pathAccessError) Error() string { return e.msg }

func normComparePath(p string) string {
	clean := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}

func isFilesystemRoot(p string) bool {
	clean := filepath.Clean(p)
	if clean == "/" || clean == string(filepath.Separator) || clean == "." {
		return true
	}
	return filepath.Dir(clean) == clean
}

func isSameOrWithin(target, base string) bool {
	if base == "" || target == "" {
		return false
	}
	rel, err := filepath.Rel(normComparePath(base), normComparePath(target))
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isStrictlyWithin(target, base string) bool {
	if base == "" || target == "" {
		return false
	}
	rel, err := filepath.Rel(normComparePath(base), normComparePath(target))
	if err != nil || rel == "." {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolveBestEffort resolves symlinks for the deepest existing ancestor and re-attaches
// any non-existent trailing segments so comparisons remain canonical even on 8.3/symlinked roots.
func resolveBestEffort(raw string) string {
	clean := filepath.Clean(raw)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	cur := clean
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Clean(filepath.Join(parts...))
		}
	}
}

func splitEnvRoots(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, chunk := range strings.Split(raw, ",") {
		for _, item := range filepath.SplitList(chunk) {
			if t := strings.TrimSpace(item); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

func (s *Service) buildPathPolicy(ctx context.Context) pathPolicy {
	var pol pathPolicy
	if s.store != nil && strings.TrimSpace(s.store.DataDir()) != "" {
		pol.dataDir = resolveBestEffort(s.store.DataDir())
	}
	if runtime.GOOS != "windows" {
		for _, p := range []string{"/proc", "/sys", "/dev"} {
			pol.hardDeny = append(pol.hardDeny, resolveBestEffort(p))
		}
		for _, p := range []string{
			"/etc", "/bin", "/sbin", "/usr", "/lib", "/lib64",
			"/boot", "/root", "/run", "/var", "/tmp",
		} {
			pol.systemDenys = append(pol.systemDenys, resolveBestEffort(p))
		}
	} else {
		sysDrive := os.Getenv("SystemDrive")
		if strings.TrimSpace(sysDrive) == "" {
			sysDrive = "C:"
		}
		for _, p := range []string{
			filepath.Join(sysDrive+`\`, "Windows"),
			filepath.Join(sysDrive+`\`, "Program Files"),
			filepath.Join(sysDrive+`\`, "Program Files (x86)"),
			filepath.Join(sysDrive+`\`, "ProgramData"),
		} {
			pol.systemDenys = append(pol.systemDenys, resolveBestEffort(p))
		}
	}

	seen := map[string]bool{}
	addRoot := func(raw string, isEnv bool) {
		raw = strings.TrimSpace(raw)
		if raw == "" || !filepath.IsAbs(raw) {
			return
		}
		resolved := resolveBestEffort(raw)
		if isFilesystemRoot(resolved) || pol.isHardDenied(resolved) {
			return
		}
		key := normComparePath(resolved)
		if isEnv {
			pol.envRoots = append(pol.envRoots, resolved)
		}
		if !seen[key] {
			seen[key] = true
			pol.allowRoots = append(pol.allowRoots, resolved)
		}
	}

	for _, r := range splitEnvRoots(os.Getenv("YOMUSE_FILEMGR_ROOTS")) {
		addRoot(r, true)
	}
	if s.store != nil {
		if raw, ok, _ := s.store.GetSetting(ctx, "Directories"); ok && strings.TrimSpace(raw) != "" {
			var list []map[string]any
			if json.Unmarshal([]byte(raw), &list) == nil {
				for _, item := range list {
					stName, _ := item["storage"].(string)
					if isLocalStorage(stName) {
						if dp, _ := item["download_path"].(string); dp != "" {
							addRoot(dp, false)
						}
					}
					libSt, _ := item["library_storage"].(string)
					if libSt == "" {
						libSt = stName
					}
					if isLocalStorage(libSt) {
						if lp, _ := item["library_path"].(string); lp != "" {
							addRoot(lp, false)
						}
					}
				}
			}
		}
		if dirs, err := s.store.ListEnabledDirectories(ctx); err == nil {
			for _, d := range dirs {
				addRoot(d.SrcPath, false)
				addRoot(d.DestPath, false)
			}
		}
	}
	return pol
}

func (p pathPolicy) isHardDenied(resolved string) bool {
	if p.dataDir != "" && isSameOrWithin(resolved, p.dataDir) {
		return true
	}
	for _, d := range p.hardDeny {
		if isSameOrWithin(resolved, d) {
			return true
		}
	}
	return false
}

// containsHardDenied checks whether deleting/renaming resolved would also destroy or move
// YOMUSE_DATA_DIR or a Layer 1 kernel virtual directory nested underneath it.
func (p pathPolicy) containsHardDenied(resolved string) bool {
	if p.dataDir != "" && isSameOrWithin(p.dataDir, resolved) {
		return true
	}
	for _, d := range p.hardDeny {
		if isSameOrWithin(d, resolved) {
			return true
		}
	}
	return false
}

func (p pathPolicy) matchAllowRoot(resolved string) (string, bool) {
	// Pick the most specific (longest) allowRoot containing resolved.
	best := ""
	for _, r := range p.allowRoots {
		if isSameOrWithin(resolved, r) && len(r) > len(best) {
			best = r
		}
	}
	return best, best != ""
}

func (p pathPolicy) isInAllowRoots(resolved string) bool {
	_, ok := p.matchAllowRoot(resolved)
	return ok
}

func (p pathPolicy) isStrictlyInAllowRoots(resolved string) bool {
	for _, r := range p.allowRoots {
		if isStrictlyWithin(resolved, r) {
			return true
		}
	}
	return false
}

func (p pathPolicy) isAllowRootSelf(resolved string) bool {
	key := normComparePath(resolved)
	for _, r := range p.allowRoots {
		if normComparePath(r) == key {
			return true
		}
	}
	return false
}

func (p pathPolicy) isInEnvRoots(resolved string) bool {
	for _, r := range p.envRoots {
		if isSameOrWithin(resolved, r) {
			return true
		}
	}
	return false
}

func (p pathPolicy) isStrictAncestorOf(resolved string, roots []string) bool {
	for _, r := range roots {
		if isStrictlyWithin(r, resolved) {
			return true
		}
	}
	return false
}

func (p pathPolicy) isSystemDenied(resolved string) bool {
	for _, d := range p.systemDenys {
		if isSameOrWithin(resolved, d) {
			return true
		}
	}
	return false
}

func (p pathPolicy) canListChild(childPath string, restrictToRoots []string) bool {
	resolved := resolveBestEffort(childPath)
	if p.isHardDenied(resolved) {
		return false
	}
	if len(restrictToRoots) > 0 {
		for _, r := range restrictToRoots {
			if isSameOrWithin(resolved, r) || isStrictlyWithin(r, resolved) {
				return true
			}
		}
		return false
	}
	if p.isInAllowRoots(resolved) {
		return true
	}
	if p.isSystemDenied(resolved) {
		return p.isStrictAncestorOf(resolved, p.allowRoots)
	}
	return true
}

func (p pathPolicy) validateReadDir(rawPath string) (realDir string, matchedRoot string, virtualRoots []string, restrictChildren []string, err error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		trimmed = "/"
	}
	clean := filepath.Clean(trimmed)
	if isFilesystemRoot(clean) {
		if len(p.envRoots) > 0 {
			return "", "", p.envRoots, nil, nil
		}
		return clean, "", nil, nil, nil
	}
	if !filepath.IsAbs(clean) {
		return "", "", nil, nil, &pathAccessError{status: http.StatusBadRequest, msg: "本地路径必须为绝对路径"}
	}
	resolved, serr := filepath.EvalSymlinks(clean)
	if serr != nil {
		if errors.Is(serr, os.ErrNotExist) {
			return "", "", nil, nil, &pathAccessError{status: http.StatusNotFound, msg: "目录不存在"}
		}
		return "", "", nil, nil, &pathAccessError{status: http.StatusBadRequest, msg: serr.Error()}
	}
	resolved = filepath.Clean(resolved)
	if p.isHardDenied(resolved) {
		return "", "", nil, nil, &pathAccessError{status: http.StatusForbidden, msg: "禁止访问系统数据或敏感目录"}
	}
	if len(p.envRoots) > 0 {
		if p.isInEnvRoots(resolved) {
			root, _ := p.matchAllowRoot(resolved)
			return resolved, root, nil, nil, nil
		}
		if p.isStrictAncestorOf(resolved, p.envRoots) {
			return resolved, "", nil, p.envRoots, nil
		}
		return "", "", nil, nil, &pathAccessError{status: http.StatusForbidden, msg: "路径不在 YOMUSE_FILEMGR_ROOTS 允许范围内"}
	}
	if root, ok := p.matchAllowRoot(resolved); ok {
		return resolved, root, nil, nil, nil
	}
	if p.isSystemDenied(resolved) {
		if p.isStrictAncestorOf(resolved, p.allowRoots) {
			return resolved, "", nil, p.allowRoots, nil
		}
		return "", "", nil, nil, &pathAccessError{status: http.StatusForbidden, msg: "禁止访问系统目录，请通过已配置的媒体或下载目录浏览"}
	}
	return resolved, "", nil, nil, nil
}

func (p pathPolicy) requireAllowRoots() error {
	if len(p.allowRoots) == 0 {
		return &pathAccessError{
			status: http.StatusForbidden,
			msg:    "未配置允许管理的本地目录，请先在设定→目录中配置下载/媒体目录或设置 YOMUSE_FILEMGR_ROOTS",
		}
	}
	return nil
}

func (p pathPolicy) validateMkdir(parentPath, name string) (matchedRoot, relTarget string, err error) {
	if err := p.requireAllowRoots(); err != nil {
		return "", "", err
	}
	cleanParent := filepath.Clean(strings.TrimSpace(parentPath))
	if !filepath.IsAbs(cleanParent) {
		return "", "", &pathAccessError{status: http.StatusBadRequest, msg: "父目录必须为绝对路径"}
	}
	resolvedParent, err := filepath.EvalSymlinks(cleanParent)
	if err != nil {
		return "", "", &pathAccessError{status: http.StatusBadRequest, msg: "父目录不存在或无法访问"}
	}
	resolvedParent = filepath.Clean(resolvedParent)
	root, ok := p.matchAllowRoot(resolvedParent)
	if p.isHardDenied(resolvedParent) || !ok {
		return "", "", &pathAccessError{status: http.StatusForbidden, msg: "仅允许在已配置的本地媒体或下载目录内新建文件夹"}
	}
	target := filepath.Clean(filepath.Join(resolvedParent, name))
	if p.isHardDenied(resolveBestEffort(target)) || !isStrictlyWithin(target, root) {
		return "", "", &pathAccessError{status: http.StatusForbidden, msg: "目标路径超出允许管理的目录范围"}
	}
	rel, rerr := filepath.Rel(root, target)
	if rerr != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", "", &pathAccessError{status: http.StatusForbidden, msg: "目标路径超出允许管理的目录范围"}
	}
	return root, rel, nil
}

func (p pathPolicy) validateExistingMutateTarget(rawPath string) (matchedRoot, canonical, resolvedParent string, err error) {
	if err := p.requireAllowRoots(); err != nil {
		return "", "", "", err
	}
	clean := filepath.Clean(strings.TrimSpace(rawPath))
	if clean == "" || isFilesystemRoot(clean) || !filepath.IsAbs(clean) {
		return "", "", "", &pathAccessError{status: http.StatusForbidden, msg: "拒绝操作根目录或非法路径"}
	}
	parent := filepath.Dir(clean)
	resParent, perr := filepath.EvalSymlinks(parent)
	if perr != nil {
		return "", "", "", &pathAccessError{status: http.StatusBadRequest, msg: "路径不存在或无法访问"}
	}
	resParent = filepath.Clean(resParent)
	root, ok := p.matchAllowRoot(resParent)
	if p.isHardDenied(resParent) || !ok {
		return "", "", "", &pathAccessError{status: http.StatusForbidden, msg: "仅允许操作已配置的本地媒体或下载目录内的文件"}
	}
	canonical = filepath.Clean(filepath.Join(resParent, filepath.Base(clean)))
	if p.isHardDenied(canonical) || p.containsHardDenied(canonical) || p.isAllowRootSelf(canonical) || !isStrictlyWithin(canonical, root) {
		return "", "", "", &pathAccessError{status: http.StatusForbidden, msg: "禁止删除或重命名受保护目录及根目录本身"}
	}
	info, lerr := os.Lstat(canonical)
	if lerr != nil {
		if errors.Is(lerr, os.ErrNotExist) {
			return "", "", "", &pathAccessError{status: http.StatusNotFound, msg: "目标路径不存在"}
		}
		return "", "", "", &pathAccessError{status: http.StatusBadRequest, msg: lerr.Error()}
	}
	// Resolve symlinks to ensure the target never escapes allowRoots or touches Layer 1 dataDir/system dirs.
	if info.Mode()&os.ModeSymlink != 0 {
		if linkDest, rerr := filepath.EvalSymlinks(canonical); rerr == nil {
			linkDest = filepath.Clean(linkDest)
			if p.isHardDenied(linkDest) || !isStrictlyWithin(linkDest, root) {
				return "", "", "", &pathAccessError{status: http.StatusForbidden, msg: "拒绝操作指向受保护或越界目标的符号链接"}
			}
		} else if rawDest, rlerr := os.Readlink(canonical); rlerr == nil {
			cand := rawDest
			if !filepath.IsAbs(cand) {
				cand = filepath.Join(resParent, cand)
			}
			cand = resolveBestEffort(cand)
			if p.isHardDenied(cand) || !isStrictlyWithin(cand, root) {
				return "", "", "", &pathAccessError{status: http.StatusForbidden, msg: "拒绝操作指向越界目标的符号链接"}
			}
		}
	} else if resolvedSelf, serr := filepath.EvalSymlinks(canonical); serr == nil {
		resolvedSelf = filepath.Clean(resolvedSelf)
		if p.isHardDenied(resolvedSelf) || p.containsHardDenied(resolvedSelf) || p.isAllowRootSelf(resolvedSelf) || !isStrictlyWithin(resolvedSelf, root) {
			return "", "", "", &pathAccessError{status: http.StatusForbidden, msg: "路径解析后超出允许管理的目录范围"}
		}
	}
	return root, canonical, resParent, nil
}

func (p pathPolicy) validateRename(rawPath, newName string) (matchedRoot, relSrc, relDst string, err error) {
	root, canonical, resParent, err := p.validateExistingMutateTarget(rawPath)
	if err != nil {
		return "", "", "", err
	}
	dst := filepath.Clean(filepath.Join(resParent, newName))
	if p.isHardDenied(resolveBestEffort(dst)) || p.isAllowRootSelf(dst) || !isStrictlyWithin(dst, root) {
		return "", "", "", &pathAccessError{status: http.StatusForbidden, msg: "重命名目标超出允许管理的目录范围"}
	}
	relSrc, serr := filepath.Rel(root, canonical)
	relDst, derr := filepath.Rel(root, dst)
	if serr != nil || derr != nil || relSrc == "." || relDst == "." || strings.HasPrefix(relSrc, "..") || strings.HasPrefix(relDst, "..") {
		return "", "", "", &pathAccessError{status: http.StatusForbidden, msg: "重命名目标超出允许管理的目录范围"}
	}
	return root, relSrc, relDst, nil
}

func (p pathPolicy) validateDelete(rawPath string) (matchedRoot, relTarget string, err error) {
	root, canonical, _, err := p.validateExistingMutateTarget(rawPath)
	if err != nil {
		return "", "", err
	}
	relTarget, rerr := filepath.Rel(root, canonical)
	if rerr != nil || relTarget == "." || strings.HasPrefix(relTarget, "..") {
		return "", "", &pathAccessError{status: http.StatusForbidden, msg: "删除目标超出允许管理的目录范围"}
	}
	return root, relTarget, nil
}
