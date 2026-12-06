package probe

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"airoute/internal/domain"
)

// DialAddrFunc dials a host:port address (used when probing through an upstream proxy).
type DialAddrFunc func(ctx context.Context, targetAddr string) (net.Conn, error)

// Prober performs network latency benchmarks and TLS anti-spoofing checks.
type Prober struct {
	Timeout  time.Duration
	DialAddr DialAddrFunc
}

// NewProber creates a prober with default timeout.
func NewProber(timeout time.Duration) *Prober {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return &Prober{Timeout: timeout}
}

// ProbeTargetIP executes deep validation of an IP for a single concrete AI target,
// precisely measuring its own round-trip time.
func (p *Prober) ProbeTargetIP(ip string, target domain.ServiceTarget) domain.ProbeResult {
	return p.ProbeTargetIPCtx(context.Background(), ip, target)
}

// ReasonCancelled is reported for probes interrupted by context cancellation.
const ReasonCancelled = "Проверка отменена"

// ProbeTargetIPCtx is the context-aware variant of ProbeTargetIP. Cancelling ctx
// aborts in-flight dials, TLS handshakes and reads immediately.
func (p *Prober) ProbeTargetIPCtx(ctx context.Context, ip string, target domain.ServiceTarget) domain.ProbeResult {
	if ctx == nil {
		ctx = context.Background()
	}
	res := domain.ProbeResult{
		IP:     ip,
		Target: target,
	}
	if ctx.Err() != nil {
		res.Reason = ReasonCancelled
		res.LatencyMs = 9999
		return res
	}

	start := time.Now()

	switch target {
	case domain.TargetGemini:
		res.IsClean, res.Reason = p.checkGemini(ctx, ip)
	case domain.TargetClaude:
		res.IsClean, res.Reason = p.checkClaude(ctx, ip)
	case domain.TargetChatGPT:
		res.IsClean, res.Reason = p.checkChatGPT(ctx, ip)
	case domain.TargetAntigravity:
		res.IsClean, res.Reason = p.checkAntigravity(ctx, ip)
	case domain.TargetCursor:
		res.IsClean, res.Reason = p.checkCursor(ctx, ip)
	case domain.TargetCopilot:
		res.IsClean, res.Reason = p.checkCopilot(ctx, ip)
	case domain.TargetWindsurf:
		res.IsClean, res.Reason = p.checkWindsurf(ctx, ip)
	case domain.TargetGrok:
		res.IsClean, res.Reason = p.checkGrok(ctx, ip)
	default:
		res.IsClean, res.Reason = p.checkGemini(ctx, ip)
	}

	res.LatencyMs = time.Since(start).Milliseconds()
	if ctx.Err() != nil {
		res.IsClean = false
		res.Reason = ReasonCancelled
	}
	return res
}

// ctxConn closes the underlying connection as soon as its context is cancelled,
// unblocking any pending Read/Write. Close detaches the context hook.
type ctxConn struct {
	net.Conn
	stop func() bool
}

func (c *ctxConn) Close() error {
	c.stop()
	return c.Conn.Close()
}

// dialHostCtx dials serverName:443 via DialAddr when probing through an upstream proxy,
// or ip:443 directly otherwise, honouring both p.Timeout and ctx cancellation.
func (p *Prober) dialHostCtx(ctx context.Context, ip, serverName string) (net.Conn, error) {
	var (
		conn net.Conn
		err  error
	)
	if p.DialAddr != nil {
		dialCtx := ctx
		var cancel context.CancelFunc
		if p.Timeout > 0 {
			dialCtx, cancel = context.WithTimeout(ctx, p.Timeout)
			defer cancel()
		}
		conn, err = p.DialAddr(dialCtx, net.JoinHostPort(serverName, "443"))
	} else {
		d := &net.Dialer{Timeout: p.Timeout}
		conn, err = d.DialContext(ctx, "tcp", net.JoinHostPort(ip, "443"))
	}
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	return &ctxConn{Conn: conn, stop: stop}, nil
}

