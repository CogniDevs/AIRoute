package tray

import "testing"

func TestFormatProxyMenuLabel(t *testing.T) {
	if got := FormatProxyMenuLabel(false, ""); got != "Proxy: OFF" {
		t.Fatalf("got %q, want Proxy: OFF", got)
	}
	if got := FormatProxyMenuLabel(false, "127.0.0.1:2080"); got != "Proxy: OFF" {
		t.Fatalf("got %q, want Proxy: OFF", got)
	}
	if got := FormatProxyMenuLabel(true, ""); got != "Proxy: ON" {
		t.Fatalf("got %q, want Proxy: ON", got)
	}
	if got := FormatProxyMenuLabel(true, "127.0.0.1:2080"); got != "Proxy: ON (127.0.0.1:2080)" {
		t.Fatalf("got %q, want Proxy: ON (127.0.0.1:2080)", got)
	}
}

func TestFormatTooltip(t *testing.T) {
	if got := FormatTooltip(false, ""); got != "AIRoute" {
		t.Fatalf("got %q, want AIRoute", got)
	}
	if got := FormatTooltip(true, "127.0.0.1:2080"); got != "AIRoute — Proxy ON (127.0.0.1:2080)" {
		t.Fatalf("got %q, want AIRoute — Proxy ON (127.0.0.1:2080)", got)
	}
}

func TestManagerStateAndStopSafety(t *testing.T) {
	m := New(Callbacks{}, nil, nil)
	if m.IsAvailable() {
		t.Fatalf("expected IsAvailable false before Start")
	}
	// UpdateProxyStatus and Stop before Start must be safe no-ops.
	m.UpdateProxyStatus(true, "127.0.0.1:2080")
	running, addr := m.currentProxyState()
	if !running || addr != "127.0.0.1:2080" {
		t.Fatalf("unexpected proxy state: running=%v addr=%q", running, addr)
	}
	m.Stop()
	m.Stop()
	if m.Start() {
		t.Fatalf("expected Start after Stop to return false")
	}
}
