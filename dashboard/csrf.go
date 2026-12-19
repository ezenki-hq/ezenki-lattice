package dashboard

import (
	"net/http"

	"github.com/gorilla/csrf"
)

func (m *module) protectCSRF(next http.Handler) http.Handler {
	options := []csrf.Option{
		csrf.CookieName(m.config.CookieNamePrefix + "_csrf"),
		csrf.Path(m.config.BasePath),
		csrf.Secure(!m.config.InsecureCookies),
		csrf.HttpOnly(true),
		csrf.SameSite(csrf.SameSiteLaxMode),
		csrf.FieldName("csrf_token"),
		csrf.RequestHeader("X-CSRF-Token"),
		csrf.ErrorHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeDashboardError(w, r, m.config.BasePath, http.StatusForbidden)
		})),
	}
	handler := csrf.Protect(m.config.CSRFKey, options...)(next)
	if m.config.InsecureCookies {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, csrf.PlaintextHTTPRequest(r)) })
	}
	return handler
}

func bodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		}
		next.ServeHTTP(w, r)
	})
}
