//go:build windows

package diagnostics

import (
	"context"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func detectActiveVPN() (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Detect both classic full-tunnel (0.0.0.0/0) and split-default TUN routes (0.0.0.0/1 + 128.0.0.0/1)
	// on non-physical interfaces (Happ, Xray, sing-box, AmneziaVPN, WireGuard).
	script := `$phys=@(Get-NetAdapter -Physical -ErrorAction SilentlyContinue | Where-Object {$_.Status -eq 'Up'} | ForEach-Object {$_.ifIndex}); ` +
		`$def=@(Get-NetRoute -DestinationPrefix '0.0.0.0/0' -PolicyStore ActiveStore -ErrorAction SilentlyContinue | Where-Object {$phys -notcontains $_.ifIndex}); ` +
		`$split=@(Get-NetRoute -DestinationPrefix '0.0.0.0/1','128.0.0.0/1' -PolicyStore ActiveStore -ErrorAction SilentlyContinue | Where-Object {$phys -notcontains $_.ifIndex}); ` +
		`if ($def.Count -gt 0 -or $split.Count -gt 0) { 'vpn' } else { 'none' }`

	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return false, ""
	}
	if strings.TrimSpace(string(out)) == "vpn" {
		return true, "Активен системный VPN-туннель (0.0.0.0/0 или split 0.0.0.0/1). Режим hosts может перекрываться; используйте прокси-режим или добавьте AIRoute в исключения VPN."
	}
	return false, ""
}
