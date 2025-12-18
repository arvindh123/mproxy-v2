package upstream

import "strings"

// Mode defines upstream connection reuse behavior.
type Mode string

const (
	ModeDedicated Mode = "dedicated"
	ModeReuse     Mode = "reuse"
)

// ModeForProtocol returns the recommended upstream mode for a protocol.
func ModeForProtocol(protocol string) Mode {
	switch normalizeProtocol(protocol) {
	case "http", "coap":
		return ModeReuse
	default:
		return ModeDedicated
	}
}

func normalizeProtocol(protocol string) string {
	p := strings.ToLower(strings.TrimSpace(protocol))

	switch p {
	case "https", "http1", "http1.1":
		return "http"
	case "coaps":
		return "coap"
	case "mqtt-over-websocket", "mqtt_over_ws", "mqtt-ws", "mqttws":
		return "mqttws"
	case "ws", "websocket", "wss":
		return "websocket"
	case "amqps":
		return "amqp"
	default:
		return p
	}
}
