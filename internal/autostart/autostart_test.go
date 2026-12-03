package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildLaunchCommand(t *testing.T) {
	if got := BuildLaunchCommand(`C:\Program Files\AIRoute\airoute.exe`); got != `"C:\Program Files\AIRoute\airoute.exe" --minimized` {
		t.Fatalf("unexpected launch command: %q", got)
	}
	if got := BuildLaunchCommand("   "); got != "" {
		t.Fatalf("expected empty command for blank input, got %q", got)
	}
}

func TestDesktopFilePath(t *testing.T) {
	got := DesktopFilePath("/home/user/.config")
	want := filepath.Join("/home/user/.config", "autostart", "airoute.desktop")
	if got != want {
		t.Fatalf("DesktopFilePath = %q, want %q", got, want)
	}
}

func TestDesktopAutostartLifecycle(t *testing.T) {
	tmpConfig := t.TempDir()
	desktopPath := DesktopFilePath(tmpConfig)

	enabled, err := IsDesktopEnabledAt(desktopPath)
	if err != nil {
		t.Fatalf("IsDesktopEnabledAt failed: %v", err)
	}
	if enabled {
		t.Fatalf("expected autostart to be disabled initially")
	}

	if err := SetDesktopEnabledAt(desktopPath, "/usr/local/bin/airoute", true); err != nil {
		t.Fatalf("SetDesktopEnabledAt(true) failed: %v", err)
	}

	enabled, err = IsDesktopEnabledAt(desktopPath)
	if err != nil {
		t.Fatalf("IsDesktopEnabledAt after enable failed: %v", err)
	}
	if !enabled {
		t.Fatalf("expected autostart to be enabled")
	}

	data, err := os.ReadFile(desktopPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, `Exec="/usr/local/bin/airoute" --minimized`) {
		t.Fatalf("desktop entry missing expected Exec line:\n%s", content)
	}
	if !strings.Contains(content, "Name=AIRoute") {
		t.Fatalf("desktop entry missing Name=AIRoute:\n%s", content)
	}

	if err := SetDesktopEnabledAt(desktopPath, "", false); err != nil {
		t.Fatalf("SetDesktopEnabledAt(false) failed: %v", err)
	}
	// Idempotent disable
	if err := SetDesktopEnabledAt(desktopPath, "", false); err != nil {
		t.Fatalf("second SetDesktopEnabledAt(false) failed: %v", err)
	}

	enabled, err = IsDesktopEnabledAt(desktopPath)
	if err != nil {
		t.Fatalf("IsDesktopEnabledAt after disable failed: %v", err)
	}
	if enabled {
		t.Fatalf("expected autostart to be disabled after removal")
	}
}
