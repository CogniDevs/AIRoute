package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"airoute/internal/apps"
	"airoute/internal/autostart"
	"airoute/internal/config"
	"airoute/internal/diagnostics"
	"airoute/internal/domain"
	"airoute/internal/hosts"
	"airoute/internal/probe"
	"airoute/internal/providers"
	"airoute/internal/proxy"
	"airoute/internal/tray"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type hostsManager interface {
	GetHostsPath() string
	GetActiveRoutes() (bool, map[domain.ServiceTarget]domain.ServiceRoute, int, int)
	ApplyServiceRoutes(routes map[domain.ServiceTarget]domain.ServiceRoute) error
	ClearRoute() error
}

// App struct manages core backend services and bridges with Wails frontend.
type App struct {
	ctxMu        sync.RWMutex
	ctx          context.Context
	pendingShow  bool
	providersMgr *providers.Manager
	hostsMgr     hostsManager
	prober       *probe.Prober
	proxyServer  *proxy.Server

	mu             sync.RWMutex
	latestProbes   []domain.ProbeResult
	lastFailed     map[domain.ServiceTarget]string
	gatewayHost    string
	localProxyPort int
	settingsPath   string

	probeMu     sync.Mutex
	probeCancel context.CancelFunc
	probeSeq    uint64

	trayMgr  *tray.Manager
	quitMu   sync.Mutex
	quitting bool

	emitFn func(eventName string, optionalData ...interface{})
}

// NewApp creates a new App application struct.
func NewApp() *App {
	app := &App{
		providersMgr:   providers.NewManager(),
		hostsMgr:       hosts.NewManager(),
		prober:         probe.NewProber(3 * time.Second),
		proxyServer:    proxy.NewServer(),
		gatewayHost:    config.DefaultGatewayHost,
		localProxyPort: config.DefaultLocalProxyPort,
		settingsPath:   config.DefaultPath(),
	}
	app.loadSettings()
	return app
}

func (a *App) loadSettings() {
	if strings.TrimSpace(a.settingsPath) == "" {
		return
	}
	s, err := config.Load(a.settingsPath)
	if err != nil {
		return
	}
	a.mu.Lock()
	a.gatewayHost = s.GatewayHost
	a.localProxyPort = s.LocalProxyPort
	a.mu.Unlock()

	if len(s.UpstreamProxies) > 0 {
		if err := a.proxyServer.SetUpstreamProxies(s.UpstreamProxies); err == nil {
			a.proxyServer.SetStrictProxyOnly(a.proxyServer.GetUpstreamProxy() != "")
		}
	}
	if s.UpstreamStrategy != "" {
		_ = a.proxyServer.SetUpstreamStrategy(s.UpstreamStrategy)
	}
}

func (a *App) saveSettings() {
	if strings.TrimSpace(a.settingsPath) == "" {
		return
	}
	a.mu.RLock()
	s := config.Settings{
		GatewayHost:      a.gatewayHost,
		LocalProxyPort:   a.localProxyPort,
		UpstreamProxies:  a.proxyServer.GetUpstreamProxies(),
		UpstreamStrategy: a.proxyServer.GetUpstreamStrategy(),
	}
	a.mu.RUnlock()
	_ = config.Save(a.settingsPath, s)
}

func (a *App) getCtx() context.Context {
	a.ctxMu.RLock()
	defer a.ctxMu.RUnlock()
	return a.ctx
}

// ShowWindow restores, shows, and brings the application window to the front.
func (a *App) ShowWindow() {
	a.ctxMu.Lock()
	ctx := a.ctx
	if ctx == nil {
		a.pendingShow = true
		a.ctxMu.Unlock()
		return
	}
	a.ctxMu.Unlock()

	wailsruntime.WindowUnminimise(ctx)
	wailsruntime.WindowShow(ctx)
	wailsruntime.WindowSetAlwaysOnTop(ctx, true)
	wailsruntime.WindowSetAlwaysOnTop(ctx, false)
}

func (a *App) initTray(icoBytes, pngBytes []byte) bool {
	a.trayMgr = tray.New(tray.Callbacks{
		OnShowWindow: a.ShowWindow,
		OnToggleProxy: func() {
			running := a.proxyServer.IsRunning()
			state, _ := a.ToggleProxy(!running, 0)
			a.emitEvent("proxy:status", state)
		},
		OnQuit: func() {
			a.quitMu.Lock()
			a.quitting = true
			a.quitMu.Unlock()
			if a.trayMgr != nil {
				a.trayMgr.Stop()
			}
			if ctx := a.getCtx(); ctx != nil {
				wailsruntime.Quit(ctx)
			}
		},
	}, icoBytes, pngBytes)
	return a.trayMgr.Start()
}

func (a *App) trayAvailable() bool {
	return a.trayMgr != nil && a.trayMgr.IsAvailable()
}

func (a *App) syncTrayProxyStatus() {
	if a.trayMgr != nil {
		a.trayMgr.UpdateProxyStatus(a.proxyServer.IsRunning(), a.proxyServer.GetAddr())
	}
}

