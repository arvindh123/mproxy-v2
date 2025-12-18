package plugin

import (
	"fmt"
	"sync"
)

// PluginType represents the type of plugin
type PluginType string

const (
	PluginTypeBuiltin PluginType = "builtin"
	PluginTypeWASM    PluginType = "wasm"
)

// L4PluginFactory creates L4 plugin instances
type L4PluginFactory func(config map[string]interface{}) (L4Plugin, error)

// Registry manages all plugins (built-in and WASM)
type Registry struct {
	mu sync.RWMutex

	// Built-in plugin factories
	builtinL4       map[string]L4PluginFactory
	builtinProtocol map[string]ProtocolPlugin
	builtinHandler  map[string]HandlerPlugin

	// Loaded WASM plugins
	wasmL4       map[string]*WASMPluginInstance
	wasmProtocol map[string]*WASMPluginInstance
	wasmHandler  map[string]*WASMPluginInstance

	// Plugin instances per listener
	listenerPlugins map[string]map[string]L4Plugin // listener -> plugin name -> instance
}

// WASMPluginInstance represents a loaded WASM plugin
type WASMPluginInstance struct {
	Name   string
	Type   string
	Path   string
	Module interface{} // Wazero module
	Config map[string]interface{}
}

// NewRegistry creates a new plugin registry
func NewRegistry() *Registry {
	return &Registry{
		builtinL4:       make(map[string]L4PluginFactory),
		builtinProtocol: make(map[string]ProtocolPlugin),
		builtinHandler:  make(map[string]HandlerPlugin),
		wasmL4:          make(map[string]*WASMPluginInstance),
		wasmProtocol:    make(map[string]*WASMPluginInstance),
		wasmHandler:     make(map[string]*WASMPluginInstance),
		listenerPlugins: make(map[string]map[string]L4Plugin),
	}
}

// RegisterBuiltinL4 registers a built-in L4 plugin factory
func (r *Registry) RegisterBuiltinL4(name string, factory L4PluginFactory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.builtinL4[name] = factory
}

// RegisterBuiltinProtocol registers a built-in protocol parser
func (r *Registry) RegisterBuiltinProtocol(name string, plugin ProtocolPlugin) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.builtinProtocol[name] = plugin
}

// RegisterBuiltinHandler registers a built-in handler
func (r *Registry) RegisterBuiltinHandler(name string, plugin HandlerPlugin) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.builtinHandler[name] = plugin
}

// GetProtocolPlugin gets a built-in protocol plugin by name.
func (r *Registry) GetProtocolPlugin(name string) (ProtocolPlugin, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if plugin, exists := r.builtinProtocol[name]; exists {
		return plugin, nil
	}

	return nil, fmt.Errorf("protocol plugin not found: %s", name)
}

// GetHandlerPlugin gets a built-in handler plugin by name.
func (r *Registry) GetHandlerPlugin(name string) (HandlerPlugin, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if plugin, exists := r.builtinHandler[name]; exists {
		return plugin, nil
	}

	return nil, fmt.Errorf("handler plugin not found: %s", name)
}

// GetOrCreateL4Plugin gets or creates an L4 plugin instance for a listener
func (r *Registry) GetOrCreateL4Plugin(listenerName, pluginName string, config map[string]interface{}) (L4Plugin, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Check if instance already exists for this listener
	if listenerMap, exists := r.listenerPlugins[listenerName]; exists {
		if instance, exists := listenerMap[pluginName]; exists {
			return instance, nil
		}
	}

	// Create new instance
	factory, exists := r.builtinL4[pluginName]
	if !exists {
		return nil, fmt.Errorf("plugin not found: %s", pluginName)
	}

	instance, err := factory(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create plugin: %w", err)
	}

	// Store instance
	if r.listenerPlugins[listenerName] == nil {
		r.listenerPlugins[listenerName] = make(map[string]L4Plugin)
	}
	r.listenerPlugins[listenerName][pluginName] = instance

	return instance, nil
}

// GetL4Plugin gets an L4 plugin instance for a specific listener
func (r *Registry) GetL4Plugin(listenerName, pluginName string) (L4Plugin, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if listenerMap, exists := r.listenerPlugins[listenerName]; exists {
		if instance, exists := listenerMap[pluginName]; exists {
			return instance, nil
		}
	}

	return nil, fmt.Errorf("plugin instance not found: %s for listener %s", pluginName, listenerName)
}

// LoadWASMPlugin loads a WASM plugin
func (r *Registry) LoadWASMPlugin(name, pluginType, path string, config map[string]interface{}) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Load WASM module (implementation in wasm package)
	instance := &WASMPluginInstance{
		Name:   name,
		Type:   pluginType,
		Path:   path,
		Config: config,
	}

	// Store based on type
	switch pluginType {
	case "l4":
		r.wasmL4[name] = instance
	case "protocol":
		r.wasmProtocol[name] = instance
	case "handler":
		r.wasmHandler[name] = instance
	default:
		return fmt.Errorf("invalid plugin type: %s", pluginType)
	}

	return nil
}

// UnloadWASMPlugin unloads a WASM plugin
func (r *Registry) UnloadWASMPlugin(name, pluginType string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	switch pluginType {
	case "l4":
		delete(r.wasmL4, name)
	case "protocol":
		delete(r.wasmProtocol, name)
	case "handler":
		delete(r.wasmHandler, name)
	default:
		return fmt.Errorf("invalid plugin type: %s", pluginType)
	}

	return nil
}

// ListPlugins lists all plugins
func (r *Registry) ListPlugins() map[string][]string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make(map[string][]string)

	// Built-in L4
	builtinL4 := make([]string, 0, len(r.builtinL4))
	for name := range r.builtinL4 {
		builtinL4 = append(builtinL4, name)
	}
	result["builtin_l4"] = builtinL4

	// Built-in protocol
	builtinProtocol := make([]string, 0, len(r.builtinProtocol))
	for name := range r.builtinProtocol {
		builtinProtocol = append(builtinProtocol, name)
	}
	result["builtin_protocol"] = builtinProtocol

	// Built-in middleware (handler chain)
	builtinMiddleware := make([]string, 0, len(r.builtinHandler))
	for name := range r.builtinHandler {
		builtinMiddleware = append(builtinMiddleware, name)
	}
	result["builtin_middleware"] = builtinMiddleware

	// WASM L4
	wasmL4 := make([]string, 0, len(r.wasmL4))
	for name := range r.wasmL4 {
		wasmL4 = append(wasmL4, name)
	}
	result["wasm_l4"] = wasmL4

	// WASM protocol
	wasmProtocol := make([]string, 0, len(r.wasmProtocol))
	for name := range r.wasmProtocol {
		wasmProtocol = append(wasmProtocol, name)
	}
	result["wasm_protocol"] = wasmProtocol

	// WASM middleware (handler chain)
	wasmMiddleware := make([]string, 0, len(r.wasmHandler))
	for name := range r.wasmHandler {
		wasmMiddleware = append(wasmMiddleware, name)
	}
	result["wasm_middleware"] = wasmMiddleware

	return result
}