// ProbeProxyTargetsCtx checks all requested AI service targets through dialFn (e.g. an upstream proxy).
// LatencyMs reflects the proxy tunnel connect latency (dialFn) rather than the full TLS+HTTP payload roundtrip,
// and concurrency is bounded so a single upstream SOCKS5/HTTP proxy is not saturated by 8 simultaneous handshakes.
func (p *Prober) ProbeProxyTargetsCtx(ctx context.Context, dialFn DialAddrFunc, proxyLabel string, targets []domain.ServiceTarget) []domain.ProbeResult {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(targets) == 0 {
		targets = domain.AllServiceTargets
	}

	results := make([]domain.ProbeResult, len(targets))
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Add(1)
		go func(idx int, tgt domain.ServiceTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = domain.ProbeResult{
					Target:       tgt,
					ProviderID:   "upstream-proxy",
					ProviderName: proxyLabel,
					Reason:       ReasonCancelled,
					LatencyMs:    9999,
				}
				return
			}

			var dialLatencyMs int64 = -1
			wrappedDial := func(dctx context.Context, addr string) (net.Conn, error) {
				dStart := time.Now()
				conn, err := dialFn(dctx, addr)
				elapsed := time.Since(dStart).Milliseconds()
				if dialLatencyMs < 0 {
					dialLatencyMs = elapsed
				}
				return conn, err
			}
			proxyProber := &Prober{
				Timeout:  p.Timeout,
				DialAddr: wrappedDial,
			}

			res := proxyProber.ProbeTargetIPCtx(ctx, "", tgt)
			if ctx.Err() == nil && dialLatencyMs >= 0 {
				res.LatencyMs = dialLatencyMs
			}
			res.ProviderID = "upstream-proxy"
			res.ProviderName = proxyLabel
			results[idx] = res
		}(i, target)
	}
	wg.Wait()
	return results
}

// resolveViaProviderCtx runs ResolveViaProvider but returns as soon as ctx is
// cancelled (the underlying lookup is bounded by timeout and finishes on its own).
func resolveViaProviderCtx(ctx context.Context, prov domain.Provider, domainName string, timeout time.Duration) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type result struct {
		ips []string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		ips, err := ResolveViaProvider(prov, domainName, timeout)
		ch <- result{ips, err}
	}()
	select {
	case r := <-ch:
		return r.ips, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// ProbeIPTargets executes parallel checks of a single IP for multiple targets.
// Returns one ProbeResult per target with individual latency.
func (p *Prober) ProbeIPTargets(ip string, targets []domain.ServiceTarget) []domain.ProbeResult {
	if len(targets) == 0 {
		targets = domain.AllServiceTargets
	}

	results := make([]domain.ProbeResult, len(targets))
	var wg sync.WaitGroup

	for i, t := range targets {
		wg.Add(1)
		go func(idx int, target domain.ServiceTarget) {
			defer wg.Done()
			results[idx] = p.ProbeTargetIP(ip, target)
		}(i, t)
	}

	wg.Wait()
	return results
}

// ProbeIP validates an IP for the given target. If target is TargetAll or empty,
// all targets are checked concurrently and a summary ProbeResult is returned.
func (p *Prober) ProbeIP(ip string, target domain.ServiceTarget) domain.ProbeResult {
	if target != "" && target != domain.TargetAll {
		return p.ProbeTargetIP(ip, target)
	}

	results := p.ProbeIPTargets(ip, domain.AllServiceTargets)
	var passed []string
	var minCleanLatency int64 = 999999
	var bestTarget domain.ServiceTarget = domain.TargetGemini

	for _, r := range results {
		if r.IsClean {
			passed = append(passed, string(r.Target))
			if r.LatencyMs < minCleanLatency {
				minCleanLatency = r.LatencyMs
				bestTarget = r.Target
			}
		}
	}

	summary := domain.ProbeResult{
		IP:        ip,
		Target:    bestTarget,
		LatencyMs: minCleanLatency,
	}

	if len(passed) > 0 {
		summary.IsClean = true
		summary.Reason = fmt.Sprintf("Clean Gateway (%s OK)", strings.Join(passed, ", "))
	} else {
		summary.IsClean = false
		summary.LatencyMs = results[0].LatencyMs
		summary.Reason = "Failed checks for all AI targets"
	}

	return summary
}

func (p *Prober) checkGemini(ctx context.Context, ip string) (bool, string) {
	conn, err := p.dialHostCtx(ctx, ip, "gemini.google.com")
	if err != nil {
		return false, fmt.Sprintf("TCP Timeout (%v)", err)
	}
	defer conn.Close()

	tlsConfig := &tls.Config{
		ServerName:         "gemini.google.com",
		InsecureSkipVerify: false,
	}
	tlsConn := tls.Client(conn, tlsConfig)
	_ = tlsConn.SetDeadline(time.Now().Add(p.Timeout))

	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return false, "TLS Invalid (Not authentic Google cert)"
	}
	defer tlsConn.Close()

	req := "GET /app HTTP/1.1\r\nHost: gemini.google.com\r\nUser-Agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64)\r\nConnection: close\r\n\r\n"
	if _, err := tlsConn.Write([]byte(req)); err != nil {
		return false, "HTTP Write error"
	}

	var respBuilder strings.Builder
	buf := make([]byte, 2048)
	for {
		n, err := tlsConn.Read(buf)
		if n > 0 {
			respBuilder.Write(buf[:n])
			str := strings.ToLower(respBuilder.String())
			if strings.Contains(str, "\r\n\r\n") || respBuilder.Len() >= 2048 {
				break
			}
		}
		if err != nil {
			break
		}
	}
	resp := strings.ToLower(respBuilder.String())

	status := httpStatusCode(resp)

	if status == 302 || status == 429 || strings.Contains(resp, "/sorry/") ||
		strings.Contains(resp, "unusual traffic") || strings.Contains(resp, "recaptcha") ||
		strings.Contains(resp, "cf-mitigated: challenge") {
		return false, "Blocked by Google (Captcha / Unusual Traffic)"
	}
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}

	isGoogle := strings.Contains(resp, "bardchatui") ||
		strings.Contains(resp, "boq-bard-web") ||
		strings.Contains(resp, "server: esf") ||
		strings.Contains(resp, "server: scaffolding")

	if !isGoogle && status != 200 {
		return false, "Not a recognized Gemini gateway"
	}

	return true, "Clean Gemini Gateway"
}