// startup is called when the app starts.
func (a *App) startup(ctx context.Context) {
	a.ctxMu.Lock()
	a.ctx = ctx
	show := a.pendingShow
	a.pendingShow = false
	a.ctxMu.Unlock()
	a.providersMgr.StartAutoRefresh(ctx, providers.DefaultRefreshInterval)
	diagnostics.StartNetworkWatcher(ctx, func() {
		a.emitEvent("diagnostics:changed", a.CheckConflicts())
	})
	if !a.proxyServer.IsRunning() {
		apps.CleanupStaleProxies(a.appsEnv(), []string{"127.0.0.1:18080", "127.0.0.1:2080"})
	}
	a.syncTrayProxyStatus()
	if show {
		go a.ShowWindow()
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	a.quitMu.Lock()
	quitting := a.quitting
	a.quitMu.Unlock()

	if quitting || !a.trayAvailable() {
		return false
	}
	wailsruntime.WindowHide(ctx)
	return true
}

func (a *App) shutdown(ctx context.Context) {
	if a.trayMgr != nil {
		a.trayMgr.Stop()
	}
	a.disableAllAppProxies()
	_ = a.proxyServer.Stop()
}

func (a *App) disableAllAppProxies() {
	env := a.appsEnv()
	for _, appStatus := range apps.Discover(env) {
		if appStatus.Installed && appStatus.ProxyEnabled {
			_ = apps.ConfigureProxy(env, appStatus.ID, false)
		}
	}
	if apps.IsSystemPACActive(env, "") {
		_ = apps.ConfigureSystemPAC(env, "", false)
	}
	if apps.IsTerminalProxyActive(env) {
		_ = apps.ConfigureTerminalProxy(env, "", false)
	}
	a.proxyServer.SetAIOnlyMode(false)
}

func (a *App) emitEvent(eventName string, optionalData ...interface{}) {
	if a.emitFn != nil {
		a.emitFn(eventName, optionalData...)
		return
	}
	if ctx := a.getCtx(); ctx != nil {
		wailsruntime.EventsEmit(ctx, eventName, optionalData...)
	}
}

// GetStatus returns the current route state, parsing hosts and proxy status.
func (a *App) GetStatus() domain.RouteState {
	isActive, routes, patchedCount, totalCount := a.hostsMgr.GetActiveRoutes()
	if routes == nil {
		routes = make(map[domain.ServiceTarget]domain.ServiceRoute)
	}

	// Populate ProviderID from ProviderName when hosts entry omitted ID (legacy/auto).
	var providerIDByName map[string]string
	for t, r := range routes {
		if (r.ProviderID == "" || r.ProviderID == "auto") && r.ProviderName != "" {
			if providerIDByName == nil {
				allProviders := a.providersMgr.GetAll()
				providerIDByName = make(map[string]string, len(allProviders))
				for _, p := range allProviders {
					key := strings.ToLower(strings.TrimSpace(p.Name))
					if key != "" {
						providerIDByName[key] = p.ID
					}
				}
			}
			if id, ok := providerIDByName[strings.ToLower(strings.TrimSpace(r.ProviderName))]; ok {
				r.ProviderID = id
				routes[t] = r
			}
		}
	}

	a.mu.RLock()
	var failedTargets map[domain.ServiceTarget]string
	if len(a.lastFailed) > 0 {
		failedTargets = make(map[domain.ServiceTarget]string, len(a.lastFailed))
		for t, msg := range a.lastFailed {
			if msg == "" {
				continue
			}
			failedTargets[t] = msg
			if r, ok := routes[t]; !ok {
				routes[t] = domain.ServiceRoute{
					Target:  t,
					Enabled: false,
					Error:   msg,
				}
			} else if !r.Enabled {
				r.Error = msg
				routes[t] = r
			}
		}
	}
	a.mu.RUnlock()

	proxyRunning := a.proxyServer.IsRunning()
	proxyAddr := a.proxyServer.GetAddr()

	mode := domain.ModeHosts
	if proxyRunning && !isActive {
		mode = domain.ModeProxy
	}

	state := domain.RouteState{
		IsEnabled:     isActive || proxyRunning,
		ActiveMode:    mode,
		LastUpdated:   time.Now(),
		Routes:        routes,
		PatchedCount:  patchedCount,
		TotalCount:    totalCount,
		HostsPath:     a.hostsMgr.GetHostsPath(),
		ProxyRunning:  proxyRunning,
		ProxyAddr:     proxyAddr,
		UpstreamProxy: a.proxyServer.GetUpstreamProxy(),
		FailedTargets: failedTargets,
	}

	if isActive {
		state.Message = fmt.Sprintf("Hosts пропатчен: активно %d из %d сервисов", patchedCount, totalCount)
	} else if proxyRunning {
		state.Message = fmt.Sprintf("Локальный прокси активен (%s)", proxyAddr)
	} else {
		state.Message = "Маршрутизация выключена (дефолтный DNS системы)"
	}

	return state
}

// GetHostsPath returns the detected system hosts file path.
func (a *App) GetHostsPath() string {
	return a.hostsMgr.GetHostsPath()
}

func (a *App) startProbeCtx() (context.Context, func()) {
	a.probeMu.Lock()
	if a.probeCancel != nil {
		a.probeCancel()
	}
	baseCtx := a.getCtx()
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(baseCtx)
	a.probeSeq++
	seq := a.probeSeq
	a.probeCancel = cancel
	a.probeMu.Unlock()

	cleanup := func() {
		cancel()
		a.probeMu.Lock()
		if a.probeSeq == seq {
			a.probeCancel = nil
		}
		a.probeMu.Unlock()
	}
	return ctx, cleanup
}

// CancelProbe cancels an active provider scan or auto-route probe.
func (a *App) CancelProbe() {
	a.probeMu.Lock()
	cancel := a.probeCancel
	a.probeCancel = nil
	a.probeMu.Unlock()

	if cancel != nil {
		cancel()
	}
	a.emitEvent("probe:cancelled")
}

func normalizeTargets(targets []domain.ServiceTarget) []domain.ServiceTarget {
	if len(targets) == 0 {
		return append([]domain.ServiceTarget(nil), domain.AllServiceTargets...)
	}
	seen := make(map[domain.ServiceTarget]bool, len(targets))
	out := make([]domain.ServiceTarget, 0, len(targets))
	for _, t := range targets {
		if t == "" {
			continue
		}
		if t == domain.TargetAll {
			for _, concrete := range domain.AllServiceTargets {
				if !seen[concrete] {
					seen[concrete] = true
					out = append(out, concrete)
				}
			}
			continue
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return append([]domain.ServiceTarget(nil), domain.AllServiceTargets...)
	}
	return out
}

// TestProvidersList streams benchmarks across all enabled providers for the given targets.
func (a *App) TestProvidersList(targets []domain.ServiceTarget) []domain.ProbeResult {
	normTargets := normalizeTargets(targets)
	ctx, cleanup := a.startProbeCtx()
	defer cleanup()
	return a.scanProviders(ctx, a.providersMgr.GetAll(), normTargets)
}

// TestProviders streams benchmarks across all providers and AI targets.
func (a *App) TestProviders(target domain.ServiceTarget) []domain.ProbeResult {
	var targets []domain.ServiceTarget
	if target != "" && target != domain.TargetAll {
		targets = []domain.ServiceTarget{target}
	}
	return a.TestProvidersList(targets)
}

type probeKey struct {
	provID string
	target domain.ServiceTarget
}

func (a *App) mergeProbeResults(results []domain.ProbeResult, keys ...probeKey) {
	if len(results) == 0 && len(keys) == 0 {
		return
	}
	replaced := make(map[probeKey]bool, len(results)+len(keys))
	for _, k := range keys {
		replaced[k] = true
	}
	for _, r := range results {
		replaced[probeKey{provID: r.ProviderID, target: r.Target}] = true
	}

	a.mu.Lock()
	filtered := make([]domain.ProbeResult, 0, len(a.latestProbes)+len(results))
	for _, existing := range a.latestProbes {
		if !replaced[probeKey{provID: existing.ProviderID, target: existing.Target}] {
			filtered = append(filtered, existing)
		}
	}
	a.latestProbes = append(filtered, results...)
	a.mu.Unlock()
}

func (a *App) scanProviders(ctx context.Context, providersList []domain.Provider, targets []domain.ServiceTarget) []domain.ProbeResult {
	provIDs := make([]string, 0, len(providersList))
	provNames := make(map[string]string, len(providersList))
	for _, p := range providersList {
		if p.Enabled {
			provIDs = append(provIDs, p.ID)
			provNames[p.ID] = p.Name
		}
	}
	total := len(provIDs)

	a.emitEvent("probe:start", provIDs)

	var progressMu sync.Mutex
	done := 0

	onStart := func(provID, provName string) {
		progressMu.Lock()
		currentDone := done
		progressMu.Unlock()

		a.emitEvent("probe:progress", map[string]interface{}{
			"done":         currentDone,
			"total":        total,
			"current_id":   provID,
			"current_name": provName,
		})
	}

	onDone := func(provID string, results []domain.ProbeResult) {
		keys := make([]probeKey, 0, len(targets))
		for _, t := range targets {
			keys = append(keys, probeKey{provID: provID, target: t})
		}
		a.mergeProbeResults(results, keys...)

		progressMu.Lock()
		done++
		currentDone := done
		progressMu.Unlock()

		a.emitEvent("probe:provider", map[string]interface{}{
			"provider_id": provID,
			"results":     results,
		})
		a.emitEvent("probe:progress", map[string]interface{}{
			"done":         currentDone,
			"total":        total,
			"current_id":   provID,
			"current_name": provNames[provID],
		})
	}

	results := a.prober.ProbeAllProvidersStreamCtx(ctx, providersList, targets, onStart, onDone)
	if results == nil {
		results = []domain.ProbeResult{}
	}

	a.emitEvent("probe:done", map[string]interface{}{
		"results":   results,
		"cancelled": ctx.Err() != nil,
	})

	return results
}

// ApplyAutoBest automatically resolves the lowest latency clean IP for each enabled target and patches hosts.
func (a *App) ApplyAutoBest(enabledTargets []domain.ServiceTarget) (domain.RouteState, error) {
	if len(enabledTargets) == 0 {
		enabledTargets = domain.AllServiceTargets
	}

	a.mu.RLock()
	presentTargets := make(map[domain.ServiceTarget]bool)
	for _, r := range a.latestProbes {
		presentTargets[r.Target] = true
	}
	a.mu.RUnlock()

	var missingTargets []domain.ServiceTarget
	for _, target := range enabledTargets {
		if target == domain.TargetAll {
			for _, concrete := range domain.AllServiceTargets {
				if !presentTargets[concrete] {
					missingTargets = append(missingTargets, concrete)
				}
			}
			continue
		}
		if target != "" && !presentTargets[target] {
			missingTargets = append(missingTargets, target)
		}
	}

	if len(missingTargets) > 0 {
		ctx, cleanup := a.startProbeCtx()
		_ = a.scanProviders(ctx, a.providersMgr.GetAll(), missingTargets)
		cancelled := ctx.Err() != nil
		cleanup()
		if cancelled {
			state := a.GetStatus()
			state.Message = "Подбор отменён"
			return state, nil
		}
	}

	selections := make(map[domain.ServiceTarget]string)
	for _, t := range enabledTargets {
		selections[t] = "auto"
	}

	return a.ApplyRoutes(selections, enabledTargets)
}

// ApplyRoutes applies selected gateways per target to hosts and local proxy.
func (a *App) ApplyRoutes(selections map[domain.ServiceTarget]string, enabledTargets []domain.ServiceTarget) (domain.RouteState, error) {
	enabledMap := make(map[domain.ServiceTarget]bool, len(enabledTargets))
	for _, t := range enabledTargets {
		if t == domain.TargetAll {
			for _, concrete := range domain.AllServiceTargets {
				enabledMap[concrete] = true
			}
			continue
		}
		if t != "" {
			enabledMap[t] = true
		}
	}

	ctx, cleanup := a.startProbeCtx()
	defer cleanup()

	routes := make(map[domain.ServiceTarget]domain.ServiceRoute, len(domain.AllServiceTargets))
	failedTargets := make(map[domain.ServiceTarget]string)

	for _, target := range domain.AllServiceTargets {
		if !enabledMap[target] {
			routes[target] = domain.ServiceRoute{
				Target:  target,
				Enabled: false,
			}
			continue
		}

		provID := selections[target]
		if provID == "" {
			provID = "auto"
		}

		bestIP, provName, resolvedProvID, lat := a.findBestGateway(target, provID)
		// Only probe on demand when the user explicitly chose a concrete provider
		// that hasn't been probed yet; "auto" must never trigger a full scan on Apply.
		if bestIP == "" && provID != "auto" {
			bestIP, provName, resolvedProvID, lat = a.probeOnDemandCtx(ctx, target, provID)
			if ctx.Err() != nil {
				state := a.GetStatus()
				state.Message = "Применение отменено"
				return state, nil
			}
		}

		if bestIP == "" {
			failedTargets[target] = "Нет подходящих DNS"
			routes[target] = domain.ServiceRoute{
				Target:  target,
				Enabled: false,
				Error:   "Нет подходящих DNS",
			}
			continue
		}

		routes[target] = domain.ServiceRoute{
			Target:       target,
			Enabled:      true,
			ProviderID:   resolvedProvID,
			ProviderName: provName,
			IP:           bestIP,
			LatencyMs:    lat,
		}
	}

	// Apply to system hosts file
	if err := a.hostsMgr.ApplyServiceRoutes(routes); err != nil {
		return a.GetStatus(), fmt.Errorf("ошибка записи в hosts: %w", err)
	}

	a.mu.Lock()
	if len(failedTargets) > 0 {
		a.lastFailed = failedTargets
	} else {
		a.lastFailed = nil
	}
	a.mu.Unlock()

	// If local proxy is running, synchronize its routes
	if a.proxyServer.IsRunning() {
		a.proxyServer.UpdateRoutes(routes)
	}

	return a.GetStatus(), nil
}

// ClearRoutes removes the AIRoute section from the hosts file.
func (a *App) ClearRoutes() (domain.RouteState, error) {
	if err := a.hostsMgr.ClearRoute(); err != nil {
		return a.GetStatus(), fmt.Errorf("ошибка очистки hosts: %w", err)
	}
	a.mu.Lock()
	a.lastFailed = nil
	a.mu.Unlock()
	return a.GetStatus(), nil
}

// VerifyActive performs a quick concurrent probe of only currently routed active IPs and updates routes.
func (a *App) VerifyActive() domain.RouteState {
	isActive, routes, _, _ := a.hostsMgr.GetActiveRoutes()
	if !isActive {
		return a.GetStatus()
	}

	results := a.prober.VerifyActiveRoutes(routes)

	a.mu.Lock()
	for _, r := range results {
		found := false
		for i, p := range a.latestProbes {
			if p.Target == r.Target && p.ProviderID == r.ProviderID && p.IP == r.IP {
				a.latestProbes[i] = r
				found = true
				break
			}
		}
		if !found {
			a.latestProbes = append(a.latestProbes, r)
		}

		if route, exists := routes[r.Target]; exists {
			route.LatencyMs = r.LatencyMs
			routes[r.Target] = route
		}
	}
	a.mu.Unlock()

	// Persist fresh latencies in hosts metadata comments
	_ = a.hostsMgr.ApplyServiceRoutes(routes)

	if ctx := a.getCtx(); ctx != nil {
		wailsruntime.EventsEmit(ctx, "probe:done", map[string]interface{}{
			"results": results,
		})
	}

	return a.GetStatus()
}

// Diagnostic status values returned in RouteDiagnostic.Status.
const (
	DiagStatusOK       = "ok"
	DiagStatusWarning  = "warning"
	DiagStatusError    = "error"
	DiagStatusDisabled = "disabled"
)

// RouteDiagnostic is a post-apply connectivity report for a single AI target:
// it checks that the OS resolver really honours the patched hosts entry and that
// the routed gateway completes a verified TLS handshake for the target domain.
type RouteDiagnostic struct {
	Target       domain.ServiceTarget `json:"target"`
	Domain       string               `json:"domain"`
	ExpectedIP   string               `json:"expected_ip"`
	ResolvedIPs  []string             `json:"resolved_ips"`
	MatchesHosts bool                 `json:"matches_hosts"`
	HasIPv6      bool                 `json:"has_ipv6"`
	TLSOK        bool                 `json:"tls_ok"`
	LatencyMs    int64                `json:"latency_ms"`
	Status       string               `json:"status"`
	Hint         string               `json:"hint"`
}

// DiagnoseRoutes verifies every concrete AI target after hosts have been applied:
// OS resolver result vs. patched hosts IP, IPv6 leakage and TLS reachability on 443.
func (a *App) DiagnoseRoutes() []RouteDiagnostic {
	_, routes, _, _ := a.hostsMgr.GetActiveRoutes()

	targets := domain.AllServiceTargets
	results := make([]RouteDiagnostic, len(targets))
	var wg sync.WaitGroup

	for i, t := range targets {
		route := routes[t]
		diag := RouteDiagnostic{
			Target:      t,
			Domain:      diagnosticDomain(t),
			ExpectedIP:  strings.TrimSpace(route.IP),
			ResolvedIPs: []string{},
		}
		if !route.Enabled || diag.ExpectedIP == "" {
			diag.Status = DiagStatusDisabled
			diag.Hint = "Маршрут для сервиса не активен в hosts"
			results[i] = diag
			continue
		}

		wg.Add(1)
		go func(idx int, d RouteDiagnostic) {
			defer wg.Done()
			results[idx] = runRouteDiagnostic(d, a.prober.Timeout)
		}(i, diag)
	}

	wg.Wait()

	if ctx := a.getCtx(); ctx != nil {
		wailsruntime.EventsEmit(ctx, "diagnostics:done", results)
	}
	return results
}

// diagnosticDomain picks the representative probe domain for a target, making sure
// it is one of the domains actually written to hosts for that target.
func diagnosticDomain(t domain.ServiceTarget) string {
	rep := probe.RepresentativeDomain(t)
	list := domain.TargetDomains[t]
	for _, d := range list {
		if d == rep {
			return rep
		}
	}
	if len(list) > 0 {
		return list[0]
	}
	return rep
}

func runRouteDiagnostic(d RouteDiagnostic, timeout time.Duration) RouteDiagnostic {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}

	// 1. OS resolver (honours hosts file and the system DNS client cache).
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, d.Domain)
	cancel()
	if err != nil {
		d.Status = DiagStatusError
		d.Hint = fmt.Sprintf("Системный резолвер не смог разрешить %s (%v). Проверьте hosts и службу DNS-клиента", d.Domain, err)
		return d
	}

	var ipv4s []string
	for _, ad := range addrs {
		ipStr := ad.IP.String()
		d.ResolvedIPs = append(d.ResolvedIPs, ipStr)
		if ad.IP.To4() != nil {
			ipv4s = append(ipv4s, ipStr)
			if ipStr == d.ExpectedIP {
				d.MatchesHosts = true
			}
		} else {
			d.HasIPv6 = true
		}
	}

	// 2. TLS reachability against the address the OS actually hands to applications.
	dialIP := ""
	switch {
	case d.MatchesHosts:
		dialIP = d.ExpectedIP
	case len(ipv4s) > 0:
		dialIP = ipv4s[0]
	case len(d.ResolvedIPs) > 0:
		dialIP = d.ResolvedIPs[0]
	}

	var tlsErr error
	if dialIP != "" {
		d.LatencyMs, tlsErr = verifyTLS(dialIP, d.Domain, timeout)
		d.TLSOK = tlsErr == nil
	} else {
		tlsErr = fmt.Errorf("нет адресов для подключения")
	}

	// 3. Verdict.
	switch {
	case !d.MatchesHosts && len(ipv4s) == 0:
		d.Status = DiagStatusError
		d.Hint = fmt.Sprintf("Резолвер вернул только IPv6 (%s), запись hosts %s не применяется. Отключите IPv6 на сетевом адаптере или проверьте VPN/DNS-фильтр",
			strings.Join(d.ResolvedIPs, ", "), d.ExpectedIP)
	case !d.MatchesHosts:
		d.Status = DiagStatusWarning
		if !d.TLSOK {
			d.Status = DiagStatusError
		}
		d.Hint = fmt.Sprintf("Резолвер вернул %s вместо %s из hosts: конфликт DNS. Выполните ipconfig /flushdns, проверьте VPN, антивирус или DNS-фильтр, перехватывающий запросы",
			strings.Join(ipv4s, ", "), d.ExpectedIP)
	case !d.TLSOK:
		d.Status = DiagStatusError
		d.Hint = fmt.Sprintf("hosts применён, но шлюз %s не прошёл TLS-проверку для %s (%v). Выберите другой шлюз или повторите сканирование",
			d.ExpectedIP, d.Domain, tlsErr)
	case d.HasIPv6:
		d.Status = DiagStatusWarning
		d.Hint = "hosts применён и TLS в порядке, но резолвер также отдаёт IPv6: приложения с приоритетом IPv6 могут обходить маршрут. Рекомендуется отключить IPv6 на адаптере"
	default:
		d.Status = DiagStatusOK
		d.Hint = "Маршрут работает. Если браузер всё равно не открывает сервис, отключите в нём Secure DNS (DoH) и очистите кэш DNS браузера"
	}

	return d
}

