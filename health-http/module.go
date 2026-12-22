package healthhttp

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/health"
	latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
	"github.com/go-chi/chi/v5"
)

type Module interface {
	core.SetupModule
	latticehttp.HTTPRouteProvider
}
type module struct {
	config Config
	checks health.HealthCheckProvider
}

func New(config Config) (Module, error) {
	normalized, err := normalizeConfig(config)
	if err != nil {
		return nil, err
	}
	return &module{config: normalized}, nil
}
func (m *module) GetEndpointKeys() []string { return append([]string(nil), m.config.EndpointKeys...) }
func (m *module) Setup(_ context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	providers := manager.FindModules[health.HealthCheckProvider]()
	if m.config.HealthModuleKey != "" {
		selected, ok := providers[m.config.HealthModuleKey]
		if !ok {
			return nil, fmt.Errorf("configured Health provider %q is missing", m.config.HealthModuleKey)
		}
		m.checks = selected
		return []string{m.config.HealthModuleKey}, nil
	}
	if len(providers) != 1 {
		return nil, fmt.Errorf("health HTTP requires exactly one Health provider (found %d)", len(providers))
	}
	for key, p := range providers {
		m.checks = p
		return []string{key}, nil
	}
	return nil, fmt.Errorf("Health provider unavailable")
}
func (m *module) RegisterRoutes(_ huma.API, r chi.Router) {
	r.Get("/health", m.all)
	if m.config.EnableModuleEndpoint {
		r.Get("/health/{module}", m.one)
	}
}
func (m *module) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (m *module) logger() *slog.Logger {
	if m.config.Logger != nil {
		return m.config.Logger
	}
	return slog.Default()
}
func (m *module) all(w http.ResponseWriter, r *http.Request) {
	results := m.checks.CheckAll(r.Context())
	healthy := true
	for key, result := range results {
		if result.Error != nil {
			healthy = false
			m.logger().ErrorContext(r.Context(), "health check failed", "module", key, "duration", result.Duration, "error", result.Error)
		} else {
			m.logger().DebugContext(r.Context(), "health check passed", "module", key, "duration", result.Duration)
		}
	}
	status(w, healthy)
}
