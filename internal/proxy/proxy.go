package proxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"airoute/internal/domain"

	xproxy "golang.org/x/net/proxy"
)

// Server is an embedded local HTTP CONNECT proxy for routing AI traffic without modifying hosts.
type Server struct {
	mu               sync.RWMutex
	listener         net.Listener
	httpServer       *http.Server
	addr             string
	running          bool
	domainToIP       map[string]string // domain -> routed gateway IP
	domainToUpstream map[string]string // domain -> per-route external upstream proxy URL
	upstreamProxy    string            // primary/legacy global fallback external upstream proxy URL
	upstreamPool     *UpstreamPool     // multi-upstream failover pool
	events           *EventRing        // bounded ring buffer of routing/failover events
	strictProxyOnly  bool              // fail-closed: never fall back to direct dial when proxy mode is active
	aiOnlyMode       bool              // route only AI domains via upstream proxy; non-AI domains go direct
	aiDomains        map[string]bool   // normalized AI domains
	aiDomainList     []string          // sorted/ordered AI domains for PAC generation

	tunnelsMu     sync.Mutex
	nextTunnelID  uint64
	activeTunnels map[uint64]activeTunnel
}

// ActiveTunnelInfo describes a currently open CONNECT tunnel.
type ActiveTunnelInfo struct {
	ID          uint64 `json:"id"`
	Host        string `json:"host"`
	Route       string `json:"route"`
	DurationSec int64  `json:"duration_sec"`
}

type activeTunnel struct {
	host      string
	routeKey  string
	startedAt time.Time
	closeFn   func()
}

// NewServer creates a new local proxy server instance.
func NewServer() *Server {
	s := &Server{
		domainToIP:       make(map[string]string),
		domainToUpstream: make(map[string]string),
		upstreamPool:     NewUpstreamPool(),
		events:           NewEventRing(),
		activeTunnels:    make(map[uint64]activeTunnel),
	}
	s.SetAIDomains(domain.GetAllDomains())
	return s
}

// NormalizeUpstreamProxyInput normalizes user-entered proxy strings into a validated URL.
// Supports full URLs (http/https/socks5/socks5h) as well as shorthand formats such as
// "ip:port", "user:pass@ip:port", and "ip:port:user:pass".
func NormalizeUpstreamProxyInput(raw, defaultScheme string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	scheme := strings.ToLower(strings.TrimSpace(defaultScheme))
	if scheme == "" {
		scheme = "socks5h"
	}

	candidate := trimmed
	if !strings.Contains(trimmed, "://") {
		if parts := strings.SplitN(trimmed, ":", 4); len(parts) == 4 &&
			!strings.ContainsAny(parts[0], "[]@") &&
			parts[0] != "" && isValidPort(parts[1]) && parts[2] != "" {
			// Format: host:port:user:pass (checked before '@' because password may contain '@')
			u := &url.URL{
				Scheme: scheme,
				User:   url.UserPassword(parts[2], parts[3]),
				Host:   net.JoinHostPort(parts[0], parts[1]),
			}
			candidate = u.String()
		} else {
			candidate = scheme + "://" + trimmed
		}
	}

	u, err := ValidateUpstreamProxyURL(candidate)
	if err != nil {
		return "", err
	}
	if u == nil {
		return "", nil
	}
	return u.String(), nil
}

func isValidPort(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	p, err := strconv.Atoi(s)
	return err == nil && p >= 1 && p <= 65535
}

// ValidateUpstreamProxyURL validates an optional external upstream proxy URL.
// Supported schemes: http, https, socks5, socks5h. Empty string clears the proxy.
func ValidateUpstreamProxyURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid upstream proxy URL: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("unsupported upstream proxy scheme %q (supported: http, https, socks5)", u.Scheme)
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return nil, fmt.Errorf("upstream proxy URL must include a host")
	}
	return u, nil
}

// SetUpstreamProxy configures the optional global/fallback external upstream proxy URL.
// Supports a single URL or a comma/newline-separated fallback list.
func (s *Server) SetUpstreamProxy(raw string) error {
	return s.SetUpstreamProxies(SplitProxyList(raw))
}

