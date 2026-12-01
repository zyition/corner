package render

import (
	"embed"
	"io/fs"
)

//go:embed templates
var templatesEmbedded embed.FS

// Templates is the embedded template tree, rooted at the templates directory:
// base.html at the top, partials/*.html and pages/*.html below it.
var Templates fs.FS

func init() {
	sub, err := fs.Sub(templatesEmbedded, "templates")
	if err != nil {
		panic("render: embedded template tree: " + err.Error())
	}
	Templates = sub
}
