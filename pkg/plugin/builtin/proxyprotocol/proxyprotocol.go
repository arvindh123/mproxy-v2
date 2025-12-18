package proxyprotocol

import (
	"bufio"
	"context"
	"log"
	"net"
	"sync"
	"time"

	"github.com/arvindh123/mproxy-v2/pkg/plugin"
)

type ProxyProtocolPlugin struct {
	name    string
	mu      sync.RWMutex
	configs map[string]*ProxyConfig
}

type ProxyConfig struct {
	Version int
	Timeout time.Duration
}

func New(config map[string]interface{}) (plugin.L4Plugin, error) {
	p := &ProxyProtocolPlugin{
		name:    "proxy_protocol",
		configs: make(map[string]*ProxyConfig),
	}
	if err := p.UpdateConfig("default", config); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *ProxyProtocolPlugin) Name() string { return p.name }

func (p *ProxyProtocolPlugin) OnConnect(ctx context.Context, remoteAddr, localAddr net.Addr) plugin.Decision {
	return plugin.DecisionContinue
}

func (p *ProxyProtocolPlugin) WrapConnection(conn net.Conn) net.Conn {
	listenerName := "default"

	p.mu.RLock()
	cfg := p.configs[listenerName]
	p.mu.RUnlock()

	conn.SetReadDeadline(time.Now().Add(cfg.Timeout))
	reader := bufio.NewReader(conn)

	// Parse PROXY protocol header (simplified)
	line, err := reader.ReadString('\n')
	if err != nil {
		log.Printf("[ProxyProtocol] Failed to read header: %v", err)
		conn.Close()
		return nil
	}

	conn.SetReadDeadline(time.Time{})

	// TODO: Parse actual IP from PROXY protocol
	log.Printf("[ProxyProtocol] Decoded header: %s", line[:min(len(line), 50)])

	return &ProxyProtocolConn{
		Conn:   conn,
		reader: reader,
	}
}

type ProxyProtocolConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *ProxyProtocolConn) Read(b []byte) (n int, err error) {
	return c.reader.Read(b)
}

func (p *ProxyProtocolPlugin) OnData(ctx context.Context, buf []byte) ([]byte, bool) {
	return buf, true
}
func (p *ProxyProtocolPlugin) OnClose(ctx context.Context, remoteAddr net.Addr) {}

func (p *ProxyProtocolPlugin) UpdateConfig(listenerName string, newConfig map[string]interface{}) error {
	cfg := &ProxyConfig{Version: 2, Timeout: 5 * time.Second}

	if version, ok := newConfig["version"].(int); ok {
		cfg.Version = version
	}
	if timeout, ok := newConfig["timeout"].(string); ok {
		if d, err := time.ParseDuration(timeout); err == nil {
			cfg.Timeout = d
		}
	}

	p.mu.Lock()
	p.configs[listenerName] = cfg
	p.mu.Unlock()

	log.Printf("[ProxyProtocol] Config updated for %s", listenerName)
	return nil
}

func (p *ProxyProtocolPlugin) GetConfig(listenerName string) map[string]interface{} {
	p.mu.RLock()
	defer p.mu.RUnlock()
	cfg := p.configs[listenerName]
	return map[string]interface{}{"version": cfg.Version}
}

func (p *ProxyProtocolPlugin) ValidateConfig(config map[string]interface{}) error {
	return nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
