package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"airoute/internal/domain"
	"airoute/internal/probe"
	"airoute/internal/providers"
	"airoute/internal/proxy"
)

type fakeHostsManager struct {
	mu           sync.Mutex
	path         string
	routes       map[domain.ServiceTarget]domain.ServiceRoute
	applyCalls   int
	clearCalls   int
	applyErr     error
	clearErr     error
	lastApplied  map[domain.ServiceTarget]domain.ServiceRoute
}

func newFakeHostsManager() *fakeHostsManager {
	routes := make(map[domain.ServiceTarget]domain.ServiceRoute, len(domain.AllServiceTargets))
	for _, t := range domain.AllServiceTargets {
		routes[t] = domain.ServiceRoute{Target: t, Enabled: false}
	}
	return &fakeHostsManager{
		path:   "/tmp/hosts-test",
		routes: routes,
	}
}

func (f *fakeHostsManager) GetHostsPath() string {
	return f.path
}

func (f *fakeHostsManager) GetActiveRoutes() (bool, map[domain.ServiceTarget]domain.ServiceRoute, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := make(map[domain.ServiceTarget]domain.ServiceRoute, len(domain.AllServiceTargets))
	patched := 0
	for _, t := range domain.AllServiceTargets {
		r, ok := f.routes[t]
		if !ok {
			r = domain.ServiceRoute{Target: t, Enabled: false}
		}
		out[t] = r
		if r.Enabled && r.IP != "" {
			patched++
		}
	}
	return patched > 0, out, patched, len(domain.AllServiceTargets)
}

func (f *fakeHostsManager) ApplyServiceRoutes(routes map[domain.ServiceTarget]domain.ServiceRoute) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applyCalls++
	if f.applyErr != nil {
		return f.applyErr
	}
	f.lastApplied = make(map[domain.ServiceTarget]domain.ServiceRoute, len(routes))
	next := make(map[domain.ServiceTarget]domain.ServiceRoute, len(domain.AllServiceTargets))
	for _, t := range domain.AllServiceTargets {
		r, ok := routes[t]
		if !ok || !r.Enabled || r.IP == "" {
			next[t] = domain.ServiceRoute{Target: t, Enabled: false}
			continue
		}
		next[t] = r
		f.lastApplied[t] = r
	}
	f.routes = next
	return nil
}

func (f *fakeHostsManager) ClearRoute() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clearCalls++
	if f.clearErr != nil {
		return f.clearErr
	}
	for _, t := range domain.AllServiceTargets {
		f.routes[t] = domain.ServiceRoute{Target: t, Enabled: false}
	}
	return nil
}

type recordedEvent struct {
	name string
	data []interface{}
}

func newTestApp(t *testing.T, hostsMgr *fakeHostsManager) (*App, *[]recordedEvent, *sync.Mutex) {
	t.Helper()
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	var events []recordedEvent
	var evMu sync.Mutex

	app := &App{
		ctx:          context.Background(),
		providersMgr: providers.NewManager(),
		hostsMgr:     hostsMgr,
		prober:       probe.NewProber(2 * time.Second),
		proxyServer:  proxy.NewServer(),
		emitFn: func(name string, optionalData ...interface{}) {
			evMu.Lock()
			events = append(events, recordedEvent{name: name, data: optionalData})
			evMu.Unlock()
		},
	}
	return app, &events, &evMu
}

