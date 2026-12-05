//go:build !windows

package boot

// GetDiskUsageGB returns free GB, total GB, and used percentage for the given root path.
func GetDiskUsageGB(root string) (freeGB, totalGB float64, usedPct int) {
	return 0, 0, 0
}