// verifyTLS dials ip:443 and completes a certificate-verified TLS handshake for
// serverName, returning the TCP+TLS setup time.
func verifyTLS(ip, serverName string, timeout time.Duration) (int64, error) {
	start := time.Now()
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(ip, "443"), &tls.Config{
		ServerName: serverName,
		MinVersion: tls.VersionTLS12,
	})
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return latency, err
	}
	_ = conn.Close()
	return latency, nil
}

// UpdateProvider adds or updates a provider (custom or overridden built-in).
func (a *App) UpdateProvider(p domain.Provider) error {
	return a.providersMgr.Update(p)
}

// ToggleProvider enables or disables a provider.
func (a *App) ToggleProvider(id string, enabled bool) error {
	return a.providersMgr.Toggle(id, enabled)
}

// ResetDefaultProviders resets all providers back to factory defaults.
func (a *App) ResetDefaultProviders() error {
	return a.providersMgr.Reset()
}

// SyncCatalog pulls latest online smart DNS servers and updates the local registry.
func (a *App) SyncCatalog() (int, error) {
	return a.providersMgr.SyncOnlineCatalog()
}

// SetUpstreamProxy configures the optional external upstream proxy URL (HTTP/HTTPS or SOCKS5).
func (a *App) SetUpstreamProxy(proxyURL string) (domain.RouteState, error) {
	if err := a.proxyServer.SetUpstreamProxy(proxyURL); err != nil {
		return a.GetStatus(), fmt.Errorf("некорректный URL внешнего прокси: %w", err)
	}
	a.proxyServer.SetStrictProxyOnly(a.proxyServer.GetUpstreamProxy() != "")
	a.saveSettings()
	return a.GetStatus(), nil
}

