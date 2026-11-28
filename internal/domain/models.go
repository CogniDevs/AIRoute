package domain

import (
	"net"
	"strings"
	"time"
)

// ServiceTarget defines supported AI ecosystem targets.
type ServiceTarget string

const (
	TargetAll         ServiceTarget = "all"
	TargetGemini      ServiceTarget = "gemini"
	TargetClaude      ServiceTarget = "claude"
	TargetChatGPT     ServiceTarget = "chatgpt"
	TargetAntigravity ServiceTarget = "antigravity"
	TargetCursor      ServiceTarget = "cursor"
	TargetCopilot     ServiceTarget = "copilot"
	TargetWindsurf    ServiceTarget = "windsurf"
	TargetGrok        ServiceTarget = "grok"
)

// AllServiceTargets lists all concrete AI targets (excluding TargetAll).
var AllServiceTargets = []ServiceTarget{
	TargetGemini,
	TargetClaude,
	TargetChatGPT,
	TargetAntigravity,
	TargetCursor,
	TargetCopilot,
	TargetWindsurf,
	TargetGrok,
}

// TargetDomains maps each service target to its critical routed domain list.
var TargetDomains = map[ServiceTarget][]string{
	TargetGemini: {
		"gemini.google.com",
		"gemini.google",
		"geminiweb-pa.clients6.google.com",
		"aistudio.google.com",
		"ai.studio",
		"ai.dev",
		"ai.google.dev",
		"alkalimakersuite-pa.clients6.google.com",
		"alkalicore-pa.clients6.google.com",
		"proactivebackend-pa.googleapis.com",
		"waa-pa.googleapis.com",
		"generativelanguage.googleapis.com",
		"makersuite.google.com",
		"notebooklm.google.com",
		"notebooklm-pa.googleapis.com",
		"gemini.gstatic.com",
		"scf.usercontent.goog",
		"jules.google.com",
		"labs.google.com",
	},
	TargetClaude: {
		"claude.ai",
		"claude.com",
		"claudeusercontent.com",
		"sso.claude.com",
		"api.anthropic.com",
		"cdn.claude.ai",
		"anthropic.com",
		"statsig.anthropic.com",
		"assets-proxy.anthropic.com",
	},
	TargetChatGPT: {
		"chatgpt.com",
		"chatgpt.site",
		"openai.com",
		"ai.com",
		"chat.com",
		"sora.com",
		"searchgpt.com",
		"oaistatic.com",
		"oaiusercontent.com",
		"oaistatsig.com",
		"cdn.oaistatic.com",
		"persistent.oaistatic.com",
		"images.openai.com",
		"api.openai.com",
		"auth.openai.com",
		"auth0.openai.com",
		"platform.openai.com",
		"ab.chatgpt.com",
		"files.oaiusercontent.com",
		"livekit.cloud",
		"arkoselabs.com",
		"auth0.com",
		"workos.com",
		"statsig.com",
		"statsigapi.net",
		"featuregates.org",
	},
	TargetAntigravity: {
		"antigravity.google",
		"antigravity.google.com",
		"antigravity-pa.googleapis.com",
		"antigravity.googleapis.com",
		"antigravity-unleash.goog",
		"daily-cloudcode-pa.googleapis.com",
		"cloudcode-pa.googleapis.com",
		"cloudaicompanion.googleapis.com",
		"aiplatform.googleapis.com",
		"developerprofiles-pa.googleapis.com",
		"appcatalyst.pa.googleapis.com",
		"aicode.googleapis.com",
		"jetski-webchannel.googleapis.com",
		"generativelanguage.googleapis.com",
		"oauth2.googleapis.com",
	},
	TargetCursor: {
		"cursor.com",
		"cursor.sh",
		"cursorapi.com",
		"cursor-cdn.com",
		"cursorvm.com",
		"api2.cursor.sh",
		"repo42.cursor.sh",
		"api.cursor.sh",
		"download.todesktop.com",
	},
	TargetCopilot: {
		"githubcopilot.com",
		"api.githubcopilot.com",
		"copilot-proxy.githubusercontent.com",
		"copilot-telemetry.githubusercontent.com",
		"default.exp-tas.com",
		"models.github.ai",
	},
	TargetWindsurf: {
		"windsurf.com",
		"codeium.com",
		"api.codeium.com",
		"inference.codeium.com",
	},
	TargetGrok: {
		"grok.com",
		"x.ai",
		"api.x.ai",
	},
}

