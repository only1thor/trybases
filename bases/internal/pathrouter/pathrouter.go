// Package pathrouter is an in-process, Caddy-shaped reverse proxy for running
// bases where services cannot have their own hostnames (the unkernel browser
// demo). Service "wiki" is reachable at /s/wiki/ on the bases origin (and also
// by Host, if its subdomain ever resolves to the router). Everything else goes
// to bases itself.
//
// Services that only know they live at "/" are made to work under the prefix
// by rewriting their responses: Location headers, Set-Cookie paths and domains,
// and root-relative URLs in HTML attributes and CSS url(). URLs built by
// JavaScript at runtime are not rewritten.
package pathrouter

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Prefix is the path under which services are mounted.
const Prefix = "/s/"

// Relay mode: the browser demo reaches the router through a Service Worker
// relay, and browsers neither apply Set-Cookie from responses a Service Worker
// builds nor show it the Cookie header. Requests marked with RelayHeader carry
// the page's cookie jar in RelayCookieHeader, and responses carry their
// Set-Cookie values in RelaySetCookieHeader (EncodeSetCookies) instead.
const (
	RelayHeader          = "X-Bases-Relay"
	RelayCookieHeader    = "X-Bases-Cookie"
	RelaySetCookieHeader = "X-Bases-Set-Cookie"
)

// EncodeSetCookies packs Set-Cookie values into one header value.
func EncodeSetCookies(cookies []string) string {
	b, _ := json.Marshal(cookies)
	return base64.StdEncoding.EncodeToString(b)
}

// DecodeSetCookies reverses EncodeSetCookies.
func DecodeSetCookies(v string) ([]string, error) {
	if v == "" {
		return nil, nil
	}
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return nil, fmt.Errorf("pathrouter: decoding %s: %w", RelaySetCookieHeader, err)
	}
	var out []string
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("pathrouter: decoding %s: %w", RelaySetCookieHeader, err)
	}
	return out, nil
}

// maxRewriteBody caps the size of bodies buffered for rewriting.
const maxRewriteBody = 16 << 20

// errBodyTooLarge is returned when a body to rewrite exceeds maxRewriteBody.
var errBodyTooLarge = errors.New("response body too large to rewrite")

// ServiceURL returns the public URL of service name under publicURL.
func ServiceURL(publicURL, name string) string {
	return strings.TrimRight(publicURL, "/") + Prefix + name
}

type route struct {
	Subdomain   string `json:"subdomain,omitempty"`
	Target      string `json:"target,omitempty"`       // host:port
	StoppedPort string `json:"stopped_port,omitempty"` // non-empty: serve bases' /stopped/<name>
}

type state struct {
	MgmtDomain string            `json:"mgmt_domain,omitempty"`
	MgmtPort   string            `json:"mgmt_port,omitempty"`
	Routes     map[string]*route `json:"routes"`
}

// Router implements the install/lifecycle/healthcheck CaddyClient interfaces
// and http.Handler.
type Router struct {
	path string // where routes persist; empty disables persistence
	// ReloadEvery throttles checks for route changes written by other
	// processes (the CLI). Zero checks on every request.
	ReloadEvery time.Duration

	lastCheck time.Time
	modTime   time.Time

	mu sync.RWMutex
	st state
}

// New returns a Router persisting its routes at path, loading any saved ones.
func New(path string) *Router {
	r := &Router{path: path, ReloadEvery: time.Second, st: state{Routes: map[string]*route{}}}
	r.mu.Lock()
	r.loadLocked()
	r.mu.Unlock()
	return r
}

// loadLocked (re)reads the route file; r.mu must be held.
func (r *Router) loadLocked() {
	if r.path == "" {
		return
	}
	fi, err := os.Stat(r.path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("pathrouter: %v", err)
		}
		return
	}
	b, err := os.ReadFile(r.path)
	if err != nil {
		log.Printf("pathrouter: reading %s: %v", r.path, err)
		return
	}
	var st state
	if err := json.Unmarshal(b, &st); err != nil {
		log.Printf("pathrouter: parsing %s: %v", r.path, err)
		return
	}
	if st.Routes == nil {
		st.Routes = map[string]*route{}
	}
	r.st, r.modTime = st, fi.ModTime()
}

// maybeReload picks up route changes written by another process.
func (r *Router) maybeReload() {
	if r.path == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(r.lastCheck) < r.ReloadEvery {
		return
	}
	r.lastCheck = time.Now()
	if fi, err := os.Stat(r.path); err == nil && !fi.ModTime().Equal(r.modTime) {
		r.loadLocked()
	}
}

