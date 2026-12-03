//go:build linux

package autostart

import (
	"fmt"
	"os"
	"path/filepath"
)

func xdgConfigDir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return dir, nil
	}
	dir, err := os.UserConfigDir()
	if err == nil && dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".config"), nil
}

func isEnabled() (bool, error) {
	cfgDir, err := xdgConfigDir()
	if err != nil {
		return false, err
	}
	return IsDesktopEnabledAt(DesktopFilePath(cfgDir))
}

func setEnabled(enabled bool) error {
	cfgDir, err := xdgConfigDir()
	if err != nil {
		return err
	}
	exePath := ""
	if enabled {
		p, err := os.Executable()
		if err != nil {
			return fmt.Errorf("resolve executable path: %w", err)
		}
		exePath = p
	}
	return SetDesktopEnabledAt(DesktopFilePath(cfgDir), exePath, enabled)
}
