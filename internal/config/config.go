package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const DefaultGatewayHost = "127.0.0.1"
const DefaultLocalProxyPort = 18080
const DefaultUpstreamStrategy = "ha"

// Settings stores user-configured gateway and upstream proxy pool settings on disk.
type Settings struct {
	GatewayHost      string   `json:"gateway_host,omitempty"`
	LocalProxyPort   int      `json:"local_proxy_port,omitempty"`
	UpstreamProxies  []string `json:"upstream_proxies,omitempty"`
	UpstreamStrategy string   `json:"upstream_strategy,omitempty"`
}

// DefaultPath returns the user config file path for AIRoute settings.
func DefaultPath() string {
	configDir, err := os.UserConfigDir()
	if err != nil {
		configDir = "."
	}
	targetDir := filepath.Join(configDir, "AIRoute")
	_ = os.MkdirAll(targetDir, 0755)
	return filepath.Join(targetDir, "settings.json")
}

// Normalize applies defaults to missing or out-of-range fields.
func (s Settings) Normalize() Settings {
	s.GatewayHost = strings.TrimSpace(s.GatewayHost)
	if s.GatewayHost == "" {
		s.GatewayHost = DefaultGatewayHost
	}
	if s.LocalProxyPort < 1 || s.LocalProxyPort > 65535 {
		s.LocalProxyPort = DefaultLocalProxyPort
	}
	s.UpstreamStrategy = strings.ToLower(strings.TrimSpace(s.UpstreamStrategy))
	if s.UpstreamStrategy == "" {
		s.UpstreamStrategy = DefaultUpstreamStrategy
	}
	if len(s.UpstreamProxies) > 0 {
		cleaned := make([]string, 0, len(s.UpstreamProxies))
		for _, p := range s.UpstreamProxies {
			if t := strings.TrimSpace(p); t != "" {
				cleaned = append(cleaned, t)
			}
		}
		s.UpstreamProxies = cleaned
	}
	return s
}

// Load reads settings from path, returning normalized defaults if the file does not exist.
func Load(path string) (Settings, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return (Settings{}).Normalize(), nil
		}
		return (Settings{}).Normalize(), err
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return (Settings{}).Normalize(), err
	}
	return s.Normalize(), nil
}

// Save atomically writes normalized settings to path.
func Save(path string, s Settings) error {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.Normalize(), "", "  ")
	if err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}
