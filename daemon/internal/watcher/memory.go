package watcher

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"deskpilot/daemon/internal/db"
)

var (
	modkernel32              = syscall.NewLazyDLL("kernel32.dll")
	modadvapi32              = syscall.NewLazyDLL("advapi32.dll")
	modntdll                 = syscall.NewLazyDLL("ntdll.dll")
	procGlobalMemoryStatusEx = modkernel32.NewProc("GlobalMemoryStatusEx")
	procOpenProcessToken     = modadvapi32.NewProc("OpenProcessToken")
	procLookupPrivilegeValue = modadvapi32.NewProc("LookupPrivilegeValueW")
	procAdjustTokenPrivs     = modadvapi32.NewProc("AdjustTokenPrivileges")
	procNtSetSystemInfo      = modntdll.NewProc("NtSetSystemInformation")
)

const (
	systemMemoryListInformation       uint32 = 80
	memoryPurgeStandbyList            uint32 = 4
	memoryPurgeLowPriorityStandbyList uint32 = 5

	tokenAdjustPrivileges uint32 = 0x0020
	tokenQuery            uint32 = 0x0008
	sePrivilegeEnabled    uint32 = 0x00000002
	errNotAllAssigned            = syscall.Errno(1300)
)

type luid struct {
	LowPart  uint32
	HighPart int32
}

type luidAndAttributes struct {
	Luid       luid
	Attributes uint32
}

type tokenPrivileges struct {
	PrivilegeCount uint32
	Privileges     [1]luidAndAttributes
}

func enablePrivilege(name string) error {
	hProc, err := syscall.GetCurrentProcess()
	if err != nil {
		return fmt.Errorf("GetCurrentProcess: %w", err)
	}

	var hToken syscall.Handle
	r1, _, e1 := procOpenProcessToken.Call(
		uintptr(hProc),
		uintptr(tokenAdjustPrivileges|tokenQuery),
		uintptr(unsafe.Pointer(&hToken)),
	)
	if r1 == 0 {
		return fmt.Errorf("OpenProcessToken: %w", e1)
	}
	defer syscall.CloseHandle(hToken)

	privNamePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return fmt.Errorf("UTF16PtrFromString(%q): %w", name, err)
	}

	var privLuid luid
	r1, _, e1 = procLookupPrivilegeValue.Call(
		0,
		uintptr(unsafe.Pointer(privNamePtr)),
		uintptr(unsafe.Pointer(&privLuid)),
	)
	if r1 == 0 {
		return fmt.Errorf("LookupPrivilegeValueW(%q): %w", name, e1)
	}

	tp := tokenPrivileges{
		PrivilegeCount: 1,
		Privileges: [1]luidAndAttributes{
			{
				Luid:       privLuid,
				Attributes: sePrivilegeEnabled,
			},
		},
	}

	r1, _, e1 = procAdjustTokenPrivs.Call(
		uintptr(hToken),
		0,
		uintptr(unsafe.Pointer(&tp)),
		0,
		0,
		0,
	)
	if r1 == 0 {
		return fmt.Errorf("AdjustTokenPrivileges(%q): %w", name, e1)
	}
	if e1 == errNotAllAssigned {
		return fmt.Errorf("AdjustTokenPrivileges(%q): %w (requires Administrator privileges)", name, e1)
	}
	return nil
}

// PurgeStandbyList purges the Windows Standby List via ntdll.NtSetSystemInformation.
// Requires Administrator privileges (SeProfileSingleProcessPrivilege).
func PurgeStandbyList(lowPriorityOnly bool) error {
	if err := enablePrivilege("SeProfileSingleProcessPrivilege"); err != nil {
		return err
	}

	cmd := memoryPurgeStandbyList
	if lowPriorityOnly {
		cmd = memoryPurgeLowPriorityStandbyList
	}

	status, _, _ := procNtSetSystemInfo.Call(
		uintptr(systemMemoryListInformation),
		uintptr(unsafe.Pointer(&cmd)),
		unsafe.Sizeof(cmd),
	)
	if int32(status) != 0 {
		return fmt.Errorf("NtSetSystemInformation returned NTSTATUS 0x%08X", uint32(status))
	}
	return nil
}

// ClearRAM purges the full Windows Standby List.
func ClearRAM() error {
	return PurgeStandbyList(false)
}

type MEMORYSTATUSEX struct {
	CbSize                  uint32
	DwMemoryLoad            uint32
	UllTotalPhys            uint64
	UllAvailPhys            uint64
	UllTotalPageFile        uint64
	UllAvailPageFile        uint64
	UllTotalVirtual         uint64
	UllAvailVirtual         uint64
	UllAvailExtendedVirtual uint64
}

// GetMemoryLoadPercent returns the current physical RAM load percentage (e.g. 75 for 75%).
func GetMemoryLoadPercent() int {
	var stat MEMORYSTATUSEX
	stat.CbSize = uint32(unsafe.Sizeof(stat))
	r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&stat)))
	if r == 0 {
		return 0
	}
	return int(stat.DwMemoryLoad)
}

// HighMemoryCooldownSeconds is the minimum cooldown between high-RAM triggered cleanups (5 minutes).
const HighMemoryCooldownSeconds = 300

// getMemoryLoadPercentFunc is a package-level hook for testing.
var getMemoryLoadPercentFunc = GetMemoryLoadPercent

// ShouldTriggerMemoryCleanup checks if periodic memory cleanup is due (interval or high RAM load with cooldown).
func ShouldTriggerMemoryCleanup(store TimestampStore, intervalMinutes int, loadThresholdPercent int) (bool, error) {
	lastTs, err := store.GetLastTimestamp(db.MemoryCleanupLastTriggerKey)
	if err != nil {
		return false, err
	}
	if lastTs <= 0 {
		return true, nil
	}

	now := float64(time.Now().Unix())
	elapsed := now - lastTs

	// 1. High load check (e.g. >= 75%) gated by short cooldown to avoid spamming every poll
	load := getMemoryLoadPercentFunc()
	if loadThresholdPercent > 0 && load >= loadThresholdPercent {
		return elapsed >= HighMemoryCooldownSeconds, nil
	}

	// 2. Time cadence check
	secondsThreshold := float64(intervalMinutes * 60)
	return elapsed >= secondsThreshold, nil
}
