// Package datadashboard provides optional schema-driven record management
// inside the existing Lattice administrator dashboard.
package datadashboard

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data"
)

// Module is an optional Data Dashboard component provider.
type Module interface {
	core.Module
	core.SetupModule
	dashboard.ComponentProvider
	admin.AdminPermissionProvider
}

type module struct {
	config    Config
	component *component
	mu        sync.RWMutex
	store     data.Module
	renderers map[string]FieldRenderer
	keys      *keyCodec
}

// New validates configuration and creates a module with stable component identity.
func New(config Config) (Module, error) {
	config, err := normalizeConfig(config)
	if err != nil {
		return nil, err
	}
	keys, err := newKeyCodec(config.RecordKeySecret)
	if err != nil {
		return nil, err
	}
	m := &module{config: config, keys: keys}
	m.component = &component{namespace: config.PermissionNamespace, owner: m}
	return m, nil
}

func (m *module) GetDashboardComponents() []dashboard.Component {
	return []dashboard.Component{m.component}
}

func (m *module) GetAdminPermissionDefinitions() []admin.PermissionDefinition {
	namespace := m.config.PermissionNamespace
	return []admin.PermissionDefinition{
		{Key: namespace + ".read", Name: "Read data records", Description: "Browse registered data models and records."},
		{Key: namespace + ".create", Name: "Create data records", Description: "Create records in registered data models."},
		{Key: namespace + ".update", Name: "Update data records", Description: "Edit records in registered data models."},
		{Key: namespace + ".delete", Name: "Delete data records", Description: "Delete records in registered data models."},
	}
}

func (m *module) Setup(_ context.Context, manager *core.ModuleManager, key string) ([]string, error) {
	if key != m.config.PermissionNamespace {
		return nil, fmt.Errorf("data dashboard module key %q must match PermissionNamespace %q", key, m.config.PermissionNamespace)
	}
	var selected data.Module
	selectedKey := m.config.DataModuleKey
	if m.config.DataModuleKey != "" {
		registered, ok := manager.GetModule(m.config.DataModuleKey)
		if !ok {
			return nil, fmt.Errorf("configured Data module %q is missing", m.config.DataModuleKey)
		}
		selected, ok = registered.(data.Module)
		if !ok {
			return nil, fmt.Errorf("configured module %q does not provide Data", m.config.DataModuleKey)
		}
	} else {
		providers := manager.FindModules[data.Module]()
		if len(providers) != 1 {
			return nil, fmt.Errorf("data dashboard requires exactly one Data module (found %d)", len(providers))
		}
		for key, provider := range providers {
			selectedKey = key
			selected = provider
		}
	}
	// HTTP route providers also satisfy dashboard.Module structurally, so select
	// the explicit dashboard host marker to avoid matching Health HTTP or app routes.
	portals := make(map[string]dashboard.Module)
	for candidateKey, host := range manager.FindModules[dashboard.ComponentHost]() {
		portal, ok := host.(dashboard.Module)
		if ok {
			portals[candidateKey] = portal
		}
	}
	if len(portals) != 1 {
		return nil, fmt.Errorf("data dashboard requires exactly one Dashboard module (found %d)", len(portals))
	}
	providers := manager.FindModules[FieldRendererProvider]()
	providerMaps := make(map[string]map[string]FieldRenderer, len(providers))
	providerKeys := make([]string, 0, len(providers))
	for providerKey := range providers {
		providerKeys = append(providerKeys, providerKey)
	}
	sort.Strings(providerKeys)
	for _, providerKey := range providerKeys {
		providerMaps[providerKey] = providers[providerKey].GetDataDashboardFieldRenderers()
	}
	renderers, err := qualifyRenderers(providerMaps)
	if err != nil {
		return nil, fmt.Errorf("discover data dashboard field renderers: %w", err)
	}
	if err := installExplicitCreateCallback(selected.GetDB()); err != nil {
		return nil, fmt.Errorf("install explicit field create callback: %w", err)
	}
	if err := installExplicitUpdateCallback(selected.GetDB()); err != nil {
		return nil, fmt.Errorf("install explicit field update callback: %w", err)
	}
	m.mu.Lock()
	m.store = selected
	m.renderers = renderers
	m.mu.Unlock()
	portalKeys := make([]string, 0, len(portals))
	for portalKey := range portals {
		portalKeys = append(portalKeys, portalKey)
	}
	return []string{selectedKey, portalKeys[0]}, nil
}

func (m *module) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
