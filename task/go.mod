module github.com/ezenki-hq/ezenki-lattice/task

go 1.27.0

replace github.com/ezenki-hq/ezenki-lattice/core => ../core

replace github.com/ezenki-hq/ezenki-lattice/data => ../data

require (
	github.com/ezenki-hq/ezenki-lattice/core v0.0.0
	github.com/ezenki-hq/ezenki-lattice/data v0.0.0-00010101000000-000000000000
	github.com/jackc/pgx/v5 v5.11.0
	github.com/riverqueue/river v0.51.3
	github.com/riverqueue/river/riverdriver v0.51.3
	github.com/riverqueue/river/riverdriver/riverdatabasesql v0.51.3
	github.com/riverqueue/river/riverdriver/riversqlite v0.51.3
	github.com/riverqueue/river/rivertype v0.51.3
	gorm.io/driver/postgres v1.6.3
	gorm.io/driver/sqlite v1.6.0
	gorm.io/gorm v1.31.2
)

require (
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/lib/pq v1.12.3 // indirect
	github.com/mattn/go-sqlite3 v1.14.22 // indirect
	github.com/riverqueue/river/riverdriver/riverpgxv5 v0.51.3 // indirect
	github.com/riverqueue/river/rivershared v0.51.3 // indirect
	github.com/tidwall/gjson v1.20.0 // indirect
	github.com/tidwall/match v1.2.0 // indirect
	github.com/tidwall/pretty v1.2.1 // indirect
	github.com/tidwall/sjson v1.2.5 // indirect
	golang.org/x/sync v0.24.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)
