package dashboard

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/go-chi/chi/v5"
)

type permissionsPage struct {
	Permissions []admin.AdminPermission
	Pagination  PaginationView
}
type rolePermissionsPage struct {
	Role                         admin.AdminRole
	Assigned, Choices            []admin.AdminPermission
	Pagination, ChoicePagination PaginationView
	CanAssign, IsProtected       bool
}
type accountPermissionsPage struct {
	Account     admin.Admin
	Permissions []admin.AdminPermission
	Pagination  PaginationView
}

func (c *administration) permissions(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := readPage(r)
		if err != nil {
			ctx.Error(w, r, 400, "invalid page")
			return
		}
		rows, err := c.provider.ListPermissions(r.Context(), admin.Page{Offset: page.Offset, Limit: page.Limit + 1})
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		rows, hasNext := takeLookahead(rows, page.Limit)
		renderAdminPage(ctx, w, r, "admins.permissions", "Permissions", permissionsPage{Permissions: rows, Pagination: makeLookaheadPagination(r, page, hasNext)}, 200)
	}
}
func (c *administration) rolePermissions(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := readPage(r)
		if err != nil {
			ctx.Error(w, r, 400, "invalid page")
			return
		}
		choicePage, err := readPageNamed(r, "choice_page", "choice_per_page")
		if err != nil {
			ctx.Error(w, r, 400, "invalid choice page")
			return
		}
		id := chi.URLParam(r, "roleID")
		role, err := c.provider.GetRole(r.Context(), id)
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		assigned, err := c.provider.GetRolePermissions(r.Context(), id, admin.Page{Offset: page.Offset, Limit: page.Limit + 1})
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		assigned, hasAssignedNext := takeLookahead(assigned, page.Limit)
		choices, err := c.provider.ListPermissions(r.Context(), admin.Page{Offset: choicePage.Offset, Limit: choicePage.Limit + 1})
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		choices, hasChoiceNext := takeLookahead(choices, choicePage.Limit)
		canAssign, err := ctx.HasPermissions(r, "admin.permissions.assign", "admin.roles.read")
		if err != nil {
			ctx.Error(w, r, 503, "permission check unavailable")
			return
		}
		isProtected := id == admin.SuperAdminRoleID
		data := rolePermissionsPage{Role: role, Assigned: assigned, Choices: choices, Pagination: makeLookaheadPagination(r, page, hasAssignedNext), ChoicePagination: makeLookaheadPaginationNamed(r, choicePage, hasChoiceNext, "choice_page", "choice_per_page"), CanAssign: canAssign && !isProtected, IsProtected: isProtected}
		renderAdminPage(ctx, w, r, "admins.role-permissions", "Role permissions", data, 200)
	}
}
func (c *administration) accountPermissions(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := readPage(r)
		if err != nil {
			ctx.Error(w, r, 400, "invalid page")
			return
		}
		id := chi.URLParam(r, "adminID")
		account, err := c.provider.GetAdmin(r.Context(), id)
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		rows, err := c.provider.GetAdminPermissions(r.Context(), id, admin.Page{Offset: page.Offset, Limit: page.Limit + 1})
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		rows, hasNext := takeLookahead(rows, page.Limit)
		renderAdminPage(ctx, w, r, "admins.account-permissions", "Effective permissions", accountPermissionsPage{Account: account, Permissions: rows, Pagination: makeLookaheadPagination(r, page, hasNext)}, 200)
	}
}
func (c *administration) assignPermission(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, 400, "invalid form")
			return
		}
		id, key := chi.URLParam(r, "roleID"), strings.TrimSpace(r.PostForm.Get("permission_key"))
		if key == "" {
			ctx.Error(w, r, 400, "permission is required")
			return
		}
		if err := c.provider.AssignPermission(r.Context(), id, key); err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		redirectWithQuery(ctx, w, r, "components/admins/roles/"+url.PathEscape(id)+"/permissions")
	}
}
func (c *administration) removePermission(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, 400, "invalid form")
			return
		}
		id, key := chi.URLParam(r, "roleID"), strings.TrimSpace(r.PostForm.Get("permission_key"))
		if key == "" {
			ctx.Error(w, r, 400, "permission is required")
			return
		}
		if err := c.provider.RemovePermission(r.Context(), id, key); err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		redirectWithQuery(ctx, w, r, "components/admins/roles/"+url.PathEscape(id)+"/permissions")
	}
}
