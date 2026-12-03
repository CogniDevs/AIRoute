package singleinstance

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAcquireAndSecondInstanceSignal(t *testing.T) {
	dir := t.TempDir()

	var showCount atomic.Int32
	shown := make(chan struct{}, 4)

	inst, acquired, err := AcquireInDir(dir, "airoute-test", func() {
		showCount.Add(1)
		shown <- struct{}{}
	})
	if err != nil {
		t.Fatalf("first AcquireInDir failed: %v", err)
	}
	if !acquired || inst == nil {
		t.Fatalf("expected first instance to acquire lock (acquired=%v, inst=%v)", acquired, inst)
	}
	defer func() {
		if err := inst.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}
	}()

	// Second instance must not acquire lock, must signal first instance, and return nil error.
	inst2, acquired2, err := AcquireInDir(dir, "airoute-test", func() {
		t.Error("second instance onShow should never be called")
	})
	if err != nil {
		t.Fatalf("second AcquireInDir failed: %v", err)
	}
	if acquired2 || inst2 != nil {
		t.Fatalf("expected second instance not to acquire lock (acquired=%v, inst=%v)", acquired2, inst2)
	}

	select {
	case <-shown:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first instance onShow callback")
	}

	// Third launch also signals first instance cleanly.
	inst3, acquired3, err := AcquireInDir(dir, "airoute-test", nil)
	if err != nil {
		t.Fatalf("third AcquireInDir failed: %v", err)
	}
	if acquired3 || inst3 != nil {
		t.Fatalf("expected third instance not to acquire lock")
	}

	select {
	case <-shown:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second onShow callback")
	}

	if got := showCount.Load(); got != 2 {
		t.Fatalf("expected showCount=2, got %d", got)
	}
}

func TestReleaseOnCloseAllowsReacquire(t *testing.T) {
	dir := t.TempDir()

	inst1, acquired, err := AcquireInDir(dir, "airoute-reacquire", nil)
	if err != nil || !acquired || inst1 == nil {
		t.Fatalf("first AcquireInDir failed: acquired=%v err=%v", acquired, err)
	}

	if err := inst1.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	// Idempotent close and nil close must be safe.
	if err := inst1.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
	var nilInst *Instance
	if err := nilInst.Close(); err != nil {
		t.Fatalf("nil Close failed: %v", err)
	}

	inst2, acquired2, err := AcquireInDir(dir, "airoute-reacquire", nil)
	if err != nil || !acquired2 || inst2 == nil {
		t.Fatalf("re-acquire after Close failed: acquired=%v err=%v", acquired2, err)
	}
	if err := inst2.Close(); err != nil {
		t.Fatalf("inst2 Close failed: %v", err)
	}
}

func TestConcurrentLaunch(t *testing.T) {
	dir := t.TempDir()
	const workers = 10

	var showCount atomic.Int32
	var acquiredCount atomic.Int32
	var startGate sync.WaitGroup
	startGate.Add(1)

	var wg sync.WaitGroup
	var mu sync.Mutex
	var winner *Instance
	errs := make([]error, 0)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			startGate.Wait()

			inst, acquired, err := AcquireInDir(dir, "airoute-concurrent", func() {
				showCount.Add(1)
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			if acquired {
				acquiredCount.Add(1)
				winner = inst
			}
		}()
	}

	startGate.Done()
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("unexpected errors during concurrent launch: %v", errs)
	}
	if got := acquiredCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 winner, got %d", got)
	}
	if winner == nil {
		t.Fatal("expected non-nil winning instance")
	}
	defer func() {
		_ = winner.Close()
	}()

	deadline := time.Now().Add(2 * time.Second)
	for showCount.Load() < workers-1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := showCount.Load(); got != workers-1 {
		t.Fatalf("expected %d show signals, got %d", workers-1, got)
	}
}

func TestEmptyAppID(t *testing.T) {
	dir := t.TempDir()
	inst, acquired, err := AcquireInDir(dir, "   ", nil)
	if err == nil || acquired || inst != nil {
		t.Fatalf("expected error for empty appID, got inst=%v acquired=%v err=%v", inst, acquired, err)
	}
}

func TestCrashRecoveryWithStaleFiles(t *testing.T) {
	dir := t.TempDir()
	const appID = "airoute-crash"

	// Obtain a guaranteed-dead loopback address.
	deadLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to allocate ephemeral port: %v", err)
	}
	deadAddr := deadLn.Addr().String()
	_ = deadLn.Close()

	// Pre-populate stale .lock (unlocked) and dead-port .addr files as if a prior process crashed.
	if err := os.WriteFile(filepath.Join(dir, appID+".lock"), nil, 0600); err != nil {
		t.Fatalf("write stale lock: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, appID+".addr"), []byte(deadAddr+" deadtoken\n"), 0600); err != nil {
		t.Fatalf("write stale addr: %v", err)
	}

	shown := make(chan struct{}, 1)
	inst, acquired, err := AcquireInDir(dir, appID, func() {
		shown <- struct{}{}
	})
	if err != nil || !acquired || inst == nil {
		t.Fatalf("expected recovery AcquireInDir to succeed, got acquired=%v err=%v", acquired, err)
	}
	defer func() {
		_ = inst.Close()
	}()

	// A subsequent launch must signal the recovered primary instance.
	inst2, acquired2, err := AcquireInDir(dir, appID, nil)
	if err != nil || acquired2 || inst2 != nil {
		t.Fatalf("expected second AcquireInDir to signal recovered instance, got acquired=%v err=%v", acquired2, err)
	}

	select {
	case <-shown:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for recovered instance onShow callback")
	}
}

func TestInvalidTokenRejected(t *testing.T) {
	dir := t.TempDir()
	var called atomic.Int32

	inst, acquired, err := AcquireInDir(dir, "airoute-token", func() {
		called.Add(1)
	})
	if err != nil || !acquired || inst == nil {
		t.Fatalf("AcquireInDir failed: acquired=%v err=%v", acquired, err)
	}
	defer func() {
		_ = inst.Close()
	}()

	conn, err := net.DialTimeout("tcp", inst.ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatalf("dial ipc failed: %v", err)
	}
	_, _ = fmt.Fprintf(conn, "SHOW wrongtoken\n")
	buf := make([]byte, 32)
	_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	n, _ := conn.Read(buf)
	_ = conn.Close()

	if n > 0 {
		t.Fatalf("expected no OK response for invalid token, got %q", string(buf[:n]))
	}
	time.Sleep(50 * time.Millisecond)
	if got := called.Load(); got != 0 {
		t.Fatalf("expected onShow not to be called for invalid token, got %d", got)
	}
}
