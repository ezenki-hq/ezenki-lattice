package dashboard

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/go-chi/chi/v5"
)

type accountsPage struct {
	Accounts   []admin.Admin
	Query      string
	Pagination PaginationView
	CanWrite   bool
}
type accountDetailPage struct {
	Account            admin.Admin
	CanWrite           bool
	CanReadRoles       bool
	CanReadPermissions bool
}
type accountFormPage struct {
	Account      admin.Admin
	Email, Name  string
	Active       bool
	Errors       fieldErrors
	IsCreate     bool
	ReturnTarget string
}
type confirmationPage struct {
	Account admin.Admin
}
type passwordFormPage struct {
	Account admin.Admin
	Errors  fieldErrors
}
type noticePage struct{ Message string }

func (c *administration) list(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := readPage(r)
		if err != nil {
			ctx.Error(w, r, http.StatusBadRequest, "invalid page")
			return
		}
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(query) > 320 {
			ctx.Error(w, r, http.StatusBadRequest, "invalid search")
			return
		}
		accounts, total, err := c.search.SearchAdmins(r.Context(), query, page)
		if err != nil {
			if errors.Is(err, admin.ErrInvalidInput) {
				ctx.Error(w, r, http.StatusBadRequest, "invalid search")
			} else {
				ctx.Error(w, r, http.StatusServiceUnavailable, "administrator search unavailable")
			}
			return
		}
		canWrite, err := ctx.HasPermissions(r, "admin.admins.write")
		if err != nil {
			ctx.Error(w, r, http.StatusServiceUnavailable, "permission check unavailable")
			return
		}
		data := accountsPage{Accounts: accounts, Query: query, Pagination: makePagination(r, page, total), CanWrite: canWrite}
		renderAdminPage(ctx, w, r, "admins.accounts", "Administrators", data, http.StatusOK)
	}
}

func (c *administration) newAccount(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		renderAdminPage(ctx, w, r, "admins.account-form", "Create administrator", accountFormPage{IsCreate: true, Active: true, Errors: fieldErrors{}, ReturnTarget: "components/admins/accounts"}, http.StatusOK)
	}
}
func (c *administration) createAccount(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, http.StatusBadRequest, "invalid form")
			return
		}
		email, name := formValue(r, "email"), formValue(r, "name")
		password, confirmation := r.PostForm.Get("password"), r.PostForm.Get("confirm_password")
		fieldErrs := validateAccountFields(email, name)
		mergeFieldErrors(fieldErrs, validatePassword(password, confirmation))
		if len(fieldErrs) > 0 {
			renderAdminPage(ctx, w, r, "admins.account-form", "Create administrator", accountFormPage{Email: email, Name: name, Active: true, Errors: fieldErrs, IsCreate: true, ReturnTarget: "components/admins/accounts"}, http.StatusUnprocessableEntity)
			return
		}
		account, err := c.provider.CreateAdmin(r.Context(), admin.CreateAdminInput{Email: email, Name: name, Password: password})
		if err != nil {
			if errors.Is(err, admin.ErrInvalidInput) {
				fieldErrs = adminInputErrors(err)
				renderAdminPage(ctx, w, r, "admins.account-form", "Create administrator", accountFormPage{Email: email, Name: name, Active: true, Errors: fieldErrs, IsCreate: true, ReturnTarget: "components/admins/accounts"}, http.StatusUnprocessableEntity)
				return
			}
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		redirectAfterWrite(ctx, w, r, account.ID)
	}
}

func (c *administration) account(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, err := c.provider.GetAdmin(r.Context(), chi.URLParam(r, "adminID"))
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		canWrite, err := ctx.HasPermissions(r, "admin.admins.write")
		if err != nil {
			ctx.Error(w, r, http.StatusServiceUnavailable, "permission check unavailable")
			return
		}
		canReadRoles, err := ctx.HasPermissions(r, "admin.roles.read")
		if err != nil {
			ctx.Error(w, r, http.StatusServiceUnavailable, "permission check unavailable")
			return
		}
		canReadPermissions, err := ctx.HasPermissions(r, "admin.permissions.read")
		if err != nil {
			ctx.Error(w, r, http.StatusServiceUnavailable, "permission check unavailable")
			return
		}
		renderAdminPage(ctx, w, r, "admins.account", account.Name, accountDetailPage{Account: account, CanWrite: canWrite, CanReadRoles: canReadRoles, CanReadPermissions: canReadPermissions}, http.StatusOK)
	}
}

func (c *administration) editAccount(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, err := c.provider.GetAdmin(r.Context(), chi.URLParam(r, "adminID"))
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		renderAdminPage(ctx, w, r, "admins.account-form", "Edit administrator", accountFormPage{Account: account, Email: account.Email, Name: account.Name, Active: account.Active, Errors: fieldErrors{}, ReturnTarget: "components/admins/accounts/" + url.PathEscape(account.ID)}, http.StatusOK)
	}
}

