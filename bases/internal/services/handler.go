// Package services registers service listing, detail, lifecycle, and log
// streaming handlers.
package services

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"bases/internal/auth"
	"bases/internal/basefile"
	"bases/internal/healthcheck"
	"bases/internal/install"
	"bases/internal/lifecycle"
	"bases/internal/web"
)

//go:embed templates
var templateFS embed.FS

const defaultSourcesDir = "/var/lib/bases"

const (
	statusRunning = "running"
	statusError   = "error"
)

// serviceRow is the view model for a single service in list views.
type serviceRow struct {
	Name      string
	Subdomain string
	URL       string // link to the running service
	Address   string // URL as shown (no scheme)
	Image     string
	Status    string
	Uptime    string
	IsAdmin   bool
}

type indexData struct {
	web.BasePage
	Services []serviceRow
	Total    int
	Running  int
	IsAdmin  bool
}

type servicesData struct {
	web.BasePage
	Services []serviceRow
	Total    int
	Running  int
	IsAdmin  bool
}

type serviceDetailData struct {
	web.BasePage
	Name      string
	NameJSON  template.JS
	Subdomain string
	URL       string
	Address   string
	Image     string
	Version   string
	Status    string
	Uptime    string
	Logs      []logSource
	Env       []envVar
	Storage   []storageEntry
	IsAdmin   bool
	ActiveLog int
	Error     string // human-readable message from a failed lifecycle action
}

type serviceControlsData struct {
	Name      string
	Status    string
	CSRFToken string
	Error     string // human-readable message from a failed lifecycle action
}

type logSource struct {
	Index int
	Label string
	Path  string
}

type envVar struct {
	Key    string
	Value  string
	Secret bool
}

type storageEntry struct {
	Label    string
	HostPath string
	ContPath string
}

type handlers struct {
	deps     web.Deps
	store    *ServiceStore
	pages    map[string]*template.Template
	partials *template.Template
}

// Register wires the service routes onto deps.Mux.
func Register(deps web.Deps) {
	h := &handlers{
		deps:  deps,
		store: NewServiceStore(deps.DB),
		pages: map[string]*template.Template{
			"index":                  web.ParsePage("index", templateFS),
			"services":               web.ParsePage("services", templateFS, "status-badge"),
			"service-detail":         web.ParsePage("service-detail", templateFS, "service-controls", "status-badge"),
			"service-detail-confirm": web.ParsePage("service-detail-confirm", templateFS),
		},
		partials: web.ParsePartials(templateFS, "service-controls", "stopped"),
	}
	wrap := web.Wrap(deps.Config, deps.DB)
	wrapAdmin := web.WrapAdmin(deps.Config, deps.DB)

	deps.Mux.Handle("GET /{$}", wrap(h.handleIndex))
	deps.Mux.Handle("GET /services", wrap(h.handleServices))
	deps.Mux.Handle("POST /services/{name}/start", wrapAdmin(h.handleServiceStart))
	deps.Mux.Handle("POST /services/{name}/stop", wrapAdmin(h.handleServiceStop))
	deps.Mux.Handle("DELETE /services/{name}", wrapAdmin(h.handleServiceDestroy))
	deps.Mux.Handle("POST /services/{name}/destroy", wrapAdmin(h.handleServiceDestroy))
	deps.Mux.Handle("GET /services/{name}/destroy/confirm", wrapAdmin(h.handleServiceDestroyConfirm))
	deps.Mux.Handle("GET /services/{name}", wrapAdmin(h.handleServiceDetail))
	deps.Mux.Handle("GET /services/{name}/logs/stream", wrapAdmin(h.handleServiceLogsStream))
	deps.Mux.Handle("GET /stopped/{name}", http.HandlerFunc(h.handleStoppedPage))
}

func formatUptime(status string, startedAt *time.Time) string {
	if status == "starting" {
		return "starting\u2026"
	}
	if status != statusRunning || startedAt == nil {
		return "\u2014"
	}
	d := time.Since(*startedAt)
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	if days > 0 {
		return fmt.Sprintf("%dd %dh", days, hours)
	}
	return fmt.Sprintf("%dh", hours)
}

