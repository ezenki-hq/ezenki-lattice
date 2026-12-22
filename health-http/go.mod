module github.com/ezenki-hq/ezenki-lattice/health-http

go 1.27.0

require (
	github.com/danielgtaylor/huma/v2 v2.41.0
	github.com/ezenki-hq/ezenki-lattice/core v0.0.0
	github.com/ezenki-hq/ezenki-lattice/health v0.0.0
	github.com/ezenki-hq/ezenki-lattice/http v0.0.0-00010101000000-000000000000
	github.com/go-chi/chi/v5 v5.5.0
)

replace github.com/ezenki-hq/ezenki-lattice/core => ../core

replace github.com/ezenki-hq/ezenki-lattice/health => ../health

replace github.com/ezenki-hq/ezenki-lattice/http => ../http
