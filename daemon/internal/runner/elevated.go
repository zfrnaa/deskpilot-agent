package runner

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	shell32DLL        = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = shell32DLL.NewProc("ShellExecuteW")
	procIsUserAnAdmin = shell32DLL.NewProc("IsUserAnAdmin")
)

const SW_HIDE = 0

// ErrBackgroundElevationSkipped is returned when an operation requiring elevation
// is triggered from a background daemon tick rather than an explicit user action.
var ErrBackgroundElevationSkipped = errors.New("elevation skipped in background daemon tick")

var (
	isUserAnAdminFunc = IsUserAnAdmin
	shellExecuteFunc  = shellExecuteRunas
)

// IsUserAnAdmin reports whether the current process has Administrator privileges.
func IsUserAnAdmin() bool {
	r, _, _ := procIsUserAnAdmin.Call()
	return r != 0
}

// IsAllowedElevationAction reports whether action is permitted to trigger scoped UAC elevation.
func IsAllowedElevationAction(action string) bool {
	switch action {
	case "--clear-ram", "winget":
		return true
	default:
		return false
	}
}

func shellExecuteRunas(exe, argString, workDir string) error {
	verbPtr, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	filePtr, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	argPtr, err := syscall.UTF16PtrFromString(argString)
	if err != nil {
		return err
	}
	dirPtr, err := syscall.UTF16PtrFromString(workDir)
	if err != nil {
		return err
	}

	ret, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(filePtr)),
		uintptr(unsafe.Pointer(argPtr)),
		uintptr(unsafe.Pointer(dirPtr)),
		uintptr(SW_HIDE),
	)

	// ShellExecuteW returns > 32 on success.
	if ret <= 32 {
		return fmt.Errorf("ShellExecuteW failed with error code: %d", ret)
	}
	return nil
}

func joinQuotedArgs(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = quoteWindowsArg(a)
	}
	return strings.Join(quoted, " ")
}

// EnsureElevatedForSelf enforces scoped elevation for self-reinvocation (e.g. --clear-ram).
// Background ticks (userInitiated == false) are skipped and logged rather than triggering UAC.
// Returns (true, nil) if already running as Administrator; (false, nil) if elevated child was launched.
func EnsureElevatedForSelf(action string, userInitiated bool, workDir string, args ...string) (bool, error) {
	if !userInitiated {
		log.Printf("[runner] skipping elevation for %s in background daemon tick", action)
		return false, ErrBackgroundElevationSkipped
	}
	if !IsAllowedElevationAction(action) {
		return false, fmt.Errorf("elevation not permitted for action %q", action)
	}
	if isUserAnAdminFunc() {
		return true, nil
	}

	exe, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("os.Executable: %w", err)
	}
	return false, shellExecuteFunc(exe, joinQuotedArgs(args), workDir)
}

// RunElevatedCommand launches an external command (such as winget) with scoped 'runas' elevation
// only when userInitiated is true and action is allowlisted.
func RunElevatedCommand(action string, userInitiated bool, exe, workDir string, args ...string) error {
	if !userInitiated {
		log.Printf("[runner] skipping elevation for %s in background daemon tick", action)
		return ErrBackgroundElevationSkipped
	}
	if !IsAllowedElevationAction(action) {
		return fmt.Errorf("elevation not permitted for action %q", action)
	}
	return shellExecuteFunc(exe, joinQuotedArgs(args), workDir)
}

// quoteWindowsArg quotes a single command-line argument according to Windows CommandLineToArgvW rules.
func quoteWindowsArg(arg string) string {
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for i := 0; i < len(arg); i++ {
		c := arg[i]
		if c == '\\' {
			backslashes++
		} else if c == '"' {
			for j := 0; j < backslashes*2+1; j++ {
				b.WriteByte('\\')
			}
			b.WriteByte('"')
			backslashes = 0
		} else {
			for j := 0; j < backslashes; j++ {
				b.WriteByte('\\')
			}
			backslashes = 0
			b.WriteByte(c)
		}
	}
	for j := 0; j < backslashes*2; j++ {
		b.WriteByte('\\')
	}
	b.WriteByte('"')
	return b.String()
}

// RunDeskPilotElevated triggers 'uv run deskpilot <args>' with Administrator privileges using the 'runas' verb.
func RunDeskPilotElevated(workDir string, args ...string) error {
	uv := LocateUV()

	// Arguments for uv
	cmdArgs := append([]string{"run", "--directory", workDir, "deskpilot"}, args...)
	quoted := make([]string, len(cmdArgs))
	for i, a := range cmdArgs {
		quoted[i] = quoteWindowsArg(a)
	}
	argString := strings.Join(quoted, " ")

	verbPtr, _ := syscall.UTF16PtrFromString("runas")
	filePtr, _ := syscall.UTF16PtrFromString(uv)
	argPtr, _ := syscall.UTF16PtrFromString(argString)
	dirPtr, _ := syscall.UTF16PtrFromString(workDir)

	ret, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(filePtr)),
		uintptr(unsafe.Pointer(argPtr)),
		uintptr(unsafe.Pointer(dirPtr)),
		uintptr(SW_HIDE),
	)

	// ShellExecute returns > 32 on success
	if ret <= 32 {
		return fmt.Errorf("ShellExecuteW failed with error code: %d", ret)
	}
	return nil
}
