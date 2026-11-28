package domain_test

import (
	"testing"

	"airoute/internal/domain"
)

func TestGetAllDomains(t *testing.T) {
	domains := domain.GetAllDomains()
	if len(domains) == 0 {
		t.Fatal("expected non-empty domain list")
	}

	seen := make(map[string]bool)
	for _, d := range domains {
		if seen[d] {
			t.Fatalf("duplicate domain detected: %s", d)
		}
		seen[d] = true
	}

	// Verify key domains are present across all targets
	expected := []string{
		"gemini.google.com",
		"gemini.google",
		"notebooklm.google.com",
		"claude.ai",
		"claude.com",
		"chatgpt.com",
		"searchgpt.com",
		"daily-cloudcode-pa.googleapis.com",
		"antigravity.google",
		"cursor.com",
		"cursor.sh",
		"githubcopilot.com",
		"windsurf.com",
		"grok.com",
	}

	for _, exp := range expected {
		if !seen[exp] {
			t.Errorf("expected domain %s to be present in GetAllDomains", exp)
		}
	}

	for _, d := range domains {
		if domain.IsPassthroughDomain(d) {
			t.Errorf("routed domain %s must not match IsPassthroughDomain", d)
		}
	}
}

func TestAllServiceTargetsHaveDomains(t *testing.T) {
	if len(domain.AllServiceTargets) != 8 {
		t.Fatalf("expected 8 service targets, got %d", len(domain.AllServiceTargets))
	}

	for _, target := range domain.AllServiceTargets {
		list, ok := domain.TargetDomains[target]
		if !ok || len(list) == 0 {
			t.Errorf("target %s has no domains configured", target)
			continue
		}
		seen := make(map[string]bool, len(list))
		for _, d := range list {
			if seen[d] {
				t.Errorf("duplicate domain %s in target %s", d, target)
			}
			seen[d] = true
		}
	}
}

func TestIsPassthroughDomain(t *testing.T) {
	tests := []struct {
		host string
		want bool
	}{
		{host: "localhost", want: true},
		{host: "localhost:8080", want: true},
		{host: "app.localhost", want: true},
		{host: "printer.local", want: true},
		{host: "sberbank.ru", want: true},
		{host: "online.sberbank.ru", want: true},
		{host: "GOSUSLUGI.RU.", want: true},
		{host: "tinkoff.ru", want: true},
		{host: "tbank.ru", want: true},
		{host: "vtb.ru", want: true},
		{host: "alfabank.ru", want: true},
		{host: "yandex.ru", want: true},
		{host: "vk.com", want: true},
		{host: "m.vk.com", want: true},
		{host: "mail.ru", want: true},
		{host: "ozon.ru", want: true},
		{host: "wildberries.ru", want: true},
		{host: "example.su", want: true},
		{host: "bank.by", want: true},
		{host: "президент.рф", want: true},
		{host: "xn--d1abbgf6aiiy.xn--p1ai", want: true},
		{host: "chatgpt.com", want: false},
		{host: "claude.ai", want: false},
		{host: "gemini.google.com", want: false},
		{host: "antigravity.google", want: false},
		{host: "githubcopilot.com", want: false},
		{host: "windsurf.com", want: false},
		{host: "grok.com", want: false},
		{host: "notvk.com", want: false},
		{host: "", want: false},
		{host: "   ", want: false},
	}

	for _, tc := range tests {
		if got := domain.IsPassthroughDomain(tc.host); got != tc.want {
			t.Errorf("IsPassthroughDomain(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}