// saveLocked writes the routes; r.mu must be held.
func (r *Router) saveLocked() error {
	if r.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(r.st, "", "  ")
	if err != nil {
		return fmt.Errorf("pathrouter: encoding routes: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return fmt.Errorf("pathrouter: %w", err)
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("pathrouter: writing routes: %w", err)
	}
	if err := os.Rename(tmp, r.path); err != nil {
		return fmt.Errorf("pathrouter: writing routes: %w", err)
	}
	if fi, err := os.Stat(r.path); err == nil {
		r.modTime = fi.ModTime()
	}
	return nil
}

// AddRoute routes service name (and host subdomain) to target ("host:port").
func (r *Router) AddRoute(_ context.Context, name, subdomain, target string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.Routes[name] = &route{Subdomain: subdomain, Target: target}
	return r.saveLocked()
}

// AddStoppedRoute serves bases' /stopped/<name> page for the service.
func (r *Router) AddStoppedRoute(_ context.Context, subdomain, name, hostPort string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.Routes[name] = &route{Subdomain: subdomain, StoppedPort: hostPort}
	return r.saveLocked()
}

// RemoveRoute removes the service's route; removing a missing route is a no-op.
func (r *Router) RemoveRoute(_ context.Context, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.st.Routes, name)
	return r.saveLocked()
}

// RegisterMgmtRoute sends everything not routed to a service to bases on
// localhost:listenPort.
func (r *Router) RegisterMgmtRoute(_ context.Context, domain, listenPort string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.MgmtDomain, r.st.MgmtPort = domain, listenPort
	return r.saveLocked()
}

func hostOnly(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return h
}

// ServeHTTP dispatches by Host, then by /s/<name>/ prefix, then to bases.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.maybeReload()
	r.mu.RLock()
	host := hostOnly(req.Host)
	var (
		name string
		rt   *route
	)
	for n, x := range r.st.Routes {
		if x.Subdomain != "" && strings.EqualFold(x.Subdomain, host) {
			name, rt = n, x
			break
		}
	}
	prefix := ""
	if rt == nil && strings.HasPrefix(req.URL.Path, Prefix) {
		rest := strings.TrimPrefix(req.URL.Path, Prefix)
		n, _, hasSlash := strings.Cut(rest, "/")
		x, ok := r.st.Routes[n]
		if !ok {
			r.mu.RUnlock()
			http.Error(w, "no such service: "+n, http.StatusNotFound)
			return
		}
		if !hasSlash {
			r.mu.RUnlock()
			loc := Prefix + n + "/"
			if req.URL.RawQuery != "" {
				loc += "?" + req.URL.RawQuery
			}
			http.Redirect(w, req, loc, http.StatusMovedPermanently)
			return
		}
		name, rt, prefix = n, x, Prefix+n
	}
	relay := req.Header.Get(RelayHeader) == "1"
	mgmtPort := r.st.MgmtPort
	var cp route
	if rt != nil {
		cp = *rt
	}
	r.mu.RUnlock()

	switch {
	case rt == nil && mgmtPort == "":
		http.Error(w, "bases is not up yet", http.StatusBadGateway)
	case rt == nil:
		r.proxy(relay, "localhost:"+mgmtPort, "", "", "", "").ServeHTTP(w, req)
	case cp.StoppedPort != "":
		r.proxy(relay, "localhost:"+cp.StoppedPort, "", "/stopped/"+name, "", "").ServeHTTP(w, req)
	default:
		r.proxy(relay, cp.Target, prefix, "", cp.Subdomain, name).ServeHTTP(w, req)
	}
}