func (p *Prober) checkClaude(ctx context.Context, ip string) (bool, string) {
	conn, err := p.dialHostCtx(ctx, ip, "claude.ai")
	if err != nil {
		return false, "TCP Timeout"
	}
	defer conn.Close()

	tlsConn := tls.Client(conn, &tls.Config{ServerName: "claude.ai"})
	_ = tlsConn.SetDeadline(time.Now().Add(p.Timeout))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return false, "TLS Invalid (Not Claude cert)"
	}
	defer tlsConn.Close()

	req := "GET / HTTP/1.1\r\nHost: claude.ai\r\nUser-Agent: Mozilla/5.0\r\nConnection: close\r\n\r\n"
	_, _ = tlsConn.Write([]byte(req))

	var respBuilder strings.Builder
	buf := make([]byte, 2048)
	for {
		n, err := tlsConn.Read(buf)
		if n > 0 {
			respBuilder.Write(buf[:n])
			if strings.Contains(respBuilder.String(), "\r\n\r\n") || respBuilder.Len() >= 2048 {
				break
			}
		}
		if err != nil {
			break
		}
	}
	resp := strings.ToLower(respBuilder.String())

	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if strings.Contains(resp, "app-unavailable-in-region") || strings.Contains(resp, "not available in your country") {
		return false, "Regional Block (Anthropic)"
	}
	if isCloudflareChallenge(resp) || httpStatusCode(resp) == 403 {
		return false, "Cloudflare Captcha Challenge (Blocked)"
	}
	if strings.Contains(resp, "server: cloudflare") || strings.Contains(resp, "cf-ray") {
		return true, "Clean Claude Cloudflare Gateway"
	}

	return false, "Non-Cloudflare Response"
}