func (c *administration) updateAccount(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, http.StatusBadRequest, "invalid form")
			return
		}
		id := chi.URLParam(r, "adminID")
		current, err := c.provider.GetAdmin(r.Context(), id)
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		email, name := formValue(r, "email"), formValue(r, "name")
		fieldErrs := validateAccountFields(email, name)
		var active *bool
		if value, ok := r.PostForm["active"]; ok {
			if len(value) != 1 || value[0] != "true" && value[0] != "false" {
				fieldErrs["active"] = "Choose whether this administrator is active."
			} else {
				parsed := value[0] == "true"
				active = &parsed
			}
		}
		if len(fieldErrs) > 0 {
			renderAdminPage(ctx, w, r, "admins.account-form", "Edit administrator", accountFormPage{Account: current, Email: email, Name: name, Active: current.Active, Errors: fieldErrs, ReturnTarget: "components/admins/accounts/" + url.PathEscape(id)}, http.StatusUnprocessableEntity)
			return
		}
		updated, err := c.provider.UpdateAdmin(r.Context(), id, admin.UpdateAdminInput{Email: &email, Name: &name, Active: active})
		if err != nil {
			if errors.Is(err, admin.ErrInvalidInput) {
				fieldErrs = adminInputErrors(err)
				renderAdminPage(ctx, w, r, "admins.account-form", "Edit administrator", accountFormPage{Account: current, Email: email, Name: name, Active: current.Active, Errors: fieldErrs, ReturnTarget: "components/admins/accounts/" + url.PathEscape(id)}, http.StatusUnprocessableEntity)
				return
			}
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		if !updated.Active && updated.ID == authenticatedID(r) {
			movedOverview(ctx, w, r)
			return
		}
		redirectAfterWrite(ctx, w, r, id)
	}
}

func (c *administration) confirmDelete(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, err := c.provider.GetAdmin(r.Context(), chi.URLParam(r, "adminID"))
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		renderAdminPage(ctx, w, r, "admins.account-delete", "Delete administrator", confirmationPage{Account: account}, http.StatusOK)
	}
}
func (c *administration) deleteAccount(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, http.StatusBadRequest, "invalid form")
			return
		}
		id := chi.URLParam(r, "adminID")
		if err := c.provider.DeleteAdmin(r.Context(), id); err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		movedOverview(ctx, w, r)
	}
}

func (c *administration) passwordForm(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, err := c.provider.GetAdmin(r.Context(), chi.URLParam(r, "adminID"))
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		renderAdminPage(ctx, w, r, "admins.account-password", "Reset administrator password", passwordFormPage{Account: account, Errors: fieldErrors{}}, http.StatusOK)
	}
}
func (c *administration) resetPassword(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, http.StatusBadRequest, "invalid form")
			return
		}
		id := chi.URLParam(r, "adminID")
		account, err := c.provider.GetAdmin(r.Context(), id)
		if err != nil {
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		password, confirmation := r.PostForm.Get("password"), r.PostForm.Get("confirm_password")
		fieldErrs := validatePassword(password, confirmation)
		if len(fieldErrs) > 0 {
			renderAdminPage(ctx, w, r, "admins.account-password", "Reset administrator password", passwordFormPage{Account: account, Errors: fieldErrs}, http.StatusUnprocessableEntity)
			return
		}
		if err := c.provider.ResetPassword(r.Context(), id, password); err != nil {
			if errors.Is(err, admin.ErrInvalidInput) {
				fieldErrs = adminInputErrors(err)
				renderAdminPage(ctx, w, r, "admins.account-password", "Reset administrator password", passwordFormPage{Account: account, Errors: fieldErrs}, http.StatusUnprocessableEntity)
				return
			}
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		redirectAfterWrite(ctx, w, r, id)
	}
}

func handleAdminOperationError(ctx *ComponentContext, w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, admin.ErrNotFound):
		ctx.Error(w, r, http.StatusNotFound, "administrator not found")
	case errors.Is(err, admin.ErrInvalidInput):
		renderAdminPage(ctx, w, r, "admins.notice", "Invalid administrator details", noticePage{Message: "Check the administrator details and try again."}, http.StatusUnprocessableEntity)
	case errors.Is(err, admin.ErrLastSuperAdmin):
		renderAdminPage(ctx, w, r, "admins.notice", "Administrator cannot be changed", noticePage{Message: "The last active Super Admin cannot be deactivated, deleted, or lose the protected role."}, http.StatusConflict)
	case errors.Is(err, admin.ErrProtectedRole):
		renderAdminPage(ctx, w, r, "admins.notice", "Administrator cannot be changed", noticePage{Message: "The protected Super Admin role cannot be renamed, deleted, or given explicit permission assignments."}, http.StatusConflict)
	case errors.Is(err, admin.ErrConflict):
		renderAdminPage(ctx, w, r, "admins.notice", "Administrator was changed", noticePage{Message: "The administrator changed during this request. Reload and try again."}, http.StatusConflict)
	default:
		ctx.Error(w, r, http.StatusServiceUnavailable, "administrator operation unavailable")
	}
}

func redirectAfterWrite(ctx *ComponentContext, w http.ResponseWriter, r *http.Request, id string) {
	if ok, err := ctx.HasPermissions(r, "admin.admins.read"); err == nil && ok {
		if id != "" {
			ctx.Redirect(w, r, "components/admins/accounts/"+url.PathEscape(id))
			return
		}
		ctx.Redirect(w, r, "components/admins/accounts")
		return
	}
	movedOverview(ctx, w, r)
}
func movedOverview(ctx *ComponentContext, w http.ResponseWriter, r *http.Request) {
	ctx.Redirect(w, r, "overview")
}
func authenticatedID(r *http.Request) string {
	account, _ := Administrator(r.Context())
	return account.ID
}
