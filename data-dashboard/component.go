package datadashboard

import (
	"embed"
	"io/fs"
	"net/http"

	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/go-chi/chi/v5"
)

//go:embed templates/*.gohtml
var templateFiles embed.FS

type component struct {
	namespace string
	owner     *module
}

func (c *component) ID() string { return "data" }

func (c *component) Navigation() []dashboard.NavigationEntry {
	return []dashboard.NavigationEntry{{ID: "explorer", Label: "Data Explorer", Icon: "document", Group: "Components", GroupOrder: 50, Order: 10, Path: "", RequiredPermissions: []string{c.namespace + ".read"}}}
}

func (c *component) DashboardResources() dashboard.Resources {
	files, _ := fs.Sub(templateFiles, "templates")
	return dashboard.Resources{Templates: files, TemplatePatterns: []string{"*.gohtml"}}
}

func (c *component) RegisterRoutes(router chi.Router, ctx *dashboard.ComponentContext) error {
	if c.owner == nil {
		panic("data dashboard component has no owner")
	}
	read := ctx.RequirePermissions(c.namespace + ".read")
	router.With(read).Get("/", func(w http.ResponseWriter, r *http.Request) {
		if err := ctx.Render(w, r, dashboard.Page{Template: "data.explorer", Title: "Data Explorer", NavigationID: "explorer", Data: struct{ Subtitle string }{Subtitle: "Browse and manage records in registered data models."}}); err != nil {
			ctx.Error(w, r, http.StatusInternalServerError, "Unable to render Data Explorer")
		}
	})
	return nil
}
