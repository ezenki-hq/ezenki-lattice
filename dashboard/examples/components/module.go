// Package components is a public-API example of a third-party dashboard module.
// Its deliberately static reports and tools are labeled demonstration data.
package components

import (
	"context"
	"net/http"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/go-chi/chi/v5"
)

type Module struct{}

func New() *Module { return &Module{} }
func (*Module) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (*Module) GetDashboardComponents() []dashboard.Component {
	return []dashboard.Component{Reports{}, Tools{}}
}
func (*Module) GetAdminPermissionDefinitions() []admin.PermissionDefinition {
	return []admin.PermissionDefinition{
		{Key: "third-party.reports.read", Name: "Read example reports", Description: "View the example reports dashboard."},
		{Key: "third-party.tools.read", Name: "Read example tools", Description: "View the example tools dashboard."},
	}
}

type Reports struct{}

func (Reports) ID() string { return "example-reports" }
func (Reports) Navigation() []dashboard.NavigationEntry {
	return []dashboard.NavigationEntry{
		{ID: "home", Label: "Reports", Icon: "chart", Group: "Examples", GroupOrder: 50, Path: "", Order: 1, RequiredPermissions: []string{"third-party.reports.read"}},
		{ID: "detail", Label: "Report detail", Icon: "document", Group: "Examples", GroupOrder: 50, Path: "nested/detail", Order: 2, RequiredPermissions: []string{"third-party.reports.read"}},
	}
}
func (Reports) DashboardResources() dashboard.Resources {
	return dashboard.Resources{Templates: files, TemplatePatterns: []string{"reports/templates/*.gohtml"}, Assets: assetFiles(), Stylesheets: []string{"reports/app.css"}, Scripts: []string{"reports/app.js"}}
}
func (Reports) DashboardWidgets() []dashboard.Widget {
	return []dashboard.Widget{{ID: "example-report-summary", Label: "Example report summary", Order: 20, RequiredPermissions: []string{"third-party.reports.read"}, Load: func(context.Context) (dashboard.WidgetContent, error) {
		return dashboard.WidgetContent{Template: "reports/templates/widget.gohtml", Data: struct{ Value string }{"Demo only · 3 reports"}}, nil
	}}}
}
func (Reports) RegisterRoutes(r chi.Router, c *dashboard.ComponentContext) error {
	r.Use(c.RequirePermissions("third-party.reports.read"))
	if _, err := c.AssetURL("reports/app.css"); err != nil {
		return err
	}
	detailURL, err := c.URL("nested/detail")
	if err != nil {
		return err
	}
	r.Get("/", render(c, "reports/templates/index.gohtml", "Example reports", "Demo only · report summary", detailURL))
	r.Get("/nested/detail", render(c, "reports/templates/detail.gohtml", "Example report detail", "Demo only · nested route", detailURL))
	return nil
}

type Tools struct{}

func (Tools) ID() string { return "example-tools" }
func (Tools) Navigation() []dashboard.NavigationEntry {
	return []dashboard.NavigationEntry{{ID: "home", Label: "Tools", Icon: "settings", Group: "Examples", GroupOrder: 50, Path: "", Order: 3, RequiredPermissions: []string{"third-party.tools.read"}}}
}
func (Tools) DashboardResources() dashboard.Resources {
	return dashboard.Resources{Templates: files, TemplatePatterns: []string{"tools/templates/*.gohtml"}, Assets: assetFiles(), Stylesheets: []string{"tools/app.css"}, Scripts: []string{"tools/app.js"}}
}
func (Tools) RegisterRoutes(r chi.Router, c *dashboard.ComponentContext) error {
	r.Use(c.RequirePermissions("third-party.tools.read"))
	if _, err := c.AssetURL("tools/app.css"); err != nil {
		return err
	}
	checkURL, err := c.URL("nested/check")
	if err != nil {
		return err
	}
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		data := struct {
			Text, URL string
			Dropdown  dashboard.DropdownView
		}{Text: "Demo only · tools status", URL: checkURL, Dropdown: dashboard.DropdownView{Label: "Example actions", Items: []dashboard.DropdownItem{{Label: "Nested check", URL: checkURL}}}}
		if err := c.Render(w, r, dashboard.Page{Template: "tools/templates/index.gohtml", Title: "Example tools", NavigationID: "home", Breadcrumbs: []dashboard.Breadcrumb{{Label: "Example tools"}}, Data: data}); err != nil {
			c.Error(w, r, http.StatusInternalServerError, "Unable to render example tools")
		}
	})
	r.Get("/nested/check", render(c, "tools/templates/detail.gohtml", "Example tool check", "Demo only · nested route", checkURL))
	return nil
}

func render(c *dashboard.ComponentContext, tmpl, title, text, link string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := c.Render(w, r, dashboard.Page{Template: tmpl, Title: title, NavigationID: "home", Breadcrumbs: []dashboard.Breadcrumb{{Label: title}}, Data: struct{ Text, URL string }{text, link}}); err != nil {
			c.Error(w, r, http.StatusInternalServerError, "Unable to render example page")
		}
	}
}

var _ core.Module = (*Module)(nil)
var _ dashboard.ComponentProvider = (*Module)(nil)
var _ admin.AdminPermissionProvider = (*Module)(nil)
