package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/arvindh123/mproxy-v2/pkg/api"
	"github.com/arvindh123/mproxy-v2/pkg/config"
	"github.com/arvindh123/mproxy-v2/pkg/listener"
	"github.com/arvindh123/mproxy-v2/pkg/plugin"
	"github.com/arvindh123/mproxy-v2/pkg/plugin/builtin/l4/ipfilter"
	"github.com/arvindh123/mproxy-v2/pkg/plugin/builtin/l4/proxyprotocol"
	"github.com/arvindh123/mproxy-v2/pkg/plugin/builtin/l4/ratelimit"
	"github.com/arvindh123/mproxy-v2/pkg/plugin/builtin/l4/tls"
	"github.com/arvindh123/mproxy-v2/pkg/plugin/builtin/protocol/raw"
)

var (
	configFile = flag.String("config", "config.yaml", "Configuration file path")
)

func main() {
	flag.Parse()

	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.Println("🚀 Starting mProxy - Multi-Protocol Proxy")

	// Load configuration
	cfg, err := config.Load(*configFile)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}
	log.Printf("✅ Configuration loaded from %s", *configFile)

	// Create plugin registry
	registry := plugin.NewRegistry()
	log.Println("📦 Plugin registry initialized")

	// Register built-in L4 plugins
	registry.RegisterBuiltinL4("tls", tls.New)
	registry.RegisterBuiltinL4("proxy_protocol", proxyprotocol.New)
	registry.RegisterBuiltinL4("ipfilter", ipfilter.New)
	registry.RegisterBuiltinL4("ratelimit", ratelimit.New)
	log.Println("✅ Built-in plugins registered: tls, proxy_protocol, ipfilter, ratelimit")

	// Register built-in protocol parsers
	registry.RegisterBuiltinProtocol("raw", raw.New())
	log.Println("✅ Built-in protocol parsers registered: raw")

	// Create listener manager
	listenerMgr := listener.NewManager(cfg, registry)
	log.Println("🎧 Listener manager created")

	// Start listeners
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := listenerMgr.StartAll(ctx); err != nil {
		log.Fatalf("Failed to start listeners: %v", err)
	}
	log.Println("✅ All listeners started")

	// Start admin API if enabled
	var adminServer *api.AdminServer
	if cfg.AdminAPI.Enabled {
		adminServer = api.NewAdminServer(cfg, registry, listenerMgr)
		go func() {
			log.Printf("🔧 Admin API starting on %s", cfg.AdminAPI.BindAddress)
			if err := adminServer.Start(); err != nil {
				log.Printf("Admin API error: %v", err)
			}
		}()
	}

	// Start metrics server if enabled
	if cfg.Metrics.Enabled {
		log.Printf("📊 Metrics server starting on %s%s", cfg.Metrics.BindAddress, cfg.Metrics.Path)
		// TODO: Start Prometheus metrics server
	}

	log.Println("✅ mProxy is running!")
	log.Println("")
	log.Println("Press Ctrl+C to shutdown gracefully")
	log.Println("")

	// Wait for shutdown signal
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Println("")
	log.Println("🛑 Shutdown signal received, stopping gracefully...")

	// Shutdown
	cancel()
	listenerMgr.StopAll()
	if adminServer != nil {
		adminServer.Stop()
	}

	log.Println("👋 mProxy stopped")
}
