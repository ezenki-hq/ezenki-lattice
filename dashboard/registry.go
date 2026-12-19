package dashboard

import (
	"fmt"
	"html/template"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/go-chi/chi/v5"
)

type registeredComponent struct {
	provider   string
	component  Component
	navigation []NavigationEntry
	resources  Resources
	widgets    []Widget
	router     chi.Router
	templates  *template.Template
	context    *ComponentContext
}

var componentIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

func discoverComponents(manager *core.ModuleManager, config Config, adminProvider admin.AdminProvider, search admin.AdminSearchProvider) ([]registeredComponent, error) {
	providers := manager.FindModules[ComponentProvider]()
	keys := make([]string, 0, len(providers))
	for key := range providers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var result []registeredComponent
	seen := map[string]string{"admins": "dashboard"}
	seenWidgetIDs := map[string]string{}
	for _, key := range keys {
		provided := providers[key].GetDashboardComponents()
		for _, component := range provided {
			if isNilInterface(component) {
				return nil, fmt.Errorf("component provider %q returned nil component", key)
			}
			id := component.ID()
			if !componentIDPattern.MatchString(id) {
				return nil, fmt.Errorf("component provider %q returned invalid ID %q", key, id)
			}
			if previous, ok := seen[id]; ok {
				return nil, fmt.Errorf("duplicate dashboard component ID %q from %q and %q", id, previous, key)
			}
			seen[id] = key
			navigation := cloneNavigation(component.Navigation())
			if err := validateNavigation(id, navigation); err != nil {
				return nil, fmt.Errorf("component provider %q component %q: %w", key, id, err)
			}
			resources := Resources{}
			if provider, ok := component.(ResourceProvider); ok {
				resources = cloneResources(provider.DashboardResources())
			}
			widgets := []Widget(nil)
			if provider, ok := component.(WidgetProvider); ok {
				widgets = cloneWidgets(provider.DashboardWidgets())
			}

			for _, widget := range widgets {
				if widget.ID == "" || strings.TrimSpace(widget.Label) == "" || widget.Load == nil {
					return nil, fmt.Errorf("component provider %q component %q returned an invalid widget", key, id)
				}
				if previous, ok := seenWidgetIDs[id+"\x00"+widget.ID]; ok {
					return nil, fmt.Errorf("duplicate dashboard widget ID %q from components %q and %q", widget.ID, previous, id)
				}
				seenWidgetIDs[id+"\x00"+widget.ID] = id
			}
			templates, err := prepareResources(id, resources)
			if err != nil {
				return nil, fmt.Errorf("component provider %q component %q resources: %w", key, id, err)
			}
			ctx := &ComponentContext{componentID: id, basePath: config.BasePath, admin: adminProvider, search: search, resources: resources, templates: templates, applicationName: config.ApplicationName}
			router := chi.NewRouter()
			recorder := newRouteRecorder(router)
			var registrationErr error
			func() {
				defer func() {
					if recovered := recover(); recovered != nil {
						registrationErr = fmt.Errorf("route registration panicked: %v", recovered)
					}
				}()
				registrationErr = component.RegisterRoutes(recorder, ctx)
			}()
			if registrationErr != nil {
				return nil, fmt.Errorf("component provider %q component %q: %w", key, id, registrationErr)
			}
			if err := recorder.validate(); err != nil {
				return nil, fmt.Errorf("component provider %q component %q: %w", key, id, err)
			}
			for _, entry := range navigation {
				if !routeMatches(router, "GET", "/"+entry.Path) {
					return nil, fmt.Errorf("component %q navigation entry %q does not match a registered GET route", id, entry.ID)
				}
			}
			result = append(result, registeredComponent{provider: key, component: component, navigation: navigation, resources: resources, widgets: widgets, router: router, templates: templates, context: ctx})
		}
	}
	// The administrator UI is a first-party component and follows the same
	// discovery, route recording, template isolation, and namespace rules.
	builtin := newAdministration(adminProvider, search)
	navigation := cloneNavigation(builtin.Navigation())
	if err := validateNavigation(builtin.ID(), navigation); err != nil {
		return nil, fmt.Errorf("built-in administrators component: %w", err)
	}
	resources := cloneResources(builtin.(ResourceProvider).DashboardResources())
	templates, err := prepareResources(builtin.ID(), resources)
	if err != nil {
		return nil, fmt.Errorf("built-in administrators resources: %w", err)
	}
	ctx := &ComponentContext{componentID: builtin.ID(), basePath: config.BasePath, admin: adminProvider, search: search, resources: resources, templates: templates, applicationName: config.ApplicationName}
	router := chi.NewRouter()
	recorder := newRouteRecorder(router)
	if err := builtin.RegisterRoutes(recorder, ctx); err != nil {
		return nil, fmt.Errorf("built-in administrators route registration: %w", err)
	}
	if err := recorder.validate(); err != nil {
		return nil, fmt.Errorf("built-in administrators routes: %w", err)
	}
	for _, entry := range navigation {
		if !routeMatches(router, "GET", "/"+entry.Path) {
			return nil, fmt.Errorf("built-in navigation entry %q does not match a registered GET route", entry.ID)
		}
	}
	result = append(result, registeredComponent{provider: "dashboard", component: builtin, navigation: navigation, resources: resources, router: router, templates: templates, context: ctx})
	return result, nil
}

func validateNavigation(componentID string, entries []NavigationEntry) error {
	seen := map[string]struct{}{}
	for _, entry := range entries {
		if entry.ID == "" || strings.TrimSpace(entry.Label) == "" {
			return fmt.Errorf("navigation entries require a stable ID and label")
		}
		if _, ok := seen[entry.ID]; ok {
			return fmt.Errorf("duplicate navigation ID %q", entry.ID)
		}
		seen[entry.ID] = struct{}{}
		if entry.Path != "" {
			if strings.HasPrefix(entry.Path, "/") || strings.ContainsAny(entry.Path, "?#\\{}*\r\n") {
				return fmt.Errorf("invalid navigation path %q", entry.Path)
			}
			if _, err := validateRelativeURL(entry.Path); err != nil {
				return fmt.Errorf("invalid navigation path %q", entry.Path)
			}
		}
		for _, key := range entry.RequiredPermissions {
			if strings.TrimSpace(key) == "" {
				return fmt.Errorf("navigation entry %q has blank permission", entry.ID)
			}
		}
	}
	return nil
}

func routeMatches(router chi.Router, method, path string) bool {
	ctx := chi.NewRouteContext()
	return router.(chi.Routes).Match(ctx, method, path)
}
func isNilInterface(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}
func cloneNavigation(entries []NavigationEntry) []NavigationEntry {
	out := append([]NavigationEntry(nil), entries...)
	for i := range out {
		out[i].RequiredPermissions = append([]string(nil), out[i].RequiredPermissions...)
	}
	return out
}
func cloneResources(v Resources) Resources {
	v.TemplatePatterns = append([]string(nil), v.TemplatePatterns...)
	v.Stylesheets = append([]string(nil), v.Stylesheets...)
	v.Scripts = append([]string(nil), v.Scripts...)
	v.Funcs = cloneTemplateFuncs(v.Funcs)
	return v
}
func cloneWidgets(v []Widget) []Widget {
	out := append([]Widget(nil), v...)
	for i := range out {
		out[i].RequiredPermissions = append([]string(nil), out[i].RequiredPermissions...)
	}
	return out
}
