package probe

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"airoute/internal/domain"
)

func TestProbeTargetIPCtx_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := NewProber(5 * time.Second)
	start := time.Now()
	r := p.ProbeTargetIPCtx(ctx, "192.0.2.1", domain.TargetGemini)
	if time.Since(start) > 200*time.Millisecond {
		t.Fatalf("cancelled probe took too long: %v", time.Since(start))
	}
	if r.IsClean || r.Reason != ReasonCancelled || r.Target != domain.TargetGemini {
		t.Errorf("unexpected result: %+v", r)
	}
}

func TestProbeAllProvidersStreamCtx_CancelStopsImmediately(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	provs := []domain.Provider{
		{ID: "hang1", Name: "Hang 1", Kind: domain.KindDoH, Endpoint: srv.URL + "/dns-query", Enabled: true},
		{ID: "hang2", Name: "Hang 2", Kind: domain.KindDoH, Endpoint: srv.URL + "/dns-query", Enabled: true},
		{ID: "off", Name: "Disabled", Kind: domain.KindDoH, Endpoint: srv.URL, Enabled: false},
	}

	p := NewProber(10 * time.Second)
	ctx, cancel := context.WithCancel(context.Background())

	var started, done atomic.Int32
	var gotName atomic.Value
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	results := p.ProbeAllProvidersStreamCtx(ctx, provs, []domain.ServiceTarget{domain.TargetGemini, domain.TargetClaude},
		func(id, name string) {
			started.Add(1)
			if id == "hang1" {
				gotName.Store(name)
			}
		},
		func(id string, res []domain.ProbeResult) { done.Add(1) },
	)
	elapsed := time.Since(start)

	if elapsed > 2*time.Second {
		t.Fatalf("cancellation did not stop probing promptly: %v", elapsed)
	}
	if started.Load() != 2 {
		t.Errorf("expected 2 started providers, got %d", started.Load())
	}
	if n, _ := gotName.Load().(string); n != "Hang 1" {
		t.Errorf("onProviderStart did not receive provider name, got %q", n)
	}
	if done.Load() != 0 {
		t.Errorf("onProviderDone must not fire for cancelled providers, got %d", done.Load())
	}
	if len(results) != 0 {
		t.Errorf("expected no results after cancellation, got %d", len(results))
	}
}

func TestProbeAllProvidersStream_WrapperAdaptsOnStart(t *testing.T) {
	p := NewProber(time.Second)
	var ids []string
	// Disabled-only list: wrapper must not call callbacks and must return quickly.
	res := p.ProbeAllProvidersStream([]domain.Provider{{ID: "x", Enabled: false}}, nil,
		func(id string) { ids = append(ids, id) }, nil)
	if len(res) != 0 || len(ids) != 0 {
		t.Errorf("unexpected res=%v ids=%v", res, ids)
	}
}

func TestProbeProxyTargetsCtx_UsesTargetHostnames(t *testing.T) {
	p := NewProber(2 * time.Second)
	var mu sync.Mutex
	seen := make(map[string]bool)

	dialFn := func(ctx context.Context, addr string) (net.Conn, error) {
		mu.Lock()
		seen[addr] = true
		mu.Unlock()
		return nil, errors.New("mock dial failure")
	}

	targets := []domain.ServiceTarget{domain.TargetClaude, domain.TargetChatGPT}
	results := p.ProbeProxyTargetsCtx(context.Background(), dialFn, "socks5h://127.0.0.1:1080", targets)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	for _, r := range results {
		if r.ProviderID != "upstream-proxy" || r.ProviderName != "socks5h://127.0.0.1:1080" {
			t.Errorf("unexpected provider metadata: %+v", r)
		}
		if r.IsClean {
			t.Errorf("expected failed probe on mock dial error, got clean: %+v", r)
		}
	}
	if !seen["claude.ai:443"] || !seen["chatgpt.com:443"] {
		t.Errorf("expected claude.ai:443 and chatgpt.com:443 to be dialed, got %v", seen)
	}
}

