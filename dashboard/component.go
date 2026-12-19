package dashboard

import (
	"context"
	"html/template"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/go-chi/chi/v5"
)

// ComponentProvider lets one Lattice module provide several dashboard areas.
type ComponentProvider interface {
	GetDashboardComponents() []Component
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
