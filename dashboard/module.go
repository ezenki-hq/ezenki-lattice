package dashboard

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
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
	navigation []NavigationItem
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
	allNavigation, err := navigationItems(components, m.config.BasePath, nil)
	if err != nil {
		return err
	}
	homeURL, _ := resolveURL(m.config.BasePath, "overview")
	allNavigation = append([]NavigationItem{{ComponentID: "", ProviderKey: "dashboard", NavigationEntry: NavigationEntry{ID: "overview", Label: "Overview", Icon: "home", Group: "Main", GroupOrder: 0}, URL: homeURL, IconGlyph: iconGlyph("home")}}, allNavigation...)
	allStyles, allScripts := []string(nil), []string(nil)
	for i := range components {
		component := &components[i]
		component.context.navigation = allNavigation
		for _, name := range component.resources.Stylesheets {
			allStyles = appendUnique(allStyles, assetURL(m.config.BasePath, component.component.ID(), name))
		}
		for _, name := range component.resources.Scripts {
			allScripts = appendUnique(allScripts, assetURL(m.config.BasePath, component.component.ID(), name))
		}
		if err := validateAssetEntries(component.resources.Assets, append(append([]string{}, component.resources.Stylesheets...), component.resources.Scripts...)); err != nil {
			return fmt.Errorf("component %q assets: %w", component.component.ID(), err)
		}
		assets, err := assetHandler(m.config.BasePath+"/assets/components/"+component.component.ID()+"/", component.resources.Assets, nil)
		if err != nil {
			return err
		}
		router.Mount("/assets/components/"+component.component.ID(), assets)
	}
	for i := range components {
		components[i].context.componentStyles = append([]string(nil), allStyles...)
		components[i].context.componentScripts = append([]string(nil), allScripts...)
	}
	dist, err := fs.Sub(embeddedFiles, "static/dist")
	if err != nil {
		return err
	}
	sharedAssets, err := assetHandler(m.config.BasePath+"/assets/dashboard/", dist, nil)
	if err != nil {
		return err
	}
	router.Mount("/assets/dashboard", sharedAssets)
	router.Mount("/assets/branding", brandingHandler(m.config.BasePath+"/assets/branding/", m.config.Branding))
	for _, component := range components {
		router.Mount("/components/"+component.component.ID(), component.router)
	}
	router.Get("/overview", m.handleOverview)
	router.Get("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, m.config.BasePath+"/"+m.config.DefaultLandingPage, http.StatusSeeOther)
	})
	if !routeMatches(router, "GET", "/"+m.config.DefaultLandingPage) {
		return fmt.Errorf("default landing page %q does not match a registered GET route", m.config.DefaultLandingPage)
	}
	m.mu.Lock()
	m.admin = selected
	m.search = search
	m.components = components
	m.navigation = allNavigation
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

func assetURL(base, componentID, name string) string {
	return base + "/assets/components/" + componentID + "/" + strings.TrimPrefix(name, "/")
}

func (m *module) handleOverview(w http.ResponseWriter, r *http.Request) {
	m.mu.RLock()
	components := append([]registeredComponent(nil), m.components...)
	navigation := append([]NavigationItem(nil), m.navigation...)
	m.mu.RUnlock()
	widgets, err := overviewWidgets(r.Context(), components, nil)
	if err != nil {
		http.Error(w, "dashboard unavailable", http.StatusInternalServerError)
		return
	}
	view := PageView{ApplicationName: m.config.ApplicationName, Title: "Overview", BasePath: m.config.BasePath, Navigation: navigation, NavigationGroups: groupNavigation(navigation), ActiveNavigation: "overview"}
	for i := range view.Navigation {
		view.Navigation[i].Active = view.Navigation[i].ID == "overview"
	}
	fallback := []NavigationItem(nil)
	if len(widgets) == 0 {
		fallback, err = overviewFallback(components, m.config.BasePath, nil)
		if err != nil {
			http.Error(w, "dashboard unavailable", http.StatusInternalServerError)
			return
		}
	}
	var content bytes.Buffer
	shell := shellView{PageView: view, Widgets: widgets, OverviewFallback: fallback}
	if err := dashboardTemplate.ExecuteTemplate(&content, "dashboard.overview-content", shell); err != nil {
		http.Error(w, "dashboard unavailable", http.StatusInternalServerError)
		return
	}
	if err := renderShell(w, r, view, template.HTML(content.String()), http.StatusOK, widgets, fallback); err != nil {
		http.Error(w, "dashboard unavailable", http.StatusInternalServerError)
	}
}

func appendUnique(values []string, value string) []string {
	for _, previous := range values {
		if previous == value {
			return values
		}
	}
	return append(values, value)
}
