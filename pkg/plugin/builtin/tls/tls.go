package tls

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log"
	"net"
	"os"
	"sync"

	"github.com/arvindh123/mproxy-v2/pkg/plugin"
)

// TLSPlugin handles TLS/mTLS termination
type TLSPlugin struct {
	name string
	mu   sync.RWMutex

	// Per-listener configurations
	configs map[string]*tls.Config
	// Track if mTLS is enabled per listener
	mtlsEnabled map[string]bool
}

// New creates a new TLS plugin instance
func New(config map[string]interface{}) (plugin.L4Plugin, error) {
	p := &TLSPlugin{
		name:        "tls",
		configs:     make(map[string]*tls.Config),
		mtlsEnabled: make(map[string]bool),
	}

	// Initialize with default config
	if err := p.UpdateConfig("default", config); err != nil {
		return nil, err
	}

	return p, nil
}

func (p *TLSPlugin) Name() string {
	return p.name
}

func (p *TLSPlugin) OnConnect(ctx context.Context, remoteAddr, localAddr net.Addr) plugin.Decision {
	// TLS doesn't make decisions at connection time
	return plugin.DecisionContinue
}

func (p *TLSPlugin) WrapConnection(conn net.Conn) net.Conn {
	// Get listener name from connection metadata
	listenerName := "default" // TODO: Get from context

	p.mu.RLock()
	tlsConfig, exists := p.configs[listenerName]
	mtls := p.mtlsEnabled[listenerName]
	p.mu.RUnlock()

	if !exists {
		log.Printf("[TLS] No config for listener, using default")
		p.mu.RLock()
		tlsConfig = p.configs["default"]
		mtls = p.mtlsEnabled["default"]
		p.mu.RUnlock()
	}

	// Wrap connection with TLS
	tlsConn := tls.Server(conn, tlsConfig)

	// Perform handshake
	if err := tlsConn.Handshake(); err != nil {
		log.Printf("[TLS] Handshake failed from %s: %v", conn.RemoteAddr(), err)
		conn.Close()
		return nil
	}

	// Verify client certificate if mTLS
	if mtls {
		state := tlsConn.ConnectionState()
		if len(state.PeerCertificates) == 0 {
			log.Printf("[TLS] mTLS: No client certificate from %s", conn.RemoteAddr())
			conn.Close()
			return nil
		}

		clientCert := state.PeerCertificates[0]
		log.Printf("[TLS] mTLS: Client authenticated: CN=%s", clientCert.Subject.CommonName)
	}

	log.Printf("[TLS] Connection established with %s (TLS %s)",
		conn.RemoteAddr(),
		getTLSVersion(tlsConn.ConnectionState().Version))

	return tlsConn
}

func (p *TLSPlugin) OnData(ctx context.Context, buf []byte) ([]byte, bool) {
	// TLS handles data transparently
	return buf, true
}

func (p *TLSPlugin) OnClose(ctx context.Context, remoteAddr net.Addr) {
	// Cleanup if needed
}

