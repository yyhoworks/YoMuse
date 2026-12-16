//go:build linux

package dashboard

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

func readDiskUsage(path string) (totalBytes, usedBytes uint64) {
	if path == "" {
		path = "/"
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0
	}
	total := st.Blocks * uint64(st.Bsize)
	avail := st.Bavail * uint64(st.Bsize)
	if total >= avail {
		return total, total - avail
	}
	return total, 0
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
