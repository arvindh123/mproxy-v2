package ratelimit

import (
	"context"
	"fmt"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/arvindh123/mproxy-v2/pkg/plugin"
	"golang.org/x/time/rate"
)

// RateLimitPlugin implements IP-based rate limiting with metrics
type RateLimitPlugin struct {
	name string
	mu   sync.RWMutex

	// Per-listener configuration
	configs map[string]*ListenerConfig

	// Per-listener, per-IP rate limiters
	limiters map[string]map[string]*rate.Limiter

	// Metrics per listener
	metrics map[string]*Metrics
}

type ListenerConfig struct {
	RequestsPerSecond int64
	Burst             int64
	Rules             []*RateLimitRule
	PerIP             bool
	CleanupInterval   time.Duration
	ConfigVersion     int64
}

type RateLimitRule struct {
	Name  string
	Match *MatchCondition
	Limit *RateLimit
}

type MatchCondition struct {
	SourceIP []string
	All      bool
}

type RateLimit struct {
	RequestsPerSecond int64
	Burst             int64
}

// Metrics tracks rate limit statistics
type Metrics struct {
	mu sync.RWMutex

	// Per-IP metrics
	ipMetrics map[string]*IPMetrics

	// Global counters
	totalRequests atomic.Int64
	acceptedCount atomic.Int64
	rejectedCount atomic.Int64
	lastResetTime time.Time
}

type IPMetrics struct {
	TotalRequests int64
	AcceptedCount int64
	RejectedCount int64
	LastSeenTime  time.Time
	CurrentRPS    float64
	AppliedRule   string
}

func New(config map[string]interface{}) (plugin.L4Plugin, error) {
	p := &RateLimitPlugin{
		name:     "ratelimit",
		configs:  make(map[string]*ListenerConfig),
		limiters: make(map[string]map[string]*rate.Limiter),
		metrics:  make(map[string]*Metrics),
	}

	if err := p.UpdateConfig("default", config); err != nil {
		return nil, err
	}

	return p, nil
}

func (p *RateLimitPlugin) Name() string {
	return p.name
}

func (p *RateLimitPlugin) OnConnect(ctx context.Context, remoteAddr, localAddr net.Addr) plugin.Decision {
	listenerName := "default" // TODO: Get from context
	ip := extractIP(remoteAddr)

	// Get config
	p.mu.RLock()
	cfg, exists := p.configs[listenerName]
	if !exists {
		cfg = p.configs["default"]
	}
	metrics := p.metrics[listenerName]
	p.mu.RUnlock()

	// Find matching rule
	rule := p.findMatchingRule(cfg, ip)

	// Get or create limiter for this IP
	limiter := p.getOrCreateLimiter(listenerName, ip, rule)

	// Update metrics
	metrics.totalRequests.Add(1)
	p.updateIPMetrics(metrics, ip, rule.Name)

	// Check rate limit
	if !limiter.Allow() {
		metrics.rejectedCount.Add(1)
		p.updateIPRejected(metrics, ip)
		log.Printf("[RateLimit] %s: Rejected %s (rule: %s, limit: %d rps)",
			listenerName, ip, rule.Name, rule.Limit.RequestsPerSecond)
		return plugin.DecisionReject
	}

	metrics.acceptedCount.Add(1)
	p.updateIPAccepted(metrics, ip)

	return plugin.DecisionAccept
}

func (p *RateLimitPlugin) WrapConnection(conn net.Conn) net.Conn {
	return conn
}

func (p *RateLimitPlugin) OnData(ctx context.Context, buf []byte) ([]byte, bool) {
	return buf, true
}

func (p *RateLimitPlugin) OnClose(ctx context.Context, remoteAddr net.Addr) {
	// Optional: Clean up old IP entries
}