// SetUpstreamProxies configures an ordered list of global/fallback external upstream proxies.
func (s *Server) SetUpstreamProxies(rawList []string) error {
	normalized, err := s.upstreamPool.Set(rawList)
	if err != nil {
		return err
	}
	primary := ""
	if len(normalized) > 0 {
		primary = normalized[0]
	}
	s.mu.Lock()
	s.upstreamProxy = primary
	s.mu.Unlock()
	s.closeAllTunnels()
	if s.events != nil {
		s.events.Add("upstream_updated", "", primary, fmt.Sprintf("%d upstream(s) configured", len(normalized)))
	}
	return nil
}

// SetUpstreamStrategy sets the upstream pool selection strategy ("ha", "lha", "dh").
func (s *Server) SetUpstreamStrategy(strategy string) error {
	strat := UpstreamStrategy(strings.ToLower(strings.TrimSpace(strategy)))
	if !s.upstreamPool.SetStrategy(strat) {
		return fmt.Errorf("unsupported upstream strategy %q (supported: ha, lha, dh)", strategy)
	}
	if s.events != nil {
		s.events.Add("strategy_changed", "", string(strat), "upstream pool strategy updated")
	}
	return nil
}

// GetUpstreamStrategy returns the active upstream pool selection strategy.
func (s *Server) GetUpstreamStrategy() string {
	return string(s.upstreamPool.Strategy())
}

// GetUpstreamProxies returns all normalized upstream proxies currently in the pool.
func (s *Server) GetUpstreamProxies() []string {
	if s.upstreamPool == nil {
		return []string{}
	}
	return s.upstreamPool.URLs()
}

// GetEvents returns up to limit most recent routing/failover events.
func (s *Server) GetEvents(limit int) []ProxyEvent {
	return s.events.List(limit)
}

// SetStrictProxyOnly toggles fail-closed mode: non-passthrough domains must go through
// an upstream proxy and never fall back to a direct connection.
func (s *Server) SetStrictProxyOnly(strict bool) {
	s.mu.Lock()
	s.strictProxyOnly = strict
	s.mu.Unlock()
}

// IsStrictProxyOnly reports whether strict fail-closed proxy mode is active.
func (s *Server) IsStrictProxyOnly() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.strictProxyOnly
}

// SetAIOnlyMode enables or disables AI-domain-only routing through the upstream proxy.
func (s *Server) SetAIOnlyMode(enabled bool) {
	s.mu.Lock()
	s.aiOnlyMode = enabled
	s.mu.Unlock()
}

// IsAIOnlyMode reports whether AI-domain-only routing is active.
func (s *Server) IsAIOnlyMode() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.aiOnlyMode
}

// SetAIDomains sets the list of AI service domains routed through the upstream proxy in AI-only mode.
func (s *Server) SetAIDomains(domains []string) {
	set := make(map[string]bool, len(domains))
	list := make([]string, 0, len(domains))
	for _, d := range domains {
		norm := strings.ToLower(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(d), "."), "."))
		if norm != "" && !set[norm] {
			set[norm] = true
			list = append(list, norm)
		}
	}
	s.mu.Lock()
	s.aiDomains = set
	s.aiDomainList = list
	s.mu.Unlock()
}

func (s *Server) isAIDomain(host string) bool {
	key := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if key == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.aiDomains[key] {
		return true
	}
	for d := range s.aiDomains {
		if strings.HasSuffix(key, "."+d) {
			return true
		}
	}
	return false
}

// GetUpstreamProxy returns the configured global/fallback external upstream proxy URL.
func (s *Server) GetUpstreamProxy() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.upstreamProxy
}

