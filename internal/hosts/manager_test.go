package hosts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"airoute/internal/domain"
)

func TestHostsManager_ApplyAndClear(t *testing.T) {
	tmpDir := t.TempDir()
	hostsFile := filepath.Join(tmpDir, "hosts")

	initialContent := "127.0.0.1 localhost\n::1 localhost\n192.168.1.10 my-router\n"
	if err := os.WriteFile(hostsFile, []byte(initialContent), 0644); err != nil {
		t.Fatalf("failed to write initial hosts: %v", err)
	}

	mgr := &Manager{hostsPath: hostsFile}

	// 1. Verify initially inactive
	isActive, routes, patchedCount, totalCount := mgr.GetActiveRoutes()
	if isActive || patchedCount != 0 || totalCount != len(domain.AllServiceTargets) {
		t.Errorf("expected inactive route, got active=%v, patched=%d, total=%d", isActive, patchedCount, totalCount)
	}

	// 2. Apply Route with TargetGemini
	targetIP := "194.87.196.13"
	if err := mgr.ApplyRoute(domain.TargetGemini, targetIP, "Test-DNS"); err != nil {
		t.Fatalf("ApplyRoute failed: %v", err)
	}

	// 3. Verify Active State and correctly parsed per-service route
	isActive, routes, patchedCount, _ = mgr.GetActiveRoutes()
	if !isActive || patchedCount != 1 {
		t.Errorf("expected 1 active route, got active=%v, count=%d", isActive, patchedCount)
	}
	geminiRoute := routes[domain.TargetGemini]
	if !geminiRoute.Enabled || geminiRoute.IP != targetIP {
		t.Errorf("expected gemini route with IP %s, got %+v", targetIP, geminiRoute)
	}

	// Check file content preserves initial lines
	contentBytes, _ := os.ReadFile(hostsFile)
	content := string(contentBytes)
	if !strings.Contains(content, "192.168.1.10 my-router") {
		t.Errorf("user custom hosts entry was lost: %s", content)
	}
	if !strings.Contains(content, targetIP) || !strings.Contains(content, "gemini.google.com") {
		t.Errorf("routed domain missing from hosts: %s", content)
	}

	// 4. Test ApplyServiceRoutes with rich metadata
	serviceRoutes := map[domain.ServiceTarget]domain.ServiceRoute{
		domain.TargetGemini: {
			Target:       domain.TargetGemini,
			Enabled:      true,
			ProviderName: "Zapret DNS",
			IP:           "5.129.221.64",
			LatencyMs:    38,
		},
		domain.TargetClaude: {
			Target:       domain.TargetClaude,
			Enabled:      true,
			ProviderName: "GeoHide",
			IP:           "31.25.239.132",
			LatencyMs:    45,
		},
		domain.TargetChatGPT: {
			Target:       domain.TargetChatGPT,
			Enabled:      false, // Disabled by user
			ProviderName: "MagicDNS",
			IP:           "45.83.27.4",
			LatencyMs:    50,
		},
	}

	if err := mgr.ApplyServiceRoutes(serviceRoutes); err != nil {
		t.Fatalf("ApplyServiceRoutes failed: %v", err)
	}

	isActive, parsedRoutes, patchedCount, _ := mgr.GetActiveRoutes()
	if !isActive || patchedCount != 2 {
		t.Fatalf("expected 2 active patched routes, got %d", patchedCount)
	}

	rGemini := parsedRoutes[domain.TargetGemini]
	if !rGemini.Enabled || rGemini.IP != "5.129.221.64" || rGemini.ProviderName != "Zapret DNS" || rGemini.LatencyMs != 38 {
		t.Errorf("gemini route mismatch: %+v", rGemini)
	}

	rClaude := parsedRoutes[domain.TargetClaude]
	if !rClaude.Enabled || rClaude.IP != "31.25.239.132" || rClaude.ProviderName != "GeoHide" || rClaude.LatencyMs != 45 {
		t.Errorf("claude route mismatch: %+v", rClaude)
	}

	rChatGPT := parsedRoutes[domain.TargetChatGPT]
	if rChatGPT.Enabled {
		t.Errorf("chatgpt was disabled, but got enabled in parsed routes")
	}

	// 5. Test ClearRoute
	if err := mgr.ClearRoute(); err != nil {
		t.Fatalf("ClearRoute failed: %v", err)
	}

	isActive, _, patchedCount, _ = mgr.GetActiveRoutes()
	if isActive || patchedCount != 0 {
		t.Errorf("expected 0 active routes after ClearRoute, got %d", patchedCount)
	}

	contentBytes, _ = os.ReadFile(hostsFile)
	content = string(contentBytes)
	if strings.Contains(content, SectionStartMarker) || strings.Contains(content, SectionEndMarker) {
		t.Errorf("markers remained after ClearRoute: %s", content)
	}
	if !strings.Contains(content, "192.168.1.10 my-router") {
		t.Errorf("user custom hosts entry was lost after ClearRoute: %s", content)
	}
}