func (p *Prober) checkChatGPT(ctx context.Context, ip string) (bool, string) {
	conn, err := p.dialHostCtx(ctx, ip, "chatgpt.com")
	if err != nil {
		return false, "TCP Timeout"
	}
	defer conn.Close()

	tlsConn := tls.Client(conn, &tls.Config{ServerName: "chatgpt.com"})
	_ = tlsConn.SetDeadline(time.Now().Add(p.Timeout))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return false, "TLS Invalid (Not ChatGPT cert)"
	}
	defer tlsConn.Close()

	req := "GET / HTTP/1.1\r\nHost: chatgpt.com\r\nUser-Agent: Mozilla/5.0\r\nConnection: close\r\n\r\n"
	_, _ = tlsConn.Write([]byte(req))

	var respBuilder strings.Builder
	buf := make([]byte, 2048)
	for {
		n, err := tlsConn.Read(buf)
		if n > 0 {
			respBuilder.Write(buf[:n])
			if strings.Contains(respBuilder.String(), "\r\n\r\n") || respBuilder.Len() >= 2048 {
				break
			}
		}
		if err != nil {
			break
		}
	}
	resp := strings.ToLower(respBuilder.String())

	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if strings.Contains(resp, "unable to load site") || strings.Contains(resp, "vpn") || strings.Contains(resp, "not available in your country") {
		return false, "OpenAI Region/VPN Block"
	}
	if isCloudflareChallenge(resp) || httpStatusCode(resp) == 403 {
		return false, "Cloudflare Captcha Challenge (Blocked)"
	}
	if strings.Contains(resp, "chatgpt") || strings.Contains(resp, "oai-did") || strings.Contains(resp, "cf-ray") || strings.Contains(resp, "server: cloudflare") {
		return true, "Clean ChatGPT Gateway"
	}

	return false, "Non-OpenAI Gateway"
}

func (p *Prober) checkAntigravity(ctx context.Context, ip string) (bool, string) {
	conn, err := p.dialHostCtx(ctx, ip, "daily-cloudcode-pa.googleapis.com")
	if err != nil {
		return false, "TCP Timeout"
	}
	defer conn.Close()

	tlsConn := tls.Client(conn, &tls.Config{ServerName: "daily-cloudcode-pa.googleapis.com"})
	_ = tlsConn.SetDeadline(time.Now().Add(p.Timeout))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return false, "TLS Invalid (Not Google CloudCode cert)"
	}
	defer tlsConn.Close()

	req := "POST /v1internal:loadCodeAssist HTTP/1.1\r\nHost: daily-cloudcode-pa.googleapis.com\r\nContent-Type: application/json\r\nContent-Length: 2\r\nUser-Agent: Antigravity\r\nConnection: close\r\n\r\n{}"
	_, _ = tlsConn.Write([]byte(req))

	var respBuilder strings.Builder
	buf := make([]byte, 2048)
	for {
		n, err := tlsConn.Read(buf)
		if n > 0 {
			respBuilder.Write(buf[:n])
			str := strings.ToLower(respBuilder.String())
			if strings.Contains(str, "401") || strings.Contains(str, "403") || respBuilder.Len() >= 2048 {
				break
			}
		}
		if err != nil {
			break
		}
	}
	resp := strings.ToLower(respBuilder.String())

	if (strings.Contains(resp, "401") || strings.Contains(resp, "403")) &&
		(strings.Contains(resp, "cloudcode") || strings.Contains(resp, "google") || strings.Contains(resp, "unauthenticated") || strings.Contains(resp, "loadcodeassist")) {
		return true, "Clean Antigravity CloudCode Gateway"
	}

	return false, "CloudCode endpoint rejected or filtered"
}

func (p *Prober) checkCursor(ctx context.Context, ip string) (bool, string) {
	conn, err := p.dialHostCtx(ctx, ip, "cursor.com")
	if err != nil {
		return false, "TCP Timeout"
	}
	defer conn.Close()

	tlsConn := tls.Client(conn, &tls.Config{ServerName: "cursor.com"})
	_ = tlsConn.SetDeadline(time.Now().Add(p.Timeout))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return false, "TLS Invalid (Not Cursor cert)"
	}
	defer tlsConn.Close()

	req := "GET / HTTP/1.1\r\nHost: cursor.com\r\nUser-Agent: Mozilla/5.0\r\nConnection: close\r\n\r\n"
	_, _ = tlsConn.Write([]byte(req))

	var respBuilder strings.Builder
	buf := make([]byte, 2048)
	for {
		n, err := tlsConn.Read(buf)
		if n > 0 {
			respBuilder.Write(buf[:n])
			if strings.Contains(respBuilder.String(), "\r\n\r\n") || respBuilder.Len() >= 2048 {
				break
			}
		}
		if err != nil {
			break
		}
	}
	resp := strings.ToLower(respBuilder.String())

	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if strings.Contains(resp, "not available in your region") || strings.Contains(resp, "app-unavailable-in-region") {
		return false, "Regional Block (Cursor)"
	}
	if isCloudflareChallenge(resp) || httpStatusCode(resp) == 403 {
		return false, "Cloudflare Captcha Challenge (Blocked)"
	}
	if strings.Contains(resp, "server: cloudflare") || strings.Contains(resp, "cf-ray") || strings.Contains(resp, "cursor") {
		return true, "Clean Cursor Gateway"
	}

	return false, "Non-Cursor Gateway"
}

