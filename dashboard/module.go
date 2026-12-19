package dashboard

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
	"github.com/go-chi/chi/v5"
)

// Module is a Core module that registers the dashboard on Lattice HTTP.
type Module interface {
	core.Module
	core.SetupModule
	latticehttp.HTTPRouteProvider
}

type module struct {
	config     Config
	mu         sync.RWMutex
	ready      bool
	handler    http.Handler
	admin      admin.AdminProvider
	search     admin.AdminSearchProvider
	components []registeredComponent
}

// New validates and snapshots dashboard configuration.
func New(config Config) (Module, error) {
	config, err := normalizeConfig(config)
	if err != nil {
		return nil, err
	}
	return &module{config: config}, nil
}

func (m *module) GetEndpointKeys() []string { return append([]string(nil), m.config.EndpointKeys...) }

func (m *module) Setup(_ context.Context, manager *core.ModuleManager, _ string) error {
	providers := manager.FindModules[admin.AdminProvider]()
	var selected admin.AdminProvider
	if m.config.AdminModuleKey != "" {
		module, ok := manager.GetModule(m.config.AdminModuleKey)
		if !ok {
			return fmt.Errorf("configured Admin module %q is missing", m.config.AdminModuleKey)
		}
		var okAdmin bool
		selected, okAdmin = module.(admin.AdminProvider)
		if !okAdmin {
			return fmt.Errorf("configured module %q does not provide Admin", m.config.AdminModuleKey)
		}
	} else if len(providers) != 1 {
		return fmt.Errorf("dashboard requires exactly one Admin provider (found %d)", len(providers))
	} else {
		for _, provider := range providers {
			selected = provider
		}
	}
	search, ok := selected.(admin.AdminSearchProvider)
	if !ok {
		return fmt.Errorf("selected Admin provider does not implement AdminSearchProvider")
	}
	components, err := discoverComponents(manager, m.config, selected, search)
	if err != nil {
		return err
	}
	router := chi.NewRouter()
	for _, component := range components {
		prefix := "/components/" + component.component.ID()
		router.Mount(prefix, component.router)
	}
	m.mu.Lock()
	m.admin = selected
	m.search = search
	m.components = components
	m.handler = router
	m.ready = true
	m.mu.Unlock()
	return nil
}

func (m *module) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

func (m *module) RegisterRoutes(_ huma.API, router chi.Router) {
	m.mu.RLock()
	handler, ready := m.handler, m.ready
	m.mu.RUnlock()
	if !ready || handler == nil {
		router.Route(m.config.BasePath, func(r chi.Router) {
			r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "dashboard is not ready", http.StatusServiceUnavailable)
			})
		})
		return
	}
	router.Mount(m.config.BasePath, handler)
}

var _ Module = (*module)(nil)
