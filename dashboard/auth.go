package dashboard

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/gorilla/csrf"
)

func (m *module) authCookieName() string { return m.config.CookieNamePrefix + "_auth" }
func (m *module) csrfCookieName() string { return m.config.CookieNamePrefix + "_csrf" }
func (m *module) newAuthCookie(token string, expires time.Time) *http.Cookie {
	remaining := time.Until(expires)
	maxAge := int(remaining.Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	return &http.Cookie{Name: m.authCookieName(), Value: token, Path: m.config.BasePath, Expires: expires.UTC(), MaxAge: maxAge, HttpOnly: true, Secure: !m.config.InsecureCookies, SameSite: http.SameSiteLaxMode}
}
func (m *module) clearAuthCookie(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: m.authCookieName(), Value: "", Path: m.config.BasePath, Expires: time.Unix(1, 0), MaxAge: -1, HttpOnly: true, Secure: !m.config.InsecureCookies, SameSite: http.SameSiteLaxMode})
}
func (m *module) clearCSRFCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: m.csrfCookieName(), Value: "", Path: m.config.BasePath, Expires: time.Unix(1, 0), MaxAge: -1, HttpOnly: true, Secure: !m.config.InsecureCookies, SameSite: http.SameSiteLaxMode})
}

func (m *module) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.RLock()
		provider := m.admin
		m.mu.RUnlock()
		if provider == nil {
			writeDashboardError(w, r, m.config.BasePath, http.StatusServiceUnavailable)
			return
		}
		cookie, err := r.Cookie(m.authCookieName())
		if err != nil || cookie.Value == "" {
			m.unauthorized(w, r)
			return
		}
		claims, err := provider.ValidateToken(r.Context(), cookie.Value)
		if err != nil {
			if errors.Is(err, admin.ErrInvalidToken) {
				m.clearAuthCookie(w, r)
				m.unauthorized(w, r)
				return
			}
			writeDashboardError(w, r, m.config.BasePath, http.StatusServiceUnavailable)
			return
		}
		current, err := provider.GetAdmin(r.Context(), claims.Subject)
		if errors.Is(err, admin.ErrNotFound) || err == nil && !current.Active {
			m.clearAuthCookie(w, r)
			m.unauthorized(w, r)
			return
		}
		if err != nil {
			writeDashboardError(w, r, m.config.BasePath, http.StatusServiceUnavailable)
			return
		}
		ctx := context.WithValue(r.Context(), identityContextKey{}, current)
		ctx = context.WithValue(ctx, claimsContextKey{}, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (m *module) unauthorized(w http.ResponseWriter, r *http.Request) {
	login := m.config.BasePath + "/login"
	if target := m.returnPath(r); target != "" {
		login += "?return=" + url.QueryEscape(target)
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" {
		w.Header().Set("HX-Redirect", login)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	http.Redirect(w, r, login, http.StatusSeeOther)
}
func (m *module) returnPath(r *http.Request) string {
	path := r.URL.EscapedPath()
	prefix := m.config.BasePath + "/"
	if !strings.HasPrefix(path, prefix) {
		return ""
	}
	relative := strings.TrimPrefix(path, prefix)
	if relative == "" || strings.HasPrefix(relative, "assets/") || relative == "login" || strings.HasPrefix(relative, "login/") || relative == "logout" {
		return ""
	}
	if r.URL.RawQuery != "" {
		relative += "?" + r.URL.RawQuery
	}
	return m.safeReturnPath(relative)
}
func (m *module) safeReturnPath(value string) string {
	u, err := validateRelativeURL(value)
	if err != nil || u.Path == "" || strings.HasPrefix(u.Path, "assets/") || u.Path == "login" || strings.HasPrefix(u.Path, "login/") || u.Path == "logout" {
		return ""
	}
	path, err := url.PathUnescape(u.EscapedPath())
	if err != nil || m.protectedRoutes == nil || !routeMatches(m.protectedRoutes, http.MethodGet, "/"+path) {
		return ""
	}
	return u.String()
}

func (m *module) loginGet(w http.ResponseWriter, r *http.Request) {
	next := m.safeReturnPath(r.URL.Query().Get("return"))
	if next == "" {
		next = m.config.DefaultLandingPage
	}
	view := PageView{ApplicationName: m.config.ApplicationName, Title: "Sign in", BasePath: m.config.BasePath, CSRFToken: csrf.Token(r), CSRFField: csrf.TemplateField(r), ReturnPath: next}
	m.renderLogin(w, r, view, http.StatusOK)
}
func (m *module) renderLogin(w http.ResponseWriter, r *http.Request, view PageView, status int) {
	if r.Header.Get("HX-Request") == "true" && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		target := m.config.BasePath + "/login"
		if view.ReturnPath != "" {
			target += "?return=" + url.QueryEscape(view.ReturnPath)
		}
		w.Header().Set("HX-Redirect", target)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		return
	}
	var body bytes.Buffer
	if err := dashboardTemplate.ExecuteTemplate(&body, "dashboard.login", view); err != nil {
		writeDashboardError(w, r, m.config.BasePath, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes())
}
func (m *module) loginPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, Error: "The sign-in request is invalid."}, http.StatusBadRequest)
		return
	}
	next := m.safeReturnPath(r.PostForm.Get("return"))
	if next == "" {
		next = m.config.DefaultLandingPage
	}
	result, err := m.admin.Login(r.Context(), admin.LoginInput{Email: r.PostForm.Get("email"), Password: r.PostForm.Get("password")})
	if err != nil {
		if errors.Is(err, admin.ErrRateLimited) {
			m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, CSRFToken: csrf.Token(r), CSRFField: csrf.TemplateField(r), ReturnPath: next, Error: "Too many sign-in attempts. Try again later."}, http.StatusTooManyRequests)
			return
		}
		if errors.Is(err, admin.ErrInvalidCredentials) || errors.Is(err, admin.ErrAuthenticationDenied) || errors.Is(err, admin.ErrInactive) || errors.Is(err, admin.ErrNotFound) {
			m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, CSRFToken: csrf.Token(r), CSRFField: csrf.TemplateField(r), ReturnPath: next, Error: "Email or password is incorrect."}, http.StatusUnauthorized)
			return
		}
		writeDashboardError(w, r, m.config.BasePath, http.StatusServiceUnavailable)
		return
	}
	m.completeAuthentication(w, r, result, next)
}