// UpdateConfig implements DynamicConfigurable
func (p *TLSPlugin) UpdateConfig(listenerName string, newConfig map[string]interface{}) error {
	// Validate first
	if err := p.ValidateConfig(newConfig); err != nil {
		return err
	}

	// Build TLS config
	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
	}

	// Load certificate
	certFile, _ := newConfig["cert_file"].(string)
	keyFile, _ := newConfig["key_file"].(string)

	if certFile != "" && keyFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return fmt.Errorf("failed to load certificate: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
	}

	// Parse TLS versions
	if minVer, ok := newConfig["min_version"].(string); ok {
		tlsConfig.MinVersion = parseTLSVersion(minVer)
	}
	if maxVer, ok := newConfig["max_version"].(string); ok {
		tlsConfig.MaxVersion = parseTLSVersion(maxVer)
	}

	// Check for mTLS config
	mtlsEnabled := false
	if mtlsCfg, ok := newConfig["mtls"].(map[string]interface{}); ok {
		if enabled, ok := mtlsCfg["enabled"].(bool); ok && enabled {
			mtlsEnabled = true

			// Load CA certificate
			if caFile, ok := mtlsCfg["ca_file"].(string); ok {
				caCert, err := os.ReadFile(caFile)
				if err != nil {
					return fmt.Errorf("failed to read CA file: %w", err)
				}

				caCertPool := x509.NewCertPool()
				if !caCertPool.AppendCertsFromPEM(caCert) {
					return fmt.Errorf("failed to parse CA certificate")
				}

				tlsConfig.ClientCAs = caCertPool

				// Require and verify client cert
				if verify, ok := mtlsCfg["verify_client"].(bool); ok && verify {
					tlsConfig.ClientAuth = tls.RequireAndVerifyClientCert
				} else {
					tlsConfig.ClientAuth = tls.RequireAnyClientCert
				}
			}
		}
	}

	// Store config
	p.mu.Lock()
	p.configs[listenerName] = tlsConfig
	p.mtlsEnabled[listenerName] = mtlsEnabled
	p.mu.Unlock()

	log.Printf("[TLS] Config updated for listener %s (mTLS: %v)", listenerName, mtlsEnabled)

	return nil
}

// GetConfig implements DynamicConfigurable
func (p *TLSPlugin) GetConfig(listenerName string) map[string]interface{} {
	p.mu.RLock()
	defer p.mu.RUnlock()

	config := make(map[string]interface{})
	if tlsConfig, exists := p.configs[listenerName]; exists {
		config["min_version"] = getTLSVersionString(tlsConfig.MinVersion)
		config["max_version"] = getTLSVersionString(tlsConfig.MaxVersion)
		config["mtls_enabled"] = p.mtlsEnabled[listenerName]
	}

	return config
}

// ValidateConfig implements DynamicConfigurable
func (p *TLSPlugin) ValidateConfig(config map[string]interface{}) error {
	certFile, hasCert := config["cert_file"].(string)
	keyFile, hasKey := config["key_file"].(string)

	if hasCert && hasKey {
		// Validate certificate files exist
		if _, err := os.Stat(certFile); err != nil {
			return fmt.Errorf("cert_file not found: %s", certFile)
		}
		if _, err := os.Stat(keyFile); err != nil {
			return fmt.Errorf("key_file not found: %s", keyFile)
		}

		// Try to load them
		if _, err := tls.LoadX509KeyPair(certFile, keyFile); err != nil {
			return fmt.Errorf("invalid certificate/key pair: %w", err)
		}
	}

	// Validate mTLS config
	if mtlsCfg, ok := config["mtls"].(map[string]interface{}); ok {
		if enabled, ok := mtlsCfg["enabled"].(bool); ok && enabled {
			if caFile, ok := mtlsCfg["ca_file"].(string); ok {
				if _, err := os.Stat(caFile); err != nil {
					return fmt.Errorf("ca_file not found: %s", caFile)
				}
			} else {
				return fmt.Errorf("ca_file required when mTLS is enabled")
			}
		}
	}

	return nil
}

func parseTLSVersion(version string) uint16 {
	switch version {
	case "1.0":
		return tls.VersionTLS10
	case "1.1":
		return tls.VersionTLS11
	case "1.2":
		return tls.VersionTLS12
	case "1.3":
		return tls.VersionTLS13
	default:
		return tls.VersionTLS13
	}
}

func getTLSVersion(version uint16) string {
	switch version {
	case tls.VersionTLS10:
		return "1.0"
	case tls.VersionTLS11:
		return "1.1"
	case tls.VersionTLS12:
		return "1.2"
	case tls.VersionTLS13:
		return "1.3"
	default:
		return "unknown"
	}
}

func getTLSVersionString(version uint16) string {
	return getTLSVersion(version)
}