func (h *handlers) handleIndex(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.SessionFromContext(r.Context())
	isAdmin := auth.IsAdmin(sess)

	summaries, err := h.store.ListSummary(r.Context())
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	services := make([]serviceRow, 0, len(summaries))
	for _, s := range summaries {
		url, address := serviceLink(h.deps.InstallCfg, s.Name, s.Subdomain)
		services = append(services, serviceRow{
			Name:      s.Name,
			Subdomain: s.Subdomain,
			URL:       url,
			Address:   address,
			Image:     s.Image,
			Status:    s.Status,
			IsAdmin:   isAdmin,
		})
	}

	total := len(services)
	running := 0
	for _, svc := range services {
		if svc.Status == statusRunning {
			running++
		}
	}

	web.Render(w, h.pages["index"], "base.html", indexData{
		BasePage: web.NewBasePage(r, h.deps.UserStore),
		Services: services,
		Total:    total,
		Running:  running,
		IsAdmin:  isAdmin,
	})
}

func (h *handlers) handleServices(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.SessionFromContext(r.Context())
	isAdmin := auth.IsAdmin(sess)

	withUptime, err := h.store.ListWithUptime(r.Context())
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	services := make([]serviceRow, 0, len(withUptime))
	for _, s := range withUptime {
		url, address := serviceLink(h.deps.InstallCfg, s.Name, s.Subdomain)
		services = append(services, serviceRow{
			Name:      s.Name,
			Subdomain: s.Subdomain,
			URL:       url,
			Address:   address,
			Image:     s.Image,
			Status:    s.Status,
			Uptime:    formatUptime(s.Status, s.StartedAt),
			IsAdmin:   isAdmin,
		})
	}

	total := len(services)
	running := 0
	for _, svc := range services {
		if svc.Status == statusRunning {
			running++
		}
	}

	web.Render(w, h.pages["services"], "base.html", servicesData{
		BasePage: web.NewBasePage(r, h.deps.UserStore),
		Services: services,
		Total:    total,
		Running:  running,
		IsAdmin:  isAdmin,
	})
}

func (h *handlers) handleServiceStart(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := ValidateServiceName(name); err != nil {
		http.Error(w, "invalid service name", http.StatusBadRequest)
		return
	}
	if err := lifecycle.Start(r.Context(), name, h.deps.Lifecycle, func(msg string) {
		log.Printf("start %s: %s", name, msg)
	}); err != nil {
		log.Printf("start %s: %v", name, err)
		h.serveLifecycleError(w, r, name, err)
		return
	}
	if web.IsHTMXRequest(r) {
		h.serveServiceControls(w, r, name, "")
		return
	}
	http.Redirect(w, r, "/services/"+name, http.StatusSeeOther)
}

func (h *handlers) handleStoppedPage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := ValidateServiceName(name); err != nil {
		http.Error(w, "invalid service name", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	web.RenderPartial(w, h.partials, "stopped", struct{ ServiceName string }{name})
}

func (h *handlers) handleServiceStop(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := ValidateServiceName(name); err != nil {
		http.Error(w, "invalid service name", http.StatusBadRequest)
		return
	}
	if err := lifecycle.Stop(r.Context(), name, h.deps.Lifecycle, func(msg string) {
		log.Printf("stop %s: %s", name, msg)
	}); err != nil {
		log.Printf("stop %s: %v", name, err)
		h.serveLifecycleError(w, r, name, err)
		return
	}
	if web.IsHTMXRequest(r) {
		h.serveServiceControls(w, r, name, "")
		return
	}
	http.Redirect(w, r, "/services/"+name, http.StatusSeeOther)
}

// serveServiceControls queries the current service status and renders the
// service-controls partial for HTMX responses. errMsg, when non-empty, is
// shown as an error notice above the controls.
func (h *handlers) serveServiceControls(w http.ResponseWriter, r *http.Request, name, errMsg string) {
	status, err := h.store.GetStatus(r.Context(), name)
	if errors.Is(err, ErrServiceNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("service-controls: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	sess, _ := auth.SessionFromContext(r.Context())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	web.RenderPartial(w, h.partials, "service-controls", serviceControlsData{
		Name:      name,
		Status:    status,
		CSRFToken: sess.CSRFToken,
		Error:     errMsg,
	})
}

// serveLifecycleError renders a failed start/stop/destroy action as a
// human-readable notice. For HTMX requests the service-controls partial is
// re-rendered with the message so the swap still succeeds; for no-JS requests
// the user is redirected back to the service page with the message in the
// query string. The caller logs the full error chain.
func (h *handlers) serveLifecycleError(w http.ResponseWriter, r *http.Request, name string, err error) {
	summary, _ := web.Humanize(err)
	if web.IsHTMXRequest(r) {
		h.serveServiceControls(w, r, name, summary)
		return
	}
	http.Redirect(w, r, "/services/"+name+"?error="+url.QueryEscape(summary), http.StatusSeeOther)
}

func (h *handlers) handleServiceDestroy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := ValidateServiceName(name); err != nil {
		http.Error(w, "invalid service name", http.StatusBadRequest)
		return
	}
	if err := lifecycle.Destroy(r.Context(), name, h.deps.Lifecycle, func(msg string) {
		log.Printf("destroy %s: %s", name, msg)
	}); err != nil {
		log.Printf("destroy %s: %v", name, err)
		h.serveLifecycleError(w, r, name, err)
		return
	}
	http.Redirect(w, r, "/services", http.StatusSeeOther)
}