func TestProbeProxyTargetsCtx_MeasuresDialLatency(t *testing.T) {
	p := NewProber(2 * time.Second)
	dialFn := func(ctx context.Context, addr string) (net.Conn, error) {
		time.Sleep(25 * time.Millisecond)
		clientConn, serverConn := net.Pipe()
		go func() {
			defer serverConn.Close()
			// Stall TLS handshake intentionally to ensure LatencyMs reflects dialFn, not slow TLS/HTTP.
			time.Sleep(150 * time.Millisecond)
		}()
		return clientConn, nil
	}

	targets := []domain.ServiceTarget{domain.TargetGemini}
	results := p.ProbeProxyTargetsCtx(context.Background(), dialFn, "socks5h://127.0.0.1:1080", targets)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].LatencyMs < 15 || results[0].LatencyMs >= 130 {
		t.Errorf("expected LatencyMs to reflect ~25ms dial latency rather than 150ms+ TLS stall, got %dms", results[0].LatencyMs)
	}
}

func TestRegionBlockAndRateLimitDetection(t *testing.T) {
	if !isRegionBlocked("http/1.1 403 forbidden\r\n\r\n{\"reason\": \"unsupported_location\"}", 403) {
		t.Fatal("expected unsupported_location to trigger region block")
	}
	if !isRegionBlocked("http/1.1 400 bad request\r\n\r\nuser location is not supported for the api use", 400) {
		t.Fatal("expected user location is not supported to trigger region block")
	}
	if isRegionBlocked("http/1.1 200 ok\r\n\r\nok", 200) {
		t.Fatal("did not expect 200 ok to trigger region block")
	}

	if !isRateLimitedOrUnusual("http/1.1 429 too many requests\r\n\r\n", 429) {
		t.Fatal("expected HTTP 429 to trigger rate limit detection")
	}
	if !isRateLimitedOrUnusual("http/1.1 200 ok\r\n\r\nunusual traffic from your computer network", 200) {
		t.Fatal("expected unusual traffic body to trigger rate limit detection")
	}
	if !isRegionBlocked("http/1.1 200 ok\r\n\r\ngemini isn't available in your country", 200) {
		t.Fatal("expected gemini isn't available to trigger region block")
	}
	if got := extractHeader("http/1.1 302 found\r\nlocation: https://gemini.google.com/faq\r\n\r\n", "location"); got != "https://gemini.google.com/faq" {
		t.Fatalf("unexpected location header: %q", got)
	}
}

func TestClassifyCopilotCompletionsAndXAIAPI(t *testing.T) {
	if ok, _ := classifyCopilotCompletions("http/1.1 401 unauthorized\r\n\r\nunauthorized"); !ok {
		t.Fatal("expected 401 unauthorized on copilot completions to pass geo check")
	}
	if ok, reason := classifyCopilotCompletions("http/1.1 403 forbidden\r\n\r\naccess denied"); ok || reason == "" {
		t.Fatal("expected 403 on copilot completions to fail")
	}
	if ok, _ := classifyXAIAPI("http/1.1 401 unauthorized\r\n\r\n{\"error\":\"missing auth\"}"); !ok {
		t.Fatal("expected 401 unauthorized on api.x.ai to pass geo check")
	}
	if ok, reason := classifyXAIAPI("http/1.1 403 forbidden\r\n\r\nnot available in your region"); ok || reason == "" {
		t.Fatal("expected 403 region block on api.x.ai to fail")
	}
}

func TestCloudflareTraceLocParsing(t *testing.T) {
	raw := "http/1.1 200 ok\r\ncontent-type: text/plain\r\n\r\nfl=123f45\nip=1.2.3.4\nloc=ru\ntls=tlsv1.3\n"
	loc := parseCloudflareTraceLoc(raw)
	if loc != "ru" {
		t.Fatalf("expected loc=ru, got %q", loc)
	}
	if !isGoogleBlockedCountry(loc) {
		t.Fatal("expected ru to be marked as Google-blocked country")
	}
	if isGoogleBlockedCountry("de") {
		t.Fatal("did not expect de to be marked as Google-blocked country")
	}
}
