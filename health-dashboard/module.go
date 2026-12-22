package healthdashboard

import (
	"context"
	"fmt"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/health"
)

type Module interface {
	core.SetupModule
	dashboard.ComponentProvider
	admin.AdminPermissionProvider
}
type module struct {
	config    Config
	component *component
	checks    health.HealthCheckProvider
}

func New(c Config) (Module, error) {
	c, err := normalizeConfig(c)
	if err != nil {
		return nil, err
	}
	m := &module{config: c}
	m.component = &component{owner: m}
	return m, nil
}
func (m *module) GetDashboardComponents() []dashboard.Component {
	return []dashboard.Component{m.component}
}
func (m *module) GetAdminPermissionDefinitions() []admin.PermissionDefinition {
	n := m.config.PermissionNamespace
	return []admin.PermissionDefinition{{Key: n + ".read", Name: "View health checks", Description: "View registered module health status and results."}, {Key: n + ".run", Name: "Run health checks", Description: "Execute health checks on demand."}}
}
func (m *module) Setup(_ context.Context, manager *core.ModuleManager, key string) ([]string, error) {
	if key != m.config.PermissionNamespace {
		return nil, fmt.Errorf("health dashboard module key %q must match PermissionNamespace %q", key, m.config.PermissionNamespace)
	}
	providers := manager.FindModules[health.HealthCheckProvider]()
	var healthKey string
	if m.config.HealthModuleKey != "" {
		if _, ok := providers[m.config.HealthModuleKey]; !ok {
			return nil, fmt.Errorf("configured Health provider %q is missing", m.config.HealthModuleKey)
		}
		healthKey = m.config.HealthModuleKey
	} else if len(providers) == 1 {
		for k := range providers {
			healthKey = k
		}
	} else {
		return nil, fmt.Errorf("health dashboard requires exactly one Health provider (found %d)", len(providers))
	}
	portals := make(map[string]dashboard.Module)
	for candidateKey, host := range manager.FindModules[dashboard.ComponentHost]() {
		portal, ok := host.(dashboard.Module)
		if ok {
			portals[candidateKey] = portal
		}
	}
	if len(portals) != 1 {
		return nil, fmt.Errorf("health dashboard requires exactly one Dashboard module (found %d)", len(portals))
	}
	var dashboardKey string
	for k := range portals {
		dashboardKey = k
	}
	m.checks = providers[healthKey]
	return []string{healthKey, dashboardKey}, nil
}
