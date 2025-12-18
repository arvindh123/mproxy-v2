package listener

import (
	"context"
	"fmt"
	"log"
	"net"
	"sync"

	"github.com/arvindh123/mproxy-v2/pkg/config"
	"github.com/arvindh123/mproxy-v2/pkg/plugin"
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

	return &Listener{
		name:      cfg.Name,
		config:    cfg,
		l4Plugins: l4Plugins,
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
	name        string
	config      *config.ListenerConfig
	l4Plugins   []plugin.L4Plugin
	netListener net.Listener
}

func (l *Listener) Start(ctx context.Context) error {
	var err error
	l.netListener, err = net.Listen("tcp", l.config.BindAddress)
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}

	log.Printf("[Listener] %s: Accepting connections on %s", l.name, l.config.BindAddress)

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

		go l.handleConnection(ctx, conn)
	}
}

func (l *Listener) handleConnection(ctx context.Context, conn net.Conn) {
	defer conn.Close()

	remoteAddr := conn.RemoteAddr()
	log.Printf("[Listener] %s: New connection from %s", l.name, remoteAddr)

	// Execute L4 plugin chain
	for _, p := range l.l4Plugins {
		// Check decision
		decision := p.OnConnect(ctx, remoteAddr, conn.LocalAddr())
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

	// TODO: Protocol parsing
	log.Printf("[Listener] %s: Protocol parsing not implemented - forwarding to upstream", l.name)

	// TODO: Forward to upstream
	// For now, just echo back (demo)
	buf := make([]byte, 4096)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			break
		}
		conn.Write(buf[:n])
	}

	log.Printf("[Listener] %s: Connection closed from %s", l.name, remoteAddr)
}

func (l *Listener) Stop() {
	if l.netListener != nil {
		l.netListener.Close()
	}
}
