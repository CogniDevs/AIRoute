//go:build !windows

package diagnostics

import (
	"fmt"
	"net"
	"strings"
)

func detectActiveVPN() (bool, string) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return false, ""
	}
	var active []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if !isTunnelInterfaceName(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil || len(addrs) == 0 {
			continue
		}
		active = append(active, iface.Name)
	}
	if len(active) == 0 {
		return false, ""
	}
	return true, fmt.Sprintf("Активен туннельный интерфейс (%s). Режим hosts может перекрываться; используйте прокси-режим или исключите AIRoute в VPN.", strings.Join(active, ", "))
}

func isTunnelInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, prefix := range []string{"tun", "tap", "wg", "utun", "ppp", "xray", "sing"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
