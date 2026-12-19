package dashboard

import (
	"fmt"
	"io/fs"
	"net/http"
	"strings"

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
		{ID: "roles", Label: "Roles", Icon: "shield", Group: "Access", GroupOrder: 20, Order: 30, Path: "roles", RequiredPermissions: []string{"admin.roles.read"}},
		{ID: "role-create", Label: "Create role", Icon: "shield", Group: "Access", GroupOrder: 20, Order: 31, Path: "roles/new", RequiredPermissions: []string{"admin.roles.write"}},
		{ID: "permissions", Label: "Permissions", Icon: "shield", Group: "Access", GroupOrder: 20, Order: 40, Path: "permissions", RequiredPermissions: []string{"admin.permissions.read"}},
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
	rolesRead := ctx.RequirePermissions("admin.roles.read")
	rolesWrite := ctx.RequirePermissions("admin.roles.write")
	permissionsRead := ctx.RequirePermissions("admin.permissions.read")
	adminAndRolesRead := ctx.RequirePermissions("admin.admins.read", "admin.roles.read")
	adminAndRolesWrite := ctx.RequirePermissions("admin.admins.write", "admin.roles.write")
	adminAndPermissionsRead := ctx.RequirePermissions("admin.admins.read", "admin.permissions.read")
	permissionAssign := ctx.RequirePermissions("admin.permissions.assign", "admin.roles.read")
	r.With(rolesRead).Get("/roles", c.roles(ctx))
	r.With(rolesWrite).Get("/roles/new", c.newRole(ctx))
	r.With(rolesWrite).Post("/roles", c.createRole(ctx))
	r.With(rolesRead).Get("/roles/{roleID}", c.role(ctx))
	r.With(rolesWrite).Post("/roles/{roleID}/edit", c.updateRole(ctx))
	r.With(rolesWrite).Get("/roles/{roleID}/delete", c.confirmRoleDelete(ctx))
	r.With(rolesWrite).Post("/roles/{roleID}/delete", c.deleteRole(ctx))
	r.With(adminAndRolesRead).Get("/accounts/{adminID}/roles", c.accountRoles(ctx))
	r.With(adminAndRolesWrite).Post("/accounts/{adminID}/roles/assign", c.assignRole(ctx))
	r.With(adminAndRolesWrite).Post("/accounts/{adminID}/roles/{roleID}/remove", c.removeRole(ctx))
	r.With(permissionsRead).Get("/permissions", c.permissions(ctx))
	r.With(rolesRead, permissionsRead).Get("/roles/{roleID}/permissions", c.rolePermissions(ctx))
	r.With(adminAndPermissionsRead).Get("/accounts/{adminID}/permissions", c.accountPermissions(ctx))
	r.With(permissionAssign).Post("/roles/{roleID}/permissions/assign", c.assignPermission(ctx))
	r.With(permissionAssign).Post("/roles/{roleID}/permissions/remove", c.removePermission(ctx))
	return nil
}

func renderAdminPage(ctx *ComponentContext, w http.ResponseWriter, r *http.Request, templateName, title string, data any, status int) {
	navigationID := "accounts"
	if templateName == "admins.profile" {
		navigationID = "profile"
	} else if strings.HasPrefix(templateName, "admins.roles") || strings.HasPrefix(templateName, "admins.role") {
		navigationID = "roles"
	} else if strings.HasPrefix(templateName, "admins.permissions") {
		navigationID = "permissions"
	}
	if err := ctx.Render(w, r, Page{Template: templateName, Title: title, NavigationID: navigationID, Data: data, Status: status}); err != nil {
		ctx.Error(w, r, 500, "render failed")
	}
}
