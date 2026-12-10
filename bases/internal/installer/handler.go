// Package installer registers install flow handlers and manages in-progress
// install tracking with the ProgressManager.
package installer

import (
	"context"
	"crypto/rand"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"bases/internal/auth"
	"bases/internal/basefile"
	"bases/internal/install"
	"bases/internal/services"
	"bases/internal/web"
)

//go:embed templates
var templateFS embed.FS

const defaultSourcesDir = "/var/lib/bases/sources"

var shorthandRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// expandShorthand converts "owner/repo" to "https://code.bas.es/owner/repo".
// Returns s unchanged if it does not match the shorthand pattern.
func expandShorthand(s string) string {
	if shorthandRE.MatchString(s) {
		return "https://code.bas.es/" + s
	}
	return s
}

type installPageData struct {
	web.BasePage
	Error       string
	ErrorDetail string
	PreviewData *previewData
	Progress    *progressData
}

type previewData struct {
	Name            string
	Image           string
	Version         string
	SubdomainPrefix string
	Domain          string
	SourcePath      string
	CSRFToken       string
	// Address is where the service will be reachable when that is not a
	// subdomain (install.Config.ServiceURL set, e.g. the browser demo's
	// /s/<name>): the subdomain field is then hidden.
	Address string
}

// newPreview is the preview view model for a parsed Basefile.
func (inst *Installer) newPreview(name, image, version, source string) *previewData {
	pd := &previewData{Name: name, Image: image, Version: version, SubdomainPrefix: name,
		Domain: inst.deps.Config.Domain, SourcePath: source}
	if inst.deps.InstallCfg.ServiceURL != nil {
		u := inst.deps.InstallCfg.URLFor(name, name+"."+inst.deps.Config.Domain)
		pd.Address = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	}
	return pd
}

type errorData struct {
	Error  string
	Detail string
}

// Installer holds the state and dependencies for install flow handlers.
type Installer struct {
	deps     web.Deps
	pm       *ProgressManager
	pages    map[string]*template.Template
	partials *template.Template
}

// Register creates an Installer, registers all install routes, and returns the
// Installer so the caller can manage its lifecycle.
func Register(deps web.Deps) *Installer {
	inst := &Installer{
		deps: deps,
		pm:   NewProgressManager(),
		pages: map[string]*template.Template{
			"install": web.ParsePage("install", templateFS, "install-preview", "install-progress"),
		},
		partials: web.ParsePartials(templateFS,
			"install-preview", "install-error", "install-stale", "install-progress"),
	}
	wrapAdmin := web.WrapAdmin(deps.Config, deps.DB)
	deps.Mux.Handle("GET /install", wrapAdmin(inst.handleInstall))
	deps.Mux.Handle("POST /install/preview", wrapAdmin(inst.handleInstallPreview))
	deps.Mux.Handle("POST /install/run", wrapAdmin(inst.handleInstallRun))
	deps.Mux.Handle("GET /install/progress/{id}", wrapAdmin(inst.handleInstallProgress))
	deps.Mux.Handle("POST /install/cleanup", wrapAdmin(inst.handleInstallCleanup))
	deps.Mux.Handle("DELETE /install/{id}", wrapAdmin(inst.handleInstallCancel))
	deps.Mux.Handle("POST /install/{id}/cancel", wrapAdmin(inst.handleInstallCancel))
	return inst
}

// Close stops the background progress sweeper.
func (inst *Installer) Close() {
	inst.pm.Close()
}

// InjectProgress exposes the ProgressManager's InjectProgress for testing.
func (inst *Installer) InjectProgress(id string, cancel context.CancelFunc) {
	inst.pm.InjectProgress(id, cancel)
}

func (inst *Installer) handleInstall(w http.ResponseWriter, r *http.Request) {
	web.Render(w, inst.pages["install"], "base.html", installPageData{BasePage: web.NewBasePage(r, inst.deps.UserStore)})
}

