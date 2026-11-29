package runner

import (
	"errors"
	"testing"
)

func TestQuoteWindowsArg(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{`simple`, `"simple"`},
		{`C:\Users\Test Dir\`, `"C:\Users\Test Dir\\"`},
		{`a"b`, `"a\"b"`},
		{`a\"b`, `"a\\\"b"`},
		{`--clear-ram`, `"--clear-ram"`},
	}

	for _, tc := range tests {
		got := quoteWindowsArg(tc.in)
		if got != tc.want {
			t.Errorf("quoteWindowsArg(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsAllowedElevationAction(t *testing.T) {
	if !IsAllowedElevationAction("--clear-ram") {
		t.Error("expected --clear-ram to be allowed")
	}
	if !IsAllowedElevationAction("winget") {
		t.Error("expected winget to be allowed")
	}
	if IsAllowedElevationAction("--sync-power") {
		t.Error("expected --sync-power to be disallowed")
	}
	if IsAllowedElevationAction("arbitrary") {
		t.Error("expected arbitrary action to be disallowed")
	}
}

func TestEnsureElevatedForSelf_BackgroundSkipped(t *testing.T) {
	origAdmin := isUserAnAdminFunc
	origExec := shellExecuteFunc
	defer func() {
		isUserAnAdminFunc = origAdmin
		shellExecuteFunc = origExec
	}()

	called := false
	isUserAnAdminFunc = func() bool { return false }
	shellExecuteFunc = func(exe, argString, workDir string) error {
		called = true
		return nil
	}

	alreadyAdmin, err := EnsureElevatedForSelf("--clear-ram", false, ".", "--clear-ram")
	if !errors.Is(err, ErrBackgroundElevationSkipped) {
		t.Fatalf("expected ErrBackgroundElevationSkipped, got %v", err)
	}
	if alreadyAdmin {
		t.Error("expected alreadyAdmin=false")
	}
	if called {
		t.Error("expected ShellExecuteW not to be called in background tick")
	}
}

func TestEnsureElevatedForSelf_AlreadyAdmin(t *testing.T) {
	origAdmin := isUserAnAdminFunc
	origExec := shellExecuteFunc
	defer func() {
		isUserAnAdminFunc = origAdmin
		shellExecuteFunc = origExec
	}()

	called := false
	isUserAnAdminFunc = func() bool { return true }
	shellExecuteFunc = func(exe, argString, workDir string) error {
		called = true
		return nil
	}

	alreadyAdmin, err := EnsureElevatedForSelf("--clear-ram", true, ".", "--clear-ram")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !alreadyAdmin {
		t.Error("expected alreadyAdmin=true")
	}
	if called {
		t.Error("expected ShellExecuteW not to be called when already admin")
	}
}

func TestEnsureElevatedForSelf_UserInitiatedElevates(t *testing.T) {
	origAdmin := isUserAnAdminFunc
	origExec := shellExecuteFunc
	defer func() {
		isUserAnAdminFunc = origAdmin
		shellExecuteFunc = origExec
	}()

	var gotArgs string
	isUserAnAdminFunc = func() bool { return false }
	shellExecuteFunc = func(exe, argString, workDir string) error {
		gotArgs = argString
		return nil
	}

	alreadyAdmin, err := EnsureElevatedForSelf("--clear-ram", true, `C:\work`, "--clear-ram")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if alreadyAdmin {
		t.Error("expected alreadyAdmin=false when relaunching elevated")
	}
	if gotArgs != `"--clear-ram"` {
		t.Errorf("gotArgs = %q, want %q", gotArgs, `"--clear-ram"`)
	}
}

func TestRunElevatedCommand_Winget(t *testing.T) {
	origExec := shellExecuteFunc
	defer func() { shellExecuteFunc = origExec }()

	var gotExe, gotArgs string
	shellExecuteFunc = func(exe, argString, workDir string) error {
		gotExe = exe
		gotArgs = argString
		return nil
	}

	if err := RunElevatedCommand("winget", true, "winget.exe", ".", "upgrade", "--all"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotExe != "winget.exe" || gotArgs != `"upgrade" "--all"` {
		t.Errorf("unexpected call: exe=%q args=%q", gotExe, gotArgs)
	}

	if err := RunElevatedCommand("winget", false, "winget.exe", ".", "upgrade", "--all"); !errors.Is(err, ErrBackgroundElevationSkipped) {
		t.Fatalf("expected ErrBackgroundElevationSkipped, got %v", err)
	}
}
