package dashboard

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/go-chi/chi/v5"
)

type rolesPage struct {
	Roles      []admin.AdminRole
	Pagination PaginationView
	CanWrite   bool
}
type roleFormPage struct {
	Role              admin.AdminRole
	Name, Description string
	Errors            fieldErrors
	IsCreate          bool
}
type roleDetailPage struct {
	Role                         admin.AdminRole
	CanWrite, CanReadPermissions bool
	IsProtected                  bool
	Errors                       fieldErrors
}
type roleDeletePage struct {
	Role        admin.AdminRole
	IsProtected bool
}
type accountRolesPage struct {
	Account                      admin.Admin
	Assigned, Choices            []admin.AdminRole
	Pagination, ChoicePagination PaginationView
	CanAssign                    bool
}

func (c *administration) roles(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := readPage(r)
		if err != nil {
			ctx.Error(w, r, 400, "invalid page")
			return
		}
		rows, err := c.provider.ListRoles(r.Context(), admin.Page{Offset: page.Offset, Limit: page.Limit + 1})
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		rows, hasNext := takeLookahead(rows, page.Limit)
		canWrite, err := ctx.HasPermissions(r, "admin.roles.write")
		if err != nil {
			ctx.Error(w, r, 503, "permission check unavailable")
			return
		}
		renderAdminPage(ctx, w, r, "admins.roles", "Roles", rolesPage{Roles: rows, Pagination: makeLookaheadPagination(r, page, hasNext), CanWrite: canWrite}, 200)
	}
}
func (c *administration) newRole(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		renderAdminPage(ctx, w, r, "admins.role-form", "Create role", roleFormPage{IsCreate: true, Errors: fieldErrors{}}, 200)
	}
}
func (c *administration) createRole(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, 400, "invalid form")
			return
		}
		name, description := formValue(r, "name"), formValue(r, "description")
		fieldErrs := fieldErrors{}
		if name == "" || len(name) > 128 {
			fieldErrs["name"] = "Enter a role name with at most 128 bytes."
		}
		if len(description) > 1024 {
			fieldErrs["description"] = "Description must be at most 1024 bytes."
		}
		if len(fieldErrs) > 0 {
			renderAdminPage(ctx, w, r, "admins.role-form", "Create role", roleFormPage{Name: name, Description: description, Errors: fieldErrs, IsCreate: true}, 422)
			return
		}
		_, err := c.provider.CreateRole(r.Context(), admin.CreateRoleInput{Name: name, Description: description})
		if err != nil {
			if errors.Is(err, admin.ErrInvalidInput) {
				renderAdminPage(ctx, w, r, "admins.role-form", "Create role", roleFormPage{Name: name, Description: description, Errors: fieldErrors{"form": "Check the role name and description."}, IsCreate: true}, 422)
				return
			}
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		redirectRoleList(ctx, w, r)
	}
}
func (c *administration) role(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role, err := c.provider.GetRole(r.Context(), chi.URLParam(r, "roleID"))
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		canWrite, err := ctx.HasPermissions(r, "admin.roles.write")
		if err != nil {
			ctx.Error(w, r, 503, "permission check unavailable")
			return
		}
		canReadPermissions, err := ctx.HasPermissions(r, "admin.permissions.read")
		if err != nil {
			ctx.Error(w, r, 503, "permission check unavailable")
			return
		}
		renderAdminPage(ctx, w, r, "admins.role", "Role details", roleDetailPage{Role: role, CanWrite: canWrite, CanReadPermissions: canReadPermissions, IsProtected: role.ID == admin.SuperAdminRoleID, Errors: fieldErrors{}}, 200)
	}
}
func (c *administration) updateRole(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, 400, "invalid form")
			return
		}
		id := chi.URLParam(r, "roleID")
		current, err := c.provider.GetRole(r.Context(), id)
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		name, description := formValue(r, "name"), formValue(r, "description")
		fieldErrs := fieldErrors{}
		if name == "" || len(name) > 128 {
			fieldErrs["name"] = "Enter a role name with at most 128 bytes."
		}
		if len(description) > 1024 {
			fieldErrs["description"] = "Description must be at most 1024 bytes."
		}
		if len(fieldErrs) > 0 {
			renderAdminPage(ctx, w, r, "admins.role-form", "Edit role", roleFormPage{Role: current, Name: name, Description: description, Errors: fieldErrs}, 422)
			return
		}
		_, err = c.provider.UpdateRole(r.Context(), id, admin.UpdateRoleInput{Name: &name, Description: &description})
		if err != nil {
			if errors.Is(err, admin.ErrInvalidInput) {
				renderAdminPage(ctx, w, r, "admins.role-form", "Edit role", roleFormPage{Role: current, Name: name, Description: description, Errors: fieldErrors{"form": "Check the role name and description."}}, 422)
				return
			}
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		ctx.Redirect(w, r, "components/admins/roles/"+url.PathEscape(id))
	}
}
func (c *administration) confirmRoleDelete(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role, err := c.provider.GetRole(r.Context(), chi.URLParam(r, "roleID"))
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		renderAdminPage(ctx, w, r, "admins.role-delete", "Delete role", roleDeletePage{Role: role, IsProtected: role.ID == admin.SuperAdminRoleID}, 200)
	}
}
func (c *administration) deleteRole(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, 400, "invalid form")
			return
		}
		if err := c.provider.DeleteRole(r.Context(), chi.URLParam(r, "roleID")); err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		redirectRoleList(ctx, w, r)
	}
}

