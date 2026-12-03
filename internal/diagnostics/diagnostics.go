package diagnostics

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

// Severity describes how critical a detected environment conflict is.
type Severity string

const (
	SeverityInfo    Severity = "info"
	SeverityWarning Severity = "warning"
)

// ConflictItem describes a single detected bypass/proxy/VPN conflict.
type ConflictItem struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
}

// ConflictReport summarizes all environment checks for AIRoute.
type ConflictReport struct {
	HasConflicts bool           `json:"hasConflicts"`
	VPNActive    bool           `json:"vpnActive"`
	Items        []ConflictItem `json:"items"`
}

// Options configures environment conflict detection.
type Options struct {
	HostsPath    string
	ProxyAddr    string
	ProxyRunning bool
	Domains      []string
	SkipVPNProbe bool
}

// Check inspects the host environment for active VPN tunnels, foreign proxy variables,
// conflicting hosts entries, and local proxy port contention.
func Check(opts Options) ConflictReport {
	var items []ConflictItem
	vpnActive := false

	if !opts.SkipVPNProbe {
		if active, detail := detectActiveVPN(); active {
			vpnActive = true
			items = append(items, ConflictItem{
				Code:     "vpn_active",
				Severity: SeverityWarning,
				Title:    "Обнаружен активный VPN / TUN",
				Detail:   detail,
			})
		}
	}

	items = append(items, checkEnvProxies(opts.ProxyAddr, os.Getenv)...)

	if opts.HostsPath != "" && len(opts.Domains) > 0 {
		if item, ok := checkForeignHosts(opts.HostsPath, opts.Domains); ok {
			items = append(items, item)
		}
	}

	if !opts.ProxyRunning && opts.ProxyAddr != "" {
		if item, ok := checkPortOccupied(opts.ProxyAddr); ok {
			items = append(items, item)
		}
	}

	return ConflictReport{
		HasConflicts: len(items) > 0,
		VPNActive:    vpnActive,
		Items:        items,
	}
}

func checkEnvProxies(ownProxyAddr string, getenv func(string) string) []ConflictItem {
	keys := []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"}
	seen := make(map[string]bool)
	var items []ConflictItem

	for _, key := range keys {
		val := strings.TrimSpace(getenv(key))
		if val == "" || isSameProxyAddr(val, ownProxyAddr) {
			continue
		}
		upper := strings.ToUpper(key)
		if seen[upper] {
			continue
		}
		seen[upper] = true

		items = append(items, ConflictItem{
			Code:     "foreign_env_proxy",
			Severity: SeverityWarning,
			Title:    fmt.Sprintf("Сторонний прокси в %s", upper),
			Detail:   fmt.Sprintf("Переменная %s=%s может перехватывать трафик или конфликтовать с AIRoute.", upper, val),
		})
	}
	return items
}

func isSameProxyAddr(rawVal, ownProxyAddr string) bool {
	if ownProxyAddr == "" {
		return false
	}
	normOwn := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ownProxyAddr)), "http://")
	normVal := strings.ToLower(strings.TrimSpace(rawVal))
	if u, err := url.Parse(normVal); err == nil && u.Host != "" {
		normVal = u.Host
	} else {
		normVal = strings.TrimPrefix(normVal, "http://")
		normVal = strings.TrimPrefix(normVal, "https://")
	}
	return normVal == normOwn
}

func checkForeignHosts(hostsPath string, domains []string) (ConflictItem, bool) {
	raw, err := os.ReadFile(hostsPath)
	if err != nil {
		return ConflictItem{}, false
	}

	domainSet := make(map[string]bool, len(domains))
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d != "" {
			domainSet[d] = true
		}
	}

	inManaged := false
	var foreign []string
	seen := make(map[string]bool)

	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "# === AIROUTE START ===" {
			inManaged = true
			continue
		}
		if trimmed == "# === AIROUTE END ===" {
			inManaged = false
			continue
		}
		if inManaged || trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
			trimmed = strings.TrimSpace(trimmed[:idx])
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 {
			continue
		}
		for _, host := range fields[1:] {
			h := strings.ToLower(strings.TrimSuffix(host, "."))
			if domainSet[h] && !seen[h] {
				seen[h] = true
				foreign = append(foreign, h)
			}
		}
	}

	if len(foreign) == 0 {
		return ConflictItem{}, false
	}
	preview := strings.Join(foreign, ", ")
	if len(foreign) > 4 {
		preview = strings.Join(foreign[:4], ", ") + fmt.Sprintf(" (+%d)", len(foreign)-4)
	}
	return ConflictItem{
		Code:     "foreign_hosts",
		Severity: SeverityWarning,
		Title:    "Посторонние записи AI-доменов в hosts",
		Detail:   fmt.Sprintf("Вне секции AIRoute найдены записи для: %s. Они могут перекрывать маршрутизацию.", preview),
	}, true
}

func checkPortOccupied(addr string) (ConflictItem, bool) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return ConflictItem{
			Code:     "proxy_port_busy",
			Severity: SeverityWarning,
			Title:    fmt.Sprintf("Порт %s занят другим процессом", addr),
			Detail:   fmt.Sprintf("Не удалось занять локальный порт прокси %s (%v).", addr, err),
		}, true
	}
	_ = ln.Close()
	return ConflictItem{}, false
}