func (h *handlers) handleServiceDetail(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := ValidateServiceName(name); err != nil {
		http.Error(w, "invalid service name", http.StatusBadRequest)
		return
	}
	ctx := r.Context()

	nameBytes, err := json.Marshal(name)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	nameJSON := template.JS(nameBytes) //nolint:gosec // json.Marshal output is safe JS

	// 1. Query DB
	detail, err := h.store.GetDetail(ctx, name)
	if errors.Is(err, ErrServiceNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	status := detail.Status
	uptime := formatUptime(status, detail.StartedAt)

	// 2. Read Basefile (best-effort)
	sourcesDir := h.deps.InstallCfg.SourcesDir
	if sourcesDir == "" {
		sourcesDir = defaultSourcesDir
	}
	bf, _ := basefile.Parse(filepath.Join(sourcesDir, name))

	var version string
	if bf != nil {
		version = bf.Version
	}

	// 3. Build log sources
	var logs []logSource
	if bf != nil {
		for i, p := range bf.Logs {
			logs = append(logs, logSource{
				Index: i,
				Label: filepath.Base(p),
				Path:  p,
			})
		}
	}

	// 4. Build env vars
	var envVars []envVar
	rawEnv, _ := h.deps.Incus.GetContainerEnv(ctx, name)
	secretWords := []string{"secret", "password", "key"}
	keys := make([]string, 0, len(rawEnv))
	for k := range rawEnv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		isSecret := false
		lower := strings.ToLower(k)
		for _, sw := range secretWords {
			if strings.Contains(lower, sw) {
				isSecret = true
				break
			}
		}
		v := rawEnv[k]
		if isSecret {
			v = "\u2022\u2022\u2022"
		}
		envVars = append(envVars, envVar{Key: k, Value: v, Secret: isSecret})
	}

	// 5. Build storage entries
	var storage []storageEntry
	dataDir := "/var/lib/bases"
	if bf != nil {
		storage = make([]storageEntry, 0, len(bf.Setup.Data))
		for _, d := range bf.Setup.Data {
			storage = append(storage, storageEntry{
				Label:    d.Name,
				HostPath: filepath.Join(dataDir, name, d.Name),
				ContPath: d.Path,
			})
		}
	}

	// 6. Parse ?log=N
	activeLog := 0
	if logParam := r.URL.Query().Get("log"); logParam != "" {
		if n, parseErr := strconv.Atoi(logParam); parseErr == nil && n >= 0 && n < len(logs) {
			activeLog = n
		}
	}

	// 7. Static log render: last 100 lines
	var staticLines []string
	if len(logs) > 0 && status == statusRunning {
		if content, readErr := h.deps.Incus.ReadFile(name, logs[activeLog].Path); readErr == nil {
			lines := strings.Split(strings.TrimRight(string(content), "\n"), "\n")
			if len(lines) > 100 {
				lines = lines[len(lines)-100:]
			}
			staticLines = lines
		}
	}

	// 8. On-demand health re-check for display
	if (status == statusRunning || status == statusError) && bf != nil && bf.Port > 0 {
		ip, ipErr := h.deps.Incus.GetIP(ctx, name)
		switch {
		case ipErr != nil:
			status = statusError
		case !healthcheck.Probe(ctx, ip, bf.Port, bf.Health):
			status = statusError
		case status == statusError:
			status = statusRunning
		}
		uptime = formatUptime(status, detail.StartedAt)
	}

	detailURL, detailAddress := serviceLink(h.deps.InstallCfg, name, detail.Subdomain)
	sess, _ := auth.SessionFromContext(ctx)
	web.Render(w, h.pages["service-detail"], "base.html", struct {
		serviceDetailData
		StaticLines []string
	}{
		serviceDetailData: serviceDetailData{
			BasePage:  web.NewBasePage(r, h.deps.UserStore),
			Name:      name,
			NameJSON:  nameJSON,
			Subdomain: detail.Subdomain,
			URL:       detailURL,
			Address:   detailAddress,
			Image:     detail.Image,
			Version:   version,
			Status:    status,
			Uptime:    uptime,
			Logs:      logs,
			Env:       envVars,
			Storage:   storage,
			IsAdmin:   auth.IsAdmin(sess),
			ActiveLog: activeLog,
			Error:     r.URL.Query().Get("error"),
		},
		StaticLines: staticLines,
	})
}

