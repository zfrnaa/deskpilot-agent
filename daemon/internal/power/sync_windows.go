//go:build windows

package power

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"deskpilot/daemon/internal/db"
)

const (
	createNoWindow               = 0x08000000
	th32csSnapProcess            = 0x00000002
	processQueryLimitedInfo      = 0x1000
	coinitMultithreaded          = 0x0
	maxPath                      = 260
)

var (
	kernel32                      = syscall.NewLazyDLL("kernel32.dll")
	user32                        = syscall.NewLazyDLL("user32.dll")
	ole32                         = syscall.NewLazyDLL("ole32.dll")
	procGetSystemPowerStatus      = kernel32.NewProc("GetSystemPowerStatus")
	procCreateToolhelp32Snapshot  = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW           = kernel32.NewProc("Process32FirstW")
	procProcess32NextW            = kernel32.NewProc("Process32NextW")
	procOpenProcess               = kernel32.NewProc("OpenProcess")
	procCloseHandle               = kernel32.NewProc("CloseHandle")
	procQueryFullProcessImageName = kernel32.NewProc("QueryFullProcessImageNameW")
	procGetForegroundWindow       = user32.NewProc("GetForegroundWindow")
	procIsZoomed                  = user32.NewProc("IsZoomed")
	procGetWindowRect             = user32.NewProc("GetWindowRect")
	procGetSystemMetrics          = user32.NewProc("GetSystemMetrics")
	procGetWindowThreadProcessId  = user32.NewProc("GetWindowThreadProcessId")
	procCoInitializeEx            = ole32.NewProc("CoInitializeEx")
	procCoUninitialize            = ole32.NewProc("CoUninitialize")
)

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

type rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type processEntry32W struct {
	Size              uint32
	Usage             uint32
	ProcessID         uint32
	DefaultHeapID     uintptr
	ModuleID          uint32
	Threads           uint32
	ParentProcessID   uint32
	PriClassBase      int32
	Flags             uint32
	ExeFile           [maxPath]uint16
}

var nonGameFullscreenProcesses = map[string]bool{
	"explorer.exe":            true,
	"chrome.exe":              true,
	"msedge.exe":              true,
	"firefox.exe":             true,
	"floorp.exe":              true,
	"luma.exe":                true,
	"brave.exe":               true,
	"opera.exe":               true,
	"code.exe":                true,
	"antigravity.exe":         true,
	"windowsterminal.exe":     true,
	"powershell.exe":          true,
	"pwsh.exe":                true,
	"cmd.exe":                 true,
	"conhost.exe":             true,
	"dwm.exe":                 true,
	"shellexperiencehost.exe": true,
	"searchhost.exe":          true,
	"lockapp.exe":             true,
	"vlc.exe":                 true,
	"mpv.exe":                 true,
}

var launcherProcesses = map[string]bool{
	"steam.exe":              true,
	"epicgameslauncher.exe":  true,
	"eadesktop.exe":          true,
	"battle.net.exe":         true,
	"upc.exe":                true,
}

var launcherHelperExes = map[string]bool{
	"steam.exe":             true,
	"steamwebhelper.exe":    true,
	"steamservice.exe":      true,
	"gameoverlayui.exe":     true,
	"epicgameslauncher.exe": true,
	"epicwebhelper.exe":     true,
	"crashreporter.exe":     true,
	"eadesktop.exe":         true,
	"eabackgroundservice.exe": true,
	"battle.net.exe":        true,
	"agent.exe":             true,
	"upc.exe":               true,
}

// GetPowerSource returns "ac" when plugged in or "dc" when on battery.
func GetPowerSource() string {
	var status systemPowerStatus
	ret, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&status)))
	if ret != 0 && status.ACLineStatus == 0 {
		return "dc"
	}
	return "ac"
}