// SetUpstreamProxies configures an ordered fallback list of external upstream proxies.
func (a *App) SetUpstreamProxies(proxyURLs []string) (domain.RouteState, error) {
	if err := a.proxyServer.SetUpstreamProxies(proxyURLs); err != nil {
		return a.GetStatus(), fmt.Errorf("некорректный список внешних прокси: %w", err)
	}
	a.proxyServer.SetStrictProxyOnly(a.proxyServer.GetUpstreamProxy() != "")
	a.saveSettings()
	return a.GetStatus(), nil
}

// SetUpstreamStrategy updates the upstream pool selection strategy ("ha", "lha", "dh").
func (a *App) SetUpstreamStrategy(strategy string) error {
	if err := a.proxyServer.SetUpstreamStrategy(strategy); err != nil {
		return err
	}
	a.saveSettings()
	return nil
}

// GetUpstreamStrategy returns the active upstream pool selection strategy.
func (a *App) GetUpstreamStrategy() string {
	return a.proxyServer.GetUpstreamStrategy()
}

// GetProxyEvents returns up to limit recent proxy routing and failover events.
func (a *App) GetProxyEvents(limit int) []proxy.ProxyEvent {
	return a.proxyServer.GetEvents(limit)
}

// GetActiveTunnels returns currently open proxy CONNECT tunnels.
func (a *App) GetActiveTunnels() []proxy.ActiveTunnelInfo {
	return a.proxyServer.GetActiveTunnels()
}

