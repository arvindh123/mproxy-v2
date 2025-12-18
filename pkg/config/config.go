package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Config represents the complete mProxy configuration
type Config struct {
	Version           string                        `yaml:"version"`
	AdminAPI          AdminAPIConfig                `yaml:"admin_api"`
	Metrics           MetricsConfig                 `yaml:"metrics"`
	BuiltinL4Plugins  map[string]*PluginConfig      `yaml:"builtin_l4_plugins"`
	WASMPlugins       map[string]*WASMPluginConfig  `yaml:"wasm_plugins"`
	Upstreams         map[string]*UpstreamConfig    `yaml:"upstreams"`
	Listeners         []*ListenerConfig             `yaml:"listeners"`
}

// AdminAPIConfig for hot reload and management
type AdminAPIConfig struct {
	Enabled     bool       `yaml:"enabled"`
	BindAddress string     `yaml:"bind_address"`
	Auth        AuthConfig `yaml:"auth"`
}

type AuthConfig struct {
	Type  string `yaml:"type"`
	Token string `yaml:"token"`
}

// MetricsConfig for prometheus metrics
type MetricsConfig struct {
	Enabled     bool   `yaml:"enabled"`
	BindAddress string `yaml:"bind_address"`
	Path        string `yaml:"path"`
}

// PluginConfig for built-in plugins
type PluginConfig struct {
	Enabled bool                   `yaml:"enabled"`
	Config  map[string]interface{} `yaml:"config"`
}

// WASMPluginConfig for external WASM plugins
type WASMPluginConfig struct {
	Enabled bool                   `yaml:"enabled"`
	Type    string                 `yaml:"type"` // l4, protocol, handler
	Path    string                 `yaml:"path"`
	Config  map[string]interface{} `yaml:"config"`
}

// UpstreamConfig defines upstream server pool
type UpstreamConfig struct {
	Strategy    string             `yaml:"strategy"`
	HealthCheck *HealthCheckConfig `yaml:"health_check"`
	Servers     []*ServerConfig    `yaml:"servers"`
}

type HealthCheckConfig struct {
	Enabled            bool   `yaml:"enabled"`
	Interval           string `yaml:"interval"`
	Timeout            string `yaml:"timeout"`
	UnhealthyThreshold int    `yaml:"unhealthy_threshold"`
	HealthyThreshold   int    `yaml:"healthy_threshold"`
	Path               string `yaml:"path,omitempty"`
	ExpectedStatus     int    `yaml:"expected_status,omitempty"`
}

type ServerConfig struct {
	Address        string `yaml:"address"`
	Weight         int    `yaml:"weight"`
	MaxConnections int    `yaml:"max_connections"`
}

// ListenerConfig defines a listener
type ListenerConfig struct {
	Name         string                 `yaml:"name"`
	Enabled      bool                   `yaml:"enabled"`
	Type         string                 `yaml:"type"` // tcp, udp
	BindAddress  string                 `yaml:"bind_address"`
	L4Chain      []*PluginReference     `yaml:"l4_chain"`
	Protocol     string                 `yaml:"protocol"`
	HandlerChain *HandlerChainConfig    `yaml:"handler_chain"`
	Upstream     string                 `yaml:"upstream"`
	Settings     *ListenerSettings      `yaml:"settings"`
}

// PluginReference references a plugin with optional config override
type PluginReference struct {
	Plugin string                 `yaml:"plugin"`
	Config map[string]interface{} `yaml:"config,omitempty"`
}

type HandlerChainConfig struct {
	Inbound  []string `yaml:"inbound"`
	Outbound []string `yaml:"outbound"`
}

type ListenerSettings struct {
	ReadTimeout    string `yaml:"read_timeout"`
	WriteTimeout   string `yaml:"write_timeout"`
	IdleTimeout    string `yaml:"idle_timeout"`
	MaxConnections int    `yaml:"max_connections"`
	BufferSize     int    `yaml:"buffer_size"`
}

// Load loads configuration from file
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	// Expand environment variables
	data = []byte(os.ExpandEnv(string(data)))

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	// Validate
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &cfg, nil
}

// Validate validates the configuration
func (c *Config) Validate() error {
	if c.Version == "" {
		return fmt.Errorf("version is required")
	}

	if len(c.Listeners) == 0 {
		return fmt.Errorf("at least one listener is required")
	}

	for _, listener := range c.Listeners {
		if listener.Name == "" {
			return fmt.Errorf("listener name is required")
		}
		if listener.BindAddress == "" {
			return fmt.Errorf("listener %s: bind_address is required", listener.Name)
		}
		if listener.Upstream == "" {
			return fmt.Errorf("listener %s: upstream is required", listener.Name)
		}
		if _, exists := c.Upstreams[listener.Upstream]; !exists {
			return fmt.Errorf("listener %s: upstream %s not found", listener.Name, listener.Upstream)
		}
	}

	return nil
}

// GetPluginConfig gets merged config for a plugin (global + listener override)
func (c *Config) GetPluginConfig(listenerName, pluginName string, override map[string]interface{}) map[string]interface{} {
	// Start with global config
	merged := make(map[string]interface{})
	
	if builtin, exists := c.BuiltinL4Plugins[pluginName]; exists {
		for k, v := range builtin.Config {
			merged[k] = v
		}
	}

	// Merge with override
	for k, v := range override {
		merged[k] = v
	}

	return merged
}

// GetListenerSettings returns settings with defaults
func (ls *ListenerSettings) GetReadTimeout() time.Duration {
	if ls == nil || ls.ReadTimeout == "" {
		return 60 * time.Second
	}
	d, _ := time.ParseDuration(ls.ReadTimeout)
	return d
}

func (ls *ListenerSettings) GetWriteTimeout() time.Duration {
	if ls == nil || ls.WriteTimeout == "" {
		return 60 * time.Second
	}
	d, _ := time.ParseDuration(ls.WriteTimeout)
	return d
}

func (ls *ListenerSettings) GetIdleTimeout() time.Duration {
	if ls == nil || ls.IdleTimeout == "" {
		return 300 * time.Second
	}
	d, _ := time.ParseDuration(ls.IdleTimeout)
	return d
}

func (ls *ListenerSettings) GetMaxConnections() int {
	if ls == nil || ls.MaxConnections == 0 {
		return 10000
	}
	return ls.MaxConnections
}

func (ls *ListenerSettings) GetBufferSize() int {
	if ls == nil || ls.BufferSize == 0 {
		return 65536
	}
	return ls.BufferSize
}
