module github.com/ezenki-hq/ezenki-lattice/http

go 1.27.0

require (
	github.com/danielgtaylor/huma/v2 v2.41.0
	github.com/ezenki-hq/ezenki-lattice/core v0.0.0
	github.com/go-chi/chi/v5 v5.5.0
)

replace github.com/ezenki-hq/ezenki-lattice/core => ../core
