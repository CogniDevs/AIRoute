package providers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"airoute/internal/domain"
)

func TestProvidersManager_CustomAddRemove(t *testing.T) {
	tmpDir := t.TempDir()
	cfgFile := filepath.Join(tmpDir, "custom.json")

	mgr := &Manager{
		providers: append([]domain.Provider(nil), defaultProviders...),
		cfgPath:   cfgFile,
	}

	initialLen := len(mgr.GetAll())
	if initialLen == 0 {
		t.Fatal("expected default providers to be loaded")
	}

	// 1. Add custom provider
	customP := domain.Provider{
		ID:       "custom-dns-test",
		Name:     "My Private DoH",
		Kind:     domain.KindDoH,
		Endpoint: "https://my.dns.example/dns-query",
		Enabled:  true,
	}

	if err := mgr.Add(customP); err != nil {
		t.Fatalf("Add failed: %v", err)
	}

	if len(mgr.GetAll()) != initialLen+1 {
		t.Errorf("expected %d providers, got %d", initialLen+1, len(mgr.GetAll()))
	}

	foundP, ok := mgr.GetByID("custom-dns-test")
	if !ok || foundP.Name != "My Private DoH" {
		t.Errorf("custom provider not found or corrupted: %+v", foundP)
	}

	// 2. Remove custom provider
	if err := mgr.Remove("custom-dns-test"); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}

	if len(mgr.GetAll()) != initialLen {
		t.Errorf("expected %d providers after removal, got %d", initialLen, len(mgr.GetAll()))
	}
}

func TestDefaultProviders_Pereval(t *testing.T) {
	mgr := &Manager{
		providers: append([]domain.Provider(nil), defaultProviders...),
		cfgPath:   filepath.Join(t.TempDir(), "custom.json"),
	}

	seen := make(map[string]bool)
	for _, p := range mgr.GetAll() {
		if seen[p.ID] {
			t.Fatalf("duplicate provider ID: %s", p.ID)
		}
		seen[p.ID] = true
	}

	p, ok := mgr.GetByID("pereval")
	if !ok {
		t.Fatal("expected pereval provider to be registered in defaultProviders")
	}
	if p.Name != "Pereval Smart DNS" {
		t.Errorf("unexpected Name: %q", p.Name)
	}
	if p.Kind != domain.KindDoH {
		t.Errorf("unexpected Kind: %q", p.Kind)
	}
	if p.Endpoint != "https://free.pereval.top/dns-query" {
		t.Errorf("unexpected Endpoint: %q", p.Endpoint)
	}
	if !p.Enabled || p.IsCustom {
		t.Errorf("unexpected flags: Enabled=%v IsCustom=%v", p.Enabled, p.IsCustom)
	}
	if len(p.FallbackIPs) != 1 || p.FallbackIPs[0] != "153.80.200.170" {
		t.Errorf("unexpected FallbackIPs: %v", p.FallbackIPs)
	}
	if len(p.Gateways) != 7 {
		t.Errorf("expected 7 gateways for pereval, got %d", len(p.Gateways))
	}
}

func newTestManager(cfgFile string) *Manager {
	m := &Manager{
		providers:  append([]domain.Provider(nil), defaultProviders...),
		deletedIDs: make(map[string]bool),
		cfgPath:    cfgFile,
	}
	m.loadPersisted()
	return m
}

func TestProvidersManager_PermanentRemoveAndReset(t *testing.T) {
	tmpDir := t.TempDir()
	cfgFile := filepath.Join(tmpDir, "custom_providers.json")

	mgr := newTestManager(cfgFile)
	defaultCount := len(defaultProviders)

	customP := domain.Provider{
		ID:       "custom-dns-test",
		Name:     "My Private DoH",
		Kind:     domain.KindDoH,
		Endpoint: "https://my.dns.example/dns-query",
		Enabled:  true,
	}
	if err := mgr.Add(customP); err != nil {
		t.Fatalf("Add failed: %v", err)
	}

	// Remove both a custom provider and a built-in default provider ("zapret").
	if err := mgr.Remove("custom-dns-test"); err != nil {
		t.Fatalf("Remove custom failed: %v", err)
	}
	if err := mgr.Remove("zapret"); err != nil {
		t.Fatalf("Remove default failed: %v", err)
	}

	if _, ok := mgr.GetByID("custom-dns-test"); ok {
		t.Fatal("expected custom-dns-test to be removed")
	}
	if _, ok := mgr.GetByID("zapret"); ok {
		t.Fatal("expected zapret to be removed")
	}
	if got := len(mgr.GetAll()); got != defaultCount-1 {
		t.Fatalf("expected %d providers after removals, got %d", defaultCount-1, got)
	}

	// Reload from disk and verify both remain removed.
	reloaded := newTestManager(cfgFile)
	if _, ok := reloaded.GetByID("custom-dns-test"); ok {
		t.Fatal("expected custom-dns-test to stay removed after reload")
	}
	if _, ok := reloaded.GetByID("zapret"); ok {
		t.Fatal("expected zapret to stay removed after reload")
	}
	if got := len(reloaded.GetAll()); got != defaultCount-1 {
		t.Fatalf("expected %d providers after reload, got %d", defaultCount-1, got)
	}
	if !reloaded.deletedIDs["zapret"] || !reloaded.deletedIDs["custom-dns-test"] {
		t.Fatalf("expected deletedIDs to be restored on reload, got %+v", reloaded.deletedIDs)
	}

	// Reset restores defaults, clears deletedIDs, and removes cfgPath.
	if err := reloaded.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if _, ok := reloaded.GetByID("zapret"); !ok {
		t.Fatal("expected zapret to be restored after Reset")
	}
	if got := len(reloaded.GetAll()); got != defaultCount {
		t.Fatalf("expected %d providers after Reset, got %d", defaultCount, got)
	}
	if len(reloaded.deletedIDs) != 0 {
		t.Fatalf("expected deletedIDs to be cleared after Reset, got %+v", reloaded.deletedIDs)
	}
	if _, err := os.Stat(cfgFile); !os.IsNotExist(err) {
		t.Fatalf("expected cfgFile %s to be removed on Reset, stat err=%v", cfgFile, err)
	}

	// Reloading after Reset keeps all default providers.
	afterReset := newTestManager(cfgFile)
	if got := len(afterReset.GetAll()); got != defaultCount {
		t.Fatalf("expected %d providers after reload post-Reset, got %d", defaultCount, got)
	}
}