// UpdateRoutes updates the in-memory domain-to-IP and per-route upstream proxy tables
// and closes existing tunnels so clients re-establish connections over the new routes.
func (s *Server) UpdateRoutes(routes map[domain.ServiceTarget]domain.ServiceRoute) {
	s.mu.Lock()
	s.domainToIP = make(map[string]string)
	s.domainToUpstream = make(map[string]string)
	for target, route := range routes {
		if !route.Enabled {
			continue
		}
		ip := strings.TrimSpace(route.IP)
		upstream := strings.TrimSpace(route.UpstreamProxy)
		if ip == "" && upstream == "" {
			continue
		}
		for _, d := range domain.TargetDomains[target] {
			key := strings.ToLower(d)
			if ip != "" {
				s.domainToIP[key] = ip
			}
			if upstream != "" {
				s.domainToUpstream[key] = upstream
			}
		}
	}
	s.mu.Unlock()
	s.closeAllTunnels()
	if s.events != nil {
		s.events.Add("routes_updated", "", "", "active route table updated")
	}
}

// IsRunning reports whether the proxy is actively serving requests.
func (s *Server) IsRunning() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running
}

// GetAddr returns the listening address of the proxy.
func (s *Server) GetAddr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.addr
}

// Start launches the proxy on the requested address (e.g. "127.0.0.1:18080").
func (s *Server) Start(addr string) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}

	if addr == "" {
		addr = "127.0.0.1:18080"
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		s.mu.Unlock()
		return fmt.Errorf("proxy listen %s: %w", addr, err)
	}

	s.listener = ln
	s.addr = ln.Addr().String()
	s.running = true

	s.httpServer = &http.Server{
		Handler:      http.HandlerFunc(s.handleHTTP),
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
	}
	s.mu.Unlock()

	go func() {
		_ = s.httpServer.Serve(ln)
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	return nil
}

// Stop shuts down the proxy server.
func (s *Server) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.running || s.httpServer == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	err := s.httpServer.Shutdown(ctx)
	if s.listener != nil {
		_ = s.listener.Close()
	}
	s.running = false
	return err
}

func (s *Server) resolveDialPlan(host string) (routedIP, upstreamURL string) {
	if domain.IsPassthroughDomain(host) {
		return "", ""
	}
	key := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))

	s.mu.RLock()
	routeUpstream := s.domainToUpstream[key]
	routedIP = s.domainToIP[key]
	fallbackUpstream := s.upstreamProxy
	strict := s.strictProxyOnly
	aiOnly := s.aiOnlyMode
	s.mu.RUnlock()

	if aiOnly && !s.isAIDomain(key) {
		return "", ""
	}
	if routeUpstream != "" {
		return "", routeUpstream
	}
	if strict {
		return "", fallbackUpstream
	}
	if routedIP != "" {
		return routedIP, ""
	}
	return "", fallbackUpstream
}

func (s *Server) dialTargetWithRoute(ctx context.Context, host, port string) (net.Conn, string, error) {
	routedIP, upstreamURL := s.resolveDialPlan(host)
	targetAddr := net.JoinHostPort(host, port)

	if upstreamURL != "" {
		// Per-route upstream takes precedence; if it comes from the global pool, try pool failover.
		candidates := []string{upstreamURL}
		if s.upstreamPool != nil && len(s.upstreamPool.URLs()) > 1 && upstreamURL == s.GetUpstreamProxy() {
			candidates = s.upstreamPool.OrderedCandidates(host)
		}
		var lastErr error
		for _, cand := range candidates {
			start := time.Now()
			conn, err := DialViaUpstream(ctx, cand, targetAddr)
			if err == nil {
				if s.upstreamPool != nil {
					s.upstreamPool.RecordSuccess(cand, time.Since(start).Milliseconds())
				}
				return conn, "upstream:" + cand, nil
			}
			lastErr = err
			if s.upstreamPool != nil {
				cooldown := s.upstreamPool.RecordFailure(cand)
				if cooldown > 0 {
					s.closeTunnelsByRoute("upstream:" + cand)
				}
			}
			if s.events != nil {
				s.events.Add("upstream_failover", host, cand, err.Error())
			}
		}
		return nil, "", lastErr
	}

	if s.IsStrictProxyOnly() && !domain.IsPassthroughDomain(host) {
		if !s.IsAIOnlyMode() || s.isAIDomain(host) {
			return nil, "", fmt.Errorf("strict proxy mode: upstream proxy is not configured for %s", host)
		}
	}

	routeKey := "direct"
	if routedIP != "" {
		targetAddr = net.JoinHostPort(routedIP, port)
		routeKey = "ip:" + routedIP
	}

	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", targetAddr)
	return conn, routeKey, err
}

