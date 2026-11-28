package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"airoute/internal/domain"
	"airoute/internal/hosts"
	"airoute/internal/probe"
	"airoute/internal/providers"
	"airoute/internal/proxy"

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
	ctx          context.Context
	providersMgr *providers.Manager
	hostsMgr     hostsManager
	prober       *probe.Prober
	proxyServer  *proxy.Server

	mu           sync.RWMutex
	latestProbes []domain.ProbeResult
	lastFailed   map[domain.ServiceTarget]string

	probeMu     sync.Mutex
	probeCancel context.CancelFunc
	probeSeq    uint64

	emitFn func(eventName string, optionalData ...interface{})
}

// NewApp creates a new App application struct.
func NewApp() *App {
	return &App{
		providersMgr: providers.NewManager(),
		hostsMgr:     hosts.NewManager(),
		prober:       probe.NewProber(3 * time.Second),
		proxyServer:  proxy.NewServer(),
	}
}

// startup is called when the app starts.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.providersMgr.StartAutoRefresh(ctx, providers.DefaultRefreshInterval)
}

func (a *App) emitEvent(eventName string, optionalData ...interface{}) {
	if a.emitFn != nil {
		a.emitFn(eventName, optionalData...)
		return
	}
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, eventName, optionalData...)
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
	baseCtx := a.ctx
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

	// Only scan enabled targets with "auto" selection that are missing from latestProbes.
	a.mu.RLock()
	presentTargets := make(map[domain.ServiceTarget]bool)
	for _, r := range a.latestProbes {
		presentTargets[r.Target] = true
	}
	a.mu.RUnlock()

	var missingTargets []domain.ServiceTarget
	scannedInThisCall := make(map[domain.ServiceTarget]bool)
	for _, target := range domain.AllServiceTargets {
		if !enabledMap[target] {
			continue
		}
		provID := selections[target]
		if (provID == "" || provID == "auto") && !presentTargets[target] {
			missingTargets = append(missingTargets, target)
			scannedInThisCall[target] = true
		}
	}

	ctx, cleanup := a.startProbeCtx()
	defer cleanup()

	if len(missingTargets) > 0 {
		_ = a.scanProviders(ctx, a.providersMgr.GetAll(), missingTargets)
		if ctx.Err() != nil {
			state := a.GetStatus()
			state.Message = "Подбор отменён"
			return state, nil
		}
	}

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
		if bestIP == "" && !scannedInThisCall[target] {
			// Try on-demand scan if not found
			bestIP, provName, resolvedProvID, lat = a.probeOnDemandCtx(ctx, target, provID)
			if ctx.Err() != nil {
				state := a.GetStatus()
				state.Message = "Подбор отменён"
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

	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "probe:done", map[string]interface{}{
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

	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "diagnostics:done", results)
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
	return a.GetStatus(), nil
}

// ToggleProxy enables or disables embedded local HTTP CONNECT proxy.
func (a *App) ToggleProxy(enable bool, port int) (domain.RouteState, error) {
	if port <= 0 {
		port = 2080
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)

	if !enable {
		if err := a.proxyServer.Stop(); err != nil {
			return a.GetStatus(), fmt.Errorf("ошибка остановки прокси: %w", err)
		}
		return a.GetStatus(), nil
	}

	_, routes, _, _ := a.hostsMgr.GetActiveRoutes()
	a.proxyServer.UpdateRoutes(routes)

	if err := a.proxyServer.Start(addr); err != nil {
		return a.GetStatus(), fmt.Errorf("ошибка запуска прокси на %s: %w", addr, err)
	}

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