func (p *Prober) checkCopilot(ctx context.Context, ip string) (bool, string) {
	const host = "api.githubcopilot.com"
	req := "GET /_ping HTTP/1.1\r\nHost: " + host + "\r\nUser-Agent: GitHubCopilotChat/0.22.0\r\nAccept: */*\r\nConnection: close\r\n\r\n"
	resp, fail := p.tlsExchangeCtx(ctx, ip, host, req, "GitHub Copilot", 8*1024)
	if fail != "" {
		return false, fail
	}
	return classifyCopilot(resp)
}

func classifyCopilot(resp string) (bool, string) {
	status := httpStatusCode(resp)
	if status == 0 {
		return false, "Malformed HTTP response"
	}
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if isRegionBlocked(resp, status) {
		return false, "Regional Block (GitHub Copilot)"
	}
	if isCloudflareChallenge(resp) || status == 429 {
		return false, "Rate-limited / Challenge (Blocked)"
	}
	isGitHub := strings.Contains(resp, "x-github-request-id") ||
		strings.Contains(resp, "x-github-backend") ||
		strings.Contains(resp, "server: github.com")
	if !isGitHub {
		return false, "Non-GitHub Copilot Gateway"
	}
	if status == 403 {
		return false, "Access Denied by GitHub (403)"
	}
	if status >= 200 && status < 500 {
		return true, "Clean GitHub Copilot Gateway"
	}
	return false, fmt.Sprintf("GitHub Copilot upstream error (HTTP %d)", status)
}

func (p *Prober) checkWindsurf(ctx context.Context, ip string) (bool, string) {
	const host = "windsurf.com"
	req := "GET / HTTP/1.1\r\nHost: " + host + "\r\nUser-Agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64)\r\nAccept: text/html\r\nConnection: close\r\n\r\n"
	resp, fail := p.tlsExchangeCtx(ctx, ip, host, req, "Windsurf", 16*1024)
	if fail != "" {
		return false, fail
	}
	return classifyWindsurf(resp)
}

func classifyWindsurf(resp string) (bool, string) {
	status := httpStatusCode(resp)
	if status == 0 {
		return false, "Malformed HTTP response"
	}
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if isRegionBlocked(resp, status) {
		return false, "Regional Block (Windsurf)"
	}
	if isCloudflareChallenge(resp) || status == 429 || strings.Contains(resp, "x-vercel-mitigated: challenge") {
		return false, "Bot Challenge (Blocked)"
	}
	if status == 403 {
		return false, "Access Denied (403)"
	}
	isWindsurf := strings.Contains(resp, "server: vercel") ||
		strings.Contains(resp, "x-vercel-id") ||
		strings.Contains(resp, "windsurf") ||
		strings.Contains(resp, "codeium")
	if isWindsurf && status >= 200 && status < 400 {
		return true, "Clean Windsurf Gateway"
	}
	return false, "Non-Windsurf Gateway"
}

func (p *Prober) checkGrok(ctx context.Context, ip string) (bool, string) {
	const host = "grok.com"
	req := "GET / HTTP/1.1\r\nHost: " + host + "\r\nUser-Agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36\r\nAccept: text/html\r\nConnection: close\r\n\r\n"
	resp, fail := p.tlsExchangeCtx(ctx, ip, host, req, "Grok", 16*1024)
	if fail != "" {
		return false, fail
	}
	return classifyGrok(resp)
}

