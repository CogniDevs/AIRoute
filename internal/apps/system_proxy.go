package apps

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	shellBlockStart = "# BEGIN AIRoute Shell"
	shellBlockEnd   = "# END AIRoute Shell"
	winInetRegKey   = `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`
)

var shellBlockRe = regexp.MustCompile(`(?ms)\r?\n?` + regexp.QuoteMeta(shellBlockStart) + `\r?\n.*?^` + regexp.QuoteMeta(shellBlockEnd) + `\r?\n?`)

// SystemProxyStatus reports whether global AI-only PAC and terminal shell proxy hooks are active.
type SystemProxyStatus struct {
	PACActive      bool   `json:"pacActive"`
	TerminalActive bool   `json:"terminalActive"`
	PACURL         string `json:"pacUrl"`
}

// GetSystemProxyStatus inspects OS PAC settings and terminal shell profiles.
func GetSystemProxyStatus(env EnvSnapshot) SystemProxyStatus {
	pacURL := systemPACURL(env.ProxyAddr)
	return SystemProxyStatus{
		PACActive:      IsSystemPACActive(env, pacURL),
		TerminalActive: IsTerminalProxyActive(env),
		PACURL:         pacURL,
	}
}

func systemPACURL(proxyAddr string) string {
	addr := strings.TrimSpace(proxyAddr)
	if addr == "" {
		return ""
	}
	addr = strings.TrimPrefix(addr, "http://")
	return "http://" + addr + "/proxy.pac"
}

// ConfigureSystemPAC enables or disables the OS AutoConfigURL (PAC) for the current user.
func ConfigureSystemPAC(env EnvSnapshot, pacURL string, enable bool) error {
	if enable && strings.TrimSpace(pacURL) == "" {
		return fmt.Errorf("адрес PAC-файла не задан")
	}
	switch env.GOOS {
	case "windows":
		if enable {
			return hiddenCmd("reg", "add", winInetRegKey, "/v", "AutoConfigURL", "/t", "REG_SZ", "/d", pacURL, "/f").Run()
		}
		_ = hiddenCmd("reg", "delete", winInetRegKey, "/v", "AutoConfigURL", "/f").Run()
		return nil

	case "darwin":
		services := listMacNetworkServices()
		for _, svc := range services {
			if enable {
				_ = hiddenCmd("networksetup", "-setautoproxyurl", svc, pacURL).Run()
				_ = hiddenCmd("networksetup", "-setautoproxystate", svc, "on").Run()
			} else {
				_ = hiddenCmd("networksetup", "-setautoproxystate", svc, "off").Run()
			}
		}
		return nil

	case "linux":
		if _, err := exec.LookPath("gsettings"); err != nil {
			if enable {
				return fmt.Errorf("gsettings не найден для настройки системного PAC")
			}
			return nil
		}
		if enable {
			if err := hiddenCmd("gsettings", "set", "org.gnome.system.proxy", "autoconfig-url", pacURL).Run(); err != nil {
				return err
			}
			return hiddenCmd("gsettings", "set", "org.gnome.system.proxy", "mode", "auto").Run()
		}
		_ = hiddenCmd("gsettings", "set", "org.gnome.system.proxy", "mode", "none").Run()
		return nil

	default:
		return nil
	}
}

