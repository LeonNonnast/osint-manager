package web

import (
	"net/http"
	"strings"

	webassets "github.com/leonnonnast/osint-case-manager/web"

)

// staticSubFS exposes only the embedded static directory so we can
// serve files from it without re-deriving the layout in every call.
var staticSubFS = webassets.Static()

// staticHandler returns an http.Handler that serves files from the
// embedded static FS. It strips the configured prefix from r.URL.Path
// before looking up the file, and returns 404 for missing paths.
func staticHandler(prefix string) http.Handler {
	fs := http.FS(staticSubFS)
	fileserver := http.FileServer(fs)
	return http.StripPrefix(strings.TrimRight(prefix, "/")+"/", fileserver)
}