func runPowercfg(args ...string) (string, error) {
	cmd := exec.Command("powercfg", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func getProcessImagePath(pid uint32) string {
	h, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)

	var buf [maxPath * 2]uint16
	size := uint32(len(buf))
	ret, _, _ := procQueryFullProcessImageName.Call(
		h,
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if ret == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}

type procInfo struct {
	pid  uint32
	ppid uint32
	exe  string
}

func snapshotProcesses() []procInfo {
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == ^uintptr(0) {
		return nil
	}
	defer procCloseHandle.Call(snap)

	var entry processEntry32W
	entry.Size = uint32(unsafe.Sizeof(entry))
	ret, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	if ret == 0 {
		return nil
	}

	var procs []procInfo
	for {
		exe := strings.ToLower(strings.TrimSpace(syscall.UTF16ToString(entry.ExeFile[:])))
		procs = append(procs, procInfo{
			pid:  entry.ProcessID,
			ppid: entry.ParentProcessID,
			exe:  exe,
		})
		ret, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&entry)))
		if ret == 0 {
			break
		}
	}
	return procs
}

func getSteamLibraryPaths() []string {
	candidates := []string{
		filepath.Join(os.Getenv("PROGRAMFILES(X86)"), "Steam", "steamapps", "libraryfolders.vdf"),
		filepath.Join(os.Getenv("PROGRAMFILES"), "Steam", "steamapps", "libraryfolders.vdf"),
	}
	var paths []string
	for _, vdf := range candidates {
		if vdf == "" {
			continue
		}
		data, err := os.ReadFile(vdf)
		if err != nil {
			continue
		}
		for _, p := range ParseLibraryFoldersVDF(string(data)) {
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				paths = append(paths, p)
			}
		}
	}
	return paths
}

// DetectActiveGame returns the name of any active game (known process, fullscreen foreground window, or Steam library executable), or "".
func DetectActiveGame(knownGames []string) string {
	return detectActiveGame(knownGames)
}

func detectActiveGame(knownGames []string) string {
	procs := snapshotProcesses()
	running := make(map[string]bool, len(procs))
	launcherPIDs := make(map[uint32]bool)
	for _, p := range procs {
		running[p.exe] = true
		if launcherProcesses[p.exe] {
			launcherPIDs[p.pid] = true
		}
	}

	// 1. Known game processes
	for _, g := range knownGames {
		target := strings.ToLower(strings.TrimSpace(g))
		if target != "" && running[target] {
			return target
		}
	}

	// 2. Launcher child processes
	for _, p := range procs {
		if launcherPIDs[p.ppid] && p.exe != "" && !launcherHelperExes[p.exe] {
			return p.exe
		}
	}

	// 3. Steam libraryfolders.vdf matching
	steamLibs := getSteamLibraryPaths()
	if len(steamLibs) > 0 {
		for _, p := range procs {
			if p.exe == "" || launcherHelperExes[p.exe] {
				continue
			}
			imgPath := strings.ToLower(getProcessImagePath(p.pid))
			if imgPath == "" {
				continue
			}
			for _, lib := range steamLibs {
				if strings.HasPrefix(imgPath, lib) {
					return p.exe
				}
			}
		}
	}

	// 4. Fullscreen foreground window check (excluding desktop/shell/browsers/editors)
	return detectFullscreenForegroundGame()
}

func detectFullscreenForegroundGame() string {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return ""
	}
	if zoomed, _, _ := procIsZoomed.Call(hwnd); zoomed != 0 {
		return ""
	}

	var r rect
	ret, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if ret == 0 {
		return ""
	}

	sw, _, _ := procGetSystemMetrics.Call(0)
	sh, _, _ := procGetSystemMetrics.Call(1)
	screenW := int32(sw)
	screenH := int32(sh)
	if screenW <= 0 || screenH <= 0 {
		return ""
	}

	if r.Left > 0 || r.Top > 0 || r.Right < screenW || r.Bottom < screenH {
		return ""
	}

	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}

	imgPath := getProcessImagePath(pid)
	if imgPath == "" {
		return ""
	}
	exeName := strings.ToLower(strings.TrimSpace(filepath.Base(imgPath)))
	if exeName != "" && !nonGameFullscreenProcesses[exeName] {
		return exeName
	}
	return ""
}

