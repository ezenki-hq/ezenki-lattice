package http

import (
	"net/http"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
)

func newServer(plan listenerPlan) *http.Server {
	router := chi.NewRouter()
	for _, middleware := range plan.config.Middleware {
		router.Use(middleware)
	}

	apiConfig := huma.DefaultConfig("Ezenki Lattice", "1.0.0")
	apiConfig.Formats = cloneMap(apiConfig.Formats)
	if plan.config.ConfigureHuma != nil {
		plan.config.ConfigureHuma(&apiConfig)
	}

	var docsMu sync.Mutex
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			isOpenAPI := apiConfig.OpenAPIPath != "" && strings.HasPrefix(path, apiConfig.OpenAPIPath)
			isDocs := apiConfig.DocsPath != "" && path == apiConfig.DocsPath
			isSchema := apiConfig.SchemasPath != "" && strings.HasPrefix(path, strings.TrimSuffix(apiConfig.SchemasPath, "/")+"/")
			if isOpenAPI || isDocs || isSchema {
				docsMu.Lock()
				defer docsMu.Unlock()
			}
			next.ServeHTTP(w, r)
		})
	})

	api := humachi.New(router, apiConfig)
	for _, registration := range plan.providers {
		registration.provider.RegisterRoutes(api, router)
	}

	return &http.Server{
		Addr:              plan.address,
		Handler:           router,
		ReadTimeout:       plan.config.ReadTimeout,
		ReadHeaderTimeout: plan.config.ReadHeaderTimeout,
		WriteTimeout:      plan.config.WriteTimeout,
		IdleTimeout:       plan.config.IdleTimeout,
		MaxHeaderBytes:    plan.config.MaxHeaderBytes,
	}
}
