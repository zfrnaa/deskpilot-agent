package power

import (
	"testing"
	"time"

	"deskpilot/daemon/internal/db"
)

type fakeBrightnessController struct {
	supported bool
	level     int
	setCalls  []int
}

func (f *fakeBrightnessController) IsSupported() bool {
	return f.supported
}

func (f *fakeBrightnessController) Get() (int, bool) {
	if !f.supported {
		return 0, false
	}
	return f.level, true
}

func (f *fakeBrightnessController) Set(percent int) bool {
	if !f.supported {
		return false
	}
	f.level = percent
	f.setCalls = append(f.setCalls, percent)
	return true
}

func TestParsePowercfgListAndActiveScheme(t *testing.T) {
	sample := `
Existing Power Schemes (* Active)
-----------------------------------
Power Scheme GUID: 381b4222-f694-41f0-9685-ff5bb260df2e  (Balanced) *
Power Scheme GUID: 8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c  (High performance)
Power Scheme GUID: a1841308-3541-4fab-bc81-f71556f20b4a  (Power saver)
`
	plans := ParsePowercfgList(sample)
	if len(plans) != 3 {
		t.Fatalf("expected 3 plans, got %d", len(plans))
	}
	if !plans[0].IsActive || plans[0].Name != "Balanced" {
		t.Fatalf("unexpected first plan: %+v", plans[0])
	}
	if got := ResolvePlanGUIDFromList("high performance", plans); got != "8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c" {
		t.Fatalf("expected high performance GUID, got %q", got)
	}
	if got := ResolvePlanGUIDFromList("381B4222-F694-41F0-9685-FF5BB260DF2E", plans); got != "381b4222-f694-41f0-9685-ff5bb260df2e" {
		t.Fatalf("expected direct GUID lowercase, got %q", got)
	}

	activeOut := "Power Scheme GUID: 381b4222-f694-41f0-9685-ff5bb260df2e  (Balanced)"
	if got := ParsePowercfgActiveScheme(activeOut); got != "381b4222-f694-41f0-9685-ff5bb260df2e" {
		t.Fatalf("expected active scheme GUID, got %q", got)
	}
}

func TestParseLibraryFoldersVDF(t *testing.T) {
	vdf := `
"libraryfolders"
{
	"0"
	{
		"path"		"C:\\Program Files (x86)\\Steam"
	}
	"1"
	{
		"path"		"D:\\SteamLibrary"
	}
}
`
	paths := ParseLibraryFoldersVDF(vdf)
	if len(paths) != 2 {
		t.Fatalf("expected 2 paths, got %d: %v", len(paths), paths)
	}
	if paths[0] != `c:\program files (x86)\steam\steamapps\common` {
		t.Fatalf("unexpected path[0]: %q", paths[0])
	}
	if paths[1] != `d:\steamlibrary\steamapps\common` {
		t.Fatalf("unexpected path[1]: %q", paths[1])
	}
}

func TestResolveTargetBrightness(t *testing.T) {
	if got := ResolveTargetBrightness("ac", false, 20, 10, 35, 20); got != 20 {
		t.Fatalf("expected 20, got %d", got)
	}
	if got := ResolveTargetBrightness("dc", false, 20, 10, 35, 20); got != 10 {
		t.Fatalf("expected 10, got %d", got)
	}
	if got := ResolveTargetBrightness("ac", true, 20, 10, 35, 20); got != 35 {
		t.Fatalf("expected 35, got %d", got)
	}
	if got := ResolveTargetBrightness("dc", true, 20, 10, 35, 20); got != 20 {
		t.Fatalf("expected 20, got %d", got)
	}
}

func TestSyncBrightnessStateMachine(t *testing.T) {
	store, err := db.OpenStore(":memory:")
	if err != nil {
		t.Fatalf("OpenStore failed: %v", err)
	}
	defer store.Close()

	cfg := Config{
		BrightnessEnabled:   true,
		BrightnessACDefault: 20,
		BrightnessDCDefault: 10,
		BrightnessGamingAC:  35,
		BrightnessGamingDC:  20,
	}
	ctrl := &fakeBrightnessController{supported: true, level: 50}
	t0 := time.Unix(1000, 0)

	// 1. Initial AC sync
	mode := SyncBrightness(ctrl, store, cfg, false, "ac", t0, false)
	if mode != "ac_default" || ctrl.level != 20 {
		t.Fatalf("expected ac_default & 20, got mode=%q level=%d", mode, ctrl.level)
	}

	// 2. Manual override after settle window
	ctrl.level = 65
	mode = SyncBrightness(ctrl, store, cfg, false, "ac", t0.Add(5*time.Second), false)
	if mode != "manual_override" {
		t.Fatalf("expected manual_override, got %q", mode)
	}

	// 3. Gaming launch overrides manual_override and saves pre_game_brightness
	mode = SyncBrightness(ctrl, store, cfg, true, "ac", t0.Add(10*time.Second), false)
	if mode != "gaming_active" || ctrl.level != 35 {
		t.Fatalf("expected gaming_active & 35, got mode=%q level=%d", mode, ctrl.level)
	}

	// 4. Gaming exit restores pre_game_brightness (65)
	mode = SyncBrightness(ctrl, store, cfg, false, "ac", t0.Add(20*time.Second), false)
	if mode != "ac_default" || ctrl.level != 65 {
		t.Fatalf("expected ac_default & restored 65, got mode=%q level=%d", mode, ctrl.level)
	}
}