// GetUpstreamProxies returns all configured upstream proxy URLs in the pool.
func (a *App) GetUpstreamProxies() []string {
	return a.proxyServer.GetUpstreamProxies()
}

type exportedConfig struct {
	Version          int               `json:"version"`
	UpstreamProxies  []string          `json:"upstream_proxies"`
	UpstreamStrategy string            `json:"upstream_strategy"`
	CustomProviders  []domain.Provider `json:"custom_providers"`
}

// ExportConfigJSON exports user upstream proxies, pool strategy, and custom DNS providers as JSON.
func (a *App) ExportConfigJSON() (string, error) {
	var custom []domain.Provider
	for _, p := range a.providersMgr.GetAll() {
		if p.IsCustom {
			custom = append(custom, p)
		}
	}
	cfg := exportedConfig{
		Version:          1,
		UpstreamProxies:  a.proxyServer.GetUpstreamProxies(),
		UpstreamStrategy: a.proxyServer.GetUpstreamStrategy(),
		CustomProviders:  custom,
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ImportConfigJSON imports upstream proxies, pool strategy, and custom DNS providers from JSON.
func (a *App) ImportConfigJSON(raw string) (domain.RouteState, error) {
	var cfg exportedConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return a.GetStatus(), fmt.Errorf("некорректный JSON конфигурации: %w", err)
	}
	if len(cfg.UpstreamProxies) > 0 {
		if err := a.proxyServer.SetUpstreamProxies(cfg.UpstreamProxies); err != nil {
			return a.GetStatus(), fmt.Errorf("некорректный список прокси: %w", err)
		}
		a.proxyServer.SetStrictProxyOnly(a.proxyServer.GetUpstreamProxy() != "")
	}
	if strings.TrimSpace(cfg.UpstreamStrategy) != "" {
		if err := a.proxyServer.SetUpstreamStrategy(cfg.UpstreamStrategy); err != nil {
			return a.GetStatus(), err
		}
	}
	for _, p := range cfg.CustomProviders {
		p.IsCustom = true
		if err := a.providersMgr.Add(p); err != nil {
			// Ignore duplicate or update existing custom provider cleanly.
			_ = a.providersMgr.Update(p)
		}
	}
	a.saveSettings()
	return a.GetStatus(), nil
}

// NormalizeProxyURL normalizes shorthand proxy strings (e.g. ip:port:user:pass) into a full proxy URL.
func (a *App) NormalizeProxyURL(raw, defaultScheme string) (string, error) {
	return proxy.NormalizeUpstreamProxyInput(raw, defaultScheme)
}

// TestUpstreamProxy validates a user-supplied HTTP/HTTPS/SOCKS5 proxy against the requested AI targets.
func (a *App) TestUpstreamProxy(proxyURL string, targets []domain.ServiceTarget) ([]domain.ProbeResult, error) {
	normalized, err := proxy.NormalizeUpstreamProxyInput(proxyURL, "socks5h")
	if err != nil {
		return nil, fmt.Errorf("некорректный URL прокси: %w", err)
	}
	if normalized == "" {
		return nil, fmt.Errorf("укажите адрес прокси для проверки")
	}

	proxyLabel := normalized
	if u, err := proxy.ValidateUpstreamProxyURL(normalized); err == nil && u != nil {
		proxyLabel = u.Redacted()
	}

	ctx, cleanup := a.startProbeCtx()
	defer cleanup()

	results := a.prober.ProbeProxyTargetsCtx(
		ctx,
		func(dctx context.Context, addr string) (net.Conn, error) {
			return proxy.DialViaUpstream(dctx, normalized, addr)
		},
		proxyLabel,
		targets,
	)

	// Subtract repeated SOCKS5 greeting+auth RTTs (2 * tcpMs) so per-service latency
	// reflects a single proxy hop + target connect rather than multi-step handshake overhead.
	if strings.HasPrefix(strings.ToLower(normalized), "socks5") {
		if tcpMs, err := proxy.MeasureUpstreamTCP(ctx, normalized); err == nil && tcpMs > 0 {
			for i := range results {
				if results[i].IsClean && results[i].LatencyMs > tcpMs {
					adj := results[i].LatencyMs - 2*tcpMs
					if adj < tcpMs {
						adj = tcpMs
					}
					results[i].LatencyMs = adj
				}
			}
		}
	}
	return results, nil
}

// SetGatewayHost configures the bind host for the local proxy gateway (defaults to 127.0.0.1).
func (a *App) SetGatewayHost(host string) error {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		trimmed = "127.0.0.1"
	}
	if net.ParseIP(trimmed) == nil && strings.ContainsAny(trimmed, " :/\t\r\n") {
		return fmt.Errorf("некорректный адрес шлюза: %q", host)
	}
	a.mu.Lock()
	a.gatewayHost = trimmed
	a.mu.Unlock()
	a.saveSettings()
	return nil
}

