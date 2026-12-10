package web

import (
	"embed"
	"html/template"
	"io/fs"
	"log"
)

//go:embed templates
var baseTemplateFS embed.FS

// noFlashScript holds the inline JS that prevents a flash of the wrong theme
// on page load. Initialized from the embedded static assets.
var noFlashScript template.JS

func init() {
	raw, err := staticFS.ReadFile("static/no-flash.js")
	if err != nil {
		log.Printf("warning: no-flash.js not found in static assets; dark mode may flash on load")
		raw = []byte{}
	}
	noFlashScript = template.JS(raw) //nolint:gosec // trusted embedded asset
}

// ParsePage parses the shared base.html template together with page-specific
// templates from the caller's embedded FS. The files are resolved under the
// "templates/" subdirectory of pageFS.
func ParsePage(name string, pageFS fs.FS, files ...string) *template.Template {
	// Parse the shared base.html first from the web package's FS.
	tmpl := template.Must(template.ParseFS(baseTemplateFS, "templates/base.html"))
	// Then parse the page-specific templates from the caller's FS.
	pageFiles := make([]string, 0, 1+len(files))
	pageFiles = append(pageFiles, "templates/"+name+".html")
	for _, f := range files {
		pageFiles = append(pageFiles, "templates/"+f+".html")
	}
	return template.Must(tmpl.ParseFS(pageFS, pageFiles...))
}

// ParsePartials parses partial templates (no base.html) from the caller's
// embedded FS. The files are resolved under the "templates/" subdirectory.
func ParsePartials(pageFS fs.FS, files ...string) *template.Template {
	paths := make([]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, "templates/"+f+".html")
	}
	return template.Must(template.ParseFS(pageFS, paths...))
}
