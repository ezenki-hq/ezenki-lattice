package dashboard

import (
	"fmt"
	"io/fs"
	"net/http"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/go-chi/chi/v5"
)

type administration struct {
	provider  admin.AdminProvider
	search    admin.AdminSearchProvider
	resources Resources
}

func newAdministration(provider admin.AdminProvider, search admin.AdminSearchProvider) Component {
	templates, err := fs.Sub(embeddedFiles, "templates/admins")
	if err != nil {
		panic(fmt.Sprintf("dashboard administrator templates: %v", err))
	}
	return &administration{provider: provider, search: search, resources: Resources{Templates: templates, TemplatePatterns: []string{"*.gohtml"}}}
}

func (c *administration) ID() string { return "admins" }
func (c *administration) Navigation() []NavigationEntry {
	return []NavigationEntry{
		{ID: "accounts", Label: "Administrators", Icon: "users", Group: "Access", GroupOrder: 20, Order: 10, Path: "accounts", RequiredPermissions: []string{"admin.admins.read"}},
		{ID: "account-create", Label: "Create administrator", Icon: "users", Group: "Access", GroupOrder: 20, Order: 20, Path: "accounts/new", RequiredPermissions: []string{"admin.admins.write"}},
		{ID: "profile", Label: "My profile", Icon: "users", Group: "Account", GroupOrder: 90, Path: "profile"},
	}
}
func (c *administration) DashboardResources() Resources { return c.resources }
func (c *administration) RegisterRoutes(r chi.Router, ctx *ComponentContext) error {
	read := ctx.RequirePermissions("admin.admins.read")
	write := ctx.RequirePermissions("admin.admins.write")
	r.Get("/", func(w http.ResponseWriter, r *http.Request) { ctx.Redirect(w, r, "components/admins/accounts") })
	r.With(read).Get("/accounts", c.list(ctx))
	r.With(write).Get("/accounts/new", c.newAccount(ctx))
	r.With(write).Post("/accounts", c.createAccount(ctx))
	r.With(read).Get("/accounts/{adminID}", c.account(ctx))
	r.With(write).Get("/accounts/{adminID}/edit", c.editAccount(ctx))
	r.With(write).Post("/accounts/{adminID}/edit", c.updateAccount(ctx))
	r.With(write).Get("/accounts/{adminID}/delete", c.confirmDelete(ctx))
	r.With(write).Post("/accounts/{adminID}/delete", c.deleteAccount(ctx))
	r.With(write).Get("/accounts/{adminID}/password", c.passwordForm(ctx))
	r.With(write).Post("/accounts/{adminID}/password", c.resetPassword(ctx))
	r.Get("/profile", c.profile(ctx))
	r.Post("/profile/password", c.changeOwnPassword(ctx))
	return nil
}

func renderAdminPage(ctx *ComponentContext, w http.ResponseWriter, r *http.Request, templateName, title string, data any, status int) {
	navigationID := "accounts"
	if templateName == "admins.profile" {
		navigationID = "profile"
	}
	if err := ctx.Render(w, r, Page{Template: templateName, Title: title, NavigationID: navigationID, Data: data, Status: status}); err != nil {
		ctx.Error(w, r, 500, "render failed")
	}
}
