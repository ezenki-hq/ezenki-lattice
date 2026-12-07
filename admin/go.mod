module github.com/ezenki-hq/ezenki-lattice/admin

go 1.27.0

require (
	github.com/ezenki-hq/ezenki-lattice/core v0.0.0
	github.com/ezenki-hq/ezenki-lattice/data v0.0.0
	github.com/ezenki-hq/ezenki-lattice/event v0.0.0
	github.com/golang-jwt/jwt/v5 v5.2.2
	golang.org/x/crypto v0.36.0
	gorm.io/driver/sqlite v1.6.0
	gorm.io/gorm v1.31.2
)

require (
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/mattn/go-sqlite3 v1.14.22 // indirect
	golang.org/x/sys v0.31.0 // indirect
	golang.org/x/text v0.23.0 // indirect
)

replace github.com/ezenki-hq/ezenki-lattice/core => ../core

replace github.com/ezenki-hq/ezenki-lattice/data => ../data

replace github.com/ezenki-hq/ezenki-lattice/event => ../event
