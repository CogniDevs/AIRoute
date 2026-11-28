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
	upstreamProxy    string            // global/fallback external upstream proxy URL
}

// NewServer creates a new local proxy server instance.
func NewServer() *Server {
	return &Server{
		domainToIP:       make(map[string]string),
		domainToUpstream: make(map[string]string),
	}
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
func (s *Server) SetUpstreamProxy(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if _, err := ValidateUpstreamProxyURL(trimmed); err != nil {
		return err
	}
	s.mu.Lock()
	s.upstreamProxy = trimmed
	s.mu.Unlock()
	return nil
}

// GetUpstreamProxy returns the configured global/fallback external upstream proxy URL.
func (s *Server) GetUpstreamProxy() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.upstreamProxy
}

// UpdateRoutes updates the in-memory domain-to-IP and per-route upstream proxy tables.
func (s *Server) UpdateRoutes(routes map[domain.ServiceTarget]domain.ServiceRoute) {
	s.mu.Lock()
	defer s.mu.Unlock()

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

// Start launches the proxy on the requested address (e.g. "127.0.0.1:2080").
func (s *Server) Start(addr string) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}

	if addr == "" {
		addr = "127.0.0.1:2080"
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
	s.mu.RUnlock()

	if routeUpstream != "" {
		return "", routeUpstream
	}
	if routedIP != "" {
		return routedIP, ""
	}
	return "", fallbackUpstream
}

func (s *Server) dialTarget(ctx context.Context, host, port string) (net.Conn, error) {
	routedIP, upstreamURL := s.resolveDialPlan(host)
	if upstreamURL != "" {
		return dialViaUpstream(ctx, upstreamURL, net.JoinHostPort(host, port))
	}

	targetAddr := net.JoinHostPort(host, port)
	if routedIP != "" {
		targetAddr = net.JoinHostPort(routedIP, port)
	}

	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return dialer.DialContext(ctx, "tcp", targetAddr)
}

func dialViaUpstream(ctx context.Context, upstreamURL, targetAddr string) (net.Conn, error) {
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

		if err := sendHTTPConnect(conn, targetAddr, u.User); err != nil {
			_ = conn.Close()
			return nil, err
		}

		br := bufio.NewReader(conn)
		resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
		if err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("read upstream CONNECT response: %w", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			_ = conn.Close()
			return nil, fmt.Errorf("upstream proxy CONNECT %s failed: %s", targetAddr, resp.Status)
		}

		if br.Buffered() > 0 {
			return &bufferedConn{Conn: conn, r: br}, nil
		}
		return conn, nil

	default:
		return nil, fmt.Errorf("unsupported upstream proxy scheme %q", u.Scheme)
	}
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
	if r.Method == http.MethodConnect {
		s.handleConnect(w, r)
	} else {
		s.handleStandardHTTP(w, r)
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

	targetConn, err := s.dialTarget(ctx, host, port)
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

	// Signal to client that tunnel is ready
	_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	// Bidirectional tunnel
	go func() {
		defer targetConn.Close()
		defer clientConn.Close()
		_, _ = io.Copy(targetConn, clientConn)
	}()

	go func() {
		defer targetConn.Close()
		defer clientConn.Close()
		_, _ = io.Copy(clientConn, targetConn)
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
