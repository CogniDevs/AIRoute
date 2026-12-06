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
		targetHost := ip
		if net.ParseIP(ip) == nil && serverName != "" {
			targetHost = serverName
		}
		conn, err = d.DialContext(ctx, "tcp", net.JoinHostPort(targetHost, "443"))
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
	req := "GET /app HTTP/1.1\r\nHost: gemini.google.com\r\nUser-Agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64)\r\nConnection: close\r\n\r\n"
	resp, fail := p.tlsExchangeCtx(ctx, ip, "gemini.google.com", req, "Google", 32*1024)
	if fail != "" {
		return false, fail
	}

	status := httpStatusCode(resp)
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if isRegionBlocked(resp, status) {
		return false, "Regional Block (Google Gemini)"
	}
	if isRateLimitedOrUnusual(resp, status) ||
		strings.Contains(resp, "recaptcha") || strings.Contains(resp, "cf-mitigated: challenge") {
		return false, "Rate Limited / Unusual Traffic (429 / Captcha)"
	}
	if status == 301 || status == 302 || status == 307 || status == 308 {
		loc := extractHeader(resp, "location")
		switch {
		case strings.Contains(loc, "/sorry/"):
			return false, "Rate Limited / Unusual Traffic (429 / Captcha)"
		case strings.Contains(loc, "faq") || strings.Contains(loc, "support.google.com") ||
			strings.Contains(loc, "unavailable") || strings.Contains(loc, "region") ||
			strings.Contains(loc, "country") || strings.Contains(loc, "not-available"):
			return false, "Regional Block (Google Gemini)"
		case !strings.Contains(loc, "accounts.google.com"):
			return false, "Rate Limited / Unusual Traffic (429 / Captcha)"
		}
	}

	isGoogle := strings.Contains(resp, "bardchatui") ||
		strings.Contains(resp, "boq-bard-web") ||
		strings.Contains(resp, "server: esf") ||
		strings.Contains(resp, "server: scaffolding")

	if !isGoogle && status != 200 && status != 302 {
		return false, "Not a recognized Gemini gateway"
	}

	// Web /app often returns a generic shell or login redirect even from geo-blocked IPs;
	// verify actual Google AI GeoIP enforcement and critical Gemini subdomains in parallel.
	type subCheck struct {
		ok     bool
		reason string
	}
	subResults := make([]subCheck, 3)
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		ok, reason := p.checkGoogleGeoAPI(ctx, ip, "Google Gemini")
		subResults[0] = subCheck{ok, reason}
	}()
	go func() {
		defer wg.Done()
		ok, reason := p.checkTLSGoogleHost(ctx, ip, "aistudio.google.com", "Google AI Studio", "Google Gemini")
		subResults[1] = subCheck{ok, reason}
	}()
	go func() {
		defer wg.Done()
		ok, reason := p.checkTLSGoogleHost(ctx, ip, "geminiweb-pa.clients6.google.com", "Gemini API", "Google Gemini")
		subResults[2] = subCheck{ok, reason}
	}()
	wg.Wait()

	for _, r := range subResults {
		if !r.ok {
			return false, r.reason
		}
	}

	return true, "Clean Gemini Gateway"
}

func (p *Prober) checkTLSGoogleHost(ctx context.Context, ip, host, certLabel, serviceLabel string) (bool, string) {
	req := "GET / HTTP/1.1\r\nHost: " + host + "\r\nUser-Agent: AIRoute/0.3\r\nConnection: close\r\n\r\n"
	resp, fail := p.tlsExchangeCtx(ctx, ip, host, req, certLabel, 8*1024)
	if fail != "" {
		return false, fail
	}
	status := httpStatusCode(resp)
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if isRegionBlocked(resp, status) {
		return false, fmt.Sprintf("Regional Block (%s)", serviceLabel)
	}
	if isRateLimitedOrUnusual(resp, status) {
		return false, "Rate Limited / Unusual Traffic (429 / Captcha)"
	}
	if status == 0 {
		return false, "Malformed HTTP response"
	}
	return true, ""
}

