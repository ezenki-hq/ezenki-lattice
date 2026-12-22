package healthdashboard

import (
	"embed"
	"io/fs"

	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/go-chi/chi/v5"
)

//go:embed templates/*.gohtml
var templateFiles embed.FS

type component struct{ owner *module }

func (*component) ID() string { return "health" }
func (c *component) Navigation() []dashboard.NavigationEntry {
	return []dashboard.NavigationEntry{{ID: "health", Label: "Health checks", Icon: "activity", Group: "System", GroupOrder: 80, Path: "", RequiredPermissions: []string{c.owner.config.PermissionNamespace + ".read"}}}
}
func (*component) DashboardResources() dashboard.Resources {
	files, _ := fs.Sub(templateFiles, "templates")
	return dashboard.Resources{Templates: files, TemplatePatterns: []string{"*.gohtml"}}
}
func (c *component) RegisterRoutes(r chi.Router, ctx *dashboard.ComponentContext) error {
	read := ctx.RequirePermissions(c.owner.config.PermissionNamespace + ".read")
	run := ctx.RequirePermissions(c.owner.config.PermissionNamespace+".read", c.owner.config.PermissionNamespace+".run")
	r.With(read).Get("/", c.owner.render(ctx))
	r.With(run).Post("/check-all", c.owner.checkAll(ctx))
	r.With(run).Post("/check", c.owner.checkOne(ctx))
	return nil
}

var _ dashboard.Component = (*component)(nil)
