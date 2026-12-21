module github.com/ezenki-hq/ezenki-lattice/schedule

go 1.27.0

replace github.com/ezenki-hq/ezenki-lattice/core => ../core

require (
	github.com/ezenki-hq/ezenki-lattice/core v0.0.0-00010101000000-000000000000
	github.com/robfig/cron/v3 v3.0.1
)