// proxy builds a reverse proxy to target. With a non-empty prefix the prefix
// is stripped from requests and responses are rewritten to live under it.
// fixedPath, if set, replaces the request path.
func (r *Router) proxy(relay bool, target, prefix, fixedPath, subdomain, name string) *httputil.ReverseProxy {
	p := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(&url.URL{Scheme: "http", Host: target})
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			pr.Out.Header.Del(RelayHeader)
			pr.Out.Header.Del(RelayCookieHeader)
			if relay {
				pr.Out.Header.Del("Cookie")
				if c := pr.In.Header.Get(RelayCookieHeader); c != "" {
					pr.Out.Header.Set("Cookie", c)
				}
			}
			if proto := pr.In.Header.Get("X-Forwarded-Proto"); proto != "" {
				pr.Out.Header.Set("X-Forwarded-Proto", proto)
			}
			switch {
			case fixedPath != "":
				pr.Out.URL.Path, pr.Out.URL.RawPath = fixedPath, ""
			case prefix != "":
				pr.Out.URL.Path = "/" + strings.TrimPrefix(strings.TrimPrefix(pr.In.URL.Path, prefix), "/")
				pr.Out.URL.RawPath = ""
				pr.Out.Header.Set("X-Forwarded-Prefix", prefix)
				// Bodies are rewritten, so ask for them uncompressed.
				pr.Out.Header.Del("Accept-Encoding")
			}
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			log.Printf("pathrouter: %s %s -> %s: %v", req.Method, req.URL.Path, target, err)
			http.Error(w, "service unavailable", http.StatusBadGateway)
		},
	}
	var rw *rewriter
	if prefix != "" {
		rw = &rewriter{prefix: prefix, hosts: []string{target, subdomain}}
	}
	if rw != nil || relay {
		p.ModifyResponse = func(resp *http.Response) error {
			if rw != nil {
				if err := rw.response(resp); err != nil {
					return err
				}
			}
			if relay {
				if cs := resp.Header.Values("Set-Cookie"); len(cs) > 0 {
					resp.Header.Del("Set-Cookie")
					resp.Header.Set(RelaySetCookieHeader, EncodeSetCookies(cs))
				}
			}
			return nil
		}
	}
	return p
}

type rewriter struct {
	prefix string
	hosts  []string // hosts whose absolute URLs map back under prefix
}

var (
	attrRE = regexp.MustCompile(`(?i)(\s(?:href|src|action|formaction|poster)\s*=\s*["'])(/[^"']*)`)
	cssRE  = regexp.MustCompile(`(?i)(url\(\s*["']?)(/[^)"']*)`)
)

// path prefixes a root-relative path, leaving protocol-relative and
// already-prefixed paths alone.
func (rw *rewriter) path(p string) string {
	if strings.HasPrefix(p, "//") || p == rw.prefix || strings.HasPrefix(p, rw.prefix+"/") {
		return p
	}
	return rw.prefix + p
}

func (rw *rewriter) location(loc string) string {
	if strings.HasPrefix(loc, "/") {
		return rw.path(loc)
	}
	u, err := url.Parse(loc)
	if err != nil || u.Host == "" {
		return loc
	}
	for _, h := range rw.hosts {
		if h != "" && (strings.EqualFold(u.Host, h) || strings.EqualFold(hostOnly(u.Host), h)) {
			p := u.EscapedPath()
			if p == "" {
				p = "/"
			}
			if u.RawQuery != "" {
				p += "?" + u.RawQuery
			}
			if u.Fragment != "" {
				p += "#" + u.EscapedFragment()
			}
			return rw.path(p)
		}
	}
	return loc
}

func (rw *rewriter) cookie(raw string) string {
	c, err := http.ParseSetCookie(raw)
	if err != nil {
		return raw
	}
	c.Domain = ""
	if c.Path == "" || c.Path == "/" {
		c.Path = rw.prefix
	} else {
		c.Path = rw.path(c.Path)
	}
	if s := c.String(); s != "" {
		return s
	}
	return raw
}

func (rw *rewriter) response(resp *http.Response) error {
	h := resp.Header
	if loc := h.Get("Location"); loc != "" {
		h.Set("Location", rw.location(loc))
	}
	if cs := h.Values("Set-Cookie"); len(cs) > 0 {
		h.Del("Set-Cookie")
		for _, c := range cs {
			h.Add("Set-Cookie", rw.cookie(c))
		}
	}
	mt, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	if (mt != "text/html" && mt != "text/css") || h.Get("Content-Encoding") != "" {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxRewriteBody+1))
	_ = resp.Body.Close()
	if err != nil {
		return fmt.Errorf("pathrouter: reading body: %w", err)
	}
	if len(b) > maxRewriteBody {
		return errBodyTooLarge
	}
	repl := func(re *regexp.Regexp, in []byte) []byte {
		return re.ReplaceAllFunc(in, func(m []byte) []byte {
			sub := re.FindSubmatch(m)
			return append(append([]byte{}, sub[1]...), rw.path(string(sub[2]))...)
		})
	}
	if mt == "text/html" {
		b = repl(attrRE, b)
	}
	b = repl(cssRE, b)
	resp.Body = io.NopCloser(bytes.NewReader(b))
	resp.ContentLength = int64(len(b))
	h.Set("Content-Length", strconv.Itoa(len(b)))
	return nil
}
