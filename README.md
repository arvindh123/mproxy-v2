# mProxy - Multi-Protocol Proxy with Hot-Reload Plugins

A high-performance, pluggable multi-protocol proxy with dynamic configuration and hot-reload capabilities.

## Features

- ✅ **Built-in L4 Plugins**: TLS, Proxy Protocol, IP Filter, Rate Limiting
- ✅ **Hot Config Reload**: Change plugin configs without restart
- ✅ **TCP/UDP Upstream Forwarding**: Raw passthrough parser with middleware chain
- ✅ **Protocol-Aware Upstream Policy**: Dedicated connections for stateful protocols; reuse when parser supports
- ✅ **WASM Plugin Support**: User-provided plugins for L4, Protocol Parsers, Middleware (handler chain)
- ✅ **Dynamic Plugin Loading**: Load/unload/reload WASM plugins at runtime
- ✅ **Per-Listener Configuration**: Different configs for same plugin per listener
- ✅ **Metrics & Monitoring**: Real-time plugin metrics and statistics
- ✅ **Admin API**: RESTful API for configuration and management
- ✅ **Zero Downtime**: All updates without dropping connections

## Quick Start

### Build

```bash
# Build main binary
make build

# Build WASM plugins (examples)
make build-wasm-examples

# Build everything
make all
```

### Run

```bash
# Start mProxy
./bin/mproxy --config=config.yaml

# In another terminal, test admin API
curl http://localhost:9091/api/v1/plugins
```

### Hot Reload Configuration

```bash
# Update rate limit dynamically
curl -X PUT http://localhost:9091/api/v1/plugins/l4/ratelimit/config \
  -H "Authorization: Bearer secret" \
  -H "Content-Type: application/json" \
  -d '{
    "listener": "mqtt-secure",
    "config": {
      "requests_per_second": 50000,
      "burst": 100000
    }
  }'
```

## Architecture

```
┌─────────────────────────────────────────────────────────┐
│                    Client Connection                     │
└─────────────────────────────────────────────────────────┘
                         ↓
┌─────────────────────────────────────────────────────────┐
│ L4 Plugin Chain (Hot-Reloadable Config)                │
│ • Proxy Protocol → TLS → IP Filter → Rate Limit        │
│ • Built-in (fast) OR WASM (user-provided)              │
└─────────────────────────────────────────────────────────┘
                         ↓
┌─────────────────────────────────────────────────────────┐
│ Protocol Parser (WASM Plugin)                           │
│ • Parse MQTT/HTTP/CoAP/Custom Protocol                  │
│ • Extract messages for middleware (handler) chain       │
└─────────────────────────────────────────────────────────┘
                         ↓
┌─────────────────────────────────────────────────────────┐
│ Middleware (Handler) Plugin Chain (WASM)                │
│ • AuthN → AuthZ → Transform → Forward                   │
└─────────────────────────────────────────────────────────┘
                         ↓
                   Upstream Server
```

## Project Structure

```
mproxy/
├── cmd/
│   └── mproxy/              # Main binary
├── pkg/
│   ├── config/              # Configuration loader
│   ├── listener/            # TCP/UDP listener manager
│   ├── plugin/              # Plugin system
│   │   ├── builtin/         # Built-in plugins
│   │   │   ├── l4/
│   │   │   │   ├── tls/
│   │   │   │   ├── proxyprotocol/
│   │   │   │   ├── ipfilter/
│   │   │   │   └── ratelimit/
│   │   │   ├── protocol/    # Built-in protocol parsers (raw passthrough)
│   │   │   │   └── raw/      # Raw passthrough parser (TCP/UDP)
│   │   │   └── middleware/  # Built-in message processors (none yet)
│   │   ├── wasm/            # WASM plugin loader
│   │   └── registry.go      # Plugin registry
│   ├── protocol/            # Protocol parser interface
│   ├── handler/             # Handler interface (middleware chain)
│   ├── upstream/            # Upstream dialer/pool
│   ├── metrics/             # Metrics collection
│   └── api/                 # Admin HTTP API
├── wasm-examples/           # Example WASM plugins
│   ├── l4-filter/
│   ├── protocol-parser/
│   └── handler/
├── config.yaml              # Example configuration
├── Makefile
└── go.mod
```

## Configuration

See `config.yaml` for full example.

## Protocol-Aware Upstream Policy

`listeners[].protocol` selects the upstream mode. Stateful streaming protocols (MQTT, NATS, AMQP, WebSocket) use dedicated upstream connections, while request/response protocols can opt into reuse when their protocol parser supports safe boundaries. The raw passthrough parser always enforces dedicated connections to avoid cross-client leakage.

## Admin API Endpoints

- `GET /api/v1/plugins` - List all plugins
- `GET /api/v1/plugins/{type}/{name}/config` - Get plugin config
- `PUT /api/v1/plugins/{type}/{name}/config` - Update plugin config (hot reload)
- `POST /api/v1/plugins/wasm/load` - Load WASM plugin
- `POST /api/v1/plugins/wasm/unload` - Unload WASM plugin
- `GET /api/v1/metrics` - Get all metrics
- `GET /api/v1/metrics/plugins/{name}` - Get plugin-specific metrics

## Metrics

Rate limit plugin exposes:
- Requests per IP address
- Accept/reject counts
- Current rates per IP
- Configuration version

Access via:
```bash
curl http://localhost:9091/api/v1/metrics/plugins/ratelimit
```

## License

Apache 2.0