func (inst *Installer) handleInstallPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	isHTMX := web.IsHTMXRequest(r)
	bf, source, err := inst.previewSource(r.Context(), r.FormValue("source"))
	if errors.Is(err, errNotBundled) {
		inst.serveInstallError(w, r, isHTMX, "Source must be a git URL (https://\u2026) or owner/repo shorthand."+inst.bundledHint(), "")
		return
	}
	if err != nil {
		log.Printf("install preview: %v", err)
		summary, detail := web.Humanize(err)
		inst.serveInstallError(w, r, isHTMX, summary, detail)
		return
	}

	inst.serveInstallPreview(w, r, isHTMX, inst.newPreview(bf.Name, bf.Image, bf.Version, source))
}

func (inst *Installer) handleInstallRun(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	isHTMX := web.IsHTMXRequest(r)
	source := r.FormValue("source")
	prefix := strings.TrimSpace(r.FormValue("subdomain"))
	if prefix == "" {
		inst.serveInstallError(w, r, isHTMX, "Subdomain prefix is required", "")
		return
	}
	if err := services.ValidateServiceName(prefix); err != nil {
		inst.serveInstallError(w, r, isHTMX, "Invalid service name: must be lowercase alphanumeric with hyphens, 1-63 characters", "")
		return
	}
	if inst.localBasefiles() != "" && !basefile.IsGitURL(source) {
		p, ok := inst.bundledPath(source)
		if !ok {
			inst.serveInstallError(w, r, isHTMX, "Source must be a git URL or a bundled app."+inst.bundledHint(), "")
			return
		}
		source = p
	}
	subdomain := prefix + "." + inst.deps.Config.Domain

	if isHTMX {
		name := r.FormValue("name")

		// Generate a random install ID.
		var buf [4]byte
		if _, err := rand.Read(buf[:]); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		id := fmt.Sprintf("%x", buf)

		cancelCtx, cancel := context.WithCancel(context.Background()) //nolint:gosec // cancel stored in installProgress; called by handler or sweep
		p := &installProgress{ID: id, Name: name, cancelFunc: cancel}
		inst.pm.Create(id, p)

		go inst.doInstall(cancelCtx, id, source, subdomain)

		sess, _ := auth.SessionFromContext(r.Context())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		web.RenderPartial(w, inst.partials, "install-progress", progressData{ID: id, Name: name, CSRFToken: sess.CSRFToken})
		return
	}

	// No-JS synchronous path.
	name := r.FormValue("name")
	deps := install.Deps{Incus: inst.deps.Incus, Caddy: inst.deps.Caddy, DB: inst.deps.DB, OIDCClients: inst.deps.OIDCClients}
	runFn := install.Run
	if inst.deps.InstallCfg.RunFunc != nil {
		runFn = inst.deps.InstallCfg.RunFunc
	}
	pt := newProgressTracker()
	err := runFn(context.WithoutCancel(r.Context()), source, subdomain, inst.deps.InstallCfg, deps, func(msg string) {
		log.Printf("install: %s", msg)
		pt.update(msg)
	})
	if err != nil {
		pt.markError(err)
		log.Printf("install error: %v", err)
		web.Render(w, inst.pages["install"], "base.html", installPageData{
			BasePage: web.NewBasePage(r, inst.deps.UserStore),
			Progress: &progressData{Name: name, Lines: pt.snapshot(), Done: true, HasError: true},
		})
		return
	}
	http.Redirect(w, r, "/services", http.StatusSeeOther)
}

// doInstall runs the install in the background, appending progress lines to the stored entry.
func (inst *Installer) doInstall(ctx context.Context, id, source, subdomain string) {
	p := inst.pm.Get(id)

	pt := newProgressTracker()

	// Copy initial lines into installProgress.
	p.mu.Lock()
	p.Lines = pt.snapshot()
	p.mu.Unlock()

	deps := install.Deps{Incus: inst.deps.Incus, Caddy: inst.deps.Caddy, DB: inst.deps.DB, OIDCClients: inst.deps.OIDCClients}
	runFn := install.Run
	if inst.deps.InstallCfg.RunFunc != nil {
		runFn = inst.deps.InstallCfg.RunFunc
	}
	err := runFn(ctx, source, subdomain, inst.deps.InstallCfg, deps, func(msg string) {
		pt.update(msg)
		p.mu.Lock()
		p.Lines = pt.snapshot()
		p.mu.Unlock()
	})

	if err != nil {
		pt.markError(err)
		log.Printf("install error [%s]: %v", id, err)
	} else {
		pt.markDone()
	}

	p.mu.Lock()
	p.Lines = pt.snapshot()
	p.Done = true
	p.CompletedAt = time.Now()
	if err != nil {
		p.Error = err.Error()
	}
	if p.cancelFunc != nil {
		p.cancelFunc()
	}
	p.mu.Unlock()
}

