//go:build windows

package autostart

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`

type regStore interface {
	GetStringValue(name string) (string, uint32, error)
	SetStringValue(name, value string) error
	DeleteValue(name string) error
}

func isEnabled() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("open registry run key: %w", err)
	}
	defer key.Close()

	return isEnabledWithStore(key)
}

func setEnabled(enabled bool) error {
	exePath := ""
	if enabled {
		p, err := os.Executable()
		if err != nil {
			return fmt.Errorf("resolve executable path: %w", err)
		}
		exePath = p
	}

	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open/create registry run key: %w", err)
	}
	defer key.Close()

	return setEnabledWithStore(key, exePath, enabled)
}

func isEnabledWithStore(store regStore) (bool, error) {
	val, _, err := store.GetStringValue(AppName)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return strings.TrimSpace(val) != "", nil
}

func setEnabledWithStore(store regStore, exePath string, enabled bool) error {
	if !enabled {
		err := store.DeleteValue(AppName)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}

	cmd := BuildLaunchCommand(exePath)
	if cmd == "" {
		return errors.New("executable path is empty")
	}
	return store.SetStringValue(AppName, cmd)
}
