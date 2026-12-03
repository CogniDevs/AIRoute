package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// AppName is the registry value name and desktop application name.
	AppName = "AIRoute"
	// DesktopFileName is the Linux XDG autostart desktop entry filename.
	DesktopFileName = "airoute.desktop"
)

// IsEnabled reports whether AIRoute is configured to launch at user login.
func IsEnabled() (bool, error) {
	return isEnabled()
}

// SetEnabled enables or disables AIRoute launch at user login.
func SetEnabled(enabled bool) error {
	return setEnabled(enabled)
}

// BuildLaunchCommand formats the executable command line with the --minimized flag.
func BuildLaunchCommand(exePath string) string {
	trimmed := strings.TrimSpace(exePath)
	if trimmed == "" {
		return ""
	}
	return fmt.Sprintf(`"%s" --minimized`, trimmed)
}

// DesktopFilePath builds the XDG autostart .desktop file path for a given config directory.
func DesktopFilePath(configDir string) string {
	return filepath.Join(configDir, "autostart", DesktopFileName)
}

// BuildDesktopEntry renders the XDG .desktop file contents for AIRoute.
func BuildDesktopEntry(exePath string) string {
	cmd := BuildLaunchCommand(exePath)
	return fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=%s
Comment=Smart Hosts Patcher and AI Proxy Shield
Exec=%s
Icon=airoute
Terminal=false
Categories=Network;Development;Utility;
StartupWMClass=airoute
X-GNOME-Autostart-enabled=true
`, AppName, cmd)
}

// IsDesktopEnabledAt checks whether an autostart .desktop file exists at path.
func IsDesktopEnabledAt(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return !info.IsDir(), nil
}

// SetDesktopEnabledAt creates or removes an autostart .desktop file at path.
func SetDesktopEnabledAt(path, exePath string, enabled bool) error {
	if !enabled {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	if strings.TrimSpace(exePath) == "" {
		return errors.New("executable path is empty")
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create autostart dir: %w", err)
	}

	content := BuildDesktopEntry(exePath)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return fmt.Errorf("write desktop file: %w", err)
	}
	return nil
}