func TestGetStatus_PopulatesProviderIDFromNameAndMergesFailures(t *testing.T) {
	hm := newFakeHostsManager()
	hm.routes[domain.TargetGemini] = domain.ServiceRoute{
		Target:       domain.TargetGemini,
		Enabled:      true,
		ProviderID:   "auto",
		ProviderName: "Zapret DNS",
		IP:           "5.129.221.64",
		LatencyMs:    42,
	}
	hm.routes[domain.TargetCursor] = domain.ServiceRoute{
		Target:       domain.TargetCursor,
		Enabled:      true,
		ProviderID:   "",
		ProviderName: "  pereval smart dns ",
		IP:           "144.31.159.147",
		LatencyMs:    55,
	}

	app, _, _ := newTestApp(t, hm)
	app.lastFailed = map[domain.ServiceTarget]string{
		domain.TargetClaude: "Нет подходящих DNS",
		domain.TargetGemini: "should not override active route",
	}

	st := app.GetStatus()
	if st.Routes[domain.TargetGemini].ProviderID != "zapret" {
		t.Errorf("expected gemini ProviderID 'zapret', got %q", st.Routes[domain.TargetGemini].ProviderID)
	}
	if st.Routes[domain.TargetGemini].Error != "" {
		t.Errorf("active route should not have Error merged, got %q", st.Routes[domain.TargetGemini].Error)
	}
	if st.Routes[domain.TargetCursor].ProviderID != "pereval" {
		t.Errorf("expected cursor ProviderID 'pereval', got %q", st.Routes[domain.TargetCursor].ProviderID)
	}
	if st.Routes[domain.TargetClaude].Error != "Нет подходящих DNS" {
		t.Errorf("expected claude Error 'Нет подходящих DNS', got %q", st.Routes[domain.TargetClaude].Error)
	}
	if st.FailedTargets[domain.TargetClaude] != "Нет подходящих DNS" {
		t.Errorf("expected FailedTargets[claude], got %+v", st.FailedTargets)
	}

	stAfterClear, err := app.ClearRoutes()
	if err != nil {
		t.Fatalf("ClearRoutes failed: %v", err)
	}
	if len(stAfterClear.FailedTargets) != 0 || stAfterClear.Routes[domain.TargetClaude].Error != "" {
		t.Errorf("expected ClearRoutes to clear lastFailed, got failed=%+v route=%+v",
			stAfterClear.FailedTargets, stAfterClear.Routes[domain.TargetClaude])
	}
}

func TestApplyAutoBest_PartialFailureDoesNotAbortValidTargets(t *testing.T) {
	hm := newFakeHostsManager()
	app, events, _ := newTestApp(t, hm)

	// Pre-populate latestProbes for gemini (clean) and claude (all unclean),
	// leaving other non-enabled targets absent to verify they are NOT scanned.
	app.latestProbes = []domain.ProbeResult{
		{
			ProviderID:   "zapret",
			ProviderName: "Zapret DNS",
			IP:           "5.129.221.64",
			LatencyMs:    25,
			IsClean:      true,
			Target:       domain.TargetGemini,
		},
		{
			ProviderID:   "zapret",
			ProviderName: "Zapret DNS",
			IP:           "5.129.221.64",
			LatencyMs:    9999,
			IsClean:      false,
			Reason:       "Cloudflare Captcha Challenge (Blocked)",
			Target:       domain.TargetClaude,
		},
	}

	// Disable all providers except zapret? Not needed if we check probeOnDemandCtx:
	// wait — claude has no clean IP in latestProbes and wasn't scanned in this call,
	// so disable providers in test catalog to avoid real network calls during probeOnDemandCtx.
	for _, p := range app.providersMgr.GetAll() {
		_ = app.providersMgr.Toggle(p.ID, false)
	}

	state, err := app.ApplyAutoBest([]domain.ServiceTarget{domain.TargetGemini, domain.TargetClaude})
	if err != nil {
		t.Fatalf("ApplyAutoBest should not fail on partial DNS failure, got: %v", err)
	}

	if hm.applyCalls != 1 {
		t.Fatalf("expected 1 ApplyServiceRoutes call, got %d", hm.applyCalls)
	}
	if !state.IsEnabled || state.PatchedCount != 1 {
		t.Errorf("expected 1 patched service, got enabled=%v patched=%d", state.IsEnabled, state.PatchedCount)
	}
	if !state.Routes[domain.TargetGemini].Enabled || state.Routes[domain.TargetGemini].IP != "5.129.221.64" {
		t.Errorf("expected gemini applied, got %+v", state.Routes[domain.TargetGemini])
	}
	if state.Routes[domain.TargetClaude].Enabled || state.Routes[domain.TargetClaude].Error != "Нет подходящих DNS" {
		t.Errorf("expected claude failed with error, got %+v", state.Routes[domain.TargetClaude])
	}
	if state.FailedTargets[domain.TargetClaude] != "Нет подходящих DNS" {
		t.Errorf("expected FailedTargets[claude], got %+v", state.FailedTargets)
	}
	if len(*events) != 0 {
		t.Errorf("expected no full scan events when targets already in latestProbes, got %d", len(*events))
	}

	// Now make claude succeed and re-apply; failure should clear.
	app.mergeProbeResults([]domain.ProbeResult{{
		ProviderID:   "pereval",
		ProviderName: "Pereval Smart DNS",
		IP:           "144.31.159.147",
		LatencyMs:    30,
		IsClean:      true,
		Target:       domain.TargetClaude,
	}})

	state2, err := app.ApplyAutoBest([]domain.ServiceTarget{domain.TargetGemini, domain.TargetClaude})
	if err != nil {
		t.Fatalf("second ApplyAutoBest failed: %v", err)
	}
	if state2.PatchedCount != 2 || len(state2.FailedTargets) != 0 {
		t.Errorf("expected 2 patched and no failures, got patched=%d failed=%+v", state2.PatchedCount, state2.FailedTargets)
	}
	if state2.Routes[domain.TargetClaude].Error != "" {
		t.Errorf("expected claude error cleared, got %q", state2.Routes[domain.TargetClaude].Error)
	}
}