func (c *administration) accountRoles(ctx *ComponentContext) http.HandlerFunc {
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
		id := chi.URLParam(r, "adminID")
		account, err := c.provider.GetAdmin(r.Context(), id)
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		assigned, err := c.provider.GetAdminRoles(r.Context(), id, admin.Page{Offset: page.Offset, Limit: page.Limit + 1})
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		assigned, hasAssignedNext := takeLookahead(assigned, page.Limit)
		choices, err := c.provider.ListRoles(r.Context(), admin.Page{Offset: choicePage.Offset, Limit: choicePage.Limit + 1})
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		choices, hasChoiceNext := takeLookahead(choices, choicePage.Limit)
		canAssign, err := ctx.HasPermissions(r, "admin.admins.write", "admin.roles.write")
		if err != nil {
			ctx.Error(w, r, 503, "permission check unavailable")
			return
		}
		data := accountRolesPage{Account: account, Assigned: assigned, Choices: choices, Pagination: makeLookaheadPagination(r, page, hasAssignedNext), ChoicePagination: makeLookaheadPaginationNamed(r, choicePage, hasChoiceNext, "choice_page", "choice_per_page"), CanAssign: canAssign}
		renderAdminPage(ctx, w, r, "admins.account-roles", "Administrator roles", data, 200)
	}
}
func (c *administration) assignRole(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, 400, "invalid form")
			return
		}
		id := chi.URLParam(r, "adminID")
		roleID := strings.TrimSpace(r.PostForm.Get("role_id"))
		if roleID == "" {
			ctx.Error(w, r, 400, "role is required")
			return
		}
		if err := c.provider.AssignRole(r.Context(), id, roleID); err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		redirectWithQuery(ctx, w, r, "components/admins/accounts/"+url.PathEscape(id)+"/roles")
	}
}
func (c *administration) removeRole(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, 400, "invalid form")
			return
		}
		id, roleID := chi.URLParam(r, "adminID"), chi.URLParam(r, "roleID")
		if err := c.provider.RemoveRole(r.Context(), id, roleID); err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		redirectWithQuery(ctx, w, r, "components/admins/accounts/"+url.PathEscape(id)+"/roles")
	}
}

func redirectRoleList(ctx *ComponentContext, w http.ResponseWriter, r *http.Request) {
	if ok, err := ctx.HasPermissions(r, "admin.roles.read"); err == nil && ok {
		redirectWithQuery(ctx, w, r, "components/admins/roles")
		return
	}
	ctx.Redirect(w, r, "overview")
}
func redirectWithQuery(ctx *ComponentContext, w http.ResponseWriter, r *http.Request, relative string) {
	query := url.Values{}
	for _, key := range []string{"page", "per_page", "choice_page", "choice_per_page"} {
		for _, value := range r.URL.Query()[key] {
			query.Add(key, value)
		}
	}
	if encoded := query.Encode(); encoded != "" {
		relative += "?" + encoded
	}
	ctx.Redirect(w, r, relative)
}