func (s *Server) dialTarget(ctx context.Context, host, port string) (net.Conn, error) {
	conn, _, err := s.dialTargetWithRoute(ctx, host, port)
	return conn, err
}

// DialViaUpstream establishes a TCP connection to targetAddr through the given upstream proxy URL.
func DialViaUpstream(ctx context.Context, upstreamURL, targetAddr string) (net.Conn, error) {
	u, err := ValidateUpstreamProxyURL(upstreamURL)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", targetAddr)
	}

	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "socks5", "socks5h":
		var auth *xproxy.Auth
		if u.User != nil {
			pw, _ := u.User.Password()
			auth = &xproxy.Auth{
				User:     u.User.Username(),
				Password: pw,
			}
		}
		proxyAddr := proxyHostPort(u, "1080")
		dialer, err := xproxy.SOCKS5("tcp", proxyAddr, auth, &net.Dialer{Timeout: 10 * time.Second})
		if err != nil {
			return nil, fmt.Errorf("socks5 upstream %s: %w", proxyAddr, err)
		}
		if cd, ok := dialer.(xproxy.ContextDialer); ok {
			return cd.DialContext(ctx, "tcp", targetAddr)
		}
		return dialer.Dial("tcp", targetAddr)

	case "http", "https":
		defaultPort := "8080"
		if scheme == "https" {
			defaultPort = "443"
		}
		proxyAddr := proxyHostPort(u, defaultPort)
		rawConn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", proxyAddr)
		if err != nil {
			return nil, fmt.Errorf("dial upstream proxy %s: %w", proxyAddr, err)
		}

		conn := rawConn
		if scheme == "https" {
			tlsConn := tls.Client(rawConn, &tls.Config{
				ServerName: u.Hostname(),
				MinVersion: tls.VersionTLS12,
			})
			if err := tlsConn.HandshakeContext(ctx); err != nil {
				_ = rawConn.Close()
				return nil, fmt.Errorf("upstream proxy TLS handshake %s: %w", proxyAddr, err)
			}
			conn = tlsConn
		}

		deadline, ok := ctx.Deadline()
		if !ok {
			deadline = time.Now().Add(10 * time.Second)
		}
		_ = conn.SetDeadline(deadline)
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() })

		if err := sendHTTPConnect(conn, targetAddr, u.User); err != nil {
			stop()
			_ = conn.Close()
			return nil, err
		}

		br := bufio.NewReader(conn)
		resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
		if err != nil {
			stop()
			_ = conn.Close()
			return nil, fmt.Errorf("read upstream CONNECT response: %w", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			stop()
			_ = conn.Close()
			return nil, fmt.Errorf("upstream proxy CONNECT %s failed: %s", targetAddr, resp.Status)
		}

		if !stop() || ctx.Err() != nil {
			_ = conn.Close()
			return nil, ctx.Err()
		}
		_ = conn.SetDeadline(time.Time{})

		if br.Buffered() > 0 {
			return &bufferedConn{Conn: conn, r: br}, nil
		}
		return conn, nil

	default:
		return nil, fmt.Errorf("unsupported upstream proxy scheme %q", u.Scheme)
	}
}

// MeasureUpstreamTCP measures a single TCP handshake round-trip to the upstream proxy server.
func MeasureUpstreamTCP(ctx context.Context, upstreamURL string) (int64, error) {
	u, err := ValidateUpstreamProxyURL(upstreamURL)
	if err != nil || u == nil {
		return 0, err
	}
	scheme := strings.ToLower(u.Scheme)
	defaultPort := "8080"
	switch scheme {
	case "socks5", "socks5h":
		defaultPort = "1080"
	case "https":
		defaultPort = "443"
	}
	proxyAddr := proxyHostPort(u, defaultPort)
	start := time.Now()
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return 0, err
	}
	_ = conn.Close()
	ms := time.Since(start).Milliseconds()
	if ms < 1 {
		ms = 1
	}
	return ms, nil
}

