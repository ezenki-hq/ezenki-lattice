package dashboard

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
)

type routeRecord struct{ method, pattern string }
type routeRecorder struct {
	chi.Router
	records *[]routeRecord
	prefix  string
}

func newRouteRecorder(router chi.Router) *routeRecorder {
	records := []routeRecord{}
	return &routeRecorder{Router: router, records: &records}
}
func (r *routeRecorder) register(method, pattern string) {
	full := joinRoute(r.prefix, pattern)
	*r.records = append(*r.records, routeRecord{method: strings.ToUpper(method), pattern: normalizeRoutePattern(full)})
}
func (r *routeRecorder) With(middlewares ...func(http.Handler) http.Handler) chi.Router {
	return &routeRecorder{Router: r.Router.With(middlewares...), records: r.records, prefix: r.prefix}
}
func (r *routeRecorder) Group(fn func(chi.Router)) chi.Router {
	var child chi.Router
	child = r.Router.Group(func(inner chi.Router) {
		wrapped := &routeRecorder{Router: inner, records: r.records, prefix: r.prefix}
		fn(wrapped)
		child = wrapped
	})
	if child == nil {
		return r
	}
	return child
}
func (r *routeRecorder) Route(pattern string, fn func(chi.Router)) chi.Router {
	var child chi.Router
	child = r.Router.Route(pattern, func(inner chi.Router) {
		wrapped := &routeRecorder{Router: inner, records: r.records, prefix: joinRoute(r.prefix, pattern)}
		fn(wrapped)
		child = wrapped
	})
	if child == nil {
		return r
	}
	return child
}
func (r *routeRecorder) Method(method, pattern string, h http.Handler) {
	r.register(method, pattern)
	r.Router.Method(method, pattern, h)
}
func (r *routeRecorder) MethodFunc(method, pattern string, h http.HandlerFunc) {
	r.register(method, pattern)
	r.Router.MethodFunc(method, pattern, h)
}
func (r *routeRecorder) Handle(pattern string, h http.Handler) {
	r.register("*", pattern)
	r.Router.Handle(pattern, h)
}
func (r *routeRecorder) HandleFunc(pattern string, h http.HandlerFunc) {
	r.register("*", pattern)
	r.Router.HandleFunc(pattern, h)
}
func (r *routeRecorder) Connect(p string, h http.HandlerFunc) { r.MethodFunc("CONNECT", p, h) }
func (r *routeRecorder) Delete(p string, h http.HandlerFunc)  { r.MethodFunc("DELETE", p, h) }
func (r *routeRecorder) Get(p string, h http.HandlerFunc)     { r.MethodFunc("GET", p, h) }
func (r *routeRecorder) Head(p string, h http.HandlerFunc)    { r.MethodFunc("HEAD", p, h) }
func (r *routeRecorder) Options(p string, h http.HandlerFunc) { r.MethodFunc("OPTIONS", p, h) }
func (r *routeRecorder) Patch(p string, h http.HandlerFunc)   { r.MethodFunc("PATCH", p, h) }
func (r *routeRecorder) Post(p string, h http.HandlerFunc)    { r.MethodFunc("POST", p, h) }
func (r *routeRecorder) Put(p string, h http.HandlerFunc)     { r.MethodFunc("PUT", p, h) }
func (r *routeRecorder) Query(p string, h http.HandlerFunc)   { r.MethodFunc("QUERY", p, h) }
func (r *routeRecorder) Trace(p string, h http.HandlerFunc)   { r.MethodFunc("TRACE", p, h) }
func (r *routeRecorder) Mount(pattern string, h http.Handler) {
	r.register("*", strings.TrimSuffix(pattern, "/*"))
	r.Router.Mount(pattern, h)
}

func (r *routeRecorder) validate() error {
	seen := map[string]routeRecord{}
	for _, item := range *r.records {
		if !strings.HasPrefix(item.pattern, "/") || strings.ContainsAny(item.pattern, "?#\\\r\n") {
			return fmt.Errorf("invalid route pattern %q", item.pattern)
		}
		if _, err := regexp.Compile(item.pattern); err != nil {
			return fmt.Errorf("invalid route pattern %q: %w", item.pattern, err)
		}
		key := item.pattern + "\x00" + item.method
		if item.method == "*" {
			for prev := range seen {
				if strings.HasPrefix(prev, item.pattern+"\x00") || strings.HasPrefix(item.pattern+"\x00", strings.Split(prev, "\x00")[0]+"\x00") {
					return fmt.Errorf("route %q conflicts with another registration", item.pattern)
				}
			}
		}
		if previous, ok := seen[key]; ok {
			return fmt.Errorf("duplicate route %s %s (also %s)", item.method, item.pattern, previous.pattern)
		}
		seen[key] = item
	}
	return nil
}

func normalizeRoutePattern(value string) string {
	re := regexp.MustCompile(`\{[^/}]+\}`)
	return re.ReplaceAllString(value, "{}")
}
func joinRoute(prefix, pattern string) string {
	if prefix == "" {
		return pattern
	}
	if pattern == "/" {
		return strings.TrimSuffix(prefix, "/") + "/"
	}
	return strings.TrimSuffix(prefix, "/") + "/" + strings.TrimPrefix(pattern, "/")
}