func TestHostsManager_MultiDomainPerLine(t *testing.T) {
	orig := domain.TargetDomains
	defer func() { domain.TargetDomains = orig }()

	var gemini, claude []string
	for i := 0; i < 23; i++ {
		gemini = append(gemini, fmt.Sprintf("g%d.example.com", i))
	}
	for i := 0; i < 9; i++ {
		claude = append(claude, fmt.Sprintf("c%d.example.com", i))
	}
	domain.TargetDomains = map[domain.ServiceTarget][]string{
		domain.TargetGemini: gemini,
		domain.TargetClaude: claude,
	}

	hostsFile := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(hostsFile, []byte("127.0.0.1 localhost\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{hostsPath: hostsFile}

	routes := map[domain.ServiceTarget]domain.ServiceRoute{
		domain.TargetGemini: {Target: domain.TargetGemini, Enabled: true, ProviderName: "P1", IP: "1.2.3.4", LatencyMs: 12},
		domain.TargetClaude: {Target: domain.TargetClaude, Enabled: true, ProviderName: "P2", IP: "5.6.7.8"},
	}
	if err := mgr.ApplyServiceRoutes(routes); err != nil {
		t.Fatalf("ApplyServiceRoutes failed: %v", err)
	}

	data, _ := os.ReadFile(hostsFile)
	content := string(data)

	// 23 domains -> 3 lines (9+9+5), 9 domains -> 1 line.
	var geminiLines, claudeLines int
	for _, l := range strings.Split(content, "\n") {
		f := strings.Fields(l)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if len(f)-1 > MaxHostsPerLine {
			t.Errorf("line has more than %d hostnames: %q", MaxHostsPerLine, l)
		}
		switch f[0] {
		case "1.2.3.4":
			geminiLines++
		case "5.6.7.8":
			claudeLines++
		}
	}
	if geminiLines != 3 || claudeLines != 1 {
		t.Errorf("unexpected line counts gemini=%d claude=%d\n%s", geminiLines, claudeLines, content)
	}
	for _, d := range append(append([]string{}, gemini...), claude...) {
		if !strings.Contains(content, d) {
			t.Errorf("domain %s missing from hosts", d)
		}
	}
	if !strings.Contains(content, "# [gemini] Provider: P1 | IP: 1.2.3.4 | Latency: 12ms") {
		t.Errorf("metadata comment missing:\n%s", content)
	}

	// Round trip.
	isActive, parsed, patched, total := mgr.GetActiveRoutes()
	if !isActive || patched != 2 || total != len(domain.AllServiceTargets) {
		t.Fatalf("unexpected state active=%v patched=%d total=%d", isActive, patched, total)
	}
	if g := parsed[domain.TargetGemini]; !g.Enabled || g.IP != "1.2.3.4" || g.ProviderName != "P1" || g.LatencyMs != 12 {
		t.Errorf("gemini mismatch: %+v", g)
	}
	if c := parsed[domain.TargetClaude]; !c.Enabled || c.IP != "5.6.7.8" || c.ProviderName != "P2" {
		t.Errorf("claude mismatch: %+v", c)
	}
	if parsed[domain.TargetChatGPT].Enabled {
		t.Errorf("chatgpt should not be enabled")
	}

	// Idempotent re-apply and clear.
	if err := mgr.ApplyServiceRoutes(routes); err != nil {
		t.Fatal(err)
	}
	data2, _ := os.ReadFile(hostsFile)
	if string(data2) != content {
		t.Errorf("re-apply is not idempotent")
	}
	if err := mgr.ClearRoute(); err != nil {
		t.Fatal(err)
	}
	if active, _, _, _ := mgr.GetActiveRoutes(); active {
		t.Errorf("expected inactive after clear")
	}
}

func TestHostsManager_ParseLegacyAndMultiLines(t *testing.T) {
	hostsFile := filepath.Join(t.TempDir(), "hosts")
	content := "127.0.0.1 localhost\n\n" + SectionStartMarker + " ===\n" +
		"# Managed by AIRoute. Do not edit manually.\n" +
		"# [gemini] Provider: Old | IP: 9.9.9.9 | Latency: 7ms\n" +
		"9.9.9.9          gemini.google.com\n" +
		"9.9.9.9          a.example.com b.example.com c.example.com\n" +
		SectionEndMarker + "\n"
	if err := os.WriteFile(hostsFile, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{hostsPath: hostsFile}
	active, routes, patched, _ := mgr.GetActiveRoutes()
	if !active || patched != 1 {
		t.Fatalf("active=%v patched=%d", active, patched)
	}
	g := routes[domain.TargetGemini]
	if g.IP != "9.9.9.9" || g.ProviderName != "Old" || g.LatencyMs != 7 {
		t.Errorf("gemini mismatch: %+v", g)
	}
}

func TestHostsManager_ProviderIDRoundTrip(t *testing.T) {
	hostsFile := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(hostsFile, []byte("127.0.0.1 localhost\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{hostsPath: hostsFile}

	routes := map[domain.ServiceTarget]domain.ServiceRoute{
		domain.TargetGemini: {Target: domain.TargetGemini, Enabled: true, ProviderID: "magicdns", ProviderName: "MagicDNS Europe Pool", IP: "45.83.27.65", LatencyMs: 42},
		domain.TargetClaude: {Target: domain.TargetClaude, Enabled: true, ProviderID: "auto", ProviderName: "GeoHide", IP: "31.25.239.132", LatencyMs: 45},
		domain.TargetGrok:   {Target: domain.TargetGrok, Enabled: true, ProviderID: "", ProviderName: "Plain", IP: "1.1.1.1"},
		domain.TargetCursor: {Target: domain.TargetCursor, Enabled: true, ProviderID: "zapret", ProviderName: "Zapret DNS", IP: "5.129.221.64"},
	}
	if err := mgr.ApplyServiceRoutes(routes); err != nil {
		t.Fatalf("ApplyServiceRoutes failed: %v", err)
	}

	data, _ := os.ReadFile(hostsFile)
	content := string(data)
	for _, want := range []string{
		"# [gemini] Provider: MagicDNS Europe Pool | ID: magicdns | IP: 45.83.27.65 | Latency: 42ms",
		"# [claude] Provider: GeoHide | IP: 31.25.239.132 | Latency: 45ms",
		"# [grok] Provider: Plain | IP: 1.1.1.1\n",
		"# [cursor] Provider: Zapret DNS | ID: zapret | IP: 5.129.221.64\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("missing metadata comment %q in:\n%s", want, content)
		}
	}

	_, parsed, patched, _ := mgr.GetActiveRoutes()
	if patched != 4 {
		t.Fatalf("expected 4 patched routes, got %d", patched)
	}
	cases := map[domain.ServiceTarget]struct {
		id, name, ip string
		lat          int64
	}{
		domain.TargetGemini: {"magicdns", "MagicDNS Europe Pool", "45.83.27.65", 42},
		domain.TargetClaude: {"auto", "GeoHide", "31.25.239.132", 45},
		domain.TargetGrok:   {"auto", "Plain", "1.1.1.1", 0},
		domain.TargetCursor: {"zapret", "Zapret DNS", "5.129.221.64", 0},
	}
	for tgt, want := range cases {
		got := parsed[tgt]
		if !got.Enabled || got.ProviderID != want.id || got.ProviderName != want.name || got.IP != want.ip || got.LatencyMs != want.lat {
			t.Errorf("%s mismatch: got %+v, want %+v", tgt, got, want)
		}
	}
}

func TestHostsManager_LegacyCommentWithoutIDFallsBackToAuto(t *testing.T) {
	hostsFile := filepath.Join(t.TempDir(), "hosts")
	content := SectionStartMarker + " ===\n" +
		"# [claude] Provider: Legacy DNS | IP: 8.8.4.4 | Latency: 11ms\n" +
		"8.8.4.4          claude.ai\n" +
		SectionEndMarker + "\n"
	if err := os.WriteFile(hostsFile, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{hostsPath: hostsFile}
	_, routes, patched, _ := mgr.GetActiveRoutes()
	if patched != 1 {
		t.Fatalf("patched=%d", patched)
	}
	c := routes[domain.TargetClaude]
	if c.ProviderID != "auto" || c.ProviderName != "Legacy DNS" || c.IP != "8.8.4.4" || c.LatencyMs != 11 {
		t.Errorf("legacy claude mismatch: %+v", c)
	}
}
