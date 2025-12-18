package listener

import (
	"context"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"

	"github.com/arvindh123/mproxy-v2/pkg/config"
	"github.com/arvindh123/mproxy-v2/pkg/plugin"
	"github.com/arvindh123/mproxy-v2/pkg/upstream"
)

type Manager struct {
	config    *config.Config
	registry  *plugin.Registry
	listeners map[string]*Listener
	mu        sync.RWMutex
}

func NewManager(cfg *config.Config, registry *plugin.Registry) *Manager {
	return &Manager{
		config:    cfg,
		registry:  registry,
		listeners: make(map[string]*Listener),
	}
}

func (m *Manager) StartAll(ctx context.Context) error {
	for _, listenerCfg := range m.config.Listeners {
		if !listenerCfg.Enabled {
			log.Printf("[Listener] Skipping disabled listener: %s", listenerCfg.Name)
			continue
		}

		listener, err := m.createListener(ctx, listenerCfg)
		if err != nil {
			return fmt.Errorf("failed to create listener %s: %w", listenerCfg.Name, err)
		}

		m.mu.Lock()
		m.listeners[listenerCfg.Name] = listener
		m.mu.Unlock()

		go listener.Start(ctx)
		log.Printf("[Listener] Started %s on %s", listenerCfg.Name, listenerCfg.BindAddress)
	}

	return nil
}

func (m *Manager) createListener(ctx context.Context, cfg *config.ListenerConfig) (*Listener, error) {
	// Create L4 plugin chain
	l4Plugins := make([]plugin.L4Plugin, 0)
	for _, pluginRef := range cfg.L4Chain {
		// Merge global config with listener-specific override
		pluginConfig := m.config.GetPluginConfig(cfg.Name, pluginRef.Plugin, pluginRef.Config)

		// Get or create plugin instance
		p, err := m.registry.GetOrCreateL4Plugin(cfg.Name, pluginRef.Plugin, pluginConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to load plugin %s: %w", pluginRef.Plugin, err)
		}

		l4Plugins = append(l4Plugins, p)
		log.Printf("[Listener] %s: Loaded plugin %s", cfg.Name, pluginRef.Plugin)
	}

	protocolName := strings.TrimSpace(cfg.Protocol)
	if protocolName == "" {
		protocolName = "raw"
	}
	protocolPlugin, err := m.registry.GetProtocolPlugin(protocolName)
	effectiveProtocol := protocolName
	if err != nil && protocolName != "" && protocolName != "raw" {
		log.Printf("[Listener] %s: Protocol %s not found, falling back to raw", cfg.Name, protocolName)
		protocolPlugin, err = m.registry.GetProtocolPlugin("raw")
		effectiveProtocol = "raw"
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load protocol plugin %s: %w", protocolName, err)
	}

	handlerChain, err := m.buildHandlerChain(cfg.HandlerChain)
	if err != nil {
		return nil, err
	}

	upstreamCfg, exists := m.config.Upstreams[cfg.Upstream]
	if !exists {
		return nil, fmt.Errorf("upstream %s not found", cfg.Upstream)
	}

	servers := make([]string, 0, len(upstreamCfg.Servers))
	for _, server := range upstreamCfg.Servers {
		servers = append(servers, server.Address)
	}
	if len(servers) == 0 {
		return nil, fmt.Errorf("upstream %s has no servers", cfg.Upstream)
	}

	network := strings.ToLower(cfg.Type)
	if network != "udp" {
		network = "tcp"
	}
	poolMode := upstream.ModeDedicated
	if policy, ok := protocolPlugin.(plugin.UpstreamReusePolicy); ok && policy.UpstreamReuseAllowed() {
		poolMode = upstream.ModeForProtocol(effectiveProtocol)
	}
	upstreamPool := upstream.NewPool(network, servers, poolMode)

	bufferPool := newFixedBufferPool(cfg.Settings.GetBufferSize())

	return &Listener{
		name:         cfg.Name,
		config:       cfg,
		l4Plugins:    l4Plugins,
		protocol:     protocolPlugin,
		handlerChain: handlerChain,
		upstreamPool: upstreamPool,
		bufferPool:   bufferPool,
		network:      network,
	}, nil
}

func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()

	for name, listener := range m.listeners {
		listener.Stop()
		log.Printf("[Listener] Stopped %s", name)
	}
}

type Listener struct {
	name         string
	config       *config.ListenerConfig
	l4Plugins    []plugin.L4Plugin
	protocol     plugin.ProtocolPlugin
	handlerChain *plugin.HandlerChain
	upstreamPool plugin.UpstreamPool
	bufferPool   plugin.BufferPool
	network      string
	netListener  net.Listener
	packetConn   net.PacketConn
}

