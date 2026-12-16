//go:build !linux

package system

func localDiskUsage(_ string) (total, available uint64) {
	return 0, 0
}