func (inst *Installer) handleInstallProgress(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	p := inst.pm.Get(id)

	if p == nil {
		w.WriteHeader(http.StatusNotFound)
		web.RenderPartial(w, inst.partials, "install-error", errorData{
			Error: "Install not found. It may have expired \u2014 please start over.",
		})
		return
	}

	p.mu.Lock()
	done := p.Done
	installErr := p.Error
	lines := make([]progressLine, len(p.Lines))
	copy(lines, p.Lines)
	name := p.Name
	p.mu.Unlock()

	sess, _ := auth.SessionFromContext(r.Context())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if !done {
		web.RenderPartial(w, inst.partials, "install-progress", progressData{ID: id, Name: name, Lines: lines, Done: false, CSRFToken: sess.CSRFToken})
		return
	}

	// Done -- remove entry from map.
	inst.pm.Delete(id)

	if installErr != "" {
		web.RenderPartial(w, inst.partials, "install-progress", progressData{
			ID: id, Name: name, Lines: lines, Done: true, HasError: true, CSRFToken: sess.CSRFToken,
		})
		return
	}

	w.Header().Set("HX-Redirect", "/services")
}

// serveInstallError renders a human-readable install error. summary must be a
// single line; detail may contain multi-line command output and is rendered in
// a <pre> block.
func (inst *Installer) serveInstallError(w http.ResponseWriter, r *http.Request, isHTMX bool, summary, detail string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if isHTMX {
		web.RenderPartial(w, inst.partials, "install-error", errorData{Error: summary, Detail: detail})
		return
	}
	web.Render(w, inst.pages["install"], "base.html", installPageData{BasePage: web.NewBasePage(r, inst.deps.UserStore), Error: summary, ErrorDetail: detail})
}

func (inst *Installer) serveInstallPreview(w http.ResponseWriter, r *http.Request, isHTMX bool, pd *previewData) {
	sess, _ := auth.SessionFromContext(r.Context())
	pd.CSRFToken = sess.CSRFToken
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if isHTMX {
		web.RenderPartial(w, inst.partials, "install-preview", pd)
		return
	}
	web.Render(w, inst.pages["install"], "base.html", installPageData{BasePage: web.NewBasePage(r, inst.deps.UserStore), PreviewData: pd})
}

// handleInstallCancel cancels an in-progress install and redirects to /services.
// Registered for both DELETE /install/{id} (HTMX) and POST /install/{id}/cancel (no-JS).
func (inst *Installer) handleInstallCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p := inst.pm.Get(id)

	if p == nil {
		http.NotFound(w, r)
		return
	}

	p.mu.Lock()
	if p.cancelFunc != nil {
		p.cancelFunc()
	}
	p.mu.Unlock()

	http.Redirect(w, r, "/services", http.StatusSeeOther)
}

func (inst *Installer) handleInstallCleanup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	source := r.FormValue("source")
	name := r.FormValue("name")
	isHTMX := web.IsHTMXRequest(r)
	if name == "" {
		http.Error(w, "missing name", http.StatusBadRequest)
		return
	}

	sourcesDir := inst.deps.InstallCfg.SourcesDir
	if sourcesDir == "" {
		sourcesDir = defaultSourcesDir
	}

	if err := install.CleanupStale(r.Context(), name, sourcesDir, inst.deps.Incus); err != nil {
		log.Printf("install: cleanup stale %s: %v", name, err)
		summary, detail := web.Humanize(err)
		inst.serveInstallError(w, r, isHTMX, "Cleanup failed. "+summary, detail)
		return
	}

	bf, source, err := inst.previewSource(r.Context(), source)
	if err != nil {
		log.Printf("install preview after cleanup: %v", err)
		summary, detail := web.Humanize(err)
		inst.serveInstallError(w, r, isHTMX, summary, detail)
		return
	}
	inst.serveInstallPreview(w, r, isHTMX, inst.newPreview(bf.Name, bf.Image, bf.Version, source))
}