func (l *Listener) Start(ctx context.Context) error {
	if l.network == "udp" {
		return l.startUDP(ctx)
	}
	return l.startTCP(ctx)
}

func (l *Listener) startTCP(ctx context.Context) error {
	var err error
	l.netListener, err = net.Listen("tcp", l.config.BindAddress)
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}

	log.Printf("[Listener] %s: Accepting TCP connections on %s", l.name, l.config.BindAddress)

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		conn, err := l.netListener.Accept()
		if err != nil {
			log.Printf("[Listener] %s: Accept error: %v", l.name, err)
			continue
		}

		go l.handleTCPConnection(ctx, conn)
	}
}

func (l *Listener) startUDP(ctx context.Context) error {
	var err error
	l.packetConn, err = net.ListenPacket("udp", l.config.BindAddress)
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}

	log.Printf("[Listener] %s: Accepting UDP packets on %s", l.name, l.config.BindAddress)

	conn := &plugin.Connection{
		PacketConn:   l.packetConn,
		LocalAddr:    l.packetConn.LocalAddr(),
		ListenerName: l.name,
		Network:      l.network,
		Protocol:     l.protocol.Name(),
		UpstreamPool: l.upstreamPool,
		BufferPool:   l.bufferPool,
		L4Plugins:    l.l4Plugins,
		HandlerChain: l.handlerChain,
		ReadTimeout:  l.config.Settings.GetReadTimeout(),
		WriteTimeout: l.config.Settings.GetWriteTimeout(),
		IdleTimeout:  l.config.Settings.GetIdleTimeout(),
		BufferSize:   l.config.Settings.GetBufferSize(),
	}

	if err := l.protocol.Parse(ctx, conn); err != nil {
		log.Printf("[Listener] %s: UDP protocol error: %v", l.name, err)
		return err
	}

	return nil
}

func (l *Listener) handleTCPConnection(ctx context.Context, conn net.Conn) {
	remoteAddr := conn.RemoteAddr()
	localAddr := conn.LocalAddr()
	log.Printf("[Listener] %s: New connection from %s", l.name, remoteAddr)

	// Execute L4 plugin chain
	for _, p := range l.l4Plugins {
		// Check decision
		decision := p.OnConnect(ctx, remoteAddr, localAddr)
		if decision == plugin.DecisionReject {
			log.Printf("[Listener] %s: Connection rejected by %s", l.name, p.Name())
			return
		}

		// Allow plugin to wrap connection (e.g., TLS)
		wrappedConn := p.WrapConnection(conn)
		if wrappedConn == nil {
			log.Printf("[Listener] %s: Connection rejected by %s (wrap)", l.name, p.Name())
			return
		}
		conn = wrappedConn
	}

	protocolConn := &plugin.Connection{
		Conn:         conn,
		RemoteAddr:   remoteAddr,
		LocalAddr:    localAddr,
		ListenerName: l.name,
		Network:      l.network,
		Protocol:     l.protocol.Name(),
		UpstreamPool: l.upstreamPool,
		BufferPool:   l.bufferPool,
		L4Plugins:    l.l4Plugins,
		HandlerChain: l.handlerChain,
		ReadTimeout:  l.config.Settings.GetReadTimeout(),
		WriteTimeout: l.config.Settings.GetWriteTimeout(),
		IdleTimeout:  l.config.Settings.GetIdleTimeout(),
		BufferSize:   l.config.Settings.GetBufferSize(),
	}

	if err := l.protocol.Parse(ctx, protocolConn); err != nil {
		log.Printf("[Listener] %s: Protocol error: %v", l.name, err)
	}
}

func (l *Listener) Stop() {
	if l.netListener != nil {
		l.netListener.Close()
	}
	if l.packetConn != nil {
		l.packetConn.Close()
	}
}

func (m *Manager) buildHandlerChain(cfg *config.HandlerChainConfig) (*plugin.HandlerChain, error) {
	if cfg == nil {
		return &plugin.HandlerChain{}, nil
	}

	inbound := make([]plugin.HandlerPlugin, 0, len(cfg.Inbound))
	for _, name := range cfg.Inbound {
		handler, err := m.registry.GetHandlerPlugin(name)
		if err != nil {
			return nil, fmt.Errorf("failed to load inbound handler %s: %w", name, err)
		}
		inbound = append(inbound, handler)
	}

	outbound := make([]plugin.HandlerPlugin, 0, len(cfg.Outbound))
	for _, name := range cfg.Outbound {
		handler, err := m.registry.GetHandlerPlugin(name)
		if err != nil {
			return nil, fmt.Errorf("failed to load outbound handler %s: %w", name, err)
		}
		outbound = append(outbound, handler)
	}

	return &plugin.HandlerChain{
		Inbound:  inbound,
		Outbound: outbound,
	}, nil
}
