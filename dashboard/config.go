package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// Resources declares a component's isolated templates and static assets.
type Resources struct {
	Templates        fs.FS
	TemplatePatterns []string
	Funcs            template.FuncMap
	Assets           fs.FS
	Stylesheets      []string
	Scripts          []string
}

// Branding configures local logo and favicon files. The FS remains caller-owned
// and must be safe for concurrent reads after module setup.
type Branding struct {
	FS      fs.FS
	Logo    string
	Favicon string
}

// AuthenticationActionUI adapts an existing Admin authentication action to a
// local challenge template. Its behavior is implemented with authentication.
type AuthenticationActionUI struct {
	Resources Resources
	Template  string
	Data      func(context.Context, json.RawMessage) (any, error)
	Parse     func(*http.Request) (any, error)
}

// Config configures the dashboard without environment-variable or file parsing.
type Config struct {
	BasePath              string
	EndpointKeys          []string
	ApplicationName       string
	Branding              Branding
	DefaultLandingPage    string
	AdminModuleKey        string
	CookieNamePrefix      string
	InsecureCookies       bool
	CSRFKey               []byte
	AuthenticationActions map[string]AuthenticationActionUI
}

func normalizeConfig(config Config) (Config, error) {
	if config.BasePath == "" {
		config.BasePath = "/admin"
	}
	if strings.HasSuffix(config.BasePath, "/") {
		config.BasePath = strings.TrimSuffix(config.BasePath, "/")
	}
	if err := validateBasePath(config.BasePath); err != nil {
		return Config{}, err
	}
	if config.ApplicationName == "" {
		config.ApplicationName = "Ezenki Lattice"
	}
	if strings.TrimSpace(config.ApplicationName) == "" || strings.ContainsAny(config.ApplicationName, "\r\n\x00") {
		return Config{}, errors.New("application name must not be blank or contain controls")
	}
	if len(config.CSRFKey) != 32 {
		return Config{}, errors.New("CSRF key must contain exactly 32 bytes")
	}
	if config.Branding.FS != nil {
		for label, name := range map[string]string{"logo": config.Branding.Logo, "favicon": config.Branding.Favicon} {
			if name == "" || !fs.ValidPath(name) {
				return Config{}, fmt.Errorf("invalid branding %s path %q", label, name)
			}
			if info, err := fs.Stat(config.Branding.FS, name); err != nil || !info.Mode().IsRegular() {
				return Config{}, fmt.Errorf("branding %s file %q is unavailable", label, name)
			}
		}
	} else if config.Branding.Logo != "" || config.Branding.Favicon != "" {
		return Config{}, errors.New("branding file paths require a filesystem")
	}
	seen := make(map[string]struct{}, len(config.EndpointKeys))
	for _, key := range config.EndpointKeys {
		if strings.TrimSpace(key) == "" {
			return Config{}, errors.New("HTTP endpoint keys must not be blank")
		}
		if _, ok := seen[key]; ok {
			return Config{}, fmt.Errorf("duplicate HTTP endpoint key %q", key)
		}
		seen[key] = struct{}{}
	}
	if config.DefaultLandingPage == "" {
		config.DefaultLandingPage = "overview"
	}
	landing, err := validateRelativeURL(config.DefaultLandingPage)
	if err != nil {
		return Config{}, fmt.Errorf("invalid default landing page: %w", err)
	}
	landingPath := strings.TrimPrefix(landing.Path, "/")
	if landingPath == "login" || strings.HasPrefix(landingPath, "login/") || landingPath == "logout" || strings.HasPrefix(landingPath, "assets/") {
		return Config{}, errors.New("default landing page cannot target authentication or assets")
	}
	if config.CookieNamePrefix == "" {
		config.CookieNamePrefix = "lattice_" + strings.NewReplacer("/", "_", "-", "_").Replace(strings.Trim(config.BasePath, "/"))
	}
	if strings.HasPrefix(config.CookieNamePrefix, "__Host-") || strings.HasPrefix(config.CookieNamePrefix, "__Secure-") || !validCookiePrefix(config.CookieNamePrefix) {
		return Config{}, errors.New("cookie name prefix is invalid or uses a reserved cookie prefix")
	}
	config.EndpointKeys = append([]string(nil), config.EndpointKeys...)
	config.CSRFKey = append([]byte(nil), config.CSRFKey...)
	actions := make(map[string]AuthenticationActionUI, len(config.AuthenticationActions))
	for key, action := range config.AuthenticationActions {
		if !validActionKey(key) {
			return Config{}, fmt.Errorf("invalid authentication action key %q", key)
		}
		action.Resources.TemplatePatterns = append([]string(nil), action.Resources.TemplatePatterns...)
		action.Resources.Stylesheets = append([]string(nil), action.Resources.Stylesheets...)
		action.Resources.Scripts = append([]string(nil), action.Resources.Scripts...)
		action.Resources.Funcs = cloneTemplateFuncs(action.Resources.Funcs)
		actions[key] = action
	}
	config.AuthenticationActions = actions
	return config, nil
}

func validCookiePrefix(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func cloneTemplateFuncs(funcs template.FuncMap) template.FuncMap {
	if funcs == nil {
		return nil
	}
	clone := make(template.FuncMap, len(funcs))
	for name, fn := range funcs {
		clone[name] = fn
	}
	return clone
}

func validateBasePath(value string) error {
	if value == "/" || !strings.HasPrefix(value, "/") || strings.ContainsAny(value, "?#\\%{}*\r\n\x00") || strings.Contains(value, "//") {
		return fmt.Errorf("invalid dashboard base path %q", value)
	}
	for _, segment := range strings.Split(strings.TrimPrefix(value, "/"), "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("invalid dashboard base path %q", value)
		}
	}
	return nil
}

func resolveURL(basePath, relativeURL string) (string, error) {
	if err := validateBasePath(basePath); err != nil {
		return "", err
	}
	u, err := validateRelativeURL(relativeURL)
	if err != nil {
		return "", err
	}
	return basePath + "/" + u.String(), nil
}

func validateRelativeURL(value string) (*url.URL, error) {
	if value == "" || strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\\\r\n\x00") {
		return nil, fmt.Errorf("invalid dashboard-relative URL %q", value)
	}
	u, err := url.Parse(value)
	if err != nil || u.IsAbs() || u.Host != "" || u.User != nil || u.Fragment != "" {
		return nil, fmt.Errorf("invalid dashboard-relative URL %q", value)
	}
	decoded, err := url.PathUnescape(u.EscapedPath())
	if err != nil || strings.ContainsAny(decoded, "\\\r\n\x00") || strings.HasPrefix(decoded, "/") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") || strings.Contains(strings.ToLower(u.EscapedPath()), "%5c") {
		return nil, fmt.Errorf("invalid dashboard-relative URL %q", value)
	}
	for _, segment := range strings.Split(decoded, "/") {
		if segment == ".." || segment == "." {
			return nil, fmt.Errorf("invalid dashboard-relative URL %q", value)
		}
	}
	if path.Clean(decoded) != decoded {
		return nil, fmt.Errorf("non-canonical dashboard-relative URL %q", value)
	}
	return u, nil
}

func validActionKey(key string) bool {
	if key == "" || key == "." || key == ".." {
		return false
	}
	for _, r := range key {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
