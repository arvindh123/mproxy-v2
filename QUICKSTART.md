# mProxy Quick Start Guide

## Build and Run

```bash
# 1. Build mProxy
make build

# 2. Start mProxy
./bin/mproxy --config=config.yaml
```

## Test Admin API (Hot Config Reload)

### Get Rate Limit Config
```bash
curl -H "Authorization: Bearer secret-admin-token-change-me" \
  http://localhost:9091/api/v1/plugins/l4/ratelimit/config?listener=mqtt-secure
```

### Update Rate Limit (Hot Reload - No Restart!)
```bash
curl -X PUT \
  -H "Authorization: Bearer secret-admin-token-change-me" \
  -H "Content-Type: application/json" \
  -d '{
    "listener": "mqtt-secure",
    "config": {
      "requests_per_second": 50000,
      "burst": 100000
    },
    "comment": "Increased for peak traffic"
  }' \
  http://localhost:9091/api/v1/plugins/l4/ratelimit/config/l4/ratelimit

# ✅ Changes applied instantly, no restart needed!
```

### View Rate Limit Metrics (Per-IP Statistics)
```bash
curl -H "Authorization: Bearer secret-admin-token-change-me" \
  "http://localhost:9091/api/v1/metrics/plugins/ratelimit?listener=mqtt-secure"
```

Response shows:
- Total requests, accepted, rejected
- Per-IP metrics with current rates
- Applied rate limit rules per IP
- Reject percentage

### Update IP Whitelist
```bash
curl -X PUT \
  -H "Authorization: Bearer secret-admin-token-change-me" \
  -H "Content-Type: application/json" \
  -d '{
    "listener": "mqtt-secure",
    "config": {
      "mode": "whitelist",
      "whitelist": [
        "192.168.0.0/16",
        "10.0.0.0/8",
        "172.16.0.0/12"
      ]
    }
  }' \
  http://localhost:9091/api/v1/plugins/l4/ipfilter/config
```

### List All Listeners
```bash
curl -H "Authorization: Bearer secret-admin-token-change-me" \
  http://localhost:9091/api/v1/listeners
```

## Test with telnet

```bash
# Connect to MQTT listener (will be rate limited)
telnet localhost 8883

# Or plain MQTT
telnet localhost 1883
```

## Configuration

Edit `config.yaml` to:
- Add/remove listeners
- Configure plugin chains per listener
- Set rate limits, IP filters, etc.
- Enable/disable plugins

Then use Admin API to hot-reload configs without restart!

## Key Features

✅ **Per-Listener Plugin Config**: Each listener can have different config for same plugin
✅ **Hot Config Reload**: Change rate limits, IP filters without restart
✅ **Metrics**: Real-time per-IP rate limit statistics
✅ **Plugin Chaining**: L4 plugins execute in order
✅ **Built-in Plugins**: TLS, Proxy Protocol, IP Filter, Rate Limit
✅ **WASM Support**: Load custom user plugins (see wasm-examples/)

## Architecture

```
Client → L4 Chain → Protocol Parser → Handler Chain → Upstream
         (hot reload)  (TODO)          (TODO)
```

Current implementation:
- ✅ L4 plugin chain with hot reload
- ✅ Rate limiting with per-IP metrics
- ✅ IP filtering (whitelist/blacklist)
- ✅ TLS/mTLS termination
- ✅ Proxy Protocol v1/v2
- ✅ Raw passthrough protocol parser (TCP/UDP) with upstream forwarding
- ✅ Admin API for hot config updates
- 🚧 Protocol-aware parsers (MQTT/HTTP/etc.)
- 🚧 Handler plugins (interface ready)
- 🚧 WASM plugin loader (structure ready)

## Next Steps

1. Implement protocol parsers (MQTT, HTTP, CoAP in pkg/protocol/)
2. Implement handlers (AuthN, AuthZ in pkg/handler/)
3. Implement WASM loader (pkg/plugin/wasm/)
4. Add upstream connection pooling
5. Add health checks
6. Add more metrics

Enjoy building with mProxy! 🚀