// IsSystemPACActive checks whether OS AutoConfigURL currently points to pacURL (or any AIRoute /proxy.pac when pacURL is empty).
func IsSystemPACActive(env EnvSnapshot, pacURL string) bool {
	switch env.GOOS {
	case "windows":
		out, err := hiddenCmd("reg", "query", winInetRegKey, "/v", "AutoConfigURL").Output()
		if err != nil {
			return false
		}
		text := string(out)
		if pacURL != "" {
			return strings.Contains(text, pacURL)
		}
		return strings.Contains(text, "/proxy.pac")

	case "darwin":
		for _, svc := range listMacNetworkServices() {
			out, err := hiddenCmd("networksetup", "-getautoproxyurl", svc).Output()
			if err != nil {
				continue
			}
			text := string(out)
			if strings.Contains(text, "Enabled: Yes") && (pacURL == "" || strings.Contains(text, pacURL)) {
				return true
			}
		}
		return false

	case "linux":
		if _, err := exec.LookPath("gsettings"); err != nil {
			return false
		}
		modeOut, err := hiddenCmd("gsettings", "get", "org.gnome.system.proxy", "mode").Output()
		if err != nil || !strings.Contains(string(modeOut), "auto") {
			return false
		}
		urlOut, err := hiddenCmd("gsettings", "get", "org.gnome.system.proxy", "autoconfig-url").Output()
		if err != nil {
			return false
		}
		if pacURL != "" {
			return strings.Contains(string(urlOut), pacURL)
		}
		return strings.Contains(string(urlOut), "/proxy.pac")

	default:
		return false
	}
}

func listMacNetworkServices() []string {
	out, err := hiddenCmd("networksetup", "-listallnetworkservices").Output()
	if err != nil {
		return nil
	}
	var services []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "An asterisk") || strings.HasPrefix(line, "*") {
			continue
		}
		services = append(services, line)
	}
	return services
}

// ConfigureTerminalProxy installs or removes global shell proxy exports in user shell profiles.
func ConfigureTerminalProxy(env EnvSnapshot, proxyURL string, enable bool) error {
	if enable && strings.TrimSpace(proxyURL) == "" {
		return fmt.Errorf("адрес прокси не задан")
	}
	block := ""
	if enable {
		block = renderTerminalShellBlock(env.GOOS, proxyURL)
	}
	return updateMarkedFiles(terminalProfileFiles(env), shellBlockRe, block, enable)
}

// IsTerminalProxyActive reports whether any user shell profile contains the AIRoute Shell proxy block.
func IsTerminalProxyActive(env EnvSnapshot) bool {
	for _, file := range terminalProfileFiles(env) {
		raw, err := os.ReadFile(file)
		if err == nil && strings.Contains(string(raw), shellBlockStart) {
			return true
		}
	}
	return false
}

func terminalProfileFiles(env EnvSnapshot) []string {
	if env.GOOS == "windows" {
		docs := env.DocumentsDir
		if docs == "" && env.HomeDir != "" {
			docs = filepath.Join(env.HomeDir, "Documents")
		}
		return []string{
			filepath.Join(docs, "PowerShell", "Microsoft.PowerShell_profile.ps1"),
			filepath.Join(docs, "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1"),
		}
	}
	return []string{
		filepath.Join(env.HomeDir, ".bashrc"),
		filepath.Join(env.HomeDir, ".zshrc"),
	}
}

func renderTerminalShellBlock(goos, proxyURL string) string {
	if goos == "windows" {
		return fmt.Sprintf(`%s
$env:HTTP_PROXY = '%s'
$env:HTTPS_PROXY = '%s'
$env:ALL_PROXY = '%s'
$env:NO_PROXY = 'localhost,127.0.0.1,::1'
%s`, shellBlockStart, proxyURL, proxyURL, proxyURL, shellBlockEnd)
	}
	return fmt.Sprintf(`%s
export HTTP_PROXY=%q
export HTTPS_PROXY=%q
export ALL_PROXY=%q
export NO_PROXY="localhost,127.0.0.1,::1"
%s`, shellBlockStart, proxyURL, proxyURL, proxyURL, shellBlockEnd)
}

func updateMarkedFiles(files []string, blockRe *regexp.Regexp, block string, enable bool) error {
	for _, file := range files {
		if file == "" {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if os.IsNotExist(err) && !enable {
			continue
		}
		text := string(raw)
		cleaned := strings.TrimRight(blockRe.ReplaceAllString(text, ""), "\r\n")

		next := cleaned
		if enable && block != "" {
			if next != "" {
				next += "\n\n"
			}
			next += block
		}
		if next != "" {
			next += "\n"
		}
		if next == text {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(next), 0644); err != nil {
			return err
		}
	}
	return nil
}