// GetGatewayHost returns the configured bind host for the local proxy gateway.
func (a *App) GetGatewayHost() string {
	a.mu.RLock()
	h := a.gatewayHost
	a.mu.RUnlock()
	if strings.TrimSpace(h) == "" {
		return "127.0.0.1"
	}
	return h
}

// GetLocalProxyPort returns the configured port for the local proxy gateway.
func (a *App) GetLocalProxyPort() int {
	a.mu.RLock()
	p := a.localProxyPort
	a.mu.RUnlock()
	if p < 1 || p > 65535 {
		return config.DefaultLocalProxyPort
	}
	return p
}

// SetLocalProxyPort configures and persists the local proxy gateway port.
func (a *App) SetLocalProxyPort(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("некорректный порт: %d", port)
	}
	a.mu.Lock()
	a.localProxyPort = port
	a.mu.Unlock()
	a.saveSettings()
	return nil
}

// CheckCurrentStatus probes all requested AI targets using the currently active
// routing path: local proxy shield if running, otherwise active hosts route IPs,
// otherwise direct system DNS / active OS VPN.
func (a *App) CheckCurrentStatus(targets []domain.ServiceTarget) []domain.ProbeResult {
	if len(targets) == 0 {
		targets = domain.AllServiceTargets
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	if a.proxyServer.IsRunning() {
		addr := a.proxyServer.GetAddr()
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			host = a.GetGatewayHost()
			port = fmt.Sprintf("%d", a.GetLocalProxyPort())
		}
		if host == "0.0.0.0" {
			host = "127.0.0.1"
		} else if host == "::" {
			host = "::1"
		}
		localProxyURL := "http://" + net.JoinHostPort(host, port)
		return a.prober.ProbeProxyTargetsCtx(
			ctx,
			func(dctx context.Context, targetAddr string) (net.Conn, error) {
				return proxy.DialViaUpstream(dctx, localProxyURL, targetAddr)
			},
			localProxyURL,
			targets,
		)
	}

	_, routes, _, _ := a.hostsMgr.GetActiveRoutes()
	results := make([]domain.ProbeResult, len(targets))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, target domain.ServiceTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = domain.ProbeResult{
					Target:    target,
					Reason:    probe.ReasonCancelled,
					LatencyMs: 9999,
				}
				return
			}

			if r, ok := routes[target]; ok && r.Enabled && strings.TrimSpace(r.IP) != "" {
				res := a.prober.ProbeTargetIPCtx(ctx, strings.TrimSpace(r.IP), target)
				res.ProviderID = r.ProviderID
				if strings.TrimSpace(r.ProviderName) != "" {
					res.ProviderName = r.ProviderName
				} else {
					res.ProviderName = "hosts"
				}
				results[idx] = res
				return
			}

			res := a.prober.ProbeTargetIPCtx(ctx, probe.RepresentativeDomain(target), target)
			res.ProviderID = "system"
			res.ProviderName = "system"
			results[idx] = res
		}(i, tgt)
	}
	wg.Wait()
	return results
}

