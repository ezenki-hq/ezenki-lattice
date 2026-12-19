package dashboard

import (
	"errors"
	"net/http"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

type profilePage struct {
	Account admin.Admin
	Errors  fieldErrors
}

func (c *administration) profile(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, ok := Administrator(r.Context())
		if !ok {
			ctx.Error(w, r, http.StatusUnauthorized, "administrator identity unavailable")
			return
		}
		renderAdminPage(ctx, w, r, "admins.profile", "My profile", profilePage{Account: account, Errors: fieldErrors{}}, http.StatusOK)
	}
}

func (c *administration) changeOwnPassword(ctx *ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parsePostedForm(r); err != nil {
			ctx.Error(w, r, http.StatusBadRequest, "invalid form")
			return
		}
		account, ok := Administrator(r.Context())
		if !ok {
			ctx.Error(w, r, http.StatusUnauthorized, "administrator identity unavailable")
			return
		}
		current := r.PostForm.Get("current_password")
		password, confirmation := r.PostForm.Get("password"), r.PostForm.Get("confirm_password")
		fieldErrs := validatePassword(password, confirmation)
		if current == "" {
			fieldErrs["current_password"] = "Enter your current password."
		}
		if len(fieldErrs) > 0 {
			renderAdminPage(ctx, w, r, "admins.profile", "My profile", profilePage{Account: account, Errors: fieldErrs}, http.StatusUnprocessableEntity)
			return
		}
		// The target always comes from the current authenticated identity. Any
		// administrator ID posted by the browser is deliberately ignored.
		if err := c.provider.ChangePassword(r.Context(), account.ID, current, password); err != nil {
			if errors.Is(err, admin.ErrInvalidCredentials) || errors.Is(err, admin.ErrInvalidInput) || errors.Is(err, admin.ErrInactive) {
				message := "The current password is incorrect."
				if errors.Is(err, admin.ErrInvalidInput) {
					message = "Check the password and try again."
				}
				if errors.Is(err, admin.ErrInactive) {
					message = "This administrator account is inactive."
				}
				renderAdminPage(ctx, w, r, "admins.profile", "My profile", profilePage{Account: account, Errors: fieldErrors{"form": message}}, http.StatusUnprocessableEntity)
				return
			}
			handleAdminOperationError(ctx, w, r, err)
			return
		}
		ctx.Redirect(w, r, "components/admins/profile")
	}
}
