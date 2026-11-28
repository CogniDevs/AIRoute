package providers

import (
	"path/filepath"
	"testing"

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
	if len(p.Gateways) != 8 {
		t.Errorf("expected 8 gateways for pereval, got %d", len(p.Gateways))
	}
}
