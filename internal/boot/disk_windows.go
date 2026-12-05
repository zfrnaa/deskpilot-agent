//go:build windows

package boot

import (
	"syscall"
	"unsafe"
)

// GetDiskUsageGB returns free GB, total GB, and used percentage for the given root path.
func GetDiskUsageGB(root string) (freeGB, totalGB float64, usedPct int) {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	proc := k32.NewProc("GetDiskFreeSpaceExW")
	ptr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return 0, 0, 0
	}
	var freeBytes, totalBytes, totalFree uint64
	r1, _, _ := proc.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&freeBytes)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r1 == 0 || totalBytes == 0 {
		return 0, 0, 0
	}
	const gb = 1024 * 1024 * 1024
	freeGB = float64(freeBytes) / gb
	totalGB = float64(totalBytes) / gb
	usedPct = int(((totalBytes - freeBytes) * 100) / totalBytes)
	return freeGB, totalGB, usedPct
}