func classifyGrok(resp string) (bool, string) {
	status := httpStatusCode(resp)
	if status == 0 {
		return false, "Malformed HTTP response"
	}
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	// Region check must precede challenge detection: xAI's region-block page
	// embeds Cloudflare's passive jsd script under /cdn-cgi/challenge-platform/.
	if isRegionBlocked(resp, status) {
		return false, "Regional Block (xAI)"
	}
	if isCloudflareChallenge(resp) || status == 429 {
		return false, "Cloudflare Captcha Challenge (Blocked)"
	}
	if status == 403 {
		return false, "Access Denied (403)"
	}
	isGrok := strings.Contains(resp, "server: cloudflare") ||
		strings.Contains(resp, "cf-ray") ||
		strings.Contains(resp, "grok")
	if isGrok && status >= 200 && status < 400 {
		return true, "Clean Grok Gateway"
	}
	return false, "Non-Grok Gateway"
}

// tlsExchange dials ip:443, completes a TLS handshake whose certificate must be
// valid for serverName (no InsecureSkipVerify), sends rawReq and returns the
// lowercased response (headers plus up to limit bytes in total). A non-empty
// failure reason is returned when any stage fails.
func (p *Prober) tlsExchangeCtx(ctx context.Context, ip, serverName, rawReq, certLabel string, limit int) (string, string) {
	conn, err := p.dialHostCtx(ctx, ip, serverName)
	if err != nil {
		return "", "TCP Timeout"
	}
	defer conn.Close()

	tlsConn := tls.Client(conn, &tls.Config{ServerName: serverName, MinVersion: tls.VersionTLS12})
	_ = tlsConn.SetDeadline(time.Now().Add(p.Timeout))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return "", fmt.Sprintf("TLS Invalid (Not %s cert)", certLabel)
	}
	defer tlsConn.Close()

	if _, err := tlsConn.Write([]byte(rawReq)); err != nil {
		return "", "HTTP Write error"
	}

	var respBuilder strings.Builder
	buf := make([]byte, 4096)
	for respBuilder.Len() < limit {
		n, err := tlsConn.Read(buf)
		if n > 0 {
			respBuilder.Write(buf[:n])
		}
		if err != nil {
			break
		}
	}
	if respBuilder.Len() == 0 {
		return "", "Empty HTTP response"
	}
	return strings.ToLower(respBuilder.String()), ""
}

// httpStatusCode extracts the numeric status from a raw (lowercased) HTTP/1.x
// response. Returns 0 when the status line is missing or malformed.
func httpStatusCode(resp string) int {
	if !strings.HasPrefix(resp, "http/") {
		return 0
	}
	sp := strings.IndexByte(resp, ' ')
	if sp < 0 || len(resp) < sp+4 {
		return 0
	}
	code := 0
	for _, c := range resp[sp+1 : sp+4] {
		if c < '0' || c > '9' {
			return 0
		}
		code = code*10 + int(c-'0')
	}
	return code
}

// splitHTTP separates raw response headers from the (possibly partial) body.
func splitHTTP(resp string) (head, body string) {
	if idx := strings.Index(resp, "\r\n\r\n"); idx >= 0 {
		return resp[:idx], resp[idx+4:]
	}
	return resp, ""
}

// isProviderStub detects Smart DNS providers that answer with their own stub
// instead of forwarding to the real origin (e.g. comss "direct" placeholder).
// Matches the body only, so headers such as "Location: .../redirect" do not trigger it.
func isProviderStub(resp string) bool {
	if strings.Contains(resp, "comss.one") {
		return true
	}
	if strings.TrimSpace(resp) == "direct" {
		return true
	}
	_, body := splitHTTP(resp)
	b := strings.TrimSpace(body)
	return b == "direct" || strings.HasPrefix(b, "6\r\ndirect\r\n")
}

// isCloudflareChallenge detects interactive/managed bot challenges. The passive
// "/cdn-cgi/challenge-platform/scripts/jsd/" beacon present on ordinary pages is
// intentionally not treated as a challenge.
func isCloudflareChallenge(resp string) bool {
	return strings.Contains(resp, "cf-mitigated: challenge") ||
		strings.Contains(resp, "<title>just a moment") ||
		strings.Contains(resp, "just a moment...") ||
		strings.Contains(resp, "verify you are human") ||
		strings.Contains(resp, "cf_chl_opt") ||
		strings.Contains(resp, "/cdn-cgi/challenge-platform/h/") ||
		strings.Contains(resp, "challenges.cloudflare.com/turnstile/v0/api.js")
}

