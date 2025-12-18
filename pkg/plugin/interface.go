package plugin

import (
	"context"
	"net"
	"time"
)

// Decision represents L4 plugin decision
type Decision uint8

const (
	DecisionAccept Decision = iota
	DecisionReject
	DecisionContinue
)

func (d Decision) String() string {
	switch d {
	case DecisionAccept:
		return "accept"
	case DecisionReject:
		return "reject"
	case DecisionContinue:
		return "continue"
	default:
		return "unknown"
	}
}

// L4Plugin interface for Layer 4 plugins
type L4Plugin interface {
	// Name returns plugin name
	Name() string

	// OnConnect is called when a new connection arrives
	OnConnect(ctx context.Context, remoteAddr, localAddr net.Addr) Decision

	// WrapConnection can wrap the connection (e.g., for TLS)
	// Return nil to reject the connection
	WrapConnection(conn net.Conn) net.Conn

	// OnData is called for data packets (mainly for UDP)
	OnData(ctx context.Context, buf []byte) ([]byte, bool)

	// OnClose is called when connection closes
	OnClose(ctx context.Context, remoteAddr net.Addr)
}

// DynamicConfigurable interface for plugins supporting hot config reload
type DynamicConfigurable interface {
	// UpdateConfig updates plugin configuration at runtime
	UpdateConfig(listenerName string, newConfig map[string]interface{}) error

	// GetConfig returns current configuration for a listener
	GetConfig(listenerName string) map[string]interface{}

	// ValidateConfig validates configuration without applying
	ValidateConfig(config map[string]interface{}) error
}

// MetricsProvider interface for plugins that expose metrics
type MetricsProvider interface {
	// GetMetrics returns plugin metrics
	GetMetrics(listenerName string) map[string]interface{}

	// ResetMetrics resets metrics counters
	ResetMetrics(listenerName string)
}

// ConfigVersion tracks configuration changes
type ConfigVersion struct {
	Version   int64                  `json:"version"`
	Timestamp time.Time              `json:"timestamp"`
	UpdatedBy string                 `json:"updated_by"`
	Listener  string                 `json:"listener"`
	Config    map[string]interface{} `json:"config"`
}

// ProtocolPlugin interface for protocol parsers
type ProtocolPlugin interface {
	// Name returns protocol name (mqtt, http, coap, etc.)
	Name() string

	// Parse handles the connection and parses protocol-specific messages
	Parse(ctx context.Context, conn *Connection) error

	// Detect checks if data matches this protocol (for auto-detection)
	Detect(data []byte) (confidence float32, err error)
}

// UpstreamReusePolicy indicates whether upstream connections can be reused between clients.
// Only use reuse when the protocol parser can guarantee message boundaries and cleanup.
type UpstreamReusePolicy interface {
	UpstreamReuseAllowed() bool
}

// Connection wraps a network connection with context
type Connection struct {
	Conn         net.Conn
	PacketConn   net.PacketConn
	RemoteAddr   net.Addr
	LocalAddr    net.Addr
	ListenerName string
	Network      string
	Protocol     string
	Metadata     map[string]interface{}
	UpstreamPool UpstreamPool
	BufferPool   BufferPool
	L4Plugins    []L4Plugin
	HandlerChain *HandlerChain
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
	BufferSize   int
}

// UpstreamPool manages upstream connections
type UpstreamPool interface {
	Get(ctx context.Context) (net.Conn, error)
	Put(conn net.Conn)
	HealthCheck(ctx context.Context) error
}

// BufferPool for memory management
type BufferPool interface {
	Get() []byte
	Put([]byte)
}

// HandlerPlugin interface for message handlers
type HandlerPlugin interface {
	// Name returns handler name
	Name() string

	// HandleInbound processes inbound messages (client -> upstream)
	HandleInbound(ctx context.Context, msg *Message) (*Message, error)

	// HandleOutbound processes outbound messages (upstream -> client)
	HandleOutbound(ctx context.Context, msg *Message) (*Message, error)
}

// HandlerChain groups inbound and outbound middleware.
type HandlerChain struct {
	Inbound  []HandlerPlugin
	Outbound []HandlerPlugin
}

// Message represents a protocol message
type Message struct {
	Protocol   string
	Direction  Direction
	ClientID   string
	Topic      string
	Payload    []byte
	Headers    map[string]string
	Metadata   map[string]interface{}
	Timestamp  time.Time
}

// Direction of message flow
type Direction uint8

const (
	DirectionInbound Direction = iota
	DirectionOutbound
)

func (d Direction) String() string {
	switch d {
	case DirectionInbound:
		return "inbound"
	case DirectionOutbound:
		return "outbound"
	default:
		return "unknown"
	}
}
