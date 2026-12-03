package apps

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// AppID identifies a supported AI client or coding agent.
type AppID string

const (
	AppAntigravity   AppID = "antigravity"
	AppCursor        AppID = "cursor"
	AppCodexCLI      AppID = "codex-cli"
	AppClaudeCode    AppID = "claude-code"
	AppClaudeDesktop AppID = "claude-desktop"
)

// AppStatus describes installation, proxy routing, and kill-switch state for an AI app.
type AppStatus struct {
	ID               AppID  `json:"id"`
	Name             string `json:"name"`
	Installed        bool   `json:"installed"`
	InstallPath      string `json:"installPath"`
	ProxyEnabled     bool   `json:"proxyEnabled"`
	KillSwitchActive bool   `json:"killSwitchActive"`
	Method           string `json:"method"`
	Note             string `json:"note,omitempty"`
}

// EnvSnapshot captures OS environment paths used for discovery and configuration.
type EnvSnapshot struct {
	GOOS         string
	LocalAppData string
	AppData      string
	HomeDir      string
	DocumentsDir string
	PathEnv      string
	ProxyAddr    string
}

// CurrentEnv builds an EnvSnapshot from the running host environment.
func CurrentEnv(proxyAddr string) EnvSnapshot {
	home, _ := os.UserHomeDir()
	docs := filepath.Join(home, "Documents")
	return EnvSnapshot{
		GOOS:         runtime.GOOS,
		LocalAppData: os.Getenv("LOCALAPPDATA"),
		AppData:      os.Getenv("APPDATA"),
		HomeDir:      home,
		DocumentsDir: docs,
		PathEnv:      os.Getenv("PATH"),
		ProxyAddr:    proxyAddr,
	}
}

// Discover enumerates supported AI apps and inspects their current proxy/kill-switch state.
func Discover(env EnvSnapshot) []AppStatus {
	agPath := findAntigravity(env)
	cursorPath := findCursor(env)
	codexPath := findCodexCLI(env)
	claudeCodePath := findClaudeCode(env)
	claudeDesktopPath := findClaudeDesktop(env)

	proxyURL := ""
	if env.ProxyAddr != "" {
		proxyURL = "http://" + strings.TrimPrefix(env.ProxyAddr, "http://")
	}

	return []AppStatus{
		{
			ID:               AppAntigravity,
			Name:             "Antigravity",
			Installed:        agPath != "",
			InstallPath:      agPath,
			ProxyEnabled:     isJSONProxyConfigured(vscodeSettingsPath(env, "Antigravity"), proxyURL),
			KillSwitchActive: isKillSwitchActive(AppAntigravity),
			Method:           "settings.json (http.proxy)",
		},
		{
			ID:               AppCursor,
			Name:             "Cursor",
			Installed:        cursorPath != "",
			InstallPath:      cursorPath,
			ProxyEnabled:     isJSONProxyConfigured(vscodeSettingsPath(env, "Cursor"), proxyURL),
			KillSwitchActive: isKillSwitchActive(AppCursor),
			Method:           "settings.json (http.proxy)",
		},
		{
			ID:               AppCodexCLI,
			Name:             "Codex CLI",
			Installed:        codexPath != "",
			InstallPath:      codexPath,
			ProxyEnabled:     isCodexHookActive(env),
			KillSwitchActive: isKillSwitchActive(AppCodexCLI),
			Method:           "Shell wrapper + daemon restart",
		},
		{
			ID:               AppClaudeCode,
			Name:             "Claude Code",
			Installed:        claudeCodePath != "",
			InstallPath:      claudeCodePath,
			ProxyEnabled:     isClaudeCodeProxyActive(env, proxyURL),
			KillSwitchActive: isKillSwitchActive(AppClaudeCode),
			Method:           "~/.claude/settings.json (env)",
		},
		{
			ID:               AppClaudeDesktop,
			Name:             "Claude Desktop",
			Installed:        claudeDesktopPath != "",
			InstallPath:      claudeDesktopPath,
			ProxyEnabled:     false,
			KillSwitchActive: isKillSwitchActive(AppClaudeDesktop),
			Method:           "Kill-switch / system proxy",
			Note:             "Для Claude Desktop на Windows используйте kill-switch или системный прокси.",
		},
	}
}

// ConfigureProxy enables or disables local proxy routing for the specified AI app.
func ConfigureProxy(env EnvSnapshot, id AppID, enable bool) error {
	if enable && strings.TrimSpace(env.ProxyAddr) == "" {
		return fmt.Errorf("локальный адрес прокси не задан")
	}
	proxyURL := "http://" + strings.TrimPrefix(strings.TrimSpace(env.ProxyAddr), "http://")

	switch id {
	case AppAntigravity:
		return configureJSONProxy(vscodeSettingsPath(env, "Antigravity"), proxyURL, enable)
	case AppCursor:
		return configureJSONProxy(vscodeSettingsPath(env, "Cursor"), proxyURL, enable)
	case AppClaudeCode:
		return configureClaudeCodeProxy(claudeSettingsPath(env), proxyURL, enable)
	case AppCodexCLI:
		return configureCodexHook(env, proxyURL, enable)
	case AppClaudeDesktop:
		return fmt.Errorf("Claude Desktop не поддерживает отдельный per-app прокси-конфиг; используйте системный прокси или kill-switch")
	default:
		return fmt.Errorf("неизвестное приложение: %s", id)
	}
}