// wmiBrightnessController manages internal display brightness via WMI on a COM-initialized OS thread.
type wmiBrightnessController struct{}

func (w *wmiBrightnessController) runPS(command string) (string, bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	if hr == 0 || hr == 1 { // S_OK or S_FALSE
		defer procCoUninitialize.Call()
	}

	cmd := exec.Command("powershell", "-NoProfile", "-Command", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

func (w *wmiBrightnessController) IsSupported() bool {
	_, ok := w.Get()
	return ok
}

func (w *wmiBrightnessController) Get() (int, bool) {
	out, ok := w.runPS("(Get-CimInstance -Namespace root/WMI -ClassName WmiMonitorBrightness | Select-Object -First 1).CurrentBrightness")
	if !ok || out == "" {
		return 0, false
	}
	val, err := strconv.Atoi(out)
	if err != nil {
		return 0, false
	}
	return val, true
}

func (w *wmiBrightnessController) Set(percent int) bool {
	if percent < 0 {
		percent = 0
	} else if percent > 100 {
		percent = 100
	}
	cmd := fmt.Sprintf(
		"Get-CimInstance -Namespace root/WMI -ClassName WmiMonitorBrightnessMethods | Select-Object -First 1 | Invoke-CimMethod -MethodName WmiSetBrightness -Arguments @{Timeout=1; Brightness=%d}",
		percent,
	)
	_, ok := w.runPS(cmd)
	return ok
}

// Sync reconciles the Windows power plan and internal display brightness with gaming and AC/DC state.
func Sync(cfg Config, store *db.Store, opts SyncOptions) SyncResult {
	res := SyncResult{
		PowerSource: GetPowerSource(),
		DryRun:      opts.DryRun,
	}
	if !cfg.Enabled {
		return res
	}

	activeGame := detectActiveGame(cfg.GameProcesses)
	res.ActiveGame = activeGame

	targetMode := "normal"
	targetPlan := cfg.NormalPlan
	if activeGame != "" {
		targetMode = "gaming"
		targetPlan = cfg.GamingPlan
	}
	res.TargetMode = targetMode
	res.TargetPlan = targetPlan

	var prevMode string
	if store != nil {
		if item, err := store.GetItem(db.DaemonNamespace, PowerActiveModeKey); err == nil && item != nil {
			prevMode, _ = item["mode"].(string)
		}
	}

	listOut, _ := runPowercfg("/list")
	plans := ParsePowercfgList(listOut)
	targetGUID := ResolvePlanGUIDFromList(targetPlan, plans)
	res.TargetGUID = targetGUID

	activeOut, _ := runPowercfg("/getactivescheme")
	activeGUID := ParsePowercfgActiveScheme(activeOut)
	if activeGUID == "" {
		for _, p := range plans {
			if p.IsActive {
				activeGUID = p.GUID
				break
			}
		}
	}
	res.ActiveGUID = activeGUID

	if prevMode != targetMode || (targetGUID != "" && activeGUID != "" && activeGUID != targetGUID) {
		if !opts.DryRun && targetGUID != "" {
			if _, err := runPowercfg("/setactive", targetGUID); err == nil {
				if store != nil {
					_ = store.PutItem(db.DaemonNamespace, PowerActiveModeKey, map[string]any{"mode": targetMode})
				}
				res.SwitchedMode = targetMode
			}
		} else if opts.DryRun {
			res.SwitchedMode = targetMode
		}
	}

	res.TargetBrightness = ResolveTargetBrightness(
		res.PowerSource,
		activeGame != "",
		cfg.BrightnessACDefault,
		cfg.BrightnessDCDefault,
		cfg.BrightnessGamingAC,
		cfg.BrightnessGamingDC,
	)
	res.BrightnessMode = SyncBrightness(
		&wmiBrightnessController{},
		store,
		cfg,
		activeGame != "",
		res.PowerSource,
		time.Now(),
		opts.DryRun,
	)

	return res
}