func (p *Prober) checkGoogleGeoAPI(ctx context.Context, ip, serviceLabel string) (bool, string) {
	const host = "generativelanguage.googleapis.com"
	req := "GET /v1beta/models?key=AIzaSyInvalidKeyCheck000000000000000000 HTTP/1.1\r\nHost: " + host + "\r\nUser-Agent: AIRoute/0.3\r\nConnection: close\r\n\r\n"
	resp, fail := p.tlsExchangeCtx(ctx, ip, host, req, "Google AI API", 8*1024)
	if fail != "" {
		return false, fail
	}
	status := httpStatusCode(resp)
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if isRegionBlocked(resp, status) {
		return false, fmt.Sprintf("Regional Block (%s)", serviceLabel)
	}
	if isRateLimitedOrUnusual(resp, status) {
		return false, "Rate Limited / Unusual Traffic (429 / Captcha)"
	}

	// In direct/system or full-proxy mode (not Smart Hosts IP), Google API returns
	// 400/401 before GeoIP enforcement; verify egress country via Cloudflare trace.
	if p.DialAddr != nil || net.ParseIP(ip) == nil {
		if loc := p.checkCloudflareTraceLoc(ctx, ip); isGoogleBlockedCountry(loc) {
			return false, fmt.Sprintf("Regional Block (%s, %s)", serviceLabel, strings.ToUpper(loc))
		}
	}
	return true, ""
}

func (p *Prober) checkCloudflareTraceLoc(ctx context.Context, ip string) string {
	traceCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	const host = "www.cloudflare.com"
	req := "GET /cdn-cgi/trace HTTP/1.1\r\nHost: " + host + "\r\nUser-Agent: AIRoute/0.3\r\nConnection: close\r\n\r\n"
	resp, fail := p.tlsExchangeCtx(traceCtx, ip, host, req, "Cloudflare", 4*1024)
	if fail != "" {
		return ""
	}
	return parseCloudflareTraceLoc(resp)
}

func parseCloudflareTraceLoc(resp string) string {
	_, body := splitHTTP(resp)
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "loc=") {
			return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, "loc=")))
		}
	}
	return ""
}

func isGoogleBlockedCountry(loc string) bool {
	switch strings.ToLower(strings.TrimSpace(loc)) {
	case "ru", "by", "cn", "hk", "mo", "ir", "kp", "sy", "cu":
		return true
	default:
		return false
	}
}

func (p *Prober) checkClaude(ctx context.Context, ip string) (bool, string) {
	req := "GET / HTTP/1.1\r\nHost: claude.ai\r\nUser-Agent: Mozilla/5.0\r\nConnection: close\r\n\r\n"
	resp, fail := p.tlsExchangeCtx(ctx, ip, "claude.ai", req, "Claude", 8*1024)
	if fail != "" {
		return false, fail
	}

	status := httpStatusCode(resp)
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if isRegionBlocked(resp, status) {
		return false, "Regional Block (Anthropic)"
	}
	if isRateLimitedOrUnusual(resp, status) {
		return false, "Rate Limited / Unusual Traffic (429)"
	}
	if isCloudflareChallenge(resp) || status == 403 {
		return false, "Cloudflare Captcha Challenge (Blocked)"
	}
	if strings.Contains(resp, "server: cloudflare") || strings.Contains(resp, "cf-ray") {
		return true, "Clean Claude Cloudflare Gateway"
	}

	return false, "Non-Cloudflare Response"
}