// UpdateConfig implements DynamicConfigurable - HOT RELOAD!
func (p *RateLimitPlugin) UpdateConfig(listenerName string, newConfig map[string]interface{}) error {
	if err := p.ValidateConfig(newConfig); err != nil {
		return err
	}

	cfg := &ListenerConfig{
		RequestsPerSecond: 10000,
		Burst:             20000,
		PerIP:             true,
		CleanupInterval:   5 * time.Minute,
	}

	if rps, ok := newConfig["requests_per_second"].(int); ok {
		cfg.RequestsPerSecond = int64(rps)
	}
	if rps, ok := newConfig["requests_per_second"].(float64); ok {
		cfg.RequestsPerSecond = int64(rps)
	}
	if burst, ok := newConfig["burst"].(int); ok {
		cfg.Burst = int64(burst)
	}
	if burst, ok := newConfig["burst"].(float64); ok {
		cfg.Burst = int64(burst)
	}
	if perIP, ok := newConfig["per_ip"].(bool); ok {
		cfg.PerIP = perIP
	}

	// Parse rules
	if rulesRaw, ok := newConfig["rules"].([]interface{}); ok {
		cfg.Rules = parseRules(rulesRaw)
	}

	p.mu.Lock()
	oldCfg := p.configs[listenerName]
	p.configs[listenerName] = cfg

	// Clear old limiters to apply new config
	delete(p.limiters, listenerName)
	p.limiters[listenerName] = make(map[string]*rate.Limiter)

	// Initialize metrics if not exists
	if p.metrics[listenerName] == nil {
		p.metrics[listenerName] = &Metrics{
			ipMetrics:     make(map[string]*IPMetrics),
			lastResetTime: time.Now(),
		}
	}

	p.mu.Unlock()

	if oldCfg != nil {
		log.Printf("[RateLimit] Config updated for %s: %d -> %d rps",
			listenerName, oldCfg.RequestsPerSecond, cfg.RequestsPerSecond)
	} else {
		log.Printf("[RateLimit] Config initialized for %s: %d rps", listenerName, cfg.RequestsPerSecond)
	}

	return nil
}

// GetConfig implements DynamicConfigurable
func (p *RateLimitPlugin) GetConfig(listenerName string) map[string]interface{} {
	p.mu.RLock()
	defer p.mu.RUnlock()

	cfg, exists := p.configs[listenerName]
	if !exists {
		return nil
	}

	return map[string]interface{}{
		"requests_per_second": cfg.RequestsPerSecond,
		"burst":               cfg.Burst,
		"per_ip":              cfg.PerIP,
		"rules":               cfg.Rules,
		"config_version":      cfg.ConfigVersion,
	}
}

// ValidateConfig implements DynamicConfigurable
func (p *RateLimitPlugin) ValidateConfig(config map[string]interface{}) error {
	if rps, ok := config["requests_per_second"].(float64); ok {
		if rps <= 0 || rps > 1000000 {
			return fmt.Errorf("requests_per_second must be between 1 and 1,000,000")
		}
	}
	if burst, ok := config["burst"].(float64); ok {
		if burst <= 0 {
			return fmt.Errorf("burst must be positive")
		}
	}
	return nil
}

// GetMetrics implements MetricsProvider - METRICS ENDPOINT!
func (p *RateLimitPlugin) GetMetrics(listenerName string) map[string]interface{} {
	p.mu.RLock()
	metrics, exists := p.metrics[listenerName]
	p.mu.RUnlock()

	if !exists {
		return map[string]interface{}{"error": "listener not found"}
	}

	metrics.mu.RLock()
	defer metrics.mu.RUnlock()

	// Build per-IP metrics
	ipMetricsData := make([]map[string]interface{}, 0)
	for ip, ipMetric := range metrics.ipMetrics {
		ipMetricsData = append(ipMetricsData, map[string]interface{}{
			"ip":             ip,
			"total_requests": ipMetric.TotalRequests,
			"accepted":       ipMetric.AcceptedCount,
			"rejected":       ipMetric.RejectedCount,
			"current_rps":    ipMetric.CurrentRPS,
			"applied_rule":   ipMetric.AppliedRule,
			"last_seen":      ipMetric.LastSeenTime.Format(time.RFC3339),
		})
	}

	return map[string]interface{}{
		"listener":       listenerName,
		"total_requests": metrics.totalRequests.Load(),
		"accepted":       metrics.acceptedCount.Load(),
		"rejected":       metrics.rejectedCount.Load(),
		"reject_rate":    calculateRejectRate(metrics),
		"active_ips":     len(metrics.ipMetrics),
		"per_ip_metrics": ipMetricsData,
		"last_reset":     metrics.lastResetTime.Format(time.RFC3339),
	}
}

