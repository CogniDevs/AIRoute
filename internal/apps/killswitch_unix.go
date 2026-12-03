//go:build !windows

package apps

import "fmt"

func isKillSwitchActive(_ AppID) bool {
	return false
}

// ToggleKillSwitch reports that per-process firewall kill-switch is Windows-only for now.
func ToggleKillSwitch(_ EnvSnapshot, _ AppID, enable bool) error {
	if !enable {
		return nil
	}
	return fmt.Errorf("per-process firewall kill-switch сейчас поддерживается только на Windows; используйте fail-closed режим прокси")
}
