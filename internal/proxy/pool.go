package proxy

import (
	"hash/fnv"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// UpstreamStrategy defines how an UpstreamPool selects an upstream proxy node.
type UpstreamStrategy string

const (
	// StrategyHA picks the first healthy upstream in priority order.
	StrategyHA UpstreamStrategy = "ha"
	// StrategyLHA picks the lowest-latency healthy upstream when the gain exceeds lhaToleranceMs.
	StrategyLHA UpstreamStrategy = "lha"
	// StrategyDH pins each destination host consistently to a healthy upstream via FNV-1a hash.
	StrategyDH UpstreamStrategy = "dh"
)

const (
	lhaToleranceMs = 50
	maxProxyEvents = 200
)

// ProxyEvent represents a structured routing or failover event kept in memory.
type ProxyEvent struct {
	Time   string `json:"time"`
	Action string `json:"action"`
	Host   string `json:"host,omitempty"`
	Route  string `json:"route,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// EventRing is a thread-safe bounded ring buffer of ProxyEvent entries.
type EventRing struct {
	mu     sync.RWMutex
	events []ProxyEvent
}

// NewEventRing creates a new bounded EventRing.
func NewEventRing() *EventRing {
	return &EventRing{
		events: make([]ProxyEvent, 0, maxProxyEvents),
	}
}

// Add appends a new event, evicting the oldest entry when capacity is reached.
func (r *EventRing) Add(action, host, route, detail string) {
	if r == nil {
		return
	}
	entry := ProxyEvent{
		Time:   time.Now().Format(time.RFC3339),
		Action: action,
		Host:   host,
		Route:  RedactProxyURL(route),
		Detail: detail,
	}
	r.mu.Lock()
	r.events = append(r.events, entry)
	if len(r.events) > maxProxyEvents {
		r.events = r.events[len(r.events)-maxProxyEvents:]
	}
	r.mu.Unlock()
}

// List returns up to limit most recent events in newest-first order.
func (r *EventRing) List(limit int) []ProxyEvent {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	total := len(r.events)
	if total == 0 {
		return []ProxyEvent{}
	}
	if limit <= 0 || limit > total {
		limit = total
	}
	out := make([]ProxyEvent, 0, limit)
	for i := total - 1; i >= total-limit; i-- {
		out = append(out, r.events[i])
	}
	return out
}

// RedactProxyURL masks embedded proxy credentials while keeping scheme and host readable.
func RedactProxyURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if u, err := url.Parse(trimmed); err == nil && u.Scheme != "" {
		return u.Redacted()
	}
	return trimmed
}

// SplitProxyList splits a single or multi-line/comma-separated upstream proxy string.
func SplitProxyList(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if trimmed := strings.TrimSpace(f); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// UpstreamNode tracks health, latency, and backoff state for a single upstream proxy.
type UpstreamNode struct {
	URL           string
	Priority      int
	LatencyMs     atomic.Int64
	Failures      atomic.Uint32
	CooldownUntil atomic.Int64 // UnixNano
}

// IsAvailable reports whether the node is currently outside its failure cooldown window.
func (n *UpstreamNode) IsAvailable(now time.Time) bool {
	cd := n.CooldownUntil.Load()
	return cd == 0 || now.UnixNano() >= cd
}

// UpstreamPool manages multiple ordered upstream proxies with failover and strategies.
type UpstreamPool struct {
	mu       sync.RWMutex
	nodes    []*UpstreamNode
	strategy UpstreamStrategy
}

// NewUpstreamPool creates a new UpstreamPool defaulting to StrategyHA.
func NewUpstreamPool() *UpstreamPool {
	return &UpstreamPool{
		strategy: StrategyHA,
	}
}

// SetStrategy validates and updates the pool selection strategy.
func (p *UpstreamPool) SetStrategy(strategy UpstreamStrategy) bool {
	switch strategy {
	case StrategyHA, StrategyLHA, StrategyDH:
	default:
		return false
	}
	p.mu.Lock()
	p.strategy = strategy
	p.mu.Unlock()
	return true
}

// Strategy returns the active selection strategy.
func (p *UpstreamPool) Strategy() UpstreamStrategy {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.strategy
}

// Set replaces the pool nodes with normalized, deduplicated upstream proxy URLs.
func (p *UpstreamPool) Set(rawURLs []string) ([]string, error) {
	seen := make(map[string]bool, len(rawURLs))
	nodes := make([]*UpstreamNode, 0, len(rawURLs))
	normalized := make([]string, 0, len(rawURLs))

	for _, raw := range rawURLs {
		norm, err := NormalizeUpstreamProxyInput(raw, "socks5h")
		if err != nil {
			return nil, err
		}
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		normalized = append(normalized, norm)
		nodes = append(nodes, &UpstreamNode{
			URL:      norm,
			Priority: len(nodes),
		})
	}

	p.mu.Lock()
	p.nodes = nodes
	p.mu.Unlock()
	return normalized, nil
}

// URLs returns all configured normalized upstream URLs in priority order.
func (p *UpstreamPool) URLs() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]string, len(p.nodes))
	for i, n := range p.nodes {
		out[i] = n.URL
	}
	return out
}

// OrderedCandidates returns upstream URLs ordered for dialing host according to the active strategy.
// Healthy nodes come first; nodes in cooldown are appended last as a fallback.
func (p *UpstreamPool) OrderedCandidates(host string) []string {
	p.mu.RLock()
	nodes := append([]*UpstreamNode(nil), p.nodes...)
	strategy := p.strategy
	p.mu.RUnlock()

	if len(nodes) == 0 {
		return nil
	}
	if len(nodes) == 1 {
		return []string{nodes[0].URL}
	}

	now := time.Now()
	avail := make([]*UpstreamNode, 0, len(nodes))
	cooling := make([]*UpstreamNode, 0, len(nodes))
	for _, n := range nodes {
		if n.IsAvailable(now) {
			avail = append(avail, n)
		} else {
			cooling = append(cooling, n)
		}
	}

	ordered := make([]string, 0, len(nodes))
	if len(avail) > 0 {
		primary := pickPrimary(avail, strategy, host)
		ordered = append(ordered, primary.URL)
		for _, n := range avail {
			if n != primary {
				ordered = append(ordered, n.URL)
			}
		}
	}
	for _, n := range cooling {
		ordered = append(ordered, n.URL)
	}
	return ordered
}

func pickPrimary(avail []*UpstreamNode, strategy UpstreamStrategy, host string) *UpstreamNode {
	switch strategy {
	case StrategyDH:
		h := fnv.New32a()
		_, _ = h.Write([]byte(strings.ToLower(host)))
		return avail[h.Sum32()%uint32(len(avail))]
	case StrategyLHA:
		best := avail[0]
		bestLat := best.LatencyMs.Load()
		for _, n := range avail[1:] {
			lat := n.LatencyMs.Load()
			if lat <= 0 {
				continue
			}
			if bestLat <= 0 || lat < bestLat-lhaToleranceMs {
				best = n
				bestLat = lat
			}
		}
		return best
	default: // StrategyHA
		return avail[0]
	}
}

// RecordSuccess resets failure counters and updates smoothed latency for rawURL.
func (p *UpstreamPool) RecordSuccess(rawURL string, latencyMs int64) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, n := range p.nodes {
		if n.URL != rawURL {
			continue
		}
		n.Failures.Store(0)
		n.CooldownUntil.Store(0)
		if latencyMs > 0 {
			prev := n.LatencyMs.Load()
			if prev > 0 {
				latencyMs = (prev*3 + latencyMs) / 4
			}
			n.LatencyMs.Store(latencyMs)
		}
		return
	}
}

// RecordFailure increments the failure count and puts rawURL into exponential cooldown.
func (p *UpstreamPool) RecordFailure(rawURL string) time.Duration {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, n := range p.nodes {
		if n.URL != rawURL {
			continue
		}
		fails := n.Failures.Add(1)
		shift := fails - 1
		if shift > 5 {
			shift = 5
		}
		cooldown := 5 * time.Second * time.Duration(1<<shift)
		n.CooldownUntil.Store(time.Now().Add(cooldown).UnixNano())
		return cooldown
	}
	return 0
}
