package datadashboard

import (
	"embed"
	"io/fs"

	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/go-chi/chi/v5"
)

//go:embed templates/*.gohtml static/dist/*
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
	assets, _ := fs.Sub(templateFiles, "static/dist")
	return dashboard.Resources{Templates: files, TemplatePatterns: []string{"*.gohtml"}, Assets: assets, Stylesheets: []string{"app.css"}, Scripts: []string{"app.js"}}
}

func (c *component) RegisterRoutes(router chi.Router, ctx *dashboard.ComponentContext) error {
	if c.owner == nil {
		panic("data dashboard component has no owner")
	}
	read := ctx.RequirePermissions(c.namespace + ".read")
	router.With(read).Get("/", c.workspace(ctx))
	router.With(read).Post("/records/create", c.create(ctx))
	router.With(read).Post("/records/update", c.update(ctx))
	router.With(read).Post("/records/delete", c.delete(ctx))
	router.With(read).Post("/records/delete-selected", c.deleteSelected(ctx))
	router.With(read).Get("/relationships/options", c.relationshipOptions(ctx))
	router.With(read).Get("/relationships/records", c.relationshipRecords(ctx))
	return nil
}
