package installer

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"bases/internal/web"
)

// CSS class names for progress log lines.
const (
	classActive  = "log-line--active"
	classDone    = "log-line--done"
	classError   = "log-line--error"
	classPending = "log-line--pending"
)

// progressLine is a single line in the streaming install log.
type progressLine struct {
	Class       string // CSS modifier: "log-line--active"
	Prefix      string // Visual prefix: ">"
	Text        string
	Error       string // short error summary (empty if no error)
	ErrorDetail string // full stdout/stderr (empty if no detail)
}

// preflightStepText labels failures that happen before any install step has
// started (subdomain check, clone, issuer guard).
const preflightStepText = "Pre-flight checks"

// progressTracker encapsulates step-matching and state for install progress.
// Used by both the HTMX async path (doInstall) and the no-JS sync path.
type progressTracker struct {
	mu          sync.Mutex
	lines       []progressLine
	currentStep int
	started     bool // true once any known step message has arrived
}

func newProgressTracker() *progressTracker {
	lines := make([]progressLine, 0, len(installStepKeys))
	for _, step := range installStepKeys {
		lines = append(lines, progressLine{Class: classPending, Prefix: "\u00b7", Text: step.text})
	}
	return &progressTracker{lines: lines}
}

func (pt *progressTracker) update(msg string) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	stepIdx := -1
	for i, step := range installStepKeys {
		if strings.HasPrefix(msg, step.key) {
			stepIdx = i
			break
		}
	}
	if stepIdx < 0 {
		return
	}
	if pt.currentStep < len(pt.lines) && pt.lines[pt.currentStep].Class == classActive {
		pt.lines[pt.currentStep] = progressLine{Class: classDone, Prefix: "\u2713", Text: pt.lines[pt.currentStep].Text}
	}
	pt.currentStep = stepIdx
	pt.started = true
	pt.lines[stepIdx] = progressLine{Class: classActive, Prefix: "\u203a", Text: pt.lines[stepIdx].Text}
}

func (pt *progressTracker) markError(err error) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	summary, detail := web.Humanize(err)
	if !pt.started {
		// The failure happened before any install step ran (subdomain in use,
		// clone failure, missing issuer). Show it on its own pre-flight line
		// instead of blaming the first step.
		pt.lines = append([]progressLine{{
			Class:       classError,
			Prefix:      "\u2717",
			Text:        preflightStepText,
			Error:       summary,
			ErrorDetail: detail,
		}}, pt.lines...)
		return
	}
	step := pt.currentStep
	pt.lines[step] = progressLine{
		Class:       classError,
		Prefix:      "\u2717",
		Text:        pt.lines[step].Text,
		Error:       summary,
		ErrorDetail: detail,
	}
}

func (pt *progressTracker) markDone() {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if pt.currentStep < len(pt.lines) && pt.lines[pt.currentStep].Class == classActive {
		pt.lines[pt.currentStep] = progressLine{Class: classDone, Prefix: "\u2713", Text: pt.lines[pt.currentStep].Text}
	}
}

func (pt *progressTracker) snapshot() []progressLine {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	out := make([]progressLine, len(pt.lines))
	copy(out, pt.lines)
	return out
}

// installStepKeys maps unique leading substrings of install.Run progress messages
// to display text shown in the UI. Order must match install.Run's call sequence.
var installStepKeys = []struct{ key, text string }{
	{"Creating container", "Create container"},
	{"Setting environment variables", "Set environment variables"},
	{"Creating data directories", "Create data directories"},
	{"Mounting data directories", "Mount data directories"},
	{"Injecting BASE_URL", "Inject BASE_URL"},
	{"Registering OIDC client", "Register OIDC client"},
	{"Injecting OIDC credentials", "Inject OIDC credentials"},
	{"Starting container", "Start container"},
	{"Waiting for container IP", "Wait for container IP"},
	{"Running install task", "Run install task"},
	{"Adding Caddy route", "Add Caddy route"},
	{"Starting service", "Start service"},
	{"Done", "Done"},
}

// installProgress tracks an async install's state.
type installProgress struct {
	ID          string
	Name        string
	Lines       []progressLine
	Done        bool
	Error       string
	CompletedAt time.Time
	cancelFunc  context.CancelFunc
	mu          sync.Mutex
}

// progressData is the template data for install-progress.html.
type progressData struct {
	ID        string
	Name      string
	Lines     []progressLine
	Done      bool
	HasError  bool
	CSRFToken string
}

// ProgressManager manages in-progress and recently completed install entries.
type ProgressManager struct {
	progresses map[string]*installProgress
	mu         sync.RWMutex
	sweepDone  chan struct{}
}

// NewProgressManager creates a ProgressManager and starts the background sweep goroutine.
func NewProgressManager() *ProgressManager {
	pm := &ProgressManager{
		progresses: make(map[string]*installProgress),
		sweepDone:  make(chan struct{}),
	}
	go pm.sweepProgresses()
	return pm
}

// Close stops the background sweep goroutine.
func (pm *ProgressManager) Close() {
	close(pm.sweepDone)
}

// Get returns the installProgress for the given ID, or nil.
func (pm *ProgressManager) Get(id string) *installProgress {
	pm.mu.RLock()
	p := pm.progresses[id]
	pm.mu.RUnlock()
	return p
}

// Create stores a new installProgress under the given ID.
func (pm *ProgressManager) Create(id string, p *installProgress) {
	pm.mu.Lock()
	pm.progresses[id] = p
	pm.mu.Unlock()
}

// Delete removes the installProgress for the given ID.
func (pm *ProgressManager) Delete(id string) {
	pm.mu.Lock()
	delete(pm.progresses, id)
	pm.mu.Unlock()
}

// InjectProgress inserts a fake in-progress install entry for testing.
// cancel is called when the cancel endpoint is hit.
func (pm *ProgressManager) InjectProgress(id string, cancel context.CancelFunc) {
	pm.mu.Lock()
	pm.progresses[id] = &installProgress{ID: id, Name: "test", cancelFunc: cancel}
	pm.mu.Unlock()
}

// sweepProgresses periodically removes completed install progress entries older than 10 minutes.
func (pm *ProgressManager) sweepProgresses() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			pm.mu.Lock()
			for id, p := range pm.progresses {
				p.mu.Lock()
				expired := p.Done && time.Since(p.CompletedAt) > 10*time.Minute
				p.mu.Unlock()
				if expired {
					if p.cancelFunc != nil {
						p.cancelFunc()
					}
					delete(pm.progresses, id)
					log.Printf("installer: swept expired progress %s", id)
				}
			}
			pm.mu.Unlock()
		case <-pm.sweepDone:
			return
		}
	}
}
