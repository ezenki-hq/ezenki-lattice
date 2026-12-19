package components

import (
	"embed"
	"io/fs"
)

//go:embed reports/templates/*.gohtml tools/templates/*.gohtml assets
var files embed.FS

func assetFiles() fs.FS {
	assets, _ := fs.Sub(files, "assets")
	return assets
}