func (h *handlers) handleServiceDestroyConfirm(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := ValidateServiceName(name); err != nil {
		http.Error(w, "invalid service name", http.StatusBadRequest)
		return
	}
	exists, err := h.store.Exists(r.Context(), name)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !exists {
		http.NotFound(w, r)
		return
	}
	web.Render(w, h.pages["service-detail-confirm"], "base.html", struct {
		web.BasePage
		Name string
	}{web.NewBasePage(r, h.deps.UserStore), name})
}

func (h *handlers) handleServiceLogsStream(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := ValidateServiceName(name); err != nil {
		http.Error(w, "invalid service name", http.StatusBadRequest)
		return
	}
	ctx := r.Context()

	// 1. Look up service
	exists, err := h.store.Exists(ctx, name)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !exists {
		http.NotFound(w, r)
		return
	}

	// 2. Read Basefile and validate log index
	sourcesDir := h.deps.InstallCfg.SourcesDir
	if sourcesDir == "" {
		sourcesDir = defaultSourcesDir
	}
	bf, bfErr := basefile.Parse(filepath.Join(sourcesDir, name))
	logIndexStr := r.URL.Query().Get("log")
	logIndex := 0
	if logIndexStr != "" {
		if n, parseErr := strconv.Atoi(logIndexStr); parseErr == nil {
			logIndex = n
		}
	}
	if bfErr != nil || bf == nil || logIndex < 0 || logIndex >= len(bf.Logs) {
		http.Error(w, "log index out of range", http.StatusBadRequest)
		return
	}
	logPath := bf.Logs[logIndex]

	// 3. Set SSE headers
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")

	sendLine := func(line string) {
		data, _ := json.Marshal(map[string]string{"line": line})
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
	}
	sendError := func(msg string) {
		errData, _ := json.Marshal(msg)
		fmt.Fprintf(w, "event: error\ndata: %s\n\n", errData)
		flusher.Flush()
	}

	// 4. Read initial content; send last 100 lines
	content, readErr := h.deps.Incus.ReadFile(name, logPath)
	if readErr != nil {
		sendError("container not running")
		return
	}
	lines := strings.Split(strings.TrimRight(string(content), "\n"), "\n")
	if len(lines) > 100 {
		lines = lines[len(lines)-100:]
	}
	for _, line := range lines {
		sendLine(line)
	}
	offset := len(content)

	// 5. Poll loop
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			newContent, pollErr := h.deps.Incus.ReadFile(name, logPath)
			if pollErr != nil {
				sendError("container not running")
				return
			}
			newSize := len(newContent)
			if newSize > offset {
				tail := newContent[offset:]
				for line := range strings.SplitSeq(strings.TrimRight(string(tail), "\n"), "\n") {
					if line != "" {
						sendLine(line)
					}
				}
				offset = newSize
			} else if newSize < offset {
				// log rotation - re-read from beginning
				for line := range strings.SplitSeq(strings.TrimRight(string(newContent), "\n"), "\n") {
					sendLine(line)
				}
				offset = newSize
			}
		}
	}
}

// serviceLink is where a service is reached (href) and how to show it (no
// scheme): its subdomain, or the path the guest runtime serves it under.
func serviceLink(cfg install.Config, name, subdomain string) (href, shown string) {
	href = cfg.URLFor(name, subdomain)
	shown = strings.TrimPrefix(strings.TrimPrefix(href, "https://"), "http://")
	return href, shown
}
