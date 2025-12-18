package api

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/arvindh123/mproxy-v2/pkg/config"
	"github.com/arvindh123/mproxy-v2/pkg/listener"
	"github.com/arvindh123/mproxy-v2/pkg/plugin"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type AdminServer struct {
	config      *config.Config
	registry    *plugin.Registry
	listenerMgr *listener.Manager
	router      *chi.Mux
	server      *http.Server
}

func NewAdminServer(cfg *config.Config, registry *plugin.Registry, lm *listener.Manager) *AdminServer {
	s := &AdminServer{
		config:      cfg,
		registry:    registry,
		listenerMgr: lm,
		router:      chi.NewRouter(),
	}

	s.setupRoutes()
	return s
}

func (s *AdminServer) setupRoutes() {
	s.router.Use(middleware.Logger)
	s.router.Use(middleware.Recoverer)
	s.router.Use(s.authMiddleware)

	s.router.Get("/api/v1/health", s.handleHealth)
	s.router.Get("/api/v1/plugins", s.handleListPlugins)
	s.router.Get("/api/v1/plugins/{type}/{name}/config", s.handleGetPluginConfig)
	s.router.Put("/api/v1/plugins/{type}/{name}/config", s.handleUpdatePluginConfig)
	s.router.Get("/api/v1/metrics/plugins/{name}", s.handleGetPluginMetrics)
	s.router.Get("/api/v1/listeners", s.handleListListeners)
}

func (s *AdminServer) Start() error {
	s.server = &http.Server{
		Addr:    s.config.AdminAPI.BindAddress,
		Handler: s.router,
	}
	return s.server.ListenAndServe()
}

func (s *AdminServer) Stop() {
	if s.server != nil {
		s.server.Close()
	}
}

func (s *AdminServer) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("Authorization")
		expected := "Bearer " + s.config.AdminAPI.Auth.Token
		if token != expected {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *AdminServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *AdminServer) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	plugins := s.registry.ListPlugins()
	json.NewEncoder(w).Encode(plugins)
}

func (s *AdminServer) handleGetPluginConfig(w http.ResponseWriter, r *http.Request) {
	pluginType := chi.URLParam(r, "type")
	pluginName := chi.URLParam(r, "name")
	listenerName := r.URL.Query().Get("listener")
	if listenerName == "" {
		listenerName = "default"
	}

	p, err := s.registry.GetL4Plugin(listenerName, pluginName)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	if configurable, ok := p.(plugin.DynamicConfigurable); ok {
		config := configurable.GetConfig(listenerName)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"plugin":   pluginName,
			"type":     pluginType,
			"listener": listenerName,
			"config":   config,
		})
	} else {
		http.Error(w, "Plugin does not support config retrieval", http.StatusBadRequest)
	}
}

func (s *AdminServer) handleUpdatePluginConfig(w http.ResponseWriter, r *http.Request) {
	pluginName := chi.URLParam(r, "name")

	var req struct {
		Listener string                 `json:"listener"`
		Config   map[string]interface{} `json:"config"`
		Comment  string                 `json:"comment"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if req.Listener == "" {
		req.Listener = "default"
	}

	p, err := s.registry.GetL4Plugin(req.Listener, pluginName)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	configurable, ok := p.(plugin.DynamicConfigurable)
	if !ok {
		http.Error(w, "Plugin does not support hot reload", http.StatusBadRequest)
		return
	}

	if err := configurable.ValidateConfig(req.Config); err != nil {
		http.Error(w, "Invalid config: "+err.Error(), http.StatusBadRequest)
		return
	}

	if err := configurable.UpdateConfig(req.Listener, req.Config); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	log.Printf("[AdminAPI] Plugin %s config updated for listener %s - %s",
		pluginName, req.Listener, req.Comment)

	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "success",
		"message": "Configuration updated",
		"config":  configurable.GetConfig(req.Listener),
	})
}

func (s *AdminServer) handleGetPluginMetrics(w http.ResponseWriter, r *http.Request) {
	pluginName := chi.URLParam(r, "name")
	listenerName := r.URL.Query().Get("listener")
	if listenerName == "" {
		listenerName = "default"
	}

	p, err := s.registry.GetL4Plugin(listenerName, pluginName)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	if metricsProvider, ok := p.(plugin.MetricsProvider); ok {
		metrics := metricsProvider.GetMetrics(listenerName)
		json.NewEncoder(w).Encode(metrics)
	} else {
		http.Error(w, "Plugin does not expose metrics", http.StatusBadRequest)
	}
}

func (s *AdminServer) handleListListeners(w http.ResponseWriter, r *http.Request) {
	listeners := make([]map[string]interface{}, 0)
	for _, l := range s.config.Listeners {
		listeners = append(listeners, map[string]interface{}{
			"name":         l.Name,
			"enabled":      l.Enabled,
			"type":         l.Type,
			"bind_address": l.BindAddress,
			"protocol":     l.Protocol,
		})
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"listeners": listeners,
		"count":     len(listeners),
	})
}
