package dashboard

import (
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"strings"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/go-chi/chi/v5"
)

// ComponentProvider lets one Lattice module provide several dashboard areas.
type ComponentProvider interface {
	GetDashboardComponents() []Component
}

// ComponentHost identifies the Dashboard application that mounts components.
// It disambiguates the host from unrelated HTTP route providers that satisfy
// the structural Module and HTTPRouteProvider interfaces.
type ComponentHost interface {
	DashboardComponentHost()
}

// Component registers routes on a router scoped to its own namespace.
type Component interface {
	ID() string
	Navigation() []NavigationEntry
	RegisterRoutes(chi.Router, *ComponentContext) error
}

// NavigationEntry contributes one item to the shared sidebar.
type NavigationEntry struct {
	ID, Label, Icon, Group, Path string
	GroupOrder, Order            int
	RequiredPermissions          []string
}

type ResourceProvider interface{ DashboardResources() Resources }

type WidgetProvider interface{ DashboardWidgets() []Widget }

type Widget struct {
	ID, Label           string
	Order               int
	RequiredPermissions []string
	Load                func(context.Context) (WidgetContent, error)
}

type WidgetContent struct {
	Template string
	Data     any
}

// ComponentContext exposes dashboard operations to a component. Its service
// fields remain private so components cannot replace shared middleware or auth.
type ComponentContext struct {
	componentID                       string
	basePath                          string
	admin                             admin.AdminProvider
	search                            admin.AdminSearchProvider
	resources                         Resources
	templates                         *template.Template
	applicationName                   string
	administrator                     admin.Admin
	navigation                        []NavigationItem
	permissionCheck                   permissionCheck
	componentStyles, componentScripts []string
	csrfToken                         string
	csrfField                         template.HTML
}

// ID returns this component's stable namespace identifier.
func (c *ComponentContext) ID() string { return c.componentID }

// BasePath returns the configured dashboard mount path.
func (c *ComponentContext) BasePath() string { return c.basePath }

// AssetURL returns the namespaced URL of a regular asset owned by this component.
func (c *ComponentContext) AssetURL(name string) (string, error) {
	if !fs.ValidPath(name) || name == "." {
		return "", fmt.Errorf("invalid component asset path %q", name)
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return "", fmt.Errorf("invalid component asset path %q", name)
		}
	}
	if c.resources.Assets == nil {
		return "", fmt.Errorf("component %q has no asset filesystem", c.componentID)
	}
	info, err := fs.Stat(c.resources.Assets, name)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("component asset %q is unavailable", name)
	}
	return assetURL(c.basePath, c.componentID, name), nil
}

// URL returns a component-relative URL beneath this component's namespace.
func (c *ComponentContext) URL(relative string) (string, error) {
	if relative == "" {
		return c.basePath + "/components/" + c.componentID + "/", nil
	}
	if _, err := validateRelativeURL(relative); err != nil {
		return "", err
	}
	return resolveURL(c.basePath, "components/"+c.componentID+"/"+relative)
}