func proxyHostPort(u *url.URL, defaultPort string) string {
	if u.Port() != "" {
		return u.Host
	}
	return net.JoinHostPort(u.Hostname(), defaultPort)
}

func sendHTTPConnect(conn net.Conn, targetAddr string, user *url.Userinfo) error {
	var b strings.Builder
	b.WriteString("CONNECT ")
	b.WriteString(targetAddr)
	b.WriteString(" HTTP/1.1\r\nHost: ")
	b.WriteString(targetAddr)
	b.WriteString("\r\n")
	if user != nil {
		pw, _ := user.Password()
		token := base64.StdEncoding.EncodeToString([]byte(user.Username() + ":" + pw))
		b.WriteString("Proxy-Authorization: Basic ")
		b.WriteString(token)
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	_, err := io.WriteString(conn, b.String())
	return err
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

func (s *Server) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Host == "" && r.URL.Path == "/proxy.pac" {
		s.servePAC(w, r)
		return
	}
	if r.Method == http.MethodConnect {
		s.handleConnect(w, r)
	} else {
		s.handleStandardHTTP(w, r)
	}
}

func (s *Server) servePAC(w http.ResponseWriter, r *http.Request) {
	proxyAddr := s.GetAddr()
	if proxyAddr == "" && r.Host != "" {
		proxyAddr = r.Host
	}
	if proxyAddr == "" {
		proxyAddr = "127.0.0.1:18080"
	}
	s.mu.RLock()
	domains := append([]string(nil), s.aiDomainList...)
	s.mu.RUnlock()

	w.Header().Set("Content-Type", "application/x-ns-proxy-autoconfig; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, BuildPACScript(proxyAddr, domains))
}

// BuildPACScript generates a PAC script routing only AI service domains through proxyAddr.
func BuildPACScript(proxyAddr string, domains []string) string {
	var b strings.Builder
	b.WriteString("function FindProxyForURL(url, host) {\n")
	b.WriteString("  if (isPlainHostName(host) || shExpMatch(host, \"localhost\") || shExpMatch(host, \"*.local\") || isInNet(dnsResolve(host), \"127.0.0.0\", \"255.0.0.0\") || isInNet(dnsResolve(host), \"10.0.0.0\", \"255.0.0.0\") || isInNet(dnsResolve(host), \"192.168.0.0\", \"255.255.0.0\")) {\n")
	b.WriteString("    return \"DIRECT\";\n")
	b.WriteString("  }\n")
	b.WriteString("  var h = host.toLowerCase();\n")
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		fmt.Fprintf(&b, "  if (h === %q || dnsDomainIs(h, %q)) return \"PROXY %s\";\n", d, "."+d, proxyAddr)
	}
	b.WriteString("  return \"DIRECT\";\n")
	b.WriteString("}\n")
	return b.String()
}

func (s *Server) trackTunnel(host, routeKey string, closeFn func()) uint64 {
	s.tunnelsMu.Lock()
	defer s.tunnelsMu.Unlock()
	if s.activeTunnels == nil {
		s.activeTunnels = make(map[uint64]activeTunnel)
	}
	s.nextTunnelID++
	id := s.nextTunnelID
	s.activeTunnels[id] = activeTunnel{
		host:      host,
		routeKey:  routeKey,
		startedAt: time.Now(),
		closeFn:   closeFn,
	}
	return id
}

// GetActiveTunnels returns a snapshot of currently open CONNECT tunnels.
func (s *Server) GetActiveTunnels() []ActiveTunnelInfo {
	s.tunnelsMu.Lock()
	defer s.tunnelsMu.Unlock()
	now := time.Now()
	out := make([]ActiveTunnelInfo, 0, len(s.activeTunnels))
	for id, t := range s.activeTunnels {
		route := t.routeKey
		if strings.HasPrefix(route, "upstream:") {
			route = "upstream:" + RedactProxyURL(strings.TrimPrefix(route, "upstream:"))
		}
		out = append(out, ActiveTunnelInfo{
			ID:          id,
			Host:        t.host,
			Route:       route,
			DurationSec: int64(now.Sub(t.startedAt).Seconds()),
		})
	}
	return out
}

func (s *Server) untrackTunnel(id uint64) {
	s.tunnelsMu.Lock()
	delete(s.activeTunnels, id)
	s.tunnelsMu.Unlock()
}

func (s *Server) closeTunnelsByRoute(routeKey string) {
	s.tunnelsMu.Lock()
	var toClose []func()
	for id, t := range s.activeTunnels {
		if t.routeKey == routeKey {
			toClose = append(toClose, t.closeFn)
			delete(s.activeTunnels, id)
		}
	}
	s.tunnelsMu.Unlock()
	for _, fn := range toClose {
		fn()
	}
}

func (s *Server) closeAllTunnels() {
	s.tunnelsMu.Lock()
	var toClose []func()
	for id, t := range s.activeTunnels {
		toClose = append(toClose, t.closeFn)
		delete(s.activeTunnels, id)
	}
	s.tunnelsMu.Unlock()
	for _, fn := range toClose {
		fn()
	}
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
		port = "443"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	targetConn, routeKey, err := s.dialTargetWithRoute(ctx, host, port)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to connect to gateway (%v)", err), http.StatusBadGateway)
		return
	}

	hijacker, ok := w.(http.Hijacker)
	if !ok {
		targetConn.Close()
		http.Error(w, "Hijacking not supported", http.StatusInternalServerError)
		return
	}

	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		targetConn.Close()
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	// Clear http.Server ReadTimeout/WriteTimeout deadlines so long-lived streams are not dropped after 30s.
	_ = clientConn.SetDeadline(time.Time{})

	// Signal to client that tunnel is ready
	_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	var closeOnce sync.Once
	closeBoth := func() {
		closeOnce.Do(func() {
			_ = clientConn.Close()
			_ = targetConn.Close()
		})
	}
	tunnelID := s.trackTunnel(host, routeKey, closeBoth)

	// Bidirectional tunnel with half-close support so client disconnects do not drop in-flight server data.
	relayTunnel(clientConn, targetConn, closeBoth, func() {
		s.untrackTunnel(tunnelID)
	})
}