// isRegionBlocked detects geo-restriction responses from AI vendors.
func isRegionBlocked(resp string, status int) bool {
	if status == 451 {
		return true
	}
	markers := []string{
		"not available in your region",
		"not available in your country",
		"unavailable in your region",
		"app-unavailable-in-region",
		"unsupported_country",
		"unsupported country",
		"region is not supported",
		"country is not supported",
	}
	for _, m := range markers {
		if strings.Contains(resp, m) {
			return true
		}
	}
	return false
}

func getDomainForTarget(target domain.ServiceTarget) string {
	switch target {
	case domain.TargetGemini:
		return "gemini.google.com"
	case domain.TargetClaude:
		return "claude.ai"
	case domain.TargetChatGPT:
		return "chatgpt.com"
	case domain.TargetAntigravity:
		return "daily-cloudcode-pa.googleapis.com"
	case domain.TargetCursor:
		return "cursor.com"
	case domain.TargetCopilot:
		return "api.githubcopilot.com"
	case domain.TargetWindsurf:
		return "windsurf.com"
	case domain.TargetGrok:
		return "grok.com"
	default:
		return "gemini.google.com"
	}
}

// RepresentativeDomain returns the canonical domain used to probe and diagnose
// a concrete AI target (the same domain used for TLS ServerName verification).
func RepresentativeDomain(target domain.ServiceTarget) string {
	return getDomainForTarget(target)
}

// ProbeAllProvidersStream probes each provider concurrently and invokes onProviderDone
// as soon as each provider finishes benchmarking. Limits global network probe concurrency.
// Backward-compatible wrapper around ProbeAllProvidersStreamCtx without cancellation.
func (p *Prober) ProbeAllProvidersStream(
	providersList []domain.Provider,
	targets []domain.ServiceTarget,
	onProviderStart func(provID string),
	onProviderDone func(provID string, results []domain.ProbeResult),
) []domain.ProbeResult {
	var onStart func(provID, provName string)
	if onProviderStart != nil {
		onStart = func(provID, _ string) { onProviderStart(provID) }
	}
	return p.ProbeAllProvidersStreamCtx(context.Background(), providersList, targets, onStart, onProviderDone)
}