// ToggleProxy enables or disables embedded local HTTP CONNECT proxy.
func (a *App) ToggleProxy(enable bool, port int) (domain.RouteState, error) {
	if port <= 0 {
		port = a.GetLocalProxyPort()
	} else if port != a.GetLocalProxyPort() {
		_ = a.SetLocalProxyPort(port)
	}
	addr := net.JoinHostPort(a.GetGatewayHost(), fmt.Sprintf("%d", port))

	if !enable {
		a.disableAllAppProxies()
		if err := a.proxyServer.Stop(); err != nil {
			a.syncTrayProxyStatus()
			return a.GetStatus(), fmt.Errorf("ошибка остановки прокси: %w", err)
		}
		a.syncTrayProxyStatus()
		return a.GetStatus(), nil
	}

	_, routes, _, _ := a.hostsMgr.GetActiveRoutes()
	a.proxyServer.UpdateRoutes(routes)

	if err := a.proxyServer.Start(addr); err != nil {
		a.syncTrayProxyStatus()
		return a.GetStatus(), fmt.Errorf("ошибка запуска прокси на %s: %w", addr, err)
	}

	env := a.appsEnv()
	for _, appStatus := range apps.Discover(env) {
		if appStatus.Installed && appStatus.ProxyEnabled {
			_ = apps.ConfigureProxy(env, appStatus.ID, true)
		}
	}

	a.syncTrayProxyStatus()
	return a.GetStatus(), nil
}

// ToggleRoute provides backward compatibility for single-switch toggling.
func (a *App) ToggleRoute(enable bool, target domain.ServiceTarget, providerID string) (domain.RouteState, error) {
	if !enable {
		return a.ClearRoutes()
	}
	targets := domain.AllServiceTargets
	if target != "" && target != domain.TargetAll {
		targets = []domain.ServiceTarget{target}
	}
	selections := make(map[domain.ServiceTarget]string)
	for _, t := range targets {
		selections[t] = providerID
	}
	return a.ApplyRoutes(selections, targets)
}

// GetProviders returns the registered DNS / DoH catalog.
func (a *App) GetProviders() []domain.Provider {
	return a.providersMgr.GetAll()
}

// AddCustomProvider adds or updates a user-defined provider.
func (a *App) AddCustomProvider(p domain.Provider) error {
	if p.ID == "" {
		p.ID = fmt.Sprintf("custom-%d", time.Now().Unix())
	}
	return a.providersMgr.Add(p)
}

// RemoveCustomProvider removes a custom provider by ID.
func (a *App) RemoveCustomProvider(id string) error {
	return a.providersMgr.Remove(id)
}

func (a *App) findBestGateway(target domain.ServiceTarget, provID string) (bestIP string, provName string, resolvedProvID string, minLat int64) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	minLat = 999999
	for _, r := range a.latestProbes {
		if r.Target != target || !r.IsClean || strings.TrimSpace(r.IP) == "" {
			continue
		}

		if provID != "auto" && provID != "" && r.ProviderID != provID {
			continue
		}

		if r.LatencyMs < minLat {
			minLat = r.LatencyMs
			bestIP = r.IP
			provName = r.ProviderName
			resolvedProvID = r.ProviderID
		}
	}

	if resolvedProvID == "" && provID != "auto" {
		resolvedProvID = provID
		if p, found := a.providersMgr.GetByID(provID); found {
			provName = p.Name
		}
	}

	return bestIP, provName, resolvedProvID, minLat
}