func relayTunnel(clientConn, targetConn net.Conn, closeBoth, onDone func()) {
	var wg sync.WaitGroup
	wg.Add(2)

	copySide := func(dst, src net.Conn) {
		defer wg.Done()
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		} else {
			closeBoth()
		}
	}

	go copySide(targetConn, clientConn)
	go copySide(clientConn, targetConn)

	go func() {
		wg.Wait()
		closeBoth()
		if onDone != nil {
			onDone()
		}
	}()
}

func (s *Server) handleStandardHTTP(w http.ResponseWriter, r *http.Request) {
	outReq, err := http.NewRequestWithContext(r.Context(), r.Method, r.RequestURI, r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	for k, vv := range r.Header {
		for _, v := range vv {
			outReq.Header.Add(k, v)
		}
	}

	transport := &http.Transport{}
	_, upstreamURL := s.resolveDialPlan(r.URL.Hostname())
	if u, err := ValidateUpstreamProxyURL(upstreamURL); err == nil && u != nil && (u.Scheme == "http" || u.Scheme == "https") {
		transport.Proxy = http.ProxyURL(u)
	} else {
		transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, splitErr := net.SplitHostPort(addr)
			if splitErr != nil {
				host = addr
				port = "80"
			}
			return s.dialTarget(ctx, host, port)
		}
	}
	defer transport.CloseIdleConnections()

	resp, err := transport.RoundTrip(outReq)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for k, vv := range resp.Header {
		for _, v := range vv {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
