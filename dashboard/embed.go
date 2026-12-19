package dashboard

import (
	"embed"
	"io/fs"
)

//go:embed templates static/dist
var embeddedFiles embed.FS

func EmbeddedFiles() fs.FS { return embeddedFiles }
