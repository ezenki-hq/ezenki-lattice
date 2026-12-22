package healthhttp

import (
	"errors"
	"net/http"

	"github.com/ezenki-hq/ezenki-lattice/health"
	"github.com/go-chi/chi/v5"
)

func (m *module) one(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "module")
	result, err := m.checks.Check(r.Context(), name)
	if errors.Is(err, health.ErrUnknownModule) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		statusCode(w, http.StatusInternalServerError, "unhealthy")
		return
	}
	healthy := result.Error == nil
	if healthy {
		m.logger().DebugContext(r.Context(), "health check passed", "module", name, "duration", result.Duration)
	} else {
		m.logger().ErrorContext(r.Context(), "health check failed", "module", name, "duration", result.Duration, "error", result.Error)
	}
	status(w, healthy)
}
func status(w http.ResponseWriter, healthy bool) {
	if healthy {
		statusCode(w, http.StatusOK, "healthy")
	} else {
		statusCode(w, http.StatusServiceUnavailable, "unhealthy")
	}
}
func statusCode(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(body))
}
