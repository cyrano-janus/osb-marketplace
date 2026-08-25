// Package assets bettet Templates und statische Dateien ins Binary ein (go:embed).
package assets

import (
	"embed"
	"io/fs"
)

//go:embed web/templates/*.html
var templatesFS embed.FS

//go:embed web/static
var staticFS embed.FS

// Templates liefert das eingebettete Template-FS.
func Templates() fs.FS { return templatesFS }

// Static liefert das eingebettete Static-FS (root = web/static).
func Static() (fs.FS, error) {
	return fs.Sub(staticFS, "web/static")
}
