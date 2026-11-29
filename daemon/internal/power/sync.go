package power

import (
	"math"
	"regexp"
	"strings"
	"time"

	"deskpilot/daemon/internal/db"
)

const (
	PowerActiveModeKey   = "power_active_mode"
	BrightnessStateKey   = "brightness_state"
	BrightnessSettleSecs = 2.0
	BrightnessTolerance  = 2
)

var (
	guidRe         = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	powercfgLineRe = regexp.MustCompile(`(?i)Power Scheme GUID:\s*([0-9a-f-]{36})\s+\(([^)]+)\)\s*(\*?)`)
	vdfPathRe      = regexp.MustCompile(`"path"\s+"([^"]+)"`)
)

// Config holds the power and game-detection settings needed by Sync.
type Config struct {
	Enabled             bool
	NormalPlan          string
	GamingPlan          string
	BrightnessEnabled   bool
	BrightnessACDefault int
	BrightnessDCDefault int
	BrightnessGamingAC  int
	BrightnessGamingDC  int
	GameProcesses       []string
}

// SyncOptions controls execution behavior (e.g., dry-run parity mode).
type SyncOptions struct {
	DryRun bool
}

// SyncResult captures the outcome of a single power & brightness sync cycle.
type SyncResult struct {
	ActiveGame       string `json:"active_game"`
	TargetMode       string `json:"target_mode"`
	PowerSource      string `json:"power_source"`
	TargetPlan       string `json:"target_plan"`
	TargetGUID       string `json:"target_guid,omitempty"`
	ActiveGUID       string `json:"active_guid,omitempty"`
	SwitchedMode     string `json:"switched_mode,omitempty"`
	TargetBrightness int    `json:"target_brightness"`
	BrightnessMode   string `json:"brightness_mode,omitempty"`
	DryRun           bool   `json:"dry_run,omitempty"`
}

// PowerPlan represents a Windows power scheme from `powercfg /list`.
type PowerPlan struct {
	GUID     string
	Name     string
	IsActive bool
}

// BrightnessController abstracts internal display brightness get/set operations.
type BrightnessController interface {
	IsSupported() bool
	Get() (int, bool)
	Set(percent int) bool
}

// ParsePowercfgList parses `powercfg /list` stdout into PowerPlan entries.
func ParsePowercfgList(output string) []PowerPlan {
	var plans []PowerPlan
	for _, line := range strings.Split(output, "\n") {
		m := powercfgLineRe.FindStringSubmatch(line)
		if len(m) == 4 {
			plans = append(plans, PowerPlan{
				GUID:     strings.ToLower(m[1]),
				Name:     strings.TrimSpace(m[2]),
				IsActive: m[3] == "*",
			})
		}
	}
	return plans
}

// ParsePowercfgActiveScheme parses `powercfg /getactivescheme` stdout and returns the GUID.
func ParsePowercfgActiveScheme(output string) string {
	m := powercfgLineRe.FindStringSubmatch(output)
	if len(m) >= 2 {
		return strings.ToLower(m[1])
	}
	return ""
}

// ResolvePlanGUIDFromList resolves a plan name or GUID against a parsed list of power plans.
func ResolvePlanGUIDFromList(planOrGUID string, plans []PowerPlan) string {
	candidate := strings.TrimSpace(planOrGUID)
	if candidate == "" {
		return ""
	}
	if guidRe.MatchString(candidate) {
		return strings.ToLower(candidate)
	}
	target := strings.ToLower(candidate)
	for _, p := range plans {
		if strings.ToLower(p.Name) == target {
			return p.GUID
		}
	}
	return ""
}