var passthroughSuffixes = []string{
	".ru",
	".su",
	".by",
	".рф",
	".xn--p1ai",
	".local",
	".localhost",
}

var passthroughDomains = []string{
	"localhost",
	"sberbank.ru",
	"gosuslugi.ru",
	"tinkoff.ru",
	"tbank.ru",
	"vtb.ru",
	"alfabank.ru",
	"yandex.ru",
	"vk.com",
	"mail.ru",
	"ozon.ru",
	"wildberries.ru",
}

// IsPassthroughDomain reports whether host belongs to a local or domestic (RU/BY)
// domain that must never be routed through AI bypass proxies/hosts.
func IsPassthroughDomain(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return false
	}
	if stripped, _, err := net.SplitHostPort(h); err == nil {
		h = stripped
	}
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	if h == "" {
		return false
	}

	for _, suffix := range passthroughSuffixes {
		if strings.HasSuffix(h, suffix) {
			return true
		}
	}
	for _, d := range passthroughDomains {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// GetAllDomains returns the combined deduplicated list of domains for all AI targets.
func GetAllDomains() []string {
	seen := make(map[string]bool)
	var list []string
	for _, domains := range TargetDomains {
		for _, d := range domains {
			if !seen[d] {
				seen[d] = true
				list = append(list, d)
			}
		}
	}
	return list
}

// ProviderKind defines the DNS transport protocol.
type ProviderKind string

const (
	KindDoH ProviderKind = "doh"
	KindDoT ProviderKind = "dot"
	KindUDP ProviderKind = "udp"
)

// Provider represents a Smart DNS / DoH gateway provider.
type Provider struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Kind        ProviderKind `json:"kind"`
	Endpoint    string       `json:"endpoint"`
	FallbackIPs []string     `json:"fallback_ips,omitempty"`
	Gateways    []string     `json:"gateways,omitempty"`
	Enabled     bool         `json:"enabled"`
	IsCustom    bool         `json:"is_custom"`
}

// ProbeResult stores latency and health verification for a candidate IP or gateway.
type ProbeResult struct {
	ProviderID   string        `json:"provider_id"`
	ProviderName string        `json:"provider_name"`
	IP           string        `json:"ip"`
	LatencyMs    int64         `json:"latency_ms"`
	IsClean      bool          `json:"is_clean"`
	Reason       string        `json:"reason"`
	Target       ServiceTarget `json:"target"`
}

// RouteMode indicates how traffic is redirected.
type RouteMode string

const (
	ModeHosts RouteMode = "hosts" // Direct /etc/hosts or Windows hosts file (zero-overhead)
	ModeDoH   RouteMode = "doh"   // Native system DoH (Windows 11 / systemd-resolved)
	ModeProxy RouteMode = "proxy" // Embedded local HTTP CONNECT proxy
)

// ServiceRoute represents the configured routing for a specific AI service.
type ServiceRoute struct {
	Target        ServiceTarget `json:"target"`
	Enabled       bool          `json:"enabled"`
	ProviderID    string        `json:"provider_id"` // "auto" or specific provider ID
	ProviderName  string        `json:"provider_name"`
	IP            string        `json:"ip"`
	LatencyMs     int64         `json:"latency_ms"`
	Error         string        `json:"error,omitempty"` // per-service failure reason (e.g. "Нет подходящих DNS")
	UpstreamProxy string        `json:"upstream_proxy,omitempty"`
}

// RouteState represents the live status of the system routing.
type RouteState struct {
	IsEnabled      bool                           `json:"is_enabled"`
	ActiveMode     RouteMode                      `json:"active_mode"`
	ActiveTarget   ServiceTarget                  `json:"active_target"`
	ActiveProvider string                         `json:"active_provider"`
	ActiveIP       string                         `json:"active_ip"`
	LatencyMs      int64                          `json:"latency_ms"`
	LastUpdated    time.Time                      `json:"last_updated"`
	Message        string                         `json:"message"`
	Routes         map[ServiceTarget]ServiceRoute `json:"routes"`
	PatchedCount   int                            `json:"patched_count"`
	TotalCount     int                            `json:"total_count"`
	HostsPath      string                         `json:"hosts_path"`
	ProxyRunning   bool                           `json:"proxy_running"`
	ProxyAddr      string                         `json:"proxy_addr"`
	UpstreamProxy  string                         `json:"upstream_proxy,omitempty"`
	FailedTargets  map[ServiceTarget]string       `json:"failed_targets,omitempty"`
}
