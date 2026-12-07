module github.com/ezenki-hq/ezenki-lattice/admin

go 1.27.0

require golang.org/x/crypto v0.36.0

require golang.org/x/sys v0.31.0 // indirect

replace github.com/ezenki-hq/ezenki-lattice/core => ../core

replace github.com/ezenki-hq/ezenki-lattice/data => ../data

replace github.com/ezenki-hq/ezenki-lattice/event => ../event
