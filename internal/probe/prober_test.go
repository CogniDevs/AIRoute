package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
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
