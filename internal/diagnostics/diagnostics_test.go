package diagnostics

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckEnvProxies(t *testing.T) {
	env := map[string]string{
		"HTTP_PROXY":  "http://127.0.0.1:2080", // own proxy must be ignored
		"HTTPS_PROXY": "http://127.0.0.1:8888",
		"ALL_PROXY":   "socks5://127.0.0.1:1080",
	}
	items := checkEnvProxies("127.0.0.1:2080", func(k string) string { return env[k] })
	if len(items) != 2 {
		t.Fatalf("expected 2 conflict items, got %d: %+v", len(items), items)
	}
	if items[0].Code != "foreign_env_proxy" || items[1].Code != "foreign_env_proxy" {
		t.Fatalf("unexpected conflict codes: %+v", items)
	}
}

func TestCheckForeignHosts(t *testing.T) {
	dir := t.TempDir()
	hostsFile := filepath.Join(dir, "hosts")
	content := `127.0.0.1 localhost
1.2.3.4 api.anthropic.com
# === AIROUTE START ===
45.15.184.29 gemini.google.com
# === AIROUTE END ===
`
	if err := os.WriteFile(hostsFile, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	item, ok := checkForeignHosts(hostsFile, []string{"gemini.google.com", "api.anthropic.com"})
	if !ok {
		t.Fatal("expected foreign hosts conflict for api.anthropic.com")
	}
	if item.Code != "foreign_hosts" {
		t.Fatalf("unexpected code: %q", item.Code)
	}

	// Only managed entries should not trigger a conflict.
	managedOnly := `# === AIROUTE START ===
45.15.184.29 gemini.google.com
# === AIROUTE END ===
`
	if err := os.WriteFile(hostsFile, []byte(managedOnly), 0644); err != nil {
		t.Fatal(err)
	}
	if _, ok := checkForeignHosts(hostsFile, []string{"gemini.google.com"}); ok {
		t.Fatal("expected no conflict when only AIROUTE section contains target domains")
	}
}

func TestCheckPortOccupied(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	defer ln.Close()

	if item, ok := checkPortOccupied(addr); !ok || item.Code != "proxy_port_busy" {
		t.Fatalf("expected proxy_port_busy for %s, got ok=%v item=%+v", addr, ok, item)
	}
}

func TestStartNetworkWatcher_CancelCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	StartNetworkWatcher(ctx, func() {})
	time.Sleep(50 * time.Millisecond)
	cancel()
}