func TestApplyRoutes_ReturnsErrorOnlyOnHostsWriteFailure(t *testing.T) {
	hm := newFakeHostsManager()
	hm.applyErr = errors.New("permission denied")
	app, _, _ := newTestApp(t, hm)
	app.latestProbes = []domain.ProbeResult{{
		ProviderID:   "zapret",
		ProviderName: "Zapret DNS",
		IP:           "5.129.221.64",
		LatencyMs:    20,
		IsClean:      true,
		Target:       domain.TargetGemini,
	}}

	_, err := app.ApplyAutoBest([]domain.ServiceTarget{domain.TargetGemini})
	if err == nil {
		t.Fatal("expected error when hosts write fails")
	}
}

func TestScanProviders_LiveProgressMergeAndCancel(t *testing.T) {
	hm := newFakeHostsManager()
	app, events, evMu := newTestApp(t, hm)

	// Seed an existing result for (p1, TargetGemini) and (p1, TargetChatGPT)
	app.latestProbes = []domain.ProbeResult{
		{ProviderID: "p1", Target: domain.TargetGemini, IP: "1.1.1.1", IsClean: true, LatencyMs: 10},
		{ProviderID: "p1", Target: domain.TargetChatGPT, IP: "2.2.2.2", IsClean: true, LatencyMs: 15},
	}

	// Merging only (p1, TargetGemini) must preserve (p1, TargetChatGPT).
	app.mergeProbeResults([]domain.ProbeResult{
		{ProviderID: "p1", Target: domain.TargetGemini, IP: "3.3.3.3", IsClean: true, LatencyMs: 5},
	}, probeKey{provID: "p1", target: domain.TargetGemini})

	if len(app.latestProbes) != 2 {
		t.Fatalf("expected 2 merged probes, got %d", len(app.latestProbes))
	}
	for _, r := range app.latestProbes {
		if r.Target == domain.TargetGemini && r.IP != "3.3.3.3" {
			t.Errorf("expected updated gemini IP 3.3.3.3, got %s", r.IP)
		}
		if r.Target == domain.TargetChatGPT && r.IP != "2.2.2.2" {
			t.Errorf("expected preserved chatgpt IP 2.2.2.2, got %s", r.IP)
		}
	}

	// Test live progress + cancellation against a hanging DoH server.
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	for _, p := range app.providersMgr.GetAll() {
		_ = app.providersMgr.Toggle(p.ID, false)
	}
	if err := app.providersMgr.Add(domain.Provider{
		ID:       "hang",
		Name:     "Hanging DNS",
		Kind:     domain.KindDoH,
		Endpoint: srv.URL + "/dns-query",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("add provider: %v", err)
	}

	go func() {
		time.Sleep(100 * time.Millisecond)
		app.CancelProbe()
	}()

	start := time.Now()
	state, err := app.ApplyAutoBest([]domain.ServiceTarget{domain.TargetCursor})
	if err != nil {
		t.Fatalf("cancelled ApplyAutoBest returned error: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("cancelled ApplyAutoBest took too long: %v", time.Since(start))
	}
	if hm.applyCalls != 0 {
		t.Errorf("cancelled ApplyAutoBest must not write hosts, got %d apply calls", hm.applyCalls)
	}
	if state.Message != "Подбор отменён" {
		t.Errorf("expected Message 'Подбор отменён', got %q", state.Message)
	}

	evMu.Lock()
	defer evMu.Unlock()
	var sawStart, sawProgress, sawCancelled, sawDoneCancelled bool
	for _, ev := range *events {
		switch ev.name {
		case "probe:start":
			sawStart = true
		case "probe:progress":
			sawProgress = true
			payload := ev.data[0].(map[string]interface{})
			if payload["total"] != 1 || payload["current_id"] != "hang" || payload["current_name"] != "Hanging DNS" {
				t.Errorf("unexpected progress payload: %+v", payload)
			}
		case "probe:cancelled":
			sawCancelled = true
		case "probe:done":
			payload := ev.data[0].(map[string]interface{})
			if cancelled, _ := payload["cancelled"].(bool); cancelled {
				sawDoneCancelled = true
			}
		}
	}
	if !sawStart || !sawProgress || !sawCancelled || !sawDoneCancelled {
		t.Errorf("missing expected events: start=%v progress=%v cancelled=%v doneCancelled=%v",
			sawStart, sawProgress, sawCancelled, sawDoneCancelled)
	}
}

func TestTestProvidersList_EmitsProgressProviderAndDone(t *testing.T) {
	hm := newFakeHostsManager()
	app, events, evMu := newTestApp(t, hm)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "fail fast", http.StatusInternalServerError)
	}))
	defer srv.Close()

	for _, p := range app.providersMgr.GetAll() {
		_ = app.providersMgr.Toggle(p.ID, false)
	}
	if err := app.providersMgr.Add(domain.Provider{
		ID:       "fastfail",
		Name:     "Fast Fail DNS",
		Kind:     domain.KindDoH,
		Endpoint: srv.URL + "/dns-query",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("add provider: %v", err)
	}

	results := app.TestProvidersList([]domain.ServiceTarget{domain.TargetWindsurf, domain.TargetGrok})
	if len(results) != 2 {
		t.Fatalf("expected 2 results for 2 targets, got %d", len(results))
	}
	for _, r := range results {
		if r.Target != domain.TargetWindsurf && r.Target != domain.TargetGrok {
			t.Errorf("unexpected target scanned: %s", r.Target)
		}
	}

	// Verify TestProviders delegates to TestProvidersList for a single target.
	single := app.TestProviders(domain.TargetCopilot)
	if len(single) != 1 || single[0].Target != domain.TargetCopilot {
		t.Fatalf("expected 1 copilot result, got %+v", single)
	}

	// Verify latestProbes kept all 3 distinct targets for fastfail.
	app.mu.RLock()
	gotTargets := make(map[domain.ServiceTarget]bool)
	for _, r := range app.latestProbes {
		if r.ProviderID == "fastfail" {
			gotTargets[r.Target] = true
		}
	}
	app.mu.RUnlock()
	if !gotTargets[domain.TargetWindsurf] || !gotTargets[domain.TargetGrok] || !gotTargets[domain.TargetCopilot] {
		t.Errorf("expected merged targets windsurf/grok/copilot, got %+v", gotTargets)
	}

	evMu.Lock()
	defer evMu.Unlock()
	var sawProgressZero, sawProgressOne, sawProvider, sawDoneNotCancelled bool
	for _, ev := range *events {
		switch ev.name {
		case "probe:progress":
			payload := ev.data[0].(map[string]interface{})
			if payload["done"] == 0 && payload["total"] == 1 {
				sawProgressZero = true
			}
			if payload["done"] == 1 && payload["total"] == 1 && payload["current_name"] == "Fast Fail DNS" {
				sawProgressOne = true
			}
		case "probe:provider":
			sawProvider = true
		case "probe:done":
			payload := ev.data[0].(map[string]interface{})
			if cancelled, ok := payload["cancelled"].(bool); ok && !cancelled {
				sawDoneNotCancelled = true
			}
		}
	}
	if !sawProgressZero || !sawProgressOne || !sawProvider || !sawDoneNotCancelled {
		t.Errorf("missing expected events: p0=%v p1=%v prov=%v done=%v",
			sawProgressZero, sawProgressOne, sawProvider, sawDoneNotCancelled)
	}
}

