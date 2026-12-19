package dashboard

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

type identityContextKey struct{}
type claimsContextKey struct{}

var ErrUnauthenticated = errors.New("dashboard administrator is not authenticated")

func Administrator(ctx context.Context) (admin.Admin, bool) {
	value, ok := ctx.Value(identityContextKey{}).(admin.Admin)
	return value, ok
}
func Claims(ctx context.Context) (admin.TokenClaims, bool) {
	value, ok := ctx.Value(claimsContextKey{}).(admin.TokenClaims)
	return value, ok
}

func (c *ComponentContext) HasPermissions(r *http.Request, permissions ...string) (bool, error) {
	if len(permissions) == 0 {
		return true, nil
	}
	identity, ok := Administrator(r.Context())
	if !ok {
		return false, ErrUnauthenticated
	}
	for _, permission := range permissions {
		allowed, err := c.admin.HasPermission(r.Context(), identity.ID, permission)
		if err != nil {
			return false, fmt.Errorf("check administrator permission: %w", err)
		}
		if !allowed {
			return false, nil
		}
	}
	return true, nil
}
func (c *ComponentContext) RequirePermissions(permissions ...string) func(http.Handler) http.Handler {
	required := append([]string(nil), permissions...)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, err := c.HasPermissions(r, required...)
			if err != nil {
				writeDashboardError(w, r, c.basePath, http.StatusServiceUnavailable)
				return
			}
			if !ok {
				writeDashboardError(w, r, c.basePath, http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
