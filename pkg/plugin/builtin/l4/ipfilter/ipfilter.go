package ipfilter

import (
	"context"
	"log"
	"net"
	"sync"

	"github.com/arvindh123/mproxy-v2/pkg/plugin"
)

type IPFilterPlugin struct {
	name    string
	mu      sync.RWMutex
	configs map[string]*FilterConfig
}

type FilterConfig struct {
	Mode      string
	Whitelist []*net.IPNet
	Blacklist []*net.IPNet
}

func New(config map[string]interface{}) (plugin.L4Plugin, error) {
	p := &IPFilterPlugin{
		name:    "ipfilter",
		configs: make(map[string]*FilterConfig),
	}
	if err := p.UpdateConfig("default", config); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *IPFilterPlugin) Name() string { return p.name }

func (p *IPFilterPlugin) OnConnect(ctx context.Context, remoteAddr, localAddr net.Addr) plugin.Decision {
	listenerName := "default"
	ip := extractIP(remoteAddr)

	p.mu.RLock()
	cfg := p.configs[listenerName]
	p.mu.RUnlock()

	if cfg.Mode == "whitelist" {
		for _, network := range cfg.Whitelist {
			if network.Contains(net.ParseIP(ip)) {
				return plugin.DecisionAccept
			}
		}
		log.Printf("[IPFilter] %s: Rejected %s (not in whitelist)", listenerName, ip)
		return plugin.DecisionReject
	} else {
		for _, network := range cfg.Blacklist {
			if network.Contains(net.ParseIP(ip)) {
				log.Printf("[IPFilter] %s: Rejected %s (in blacklist)", listenerName, ip)
				return plugin.DecisionReject
			}
		}
		return plugin.DecisionAccept
	}
}

func (p *IPFilterPlugin) WrapConnection(conn net.Conn) net.Conn                 { return conn }
func (p *IPFilterPlugin) OnData(ctx context.Context, buf []byte) ([]byte, bool) { return buf, true }
func (p *IPFilterPlugin) OnClose(ctx context.Context, remoteAddr net.Addr)      {}

func (p *IPFilterPlugin) UpdateConfig(listenerName string, newConfig map[string]interface{}) error {
	cfg := &FilterConfig{Mode: "whitelist"}

	if mode, ok := newConfig["mode"].(string); ok {
		cfg.Mode = mode
	}

	if whitelist, ok := newConfig["whitelist"].([]interface{}); ok {
		for _, cidr := range whitelist {
			_, network, _ := net.ParseCIDR(cidr.(string))
			if network != nil {
				cfg.Whitelist = append(cfg.Whitelist, network)
			}
		}
	}

	if blacklist, ok := newConfig["blacklist"].([]interface{}); ok {
		for _, cidr := range blacklist {
			_, network, _ := net.ParseCIDR(cidr.(string))
			if network != nil {
				cfg.Blacklist = append(cfg.Blacklist, network)
			}
		}
	}

	p.mu.Lock()
	p.configs[listenerName] = cfg
	p.mu.Unlock()

	log.Printf("[IPFilter] Config updated for %s", listenerName)
	return nil
}

func (p *IPFilterPlugin) GetConfig(listenerName string) map[string]interface{} {
	p.mu.RLock()
	defer p.mu.RUnlock()
	cfg := p.configs[listenerName]
	return map[string]interface{}{"mode": cfg.Mode}
}

func (p *IPFilterPlugin) ValidateConfig(config map[string]interface{}) error {
	return nil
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