func TestApp_SetUpstreamProxy(t *testing.T) {
	app, _, _ := newTestApp(t, newFakeHostsManager())

	st, err := app.SetUpstreamProxy("socks5://user:pass@127.0.0.1:1080")
	if err != nil {
		t.Fatalf("SetUpstreamProxy valid failed: %v", err)
	}
	if st.UpstreamProxy != "socks5://user:pass@127.0.0.1:1080" {
		t.Fatalf("expected UpstreamProxy to be set, got %q", st.UpstreamProxy)
	}

	if _, err := app.SetUpstreamProxy("ftp://127.0.0.1:21"); err == nil {
		t.Fatal("expected error for unsupported scheme")
	}

	// Verify valid value was preserved after failed update, then clear it.
	if got := app.GetStatus().UpstreamProxy; got != "socks5://user:pass@127.0.0.1:1080" {
		t.Fatalf("expected previous UpstreamProxy preserved, got %q", got)
	}

	st, err = app.SetUpstreamProxy("")
	if err != nil {
		t.Fatalf("SetUpstreamProxy clear failed: %v", err)
	}
	if st.UpstreamProxy != "" {
		t.Fatalf("expected empty UpstreamProxy after clear, got %q", st.UpstreamProxy)
	}
}

func TestApp_SettingsPersistence(t *testing.T) {
	settingsFile := filepath.Join(t.TempDir(), "settings.json")
	app1, _, _ := newTestApp(t, newFakeHostsManager())
	app1.settingsPath = settingsFile

	if err := app1.SetGatewayHost("0.0.0.0"); err != nil {
		t.Fatalf("SetGatewayHost error: %v", err)
	}
	if err := app1.SetLocalProxyPort(19191); err != nil {
		t.Fatalf("SetLocalProxyPort error: %v", err)
	}
	if _, err := app1.SetUpstreamProxies([]string{"socks5h://127.0.0.1:1080", "http://127.0.0.1:8080"}); err != nil {
		t.Fatalf("SetUpstreamProxies error: %v", err)
	}
	if err := app1.SetUpstreamStrategy("lha"); err != nil {
		t.Fatalf("SetUpstreamStrategy error: %v", err)
	}

	app2, _, _ := newTestApp(t, newFakeHostsManager())
	app2.settingsPath = settingsFile
	app2.loadSettings()

	if got := app2.GetGatewayHost(); got != "0.0.0.0" {
		t.Fatalf("persisted GatewayHost = %q, want 0.0.0.0", got)
	}
	if got := app2.GetLocalProxyPort(); got != 19191 {
		t.Fatalf("persisted LocalProxyPort = %d, want 19191", got)
	}
	if got := app2.GetUpstreamStrategy(); got != "lha" {
		t.Fatalf("persisted UpstreamStrategy = %q, want lha", got)
	}
	proxies := app2.GetUpstreamProxies()
	if len(proxies) != 2 || proxies[0] != "socks5h://127.0.0.1:1080" || proxies[1] != "http://127.0.0.1:8080" {
		t.Fatalf("persisted UpstreamProxies = %v", proxies)
	}
}

func TestApp_CheckCurrentStatus_HostsAndSystem(t *testing.T) {
	hm := newFakeHostsManager()
	hm.routes[domain.TargetGemini] = domain.ServiceRoute{
		Target:       domain.TargetGemini,
		Enabled:      true,
		IP:           "127.0.0.1",
		ProviderID:   "p1",
		ProviderName: "TestDNS",
	}
	app, _, _ := newTestApp(t, hm)
	app.prober.DialAddr = func(ctx context.Context, addr string) (net.Conn, error) {
		return nil, context.DeadlineExceeded
	}

	results := app.CheckCurrentStatus([]domain.ServiceTarget{domain.TargetGemini, domain.TargetClaude})
	if len(results) != 2 {
		t.Fatalf("len(results) = %d, want 2", len(results))
	}
	if results[0].Target != domain.TargetGemini || results[0].ProviderID != "p1" || results[0].ProviderName != "TestDNS" {
		t.Fatalf("unexpected gemini result: %+v", results[0])
	}
	if results[1].Target != domain.TargetClaude || results[1].ProviderID != "system" {
		t.Fatalf("unexpected claude result: %+v", results[1])
	}
}