// ProbeAllProvidersStreamCtx is the context-aware variant of ProbeAllProvidersStream.
// Cancelling ctx stops probing immediately: no new providers are started, pending
// DNS lookups and probe sockets are abandoned, and onProviderDone is NOT invoked
// for providers interrupted by cancellation. The returned slice contains only
// results of providers that completed before cancellation.
func (p *Prober) ProbeAllProvidersStreamCtx(
	ctx context.Context,
	providersList []domain.Provider,
	targets []domain.ServiceTarget,
	onProviderStart func(provID, provName string),
	onProviderDone func(provID string, results []domain.ProbeResult),
) []domain.ProbeResult {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(targets) == 0 {
		targets = domain.AllServiceTargets
	}

	var allResults []domain.ProbeResult
	var mu sync.Mutex
	var wg sync.WaitGroup

	// Global concurrency limiter for probe socket connections
	probeSem := make(chan struct{}, 25)

	for _, prov := range providersList {
		if ctx.Err() != nil {
			break
		}
		if !prov.Enabled {
			continue
		}

		if onProviderStart != nil {
			onProviderStart(prov.ID, prov.Name)
		}

		wg.Add(1)
		go func(pr domain.Provider) {
			defer wg.Done()

			var provResults []domain.ProbeResult

			// 1. Resolve domain for each target via DoH / DNS
			resolvedMap := make(map[domain.ServiceTarget][]string)
			var lastErr error
			checkPassthrough := pr.Endpoint != "" && (pr.Kind == domain.KindDoH || pr.Kind == domain.KindUDP || pr.Kind == domain.KindDoT)

			for _, t := range targets {
				if ctx.Err() != nil {
					return
				}
				testDomain := getDomainForTarget(t)
				ips, err := resolveViaProviderCtx(ctx, pr, testDomain, p.Timeout)
				if err != nil {
					lastErr = err
				} else {
					if checkPassthrough && len(ips) > 0 {
						if genuineSet, gErr := ResolveGenuineIPs(ctx, testDomain, p.Timeout); gErr == nil && len(genuineSet) > 0 {
							filtered, allPassthrough := FilterPassthroughIPs(ips, genuineSet)
							if allPassthrough {
								lastErr = fmt.Errorf("passthrough: DNS не подменяет %s", testDomain)
								continue
							}
							ips = filtered
						}
					}
					resolvedMap[t] = ips
				}
			}
			if ctx.Err() != nil {
				return
			}

			// 2. Candidate IPs per provider: deduplicated pool of resolved + Gateways (excluding fallback IPs)
			poolSet := make(map[string]bool)
			for _, ips := range resolvedMap {
				for _, ip := range ips {
					ip = strings.TrimSpace(ip)
					if ip != "" {
						poolSet[ip] = true
					}
				}
			}
			for _, gw := range pr.Gateways {
				gw = strings.TrimSpace(gw)
				if gw != "" {
					parsed := net.ParseIP(gw)
					if parsed != nil && !IsFilteredGatewayIP(parsed) {
						poolSet[gw] = true
					}
				}
			}

			// If no candidates found, emit failure results for targets
			if len(poolSet) == 0 {
				reason := "Нет доступных шлюзов"
				if lastErr != nil {
					reason = fmt.Sprintf("DoH ошибка: %v", lastErr)
				}
				for _, t := range targets {
					r := domain.ProbeResult{
						ProviderID:   pr.ID,
						ProviderName: pr.Name,
						IP:           "",
						LatencyMs:    9999,
						IsClean:      false,
						Reason:       reason,
						Target:       t,
					}
					provResults = append(provResults, r)
				}
			} else {
				// Probe each candidate IP against relevant targets
				var pWg sync.WaitGroup
				var pMu sync.Mutex

			candidates:
				for ip := range poolSet {
					for _, t := range targets {
						if ctx.Err() != nil {
							break candidates
						}
						pWg.Add(1)
						go func(candIP string, target domain.ServiceTarget) {
							defer pWg.Done()
							select {
							case probeSem <- struct{}{}:
							case <-ctx.Done():
								return
							}
							defer func() { <-probeSem }()
							if ctx.Err() != nil {
								return
							}

							r := p.ProbeTargetIPCtx(ctx, candIP, target)
							if ctx.Err() != nil {
								return
							}
							r.ProviderID = pr.ID
							r.ProviderName = pr.Name

							pMu.Lock()
							provResults = append(provResults, r)
							pMu.Unlock()
						}(ip, t)
					}
				}
				pWg.Wait()
			}

			if ctx.Err() != nil {
				return
			}

			if onProviderDone != nil {
				onProviderDone(pr.ID, provResults)
			}

			mu.Lock()
			allResults = append(allResults, provResults...)
			mu.Unlock()
		}(prov)
	}

	wg.Wait()
	return allResults
}

// ProbeAllProviders concurrently benchmarks all providers for a target (backward compatibility).
func (p *Prober) ProbeAllProviders(providersList []domain.Provider, target domain.ServiceTarget) []domain.ProbeResult {
	var targets []domain.ServiceTarget
	if target == "" || target == domain.TargetAll {
		targets = domain.AllServiceTargets
	} else {
		targets = []domain.ServiceTarget{target}
	}
	return p.ProbeAllProvidersStream(providersList, targets, nil, nil)
}

// VerifyActiveRoutes quickly tests only the active IPs configured in routes.
func (p *Prober) VerifyActiveRoutes(routes map[domain.ServiceTarget]domain.ServiceRoute) []domain.ProbeResult {
	var results []domain.ProbeResult
	var mu sync.Mutex
	var wg sync.WaitGroup

	for t, r := range routes {
		if !r.Enabled || strings.TrimSpace(r.IP) == "" {
			continue
		}
		wg.Add(1)
		go func(target domain.ServiceTarget, route domain.ServiceRoute) {
			defer wg.Done()
			res := p.ProbeTargetIP(route.IP, target)
			res.ProviderID = route.ProviderID
			res.ProviderName = route.ProviderName

			mu.Lock()
			results = append(results, res)
			mu.Unlock()
		}(t, r)
	}

	wg.Wait()
	return results
}