func (a *App) probeOnDemandCtx(ctx context.Context, target domain.ServiceTarget, provID string) (string, string, string, int64) {
	var providersList []domain.Provider
	if provID == "auto" || provID == "" {
		providersList = a.providersMgr.GetAll()
	} else if p, found := a.providersMgr.GetByID(provID); found {
		providersList = []domain.Provider{p}
	} else {
		return "", "", provID, 0
	}

	results := a.prober.ProbeAllProvidersStreamCtx(ctx, providersList, []domain.ServiceTarget{target}, nil, nil)
	if ctx.Err() != nil {
		return "", "", provID, 0
	}

	keys := make([]probeKey, 0, len(providersList))
	for _, p := range providersList {
		if p.Enabled {
			keys = append(keys, probeKey{provID: p.ID, target: target})
		}
	}
	a.mergeProbeResults(results, keys...)

	var bestIP, provName, resolvedProvID string
	var minLat int64 = 999999

	for _, r := range results {
		if r.Target == target && r.IsClean && strings.TrimSpace(r.IP) != "" {
			if r.LatencyMs < minLat {
				minLat = r.LatencyMs
				bestIP = r.IP
				provName = r.ProviderName
				resolvedProvID = r.ProviderID
			}
		}
	}

	return bestIP, provName, resolvedProvID, minLat
}

// CheckConflicts inspects the system environment for active VPN tunnels, foreign proxies,
// conflicting hosts entries, and local proxy port contention.
func (a *App) CheckConflicts() diagnostics.ConflictReport {
	proxyAddr := a.proxyServer.GetAddr()
	if proxyAddr == "" {
		proxyAddr = "127.0.0.1:18080"
	}
	return diagnostics.Check(diagnostics.Options{
		HostsPath:    a.hostsMgr.GetHostsPath(),
		ProxyAddr:    proxyAddr,
		ProxyRunning: a.proxyServer.IsRunning(),
		Domains:      domain.GetAllDomains(),
	})
}

func (a *App) appsEnv() apps.EnvSnapshot {
	addr := a.proxyServer.GetAddr()
	if addr == "" {
		addr = "127.0.0.1:18080"
	}
	return apps.CurrentEnv(addr)
}

// ListAIApps discovers supported AI clients (Antigravity, Cursor, Codex CLI, Claude) and their proxy/kill-switch state.
func (a *App) ListAIApps() []apps.AppStatus {
	return apps.Discover(a.appsEnv())
}

// ConfigureAIAppProxy enables or disables local AIRoute proxy routing for a supported AI app.
func (a *App) ConfigureAIAppProxy(id apps.AppID, enable bool) ([]apps.AppStatus, error) {
	env := a.appsEnv()
	if err := apps.ConfigureProxy(env, id, enable); err != nil {
		return apps.Discover(env), err
	}
	return apps.Discover(env), nil
}

// LaunchAIApp launches an installed AI app with local AIRoute proxy environment variables.
func (a *App) LaunchAIApp(id apps.AppID) ([]apps.AppStatus, error) {
	if !a.proxyServer.IsRunning() {
		return a.ListAIApps(), fmt.Errorf("сначала запустите локальный шлюз AIRoute")
	}
	env := a.appsEnv()
	if err := apps.LaunchWithProxy(env, id); err != nil {
		return apps.Discover(env), err
	}
	return apps.Discover(env), nil
}

// GetSystemProxyStatus returns whether global AI-only PAC and terminal shell proxy hooks are active.
func (a *App) GetSystemProxyStatus() apps.SystemProxyStatus {
	return apps.GetSystemProxyStatus(a.appsEnv())
}

// ConfigureSystemWideProxy toggles AI-only system PAC (browsers/IDE) and terminal shell proxy exports together.
func (a *App) ConfigureSystemWideProxy(enable bool, port int) (apps.SystemProxyStatus, error) {
	if enable {
		if !a.proxyServer.IsRunning() {
			if _, err := a.ToggleProxy(true, port); err != nil {
				return a.GetSystemProxyStatus(), err
			}
		}
		a.proxyServer.SetAIOnlyMode(true)
		env := a.appsEnv()
		pacURL := "http://" + strings.TrimPrefix(env.ProxyAddr, "http://") + "/proxy.pac"
		proxyURL := "http://" + strings.TrimPrefix(env.ProxyAddr, "http://")
		if err := apps.ConfigureSystemPAC(env, pacURL, true); err != nil {
			return a.GetSystemProxyStatus(), err
		}
		if err := apps.ConfigureTerminalProxy(env, proxyURL, true); err != nil {
			return a.GetSystemProxyStatus(), err
		}
		return a.GetSystemProxyStatus(), nil
	}

	env := a.appsEnv()
	_ = apps.ConfigureSystemPAC(env, "", false)
	_ = apps.ConfigureTerminalProxy(env, "", false)
	a.proxyServer.SetAIOnlyMode(false)

	anyAppEnabled := false
	for _, item := range apps.Discover(env) {
		if item.Installed && item.ProxyEnabled {
			anyAppEnabled = true
			break
		}
	}
	if !anyAppEnabled && a.proxyServer.IsRunning() {
		_, _ = a.ToggleProxy(false, port)
	}
	return a.GetSystemProxyStatus(), nil
}

// ToggleAppKillSwitch enables or disables outbound firewall protection for an AI app so it cannot leak direct traffic.
func (a *App) ToggleAppKillSwitch(id apps.AppID, enable bool) ([]apps.AppStatus, error) {
	env := a.appsEnv()
	if err := apps.ToggleKillSwitch(env, id, enable); err != nil {
		return apps.Discover(env), err
	}
	return apps.Discover(env), nil
}

// GetAutostart reports whether AIRoute is configured to start automatically at user login.
func (a *App) GetAutostart() (bool, error) {
	return autostart.IsEnabled()
}

// SetAutostart enables or disables automatic launch at user login (--minimized).
func (a *App) SetAutostart(enabled bool) error {
	return autostart.SetEnabled(enabled)
}
