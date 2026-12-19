module github.com/ezenki-hq/ezenki-lattice/dashboard

go 1.27.0

replace github.com/ezenki-hq/ezenki-lattice/admin => ../admin

replace github.com/ezenki-hq/ezenki-lattice/core => ../core

replace github.com/ezenki-hq/ezenki-lattice/data => ../data

replace github.com/ezenki-hq/ezenki-lattice/event => ../event

replace github.com/ezenki-hq/ezenki-lattice/http => ../http

require (
	github.com/danielgtaylor/huma/v2 v2.41.0
	github.com/ezenki-hq/ezenki-lattice/admin v0.0.0
	github.com/ezenki-hq/ezenki-lattice/core v0.0.0
	github.com/ezenki-hq/ezenki-lattice/http v0.0.0
	github.com/go-chi/chi/v5 v5.5.0
)

require (
	github.com/ezenki-hq/ezenki-lattice/data v0.0.0 // indirect
	github.com/ezenki-hq/ezenki-lattice/event v0.0.0 // indirect
	github.com/golang-jwt/jwt/v5 v5.2.2 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	golang.org/x/crypto v0.59.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	gorm.io/gorm v1.31.2 // indirect
)
