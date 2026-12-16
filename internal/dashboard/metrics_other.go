//go:build !linux

package dashboard

import "runtime"

func readDiskUsage(_ string) (uint64, uint64) { return 0, 0 }

func readStorageSummary(_ []string, _ string) StorageSummary {
	return StorageSummary{Volumes: []StorageVolume{}}
}

func readHostMemory() (total, used, cached, available uint64, usage float64) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	total = m.Sys
	used = m.Alloc
	if total > used {
		available = total - used
	}
	if total > 0 {
		usage = (float64(used) / float64(total)) * 100
	}
	return total, used, 0, available, usage
}

func readHostCPU() float64 { return 0 }

func readHostOS() string { return runtime.GOOS + " (" + runtime.GOARCH + ")" }
