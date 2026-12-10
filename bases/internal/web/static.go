package web

import (
	"embed"
	"net/http"
)

//go:embed static
var staticFS embed.FS

// ServeStatic registers the embedded static file server on mux.
func ServeStatic(mux *http.ServeMux) {
	mux.Handle("GET /static/", http.FileServer(http.FS(staticFS)))
}