func TestProvidersManager_LoadLegacyArrayFormat(t *testing.T) {
	tmpDir := t.TempDir()
	cfgFile := filepath.Join(tmpDir, "legacy_providers.json")

	legacy := []domain.Provider{
		{
			ID:       "legacy-custom",
			Name:     "Legacy Custom DNS",
			Kind:     domain.KindDoH,
			Endpoint: "https://legacy.example/dns-query",
			Enabled:  true,
		},
	}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy: %v", err)
	}
	if err := os.WriteFile(cfgFile, data, 0644); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}

	mgr := newTestManager(cfgFile)
	if got := len(mgr.GetAll()); got != len(defaultProviders)+1 {
		t.Fatalf("expected %d providers, got %d", len(defaultProviders)+1, got)
	}
	p, ok := mgr.GetByID("legacy-custom")
	if !ok || !p.IsCustom {
		t.Fatalf("expected legacy-custom to be loaded with IsCustom=true, got ok=%v p=%+v", ok, p)
	}
}

func TestDefaultProviders_DNSAIEndpoints(t *testing.T) {
	mgr := newTestManager(filepath.Join(t.TempDir(), "custom.json"))
	p, ok := mgr.GetByID("dns-ai")
	if !ok {
		t.Fatal("expected dns-ai provider in defaultProviders")
	}
	want := []string{"194.87.196.13", "45.15.184.29"}
	if len(p.FallbackIPs) != len(want) {
		t.Fatalf("expected FallbackIPs %v, got %v", want, p.FallbackIPs)
	}
	for i, ip := range want {
		if p.FallbackIPs[i] != ip {
			t.Errorf("FallbackIPs[%d] = %q, want %q", i, p.FallbackIPs[i], ip)
		}
		if i >= len(p.Gateways) || p.Gateways[i] != ip {
			t.Errorf("Gateways = %v, want %v", p.Gateways, want)
		}
	}
}

func TestProvidersManager_RefreshIfStale(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`const dns = [{ name: 'Test Bypass', region: 'bypass', ipv4: ['194.87.196.13'], doh: 'https://test.example/dns-query' }];`))
	}))
	defer srv.Close()

	cfgFile := filepath.Join(t.TempDir(), "catalog.json")
	mgr := newTestManager(cfgFile)
	mgr.catalogURL = srv.URL
	mgr.httpClient = srv.Client()

	// 1. Initial call should sync because lastSyncedAt is zero.
	count, refreshed, err := mgr.RefreshIfStale(24 * time.Hour)
	if err != nil {
		t.Fatalf("RefreshIfStale failed: %v", err)
	}
	if !refreshed || count != 1 || calls != 1 {
		t.Fatalf("expected refreshed=true count=1 calls=1, got refreshed=%v count=%d calls=%d", refreshed, count, calls)
	}

	// 2. Immediate second call should be skipped as fresh.
	count, refreshed, err = mgr.RefreshIfStale(24 * time.Hour)
	if err != nil {
		t.Fatalf("second RefreshIfStale failed: %v", err)
	}
	if refreshed || count != 0 || calls != 1 {
		t.Fatalf("expected skipped refresh, got refreshed=%v count=%d calls=%d", refreshed, count, calls)
	}

	// 3. Reload from disk: lastSyncedAt should be persisted and still fresh.
	reloaded := newTestManager(cfgFile)
	reloaded.catalogURL = srv.URL
	reloaded.httpClient = srv.Client()
	_, refreshed, err = reloaded.RefreshIfStale(24 * time.Hour)
	if err != nil {
		t.Fatalf("reloaded RefreshIfStale failed: %v", err)
	}
	if refreshed || calls != 1 {
		t.Fatalf("expected persisted timestamp to skip refresh, got refreshed=%v calls=%d", refreshed, calls)
	}
}
