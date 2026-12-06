package proxy

import (
	"net"
	"strings"
	"testing"
	"time"

	"airoute/internal/domain"
)

func TestUpstreamPoolStrategiesAndCooldown(t *testing.T) {
	pool := NewUpstreamPool()
	norm, err := pool.Set([]string{
		"socks5h://u1:p1@10.0.0.1:1080",
		"http://u2:p2@10.0.0.2:8080",
		"10.0.0.3:1080",
	})
	if err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if len(norm) != 3 {
		t.Fatalf("expected 3 normalized upstreams, got %d", len(norm))
	}

	// HA picks first available by priority.
	cands := pool.OrderedCandidates("claude.ai")
	if cands[0] != norm[0] {
		t.Fatalf("HA expected %s first, got %s", norm[0], cands[0])
	}

	// LHA switches only when latency advantage exceeds 50ms tolerance.
	pool.SetStrategy(StrategyLHA)
	pool.RecordSuccess(norm[0], 120)
	pool.RecordSuccess(norm[1], 90) // diff 30ms <= 50ms -> keep norm[0]
	if got := pool.OrderedCandidates("claude.ai")[0]; got != norm[0] {
		t.Fatalf("LHA within tolerance should keep %s, got %s", norm[0], got)
	}
	pool.RecordSuccess(norm[2], 30) // diff 90ms > 50ms -> switch to norm[2]
	if got := pool.OrderedCandidates("claude.ai")[0]; got != norm[2] {
		t.Fatalf("LHA beyond tolerance should switch to %s, got %s", norm[2], got)
	}

	// Failure puts node in cooldown and moves it to the back.
	cd := pool.RecordFailure(norm[2])
	if cd < 5*time.Second {
		t.Fatalf("expected >=5s cooldown, got %v", cd)
	}
	cands = pool.OrderedCandidates("claude.ai")
	if cands[0] == norm[2] || cands[len(cands)-1] != norm[2] {
		t.Fatalf("failed node %s should be demoted to end, got %v", norm[2], cands)
	}

	// DH consistently maps same host to same healthy upstream.
	pool.SetStrategy(StrategyDH)
	first := pool.OrderedCandidates("api.openai.com")[0]
	for i := 0; i < 5; i++ {
		if got := pool.OrderedCandidates("api.openai.com")[0]; got != first {
			t.Fatalf("DH inconsistent for same host: %s vs %s", first, got)
		}
	}
}

func TestEventRingRedactsCredentialsAndBoundsSize(t *testing.T) {
	ring := NewEventRing()
	for i := 0; i < maxProxyEvents+25; i++ {
		ring.Add("upstream_failover", "gemini.google.com", "socks5h://alice:secret123@1.2.3.4:1080", "timeout")
	}
	events := ring.List(0)
	if len(events) != maxProxyEvents {
		t.Fatalf("expected %d bounded events, got %d", maxProxyEvents, len(events))
	}
	if strings.Contains(events[0].Route, "secret123") {
		t.Fatalf("expected credentials to be redacted, got %q", events[0].Route)
	}
	if !strings.Contains(events[0].Route, "alice:xxxxx@1.2.3.4:1080") {
		t.Fatalf("unexpected redacted format: %q", events[0].Route)
	}
}

func TestServerClosesStaleTunnelsOnRouteUpdate(t *testing.T) {
	srv := NewServer()
	c1, c2 := net.Pipe()
	defer c2.Close()

	srv.trackTunnel("gemini.google.com", "ip:1.2.3.4", func() { _ = c1.Close() })
	srv.UpdateRoutes(map[domain.ServiceTarget]domain.ServiceRoute{
		domain.TargetGemini: {Target: domain.TargetGemini, Enabled: true, IP: "5.6.7.8"},
	})

	_ = c2.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 1)
	if _, err := c2.Read(buf); err == nil {
		t.Fatalf("expected tracked tunnel to be closed after UpdateRoutes")
	}
}
