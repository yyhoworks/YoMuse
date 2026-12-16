//go:build linux

package dashboard

import (
	"fmt"
	"os"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

type mountEntry struct {
	device     string
	mountPoint string
	fsType     string
}

func readDiskUsage(p string) (totalBytes, usedBytes uint64) {
	_, total, used, _, ok := probeDisk(p)
	if !ok {
		return 0, 0
	}
	return total, used
}

func probeDisk(p string) (fsKey string, totalBytes, usedBytes, freeBytes uint64, ok bool) {
	if strings.TrimSpace(p) == "" {
		p = "/"
	}
	var stat syscall.Stat_t
	if err := syscall.Stat(p, &stat); err != nil {
		return "", 0, 0, 0, false
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(p, &st); err != nil {
		return "", 0, 0, 0, false
	}
	if st.Blocks == 0 || st.Bsize <= 0 {
		return "", 0, 0, 0, false
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	avail := st.Bavail * bsize
	used := uint64(0)
	if total >= avail {
		used = total - avail
	}
	key := fmt.Sprintf("dev:%d", stat.Dev)
	if st.Fsid.X__val[0] != 0 || st.Fsid.X__val[1] != 0 {
		key = fmt.Sprintf("fsid:%x:%x", st.Fsid.X__val[0], st.Fsid.X__val[1])
	}
	return key, total, used, avail, true
}

func isVirtualFSType(fsType string) bool {
	ft := strings.ToLower(strings.TrimSpace(fsType))
	switch ft {
	case "tmpfs", "devtmpfs", "proc", "sysfs", "cgroup", "cgroup2", "overlay",
		"squashfs", "mqueue", "devpts", "shm", "nsfs", "autofs", "fuse", "fusectl",
		"fuse.synodedup-fused", "fuse.lxcfs", "fuse.gvfsd-fuse", "fuse.portal",
		"fuse.rclone", "fuse.clouddrive", "fuse.clouddrive2",
		"configfs", "debugfs", "tracefs", "securityfs", "pstore", "bpf",
		"ramfs", "rpc_pipefs", "hugetlbfs", "pipefs", "sockfs", "efivarfs",
		"binfmt_misc", "iso9660":
		return true
	default:
		return false
	}
}

func isSystemMountPoint(mp string) bool {
	if mp == "" || mp == "/" {
		return true
	}
	sysPrefixes := []string{
		"/dev", "/proc", "/sys", "/etc", "/run", "/var",
		"/usr", "/lib", "/lib64", "/bin", "/sbin", "/tmp", "/boot",
	}
	for _, pref := range sysPrefixes {
		if mp == pref || strings.HasPrefix(mp, pref+"/") {
			return true
		}
	}
	return false
}

func unescapeMountPath(s string) string {
	r := strings.NewReplacer(
		`\040`, " ",
		`\011`, "\t",
		`\012`, "\n",
		`\134`, `\`,
	)
	return r.Replace(s)
}

func readProcMounts() []mountEntry {
	raw, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return nil
	}
	var out []mountEntry
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		out = append(out, mountEntry{
			device:     unescapeMountPath(fields[0]),
			mountPoint: path.Clean(unescapeMountPath(fields[1])),
			fsType:     fields[2],
		})
	}
	return out
}

func matchMountForPath(target string, mounts []mountEntry) (mountEntry, bool) {
	clean := path.Clean(strings.TrimSpace(target))
	if clean == "" || clean == "." {
		return mountEntry{}, false
	}
	var best mountEntry
	bestLen := -1
	for _, m := range mounts {
		mp := m.mountPoint
		if mp == "" {
			continue
		}
		if mp == "/" || clean == mp || strings.HasPrefix(clean, mp+"/") {
			if len(mp) > bestLen {
				best = m
				bestLen = len(mp)
			}
		}
	}
	if bestLen < 0 {
		return mountEntry{}, false
	}
	return best, true
}

func fsKeyForMount(m mountEntry, fallbackKey string) string {
	if strings.HasPrefix(m.device, "/dev/") {
		return "src:" + m.device
	}
	if fallbackKey != "" {
		return fallbackKey
	}
	if m.device != "" {
		return "src:" + m.device
	}
	return ""
}

func readStorageSummary(configuredPaths []string, fallbackPath string) StorageSummary {
	mounts := readProcMounts()
	systemFSKeys := make(map[string]struct{})

	for _, sysPath := range []string{"/", fallbackPath} {
		if strings.TrimSpace(sysPath) == "" {
			continue
		}
		fk, _, _, _, ok := probeDisk(sysPath)
		if !ok {
			continue
		}
		if m, found := matchMountForPath(sysPath, mounts); found {
			fk = fsKeyForMount(m, fk)
		}
		if fk != "" {
			systemFSKeys[fk] = struct{}{}
		}
	}

	mountByKey := make(map[string]string)
	var candidates []volumeCandidate

	for _, m := range mounts {
		if m.device == "none" || m.device == "overlay" || isVirtualFSType(m.fsType) || isSystemMountPoint(m.mountPoint) {
			continue
		}
		fk, total, used, free, ok := probeDisk(m.mountPoint)
		if !ok || total == 0 {
			continue
		}
		key := fsKeyForMount(m, fk)
		if key == "" {
			continue
		}
		if prev, exists := mountByKey[key]; !exists || len(m.mountPoint) < len(prev) {
			mountByKey[key] = m.mountPoint
		}
		candidates = append(candidates, volumeCandidate{
			FSKey:      key,
			Path:       m.mountPoint,
			Label:      volumeLabelFromPath(m.mountPoint),
			Total:      total,
			Used:       used,
			Free:       free,
			Configured: false,
		})
	}

	for _, p := range configuredPaths {
		fk, total, used, free, ok := probeDisk(p)
		if !ok || total == 0 {
			continue
		}
		key := fk
		canonicalPath := p
		if m, found := matchMountForPath(p, mounts); found {
			if isVirtualFSType(m.fsType) {
				continue
			}
			key = fsKeyForMount(m, fk)
			if !isSystemMountPoint(m.mountPoint) {
				canonicalPath = m.mountPoint
			}
		}
		if mp, exists := mountByKey[key]; exists && mp != "" {
			canonicalPath = mp
		}
		candidates = append(candidates, volumeCandidate{
			FSKey:      key,
			Path:       canonicalPath,
			Label:      volumeLabelFromPath(canonicalPath),
			Total:      total,
			Used:       used,
			Free:       free,
			Configured: true,
		})
	}

	summary := aggregateVolumes(candidates, systemFSKeys)
	if len(summary.Volumes) == 0 {
		if fk, total, used, free, ok := probeDisk(fallbackPath); ok && total > 0 {
			summary = aggregateVolumes([]volumeCandidate{{
				FSKey:      fk,
				Path:       fallbackPath,
				Label:      volumeLabelFromPath(fallbackPath),
				Total:      total,
				Used:       used,
				Free:       free,
				Configured: true,
			}}, nil)
		}
	}
	return summary
}

func readHostMemory() (total, used, cached, available uint64, usage float64) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, 0, 0, 0
	}
	vals := map[string]uint64{}
	for _, line := range strings.Split(string(raw), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSuffix(parts[0], ":")
		if n, perr := strconv.ParseUint(parts[1], 10, 64); perr == nil {
			vals[key] = n * 1024
		}
	}
	total = vals["MemTotal"]
	available = vals["MemAvailable"]
	if available == 0 {
		available = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
	}
	cached = vals["Cached"] + vals["Buffers"]
	if total > available {
		used = total - available
	}
	if total > 0 {
		usage = (float64(used) / float64(total)) * 100
	}
	return total, used, cached, available, usage
}

var (
	cpuMu        sync.Mutex
	prevCPUIdle  uint64
	prevCPUTotal uint64
)

func readHostCPU() float64 {
	cpuMu.Lock()
	defer cpuMu.Unlock()

	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	firstLine := strings.SplitN(string(raw), "\n", 2)[0]
	fields := strings.Fields(firstLine)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0
	}
	// Sum user..steal (indices 1..8) and exclude guest/guest_nice (indices 9..10) to avoid double counting.
	limit := len(fields)
	if limit > 9 {
		limit = 9
	}
	var total, idle uint64
	for i := 1; i < limit; i++ {
		v, _ := strconv.ParseUint(fields[i], 10, 64)
		total += v
		if i == 4 || i == 5 {
			idle += v
		}
	}
	if prevCPUTotal == 0 || total <= prevCPUTotal {
		prevCPUTotal = total
		prevCPUIdle = idle
		return 0
	}
	dt := float64(total - prevCPUTotal)
	di := float64(idle - prevCPUIdle)
	prevCPUTotal = total
	prevCPUIdle = idle
	pct := ((dt - di) / dt) * 100
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct
}

func readHostOS() string {
	raw, err := os.ReadFile("/etc/os-release")
	if err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				name := strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), "\"' \r\n")
				if name != "" {
					return name + " (" + runtime.GOARCH + ")"
				}
			}
		}
	}
	return "Linux (" + runtime.GOARCH + ")"
}
