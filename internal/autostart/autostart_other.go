//go:build !windows && !linux

package autostart

import "fmt"

func isEnabled() (bool, error) {
	return false, nil
}

func setEnabled(enabled bool) error {
	return fmt.Errorf("autostart is not supported on this platform")
}
