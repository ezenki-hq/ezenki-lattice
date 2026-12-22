// Package http provides the Lattice HTTP server module.
package http

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/go-chi/chi/v5"
)

// HTTPRouteProvider registers Huma operations and standard Chi routes.
type HTTPRouteProvider interface {
	GetEndpointKeys() []string
	RegisterRoutes(api huma.API, router chi.Router)
}

// Config configures the default listener or endpoint-key address mapping.
type Config struct {
	DefaultHost string
	DefaultPort int
	Endpoints   map[string]string
	Listeners   map[string]ListenerConfig
}

// ListenerConfig configures one listener, selected by its full address.
type ListenerConfig struct {
	ReadTimeout       time.Duration
	ReadHeaderTimeout time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
	MaxHeaderBytes    int
	Middleware        []func(http.Handler) http.Handler
	ConfigureHuma     func(*huma.Config)
}

type providerRegistration struct {
	key      string
	provider HTTPRouteProvider
}

type listenerPlan struct {
	address   string
	config    ListenerConfig
	providers []providerRegistration
}

type module struct {
	config  Config
	healthy atomic.Bool
}

func (m *module) Setup(_ context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	return resolveListenerDependencies(m.config, manager.FindModules[HTTPRouteProvider]())
}

func resolveListenerDependencies(config Config, providers map[string]HTTPRouteProvider) ([]string, error) {
	plans, err := resolveListeners(config, providers)
	if err != nil {
		return nil, err
	}
	dependencies := make([]string, 0)
	for _, plan := range plans {
		for _, provider := range plan.providers {
			dependencies = append(dependencies, provider.key)
		}
	}
	return dependencies, nil
}

// New creates an HTTP module with an independent configuration snapshot.
func New(config Config) core.Module {
	config.Endpoints = cloneMap(config.Endpoints)
	config.Listeners = cloneMap(config.Listeners)
	for address, listener := range config.Listeners {
		listener.Middleware = append([]func(http.Handler) http.Handler(nil), listener.Middleware...)
		config.Listeners[address] = listener
	}
	return &module{config: config}
}

func resolveListeners(config Config, providers map[string]HTTPRouteProvider) ([]listenerPlan, error) {
	plansByAddress := make(map[string]*listenerPlan)
	if config.Endpoints == nil {
		port := config.DefaultPort
		if port == 0 {
			port = 8080
		}
		if port < 1 || port > 65535 {
			return nil, fmt.Errorf("default port %d is outside 1..65535", config.DefaultPort)
		}
		address := net.JoinHostPort(config.DefaultHost, strconv.Itoa(port))
		plansByAddress[address] = &listenerPlan{address: address, config: config.Listeners[address]}
		for key, provider := range providers {
			plansByAddress[address].providers = append(plansByAddress[address].providers, providerRegistration{key: key, provider: provider})
		}
	} else {
		for key, address := range config.Endpoints {
			if address == "" {
				return nil, fmt.Errorf("endpoint %q has an empty listener address", key)
			}
			if plansByAddress[address] == nil {
				plansByAddress[address] = &listenerPlan{address: address, config: config.Listeners[address]}
			}
		}
		for key, provider := range providers {
			seen := make(map[string]struct{})
			for _, endpoint := range provider.GetEndpointKeys() {
				address, ok := config.Endpoints[endpoint]
				if !ok {
					return nil, fmt.Errorf("HTTP route provider %q references unknown endpoint %q", key, endpoint)
				}
				if _, ok := seen[address]; ok {
					continue
				}
				seen[address] = struct{}{}
				plansByAddress[address].providers = append(plansByAddress[address].providers, providerRegistration{key: key, provider: provider})
			}
		}
	}
	addresses := make([]string, 0, len(plansByAddress))
	for address := range plansByAddress {
		addresses = append(addresses, address)
	}
	sort.Strings(addresses)
	plans := make([]listenerPlan, 0, len(addresses))
	for _, address := range addresses {
		plan := plansByAddress[address]
		sort.Slice(plan.providers, func(i, j int) bool { return plan.providers[i].key < plan.providers[j].key })
		if plan.config.ShutdownTimeout < 0 {
			return nil, fmt.Errorf("listener %q has negative shutdown timeout", address)
		}
		plans = append(plans, *plan)
	}
	return plans, nil
}

func cloneMap[K comparable, V any](values map[K]V) map[K]V {
	if values == nil {
		return nil
	}
	result := make(map[K]V, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func (m *module) Run(ctx context.Context, manager *core.ModuleManager, _ string) error {
	if ctx.Err() != nil {
		return nil
	}
	plans, err := resolveListeners(m.config, manager.FindModules[HTTPRouteProvider]())
	if err != nil {
		return err
	}
	bound := make([]boundListener, 0, len(plans))
	for _, plan := range plans {
		listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", plan.address)
		if err != nil {
			for _, opened := range bound {
				_ = opened.listener.Close()
			}
			return fmt.Errorf("listen on %q: %w", plan.address, err)
		}
		bound = append(bound, boundListener{address: plan.address, server: newServer(plan), listener: listener, shutdownTimeout: plan.config.ShutdownTimeout})
	}
	m.healthy.Store(len(bound) > 0)
	stop := context.AfterFunc(ctx, func() { m.healthy.Store(false) })
	defer func() { stop(); m.healthy.Store(false) }()
	return runServers(ctx, bound)
}
