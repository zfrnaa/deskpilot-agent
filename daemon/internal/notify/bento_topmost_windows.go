//go:build windows

package notify

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	user32                 = syscall.NewLazyDLL("user32.dll")
	gdi32                  = syscall.NewLazyDLL("gdi32.dll")
	procEnumWindows        = user32.NewProc("EnumWindows")
	procGetWindowThreadPID = user32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible    = user32.NewProc("IsWindowVisible")
	procSetWindowPos       = user32.NewProc("SetWindowPos")
	procGetWindowRect      = user32.NewProc("GetWindowRect")
	procSetWindowRgn       = user32.NewProc("SetWindowRgn")
	procCreateRoundRectRgn = gdi32.NewProc("CreateRoundRectRgn")
)

const (
	hwndTopMost   = ^uintptr(0) // (HWND)-1
	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoActivate = 0x0010
)

type rect struct {
	Left, Top, Right, Bottom int32
}

// setWindowTopMost polls briefly for the spawned process's visible window,
// clips it to a rounded rectangle (removing mshta's 1px silver frame), and sets HWND_TOPMOST.
func setWindowTopMost(pid int) {
	if pid <= 0 {
		return
	}
	targetPID := uint32(pid)
	for attempt := 0; attempt < 20; attempt++ {
		time.Sleep(50 * time.Millisecond)
		found := false
		cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
			var winPID uint32
			procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&winPID)))
			if winPID == targetPID {
				vis, _, _ := procIsWindowVisible.Call(hwnd)
				if vis != 0 {
					var r rect
					procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
					w := r.Right - r.Left
					h := r.Bottom - r.Top
					if w > 2 && h > 2 {
						// Inset by 1px on each side to clip off mshta's 1px silver/white frame
						rgn, _, _ := procCreateRoundRectRgn.Call(1, 1, uintptr(w-1), uintptr(h-1), 24, 24)
						if rgn != 0 {
							procSetWindowRgn.Call(hwnd, rgn, 1)
						}
					}
					procSetWindowPos.Call(hwnd, hwndTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
					found = true
					return 0 // stop enumeration
				}
			}
			return 1
		})
		procEnumWindows.Call(cb, 0)
		if found {
			return
		}
	}
}
