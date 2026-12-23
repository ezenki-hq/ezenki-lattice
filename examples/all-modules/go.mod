module github.com/ezenki-hq/ezenki-lattice/examples/all-modules

go 1.27.0

replace github.com/ezenki-hq/ezenki-lattice/admin => ../../admin

replace github.com/ezenki-hq/ezenki-lattice/core => ../../core

replace github.com/ezenki-hq/ezenki-lattice/dashboard => ../../dashboard

replace github.com/ezenki-hq/ezenki-lattice/data => ../../data

replace github.com/ezenki-hq/ezenki-lattice/data-dashboard => ../../data-dashboard

replace github.com/ezenki-hq/ezenki-lattice/event => ../../event

replace github.com/ezenki-hq/ezenki-lattice/health => ../../health

replace github.com/ezenki-hq/ezenki-lattice/health-dashboard => ../../health-dashboard

replace github.com/ezenki-hq/ezenki-lattice/health-http => ../../health-http

replace github.com/ezenki-hq/ezenki-lattice/http => ../../http

replace github.com/ezenki-hq/ezenki-lattice/schedule => ../../schedule

replace github.com/ezenki-hq/ezenki-lattice/task => ../../task

require (
	github.com/danielgtaylor/huma/v2 v2.41.0
	github.com/ezenki-hq/ezenki-lattice/admin v0.0.0
	github.com/ezenki-hq/ezenki-lattice/core v0.0.0
	github.com/ezenki-hq/ezenki-lattice/dashboard v0.0.0
	github.com/ezenki-hq/ezenki-lattice/data v0.0.0
	github.com/ezenki-hq/ezenki-lattice/data-dashboard v0.0.0-00010101000000-000000000000
	github.com/ezenki-hq/ezenki-lattice/event v0.0.0
	github.com/ezenki-hq/ezenki-lattice/health v0.0.0
	github.com/ezenki-hq/ezenki-lattice/health-dashboard v0.0.0-00010101000000-000000000000
	github.com/ezenki-hq/ezenki-lattice/health-http v0.0.0
	github.com/ezenki-hq/ezenki-lattice/http v0.0.0
	github.com/ezenki-hq/ezenki-lattice/schedule v0.0.0-00010101000000-000000000000
	github.com/ezenki-hq/ezenki-lattice/task v0.0.0
	github.com/go-chi/chi/v5 v5.5.0
	gorm.io/driver/postgres v1.6.3
	gorm.io/gorm v1.31.2
)

require (
	github.com/golang-jwt/jwt/v5 v5.2.2 // indirect
	github.com/gorilla/csrf v1.7.3 // indirect
	github.com/gorilla/securecookie v1.1.2 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/pgx/v5 v5.11.0 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/robfig/cron/v3 v3.0.1 // indirect
	golang.org/x/crypto v0.59.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)