func vscodeSettingsPath(env EnvSnapshot, appFolder string) string {
	if env.GOOS == "windows" {
		if env.AppData != "" {
			return filepath.Join(env.AppData, appFolder, "User", "settings.json")
		}
		return filepath.Join(env.HomeDir, "AppData", "Roaming", appFolder, "User", "settings.json")
	}
	if env.GOOS == "darwin" {
		return filepath.Join(env.HomeDir, "Library", "Application Support", appFolder, "User", "settings.json")
	}
	return filepath.Join(env.HomeDir, ".config", appFolder, "User", "settings.json")
}

func claudeSettingsPath(env EnvSnapshot) string {
	return filepath.Join(env.HomeDir, ".claude", "settings.json")
}

func readJSONObject(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	cleaned := stripJSONC(raw)
	if strings.TrimSpace(string(cleaned)) == "" {
		return map[string]any{}, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(cleaned, &obj); err != nil {
		return nil, fmt.Errorf("invalid JSON in %s: %w", path, err)
	}
	if obj == nil {
		obj = map[string]any{}
	}
	return obj, nil
}

// stripJSONC removes // line comments, /* */ block comments, and trailing commas
// outside of JSON string literals so VS Code-style settings.json files parse cleanly.
func stripJSONC(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inString := false
	escaped := false

	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}

		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}

		// Line comment: // ...
		if c == '/' && i+1 < len(data) && data[i+1] == '/' {
			i += 2
			for i < len(data) && data[i] != '\n' {
				i++
			}
			if i < len(data) {
				out = append(out, '\n')
			}
			continue
		}

		// Block comment: /* ... */
		if c == '/' && i+1 < len(data) && data[i+1] == '*' {
			i += 2
			for i+1 < len(data) && !(data[i] == '*' && data[i+1] == '/') {
				i++
			}
			i++ // skip closing '/'
			continue
		}

		// Trailing comma before '}' or ']'
		if c == ',' {
			j := i + 1
			for j < len(data) {
				nc := data[j]
				if nc == ' ' || nc == '\t' || nc == '\r' || nc == '\n' {
					j++
					continue
				}
				if nc == '/' && j+1 < len(data) && data[j+1] == '/' {
					j += 2
					for j < len(data) && data[j] != '\n' {
						j++
					}
					continue
				}
				if nc == '/' && j+1 < len(data) && data[j+1] == '*' {
					j += 2
					for j+1 < len(data) && !(data[j] == '*' && data[j+1] == '/') {
						j++
					}
					j += 2
					continue
				}
				break
			}
			if j < len(data) && (data[j] == '}' || data[j] == ']') {
				continue
			}
		}

		out = append(out, c)
	}
	return out
}

func writeJSONObjectAtomic(path string, obj map[string]any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".airoute.tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func isJSONProxyConfigured(settingsPath, proxyURL string) bool {
	if proxyURL == "" {
		return false
	}
	obj, err := readJSONObject(settingsPath)
	if err != nil {
		return false
	}
	v, _ := obj["http.proxy"].(string)
	return strings.EqualFold(strings.TrimSpace(v), proxyURL)
}

func configureJSONProxy(settingsPath, proxyURL string, enable bool) error {
	obj, err := readJSONObject(settingsPath)
	if err != nil {
		return err
	}
	if enable {
		obj["http.proxy"] = proxyURL
		obj["http.proxySupport"] = "override"
	} else {
		delete(obj, "http.proxy")
		if sup, _ := obj["http.proxySupport"].(string); sup == "override" {
			delete(obj, "http.proxySupport")
		}
	}
	return writeJSONObjectAtomic(settingsPath, obj)
}

func isClaudeCodeProxyActive(env EnvSnapshot, proxyURL string) bool {
	if proxyURL == "" {
		return false
	}
	obj, err := readJSONObject(claudeSettingsPath(env))
	if err != nil {
		return false
	}
	envMap, ok := obj["env"].(map[string]any)
	if !ok {
		return false
	}
	hp, _ := envMap["HTTPS_PROXY"].(string)
	return strings.EqualFold(strings.TrimSpace(hp), proxyURL)
}

func configureClaudeCodeProxy(settingsPath, proxyURL string, enable bool) error {
	obj, err := readJSONObject(settingsPath)
	if err != nil {
		return err
	}
	envMap, _ := obj["env"].(map[string]any)
	if envMap == nil {
		envMap = map[string]any{}
	}
	if enable {
		envMap["HTTP_PROXY"] = proxyURL
		envMap["HTTPS_PROXY"] = proxyURL
		envMap["NO_PROXY"] = "localhost,127.0.0.1,::1"
		obj["env"] = envMap
	} else {
		delete(envMap, "HTTP_PROXY")
		delete(envMap, "HTTPS_PROXY")
		delete(envMap, "NO_PROXY")
		if len(envMap) == 0 {
			delete(obj, "env")
		} else {
			obj["env"] = envMap
		}
	}
	return writeJSONObjectAtomic(settingsPath, obj)
}