// Helper functions
func (p *RateLimitPlugin) findMatchingRule(cfg *ListenerConfig, ip string) *RateLimitRule {
	for _, rule := range cfg.Rules {
		if rule.Match.All {
			return rule
		}
		for _, cidr := range rule.Match.SourceIP {
			_, network, _ := net.ParseCIDR(cidr)
			if network != nil && network.Contains(net.ParseIP(ip)) {
				return rule
			}
		}
	}

	return &RateLimitRule{
		Name: "default",
		Limit: &RateLimit{
			RequestsPerSecond: cfg.RequestsPerSecond,
			Burst:             cfg.Burst,
		},
	}
}

func (p *RateLimitPlugin) getOrCreateLimiter(listenerName, ip string, rule *RateLimitRule) *rate.Limiter {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.limiters[listenerName] == nil {
		p.limiters[listenerName] = make(map[string]*rate.Limiter)
	}

	key := fmt.Sprintf("%s:%s", ip, rule.Name)
	if limiter, exists := p.limiters[listenerName][key]; exists {
		return limiter
	}

	limiter := rate.NewLimiter(rate.Limit(rule.Limit.RequestsPerSecond), int(rule.Limit.Burst))
	p.limiters[listenerName][key] = limiter
	return limiter
}

func (p *RateLimitPlugin) updateIPMetrics(metrics *Metrics, ip, ruleName string) {
	metrics.mu.Lock()
	defer metrics.mu.Unlock()

	if metrics.ipMetrics[ip] == nil {
		metrics.ipMetrics[ip] = &IPMetrics{
			AppliedRule: ruleName,
		}
	}

	m := metrics.ipMetrics[ip]
	m.TotalRequests++
	m.LastSeenTime = time.Now()
}

func (p *RateLimitPlugin) updateIPAccepted(metrics *Metrics, ip string) {
	metrics.mu.Lock()
	defer metrics.mu.Unlock()
	if m := metrics.ipMetrics[ip]; m != nil {
		m.AcceptedCount++
	}
}

func (p *RateLimitPlugin) updateIPRejected(metrics *Metrics, ip string) {
	metrics.mu.Lock()
	defer metrics.mu.Unlock()
	if m := metrics.ipMetrics[ip]; m != nil {
		m.RejectedCount++
	}
}

func calculateRejectRate(metrics *Metrics) float64 {
	total := metrics.totalRequests.Load()
	if total == 0 {
		return 0
	}
	rejected := metrics.rejectedCount.Load()
	return float64(rejected) / float64(total) * 100
}

func parseRules(rulesRaw []interface{}) []*RateLimitRule {
	rules := make([]*RateLimitRule, 0)
	for _, ruleRaw := range rulesRaw {
		ruleMap, ok := ruleRaw.(map[string]interface{})
		if !ok {
			continue
		}

		rule := &RateLimitRule{
			Name: ruleMap["name"].(string),
		}

		if matchMap, ok := ruleMap["match"].(map[string]interface{}); ok {
			rule.Match = &MatchCondition{}
			if all, ok := matchMap["all"].(bool); ok {
				rule.Match.All = all
			}
			if ips, ok := matchMap["source_ip"].([]interface{}); ok {
				rule.Match.SourceIP = make([]string, len(ips))
				for i, ip := range ips {
					rule.Match.SourceIP[i] = ip.(string)
				}
			}
		}

		if limitMap, ok := ruleMap["limit"].(map[string]interface{}); ok {
			rule.Limit = &RateLimit{}
			if rps, ok := limitMap["requests_per_second"].(int); ok {
				rule.Limit.RequestsPerSecond = int64(rps)
			}
			if rps, ok := limitMap["requests_per_second"].(float64); ok {
				rule.Limit.RequestsPerSecond = int64(rps)
			}
			if burst, ok := limitMap["burst"].(int); ok {
				rule.Limit.Burst = int64(burst)
			}
			if burst, ok := limitMap["burst"].(float64); ok {
				rule.Limit.Burst = int64(burst)
			}
		}

		rules = append(rules, rule)
	}
	return rules
}

func extractIP(addr net.Addr) string {
	switch a := addr.(type) {
	case *net.TCPAddr:
		return a.IP.String()
	case *net.UDPAddr:
		return a.IP.String()
	default:
		return addr.String()
	}
}
