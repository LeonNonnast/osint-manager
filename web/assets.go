// Package webassets owns the embedded UI assets (templates and
// static files). It lives in the same directory as the assets so
// Go's embed directive can reach them; the internal/web package
// imports this package and consumes the exposed FSes.
package webassets

import (
	"embed"
	"io/fs"
)

// assetsFS bundles every template and static file under this
// directory into the binary.
//
//go:embed all:templates all:static
var assetsFS embed.FS

// Templates returns a sub-FS containing only the templates
// directory. The returned FS is rooted at the templates directory
// itself; callers can fs.Glob on it directly.
func Templates() fs.FS {
	sub, err := fs.Sub(assetsFS, "templates")
	if err != nil {
		// fs.Sub on a key we just embedded cannot fail at
		// runtime. Treat it as fatal so the binary fails
		// fast with a readable message rather than silently
		// shipping a broken UI.
		panic("webassets: templates sub-FS: " + err.Error())
	}
	return sub
}

// Static returns a sub-FS containing only the static assets. The
// returned FS is rooted at the static directory itself.
func Static() fs.FS {
	sub, err := fs.Sub(assetsFS, "static")
	if err != nil {
		panic("webassets: static sub-FS: " + err.Error())
	}
	return sub
}