func (p *Prober) checkChatGPT(ctx context.Context, ip string) (bool, string) {
	req := "GET / HTTP/1.1\r\nHost: chatgpt.com\r\nUser-Agent: Mozilla/5.0\r\nConnection: close\r\n\r\n"
	resp, fail := p.tlsExchangeCtx(ctx, ip, "chatgpt.com", req, "ChatGPT", 8*1024)
	if fail != "" {
		return false, fail
	}

	status := httpStatusCode(resp)
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if isRegionBlocked(resp, status) || strings.Contains(resp, "unable to load site") || strings.Contains(resp, "vpn") {
		return false, "OpenAI Region/VPN Block"
	}
	if isRateLimitedOrUnusual(resp, status) {
		return false, "Rate Limited / Unusual Traffic (429)"
	}
	if isCloudflareChallenge(resp) || status == 403 {
		return false, "Cloudflare Captcha Challenge (Blocked)"
	}
	if strings.Contains(resp, "chatgpt") || strings.Contains(resp, "oai-did") || strings.Contains(resp, "cf-ray") || strings.Contains(resp, "server: cloudflare") {
		return true, "Clean ChatGPT Gateway"
	}

	return false, "Non-OpenAI Gateway"
}

func (p *Prober) checkAntigravity(ctx context.Context, ip string) (bool, string) {
	type subCheck struct {
		ok     bool
		reason string
	}
	extraHosts := []string{
		"antigravity-pa.googleapis.com",
		"antigravity.googleapis.com",
		"cloudaicompanion.googleapis.com",
		"aiplatform.googleapis.com",
	}
	results := make([]subCheck, 3+len(extraHosts))
	var wg sync.WaitGroup

	checkCloudCode := func(idx int, host string) {
		defer wg.Done()
		req := "POST /v1internal:loadCodeAssist HTTP/1.1\r\nHost: " + host + "\r\nContent-Type: application/json\r\nContent-Length: 2\r\nUser-Agent: Antigravity\r\nConnection: close\r\n\r\n{}"
		resp, fail := p.tlsExchangeCtx(ctx, ip, host, req, "Google CloudCode", 8*1024)
		if fail != "" {
			results[idx] = subCheck{false, fail}
			return
		}
		status := httpStatusCode(resp)
		if isProviderStub(resp) {
			results[idx] = subCheck{false, "Provider Stub (Not a proxy)"}
			return
		}
		if isRegionBlocked(resp, status) {
			results[idx] = subCheck{false, "Regional Block (Google CloudCode)"}
			return
		}
		if isRateLimitedOrUnusual(resp, status) {
			results[idx] = subCheck{false, "Rate Limited / Unusual Traffic (429)"}
			return
		}
		if (status == 401 || status == 403) &&
			(strings.Contains(resp, "cloudcode") || strings.Contains(resp, "google") || strings.Contains(resp, "unauthenticated") || strings.Contains(resp, "loadcodeassist")) {
			results[idx] = subCheck{true, ""}
			return
		}
		results[idx] = subCheck{false, "CloudCode endpoint rejected or filtered"}
	}

	wg.Add(3 + len(extraHosts))
	go checkCloudCode(0, "daily-cloudcode-pa.googleapis.com")
	go checkCloudCode(1, "cloudcode-pa.googleapis.com")
	go func() {
		defer wg.Done()
		ok, reason := p.checkGoogleGeoAPI(ctx, ip, "Google Antigravity")
		results[2] = subCheck{ok, reason}
	}()
	for i, h := range extraHosts {
		go func(idx int, host string) {
			defer wg.Done()
			ok, reason := p.checkTLSGoogleHost(ctx, ip, host, "Google Antigravity", "Google Antigravity")
			results[idx] = subCheck{ok, reason}
		}(3+i, h)
	}
	wg.Wait()

	// Surface GeoIP / rate-limit / stub blocks before generic endpoint errors.
	if !results[2].ok {
		return false, results[2].reason
	}
	for i := 0; i < len(results); i++ {
		if i != 2 && !results[i].ok {
			return false, results[i].reason
		}
	}
	return true, "Clean Antigravity CloudCode Gateway"
}