// ParseLibraryFoldersVDF extracts Steam library `steamapps/common` paths from libraryfolders.vdf content.
func ParseLibraryFoldersVDF(content string) []string {
	matches := vdfPathRe.FindAllStringSubmatch(content, -1)
	var paths []string
	for _, m := range matches {
		if len(m) >= 2 {
			raw := strings.ReplaceAll(m[1], `\\`, `\`)
			raw = strings.TrimRight(raw, `\/`)
			if raw != "" {
				paths = append(paths, strings.ToLower(raw+`\steamapps\common`))
			}
		}
	}
	return paths
}

// ResolveTargetBrightness returns the target brightness percentage for the given power source and gaming state.
func ResolveTargetBrightness(powerSource string, isGaming bool, acDefault, dcDefault, gamingAC, gamingDC int) int {
	if isGaming {
		if powerSource == "ac" {
			return gamingAC
		}
		return gamingDC
	}
	if powerSource == "ac" {
		return acDefault
	}
	return dcDefault
}

// SyncBrightness reconciles internal display brightness with AC/DC, gaming state, and manual overrides.
func SyncBrightness(
	ctrl BrightnessController,
	store *db.Store,
	cfg Config,
	isGaming bool,
	powerSource string,
	now time.Time,
	dryRun bool,
) string {
	if !cfg.BrightnessEnabled || ctrl == nil || !ctrl.IsSupported() {
		return ""
	}

	ts := float64(now.UnixNano()) / 1e9
	current, hasCurrent := ctrl.Get()

	var state map[string]any
	if store != nil {
		if item, err := store.GetItem(db.DaemonNamespace, BrightnessStateKey); err == nil && item != nil {
			state = item
		}
	}
	if state == nil {
		state = make(map[string]any)
	}

	prevMode, _ := state["brightness_mode"].(string)
	prevSrc, hasPrevSrc := state["last_power_source"].(string)
	preGame, hasPreGame := asInt(state["pre_game_brightness"])
	lastSet, hasLastSet := asInt(state["last_set_brightness"])
	lastSetTS, _ := asFloat(state["last_set_ts"])
	wasGaming, _ := state["was_gaming"].(bool)

	acChanged := hasPrevSrc && prevSrc != "" && prevSrc != powerSource
	gameChanged := wasGaming != isGaming

	// Startup/crash reconciliation: pre_game left over while not gaming
	if !isGaming && !wasGaming && hasPreGame {
		target := preGame
		if acChanged {
			target = ResolveTargetBrightness(powerSource, false, cfg.BrightnessACDefault, cfg.BrightnessDCDefault, cfg.BrightnessGamingAC, cfg.BrightnessGamingDC)
		}
		newMode := "dc_default"
		if powerSource == "ac" {
			newMode = "ac_default"
		}
		if dryRun {
			return newMode
		}
		ctrl.Set(target)
		recorded := target
		if rb, ok := ctrl.Get(); ok {
			recorded = rb
		}
		if store != nil {
			_ = store.PutItem(db.DaemonNamespace, BrightnessStateKey, map[string]any{
				"brightness_mode":     newMode,
				"pre_game_brightness": nil,
				"last_set_brightness": recorded,
				"last_set_ts":         ts,
				"last_power_source":   powerSource,
				"was_gaming":          false,
			})
		}
		return newMode
	}

	// Manual-override detection
	if prevMode != "" && !(acChanged || gameChanged) && prevMode != "manual_override" {
		if (ts-lastSetTS) >= BrightnessSettleSecs && hasLastSet && hasCurrent && int(math.Abs(float64(current-lastSet))) > BrightnessTolerance {
			if !dryRun && store != nil {
				state["brightness_mode"] = "manual_override"
				state["last_power_source"] = powerSource
				state["was_gaming"] = isGaming
				_ = store.PutItem(db.DaemonNamespace, BrightnessStateKey, state)
			}
			return "manual_override"
		}
		return ""
	}

	if prevMode == "manual_override" && !(acChanged || gameChanged) {
		return ""
	}

	newPreGame := any(nil)
	if hasPreGame {
		newPreGame = preGame
	}
	var target int
	var newMode string

	if gameChanged && isGaming {
		if hasCurrent {
			newPreGame = current
		}
		target = ResolveTargetBrightness(powerSource, true, cfg.BrightnessACDefault, cfg.BrightnessDCDefault, cfg.BrightnessGamingAC, cfg.BrightnessGamingDC)
		newMode = "gaming_active"
	} else if gameChanged && !isGaming {
		if !acChanged && hasPreGame {
			target = preGame
		} else {
			target = ResolveTargetBrightness(powerSource, false, cfg.BrightnessACDefault, cfg.BrightnessDCDefault, cfg.BrightnessGamingAC, cfg.BrightnessGamingDC)
		}
		newPreGame = nil
		newMode = "dc_default"
		if powerSource == "ac" {
			newMode = "ac_default"
		}
	} else {
		target = ResolveTargetBrightness(powerSource, isGaming, cfg.BrightnessACDefault, cfg.BrightnessDCDefault, cfg.BrightnessGamingAC, cfg.BrightnessGamingDC)
		if isGaming {
			newMode = "gaming_active"
		} else if powerSource == "ac" {
			newMode = "ac_default"
		} else {
			newMode = "dc_default"
		}
	}

	if dryRun {
		return newMode
	}

	recorded := current
	if !hasCurrent || int(math.Abs(float64(current-target))) > BrightnessTolerance {
		ctrl.Set(target)
		if rb, ok := ctrl.Get(); ok {
			recorded = rb
		} else {
			recorded = target
		}
	}

	if store != nil {
		_ = store.PutItem(db.DaemonNamespace, BrightnessStateKey, map[string]any{
			"brightness_mode":     newMode,
			"pre_game_brightness": newPreGame,
			"last_set_brightness": recorded,
			"last_set_ts":         ts,
			"last_power_source":   powerSource,
			"was_gaming":          isGaming,
		})
	}
	return newMode
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}