func (m *module) completeAuthentication(w http.ResponseWriter, r *http.Request, result admin.AuthenticationResult, next string) {
	if result.Action != nil {
		m.renderAuthenticationAction(w, r, result.Action, next)
		return
	}
	if result.AccessToken == "" {
		m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, Error: "Sign-in could not be completed. Restart sign-in."}, http.StatusUnauthorized)
		return
	}
	claims, err := m.admin.ValidateToken(r.Context(), result.AccessToken)
	if err != nil || claims.Subject == "" || claims.ExpiresAt == nil || !claims.ExpiresAt.Time.After(time.Now()) {
		writeDashboardError(w, r, m.config.BasePath, http.StatusServiceUnavailable)
		return
	}
	current, err := m.admin.GetAdmin(r.Context(), claims.Subject)
	if err != nil || !current.Active {
		writeDashboardError(w, r, m.config.BasePath, http.StatusServiceUnavailable)
		return
	}
	http.SetCookie(w, m.newAuthCookie(result.AccessToken, claims.ExpiresAt.Time))
	m.clearCSRFCookie(w)
	target := m.config.BasePath + "/" + next
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (m *module) logout(w http.ResponseWriter, r *http.Request) {
	m.clearAuthCookie(w, r)
	m.clearCSRFCookie(w)
	target := m.config.BasePath + "/login"
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
func (m *module) requestHandler(router http.Handler) http.Handler {
	csrfWrapped := m.protectCSRF(router)
	authWrapped := m.authenticate(csrfWrapped)
	return bodyLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, m.config.BasePath)
		publicAsset := strings.HasPrefix(path, "/assets/dashboard/") || strings.HasPrefix(path, "/assets/branding/") || strings.HasPrefix(path, "/assets/auth/")
		if publicAsset {
			router.ServeHTTP(w, r)
			return
		}
		if path == "/login" && (r.Method == http.MethodGet || r.Method == http.MethodPost) || path == "/login/continue" && r.Method == http.MethodPost {
			csrfWrapped.ServeHTTP(w, r)
			return
		}
		authWrapped.ServeHTTP(w, r)
	}))
}
func writeDashboardError(w http.ResponseWriter, r *http.Request, base string, status int) {
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	title := http.StatusText(status)
	if title == "" {
		title = "Request failed"
	}
	view := ErrorView{BasePath: base, Status: status, Title: title, Message: "The request could not be completed."}
	var body bytes.Buffer
	full := r.Header.Get("HX-History-Restore-Request") == "true" || r.Header.Get("HX-Request") != "true"
	name := "dashboard.error"
	if full {
		name = "dashboard.error-document"
	} else {
		name = "dashboard.error-page"
	}
	if err := dashboardTemplate.ExecuteTemplate(&body, name, view); err != nil {
		http.Error(w, title, status)
		return
	}
	mergeVary(w.Header(), "HX-Request")
	mergeVary(w.Header(), "HX-History-Restore-Request")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes())
}
func (c *ComponentContext) authError(w http.ResponseWriter, r *http.Request, status int) {
	writeDashboardError(w, r, c.basePath, status)
}