func (p *Prober) checkCursor(ctx context.Context, ip string) (bool, string) {
	req := "GET / HTTP/1.1\r\nHost: cursor.com\r\nUser-Agent: Mozilla/5.0\r\nConnection: close\r\n\r\n"
	resp, fail := p.tlsExchangeCtx(ctx, ip, "cursor.com", req, "Cursor", 8*1024)
	if fail != "" {
		return false, fail
	}

	status := httpStatusCode(resp)
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if isRegionBlocked(resp, status) {
		return false, "Regional Block (Cursor)"
	}
	if isRateLimitedOrUnusual(resp, status) {
		return false, "Rate Limited / Unusual Traffic (429)"
	}
	if isCloudflareChallenge(resp) || status == 403 {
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
	if ok, reason := classifyCopilot(resp); !ok {
		return false, reason
	}

	// /_ping is a healthcheck that does not enforce geo-restrictions; verify /chat/completions.
	apiReq := "POST /chat/completions HTTP/1.1\r\nHost: " + host + "\r\nUser-Agent: GitHubCopilotChat/0.22.0\r\nContent-Type: application/json\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}"
	apiResp, apiFail := p.tlsExchangeCtx(ctx, ip, host, apiReq, "GitHub Copilot", 8*1024)
	if apiFail != "" {
		return false, apiFail
	}
	return classifyCopilotCompletions(apiResp)
}

func classifyCopilotCompletions(resp string) (bool, string) {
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
	if status == 403 {
		return false, "Regional Block / Access Denied (GitHub 403)"
	}
	if status == 401 || status == 400 || (status >= 200 && status < 400) {
		return true, "Clean GitHub Copilot Gateway"
	}
	return false, fmt.Sprintf("GitHub Copilot upstream error (HTTP %d)", status)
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
	resp, fail := p.tlsExchangeCtx(ctx, ip, host, req, "Grok", 32*1024)
	if fail != "" {
		return false, fail
	}
	if ok, reason := classifyGrok(resp); !ok {
		return false, reason
	}

	// grok.com / can serve a static SPA shell; verify GeoIP on api.x.ai as well.
	const apiHost = "api.x.ai"
	apiReq := "GET /v1/models HTTP/1.1\r\nHost: " + apiHost + "\r\nUser-Agent: AIRoute/0.3\r\nAccept: application/json\r\nConnection: close\r\n\r\n"
	apiResp, apiFail := p.tlsExchangeCtx(ctx, ip, apiHost, apiReq, "xAI API", 8*1024)
	if apiFail != "" {
		return false, apiFail
	}
	return classifyXAIAPI(apiResp)
}

func classifyXAIAPI(resp string) (bool, string) {
	status := httpStatusCode(resp)
	if status == 0 {
		return false, "Malformed HTTP response"
	}
	if isProviderStub(resp) {
		return false, "Provider Stub (Not a proxy)"
	}
	if isRegionBlocked(resp, status) {
		return false, "Regional Block (xAI)"
	}
	if isCloudflareChallenge(resp) || status == 429 {
		return false, "Cloudflare Captcha Challenge (Blocked)"
	}
	if status == 403 {
		return false, "Regional Block / Access Denied (xAI 403)"
	}
	if status == 401 || status == 400 || (status >= 200 && status < 400) {
		return true, "Clean Grok Gateway"
	}
	return false, "Non-Grok Gateway"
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

// extractHeader returns the lowercased value of the named HTTP header from a
// lowercased raw HTTP response, or "" when absent.
func extractHeader(resp, name string) string {
	head, _ := splitHTTP(resp)
	prefix := strings.ToLower(name) + ":"
	for _, line := range strings.Split(head, "\r\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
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
		"not available in your",
		"unavailable in your region",
		"unavailable in your",
		"not supported in your",
		"service is unavailable in",
		"app-unavailable-in-region",
		"unsupported_country",
		"unsupported country",
		"region is not supported",
		"country is not supported",
		"user location is not supported",
		"location is not supported",
		"unsupported_location",
		"gemini isn't available",
		"gemini is not available",
		"blocked in your country",
		"blocked in your region",
		"restricted in your",
		"access from your location is",
		"not eligible",
	}
	for _, m := range markers {
		if strings.Contains(resp, m) {
			return true
		}
	}
	return false
}

func isRateLimitedOrUnusual(resp string, status int) bool {
	if status == 429 {
		return true
	}
	markers := []string{
		"resource_exhausted",
		"too many requests",
		"rate limit",
		"/sorry/",
		"unusual traffic",
		"suspicious activity",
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
