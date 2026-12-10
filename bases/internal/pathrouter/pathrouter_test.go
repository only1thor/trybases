package pathrouter

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func backend(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	u, _ := url.Parse(s.URL)
	return u.Host
}

func get(t *testing.T, h http.Handler, target string, hdr map[string]string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Result()
}

func body(t *testing.T, r *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newRouter(t *testing.T) *Router {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "routes.json"))
}

func TestMgmtRouteIsDefault(t *testing.T) {
	t.Parallel()
	mgmt := backend(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "bases %s", r.URL.Path)
	})
	r := newRouter(t)
	_, port, _ := strings.Cut(mgmt, ":")
	if err := r.RegisterMgmtRoute(context.Background(), "try.bas.es", port); err != nil {
		t.Fatal(err)
	}
	resp := get(t, r, "http://try.bas.es/services", nil)
	if got := body(t, resp); got != "bases /services" {
		t.Fatalf("body = %q", got)
	}
}

func TestNoMgmtRouteIs502(t *testing.T) {
	t.Parallel()
	r := newRouter(t)
	if resp := get(t, r, "http://x/", nil); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestPathRouteStripsPrefixAndSetsHeaders(t *testing.T) {
	t.Parallel()
	svc := backend(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "path=%s prefix=%s q=%s", r.URL.Path, r.Header.Get("X-Forwarded-Prefix"), r.URL.RawQuery)
	})
	r := newRouter(t)
	if err := r.AddRoute(context.Background(), "wiki", "wiki.try.bas.es", svc); err != nil {
		t.Fatal(err)
	}
	got := body(t, get(t, r, "http://try.bas.es/s/wiki/docs/a?x=1", nil))
	if got != "path=/docs/a prefix=/s/wiki q=x=1" {
		t.Fatalf("body = %q", got)
	}
	resp := get(t, r, "http://try.bas.es/s/wiki", nil)
	if resp.StatusCode != http.StatusMovedPermanently || resp.Header.Get("Location") != "/s/wiki/" {
		t.Fatalf("bare prefix: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestHostRouteDoesNotRewrite(t *testing.T) {
	t.Parallel()
	svc := backend(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprintf(w, `<a href="/x">%s</a>`, r.URL.Path)
	})
	r := newRouter(t)
	_ = r.AddRoute(context.Background(), "wiki", "wiki.try.bas.es", svc)
	got := body(t, get(t, r, "http://wiki.try.bas.es/page", nil))
	if got != `<a href="/x">/page</a>` {
		t.Fatalf("body = %q", got)
	}
}

func TestUnknownServiceIs404(t *testing.T) {
	t.Parallel()
	r := newRouter(t)
	if resp := get(t, r, "http://x/s/nope/", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestRewritesLocationAndCookies(t *testing.T) {
	t.Parallel()
	var svc string
	svc = backend(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/abs":
			http.Redirect(w, r, "http://"+svc+"/login?next=/", http.StatusFound)
		case "/sub":
			http.Redirect(w, r, "https://wiki.try.bas.es/home", http.StatusFound)
		case "/ext":
			http.Redirect(w, r, "https://example.com/x", http.StatusFound)
		default:
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "1", Path: "/", Domain: "wiki.try.bas.es"})
			http.SetCookie(w, &http.Cookie{Name: "pref", Value: "2"})
			http.Redirect(w, r, "/login", http.StatusFound)
		}
	})
	r := newRouter(t)
	_ = r.AddRoute(context.Background(), "wiki", "wiki.try.bas.es", svc)
	cases := map[string]string{
		"/s/wiki/":    "/s/wiki/login",
		"/s/wiki/abs": "/s/wiki/login?next=/",
		"/s/wiki/sub": "/s/wiki/home",
		"/s/wiki/ext": "https://example.com/x",
	}
	for path, want := range cases {
		resp := get(t, r, "http://try.bas.es"+path, nil)
		if got := resp.Header.Get("Location"); got != want {
			t.Errorf("%s: Location = %q; want %q", path, got, want)
		}
	}
	resp := get(t, r, "http://try.bas.es/s/wiki/", nil)
	cookies := resp.Header.Values("Set-Cookie")
	if len(cookies) != 2 {
		t.Fatalf("cookies = %v", cookies)
	}
	for _, c := range cookies {
		if strings.Contains(strings.ToLower(c), "domain=") {
			t.Errorf("cookie kept Domain: %q", c)
		}
		if !strings.Contains(c, "Path=/s/wiki") {
			t.Errorf("cookie path not prefixed: %q", c)
		}
	}
}

func TestRewritesHTML(t *testing.T) {
	t.Parallel()
	svc := backend(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<html><head><link href="/static/a.css" rel="stylesheet">`+
			`<style>@font-face{src:url('/static/f.woff2')} .x{background:url(/img/b.png)}</style></head>`+
			`<body><a href="/docs">d</a> <a href='/q'>q</a> <a href="//cdn.example/x">c</a> `+
			`<a href="rel">r</a> <a href="https://e.com/">e</a> <img src="/i.png">`+
			`<form action="/save" method="post"></form><a href="/s/wiki/already">a</a></body></html>`)
	})
	r := newRouter(t)
	_ = r.AddRoute(context.Background(), "wiki", "wiki.try.bas.es", svc)
	resp := get(t, r, "http://try.bas.es/s/wiki/", map[string]string{"Accept-Encoding": "gzip"})
	got := body(t, resp)
	for _, want := range []string{
		`href="/s/wiki/static/a.css"`,
		`url('/s/wiki/static/f.woff2')`,
		`url(/s/wiki/img/b.png)`,
		`href="/s/wiki/docs"`,
		`href='/s/wiki/q'`,
		`href="//cdn.example/x"`,
		`href="rel"`,
		`href="https://e.com/"`,
		`src="/s/wiki/i.png"`,
		`action="/s/wiki/save"`,
		`href="/s/wiki/already"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	if cl := resp.Header.Get("Content-Length"); cl != "" && cl != fmt.Sprint(len(got)) {
		t.Errorf("Content-Length %s != %d", cl, len(got))
	}
}

func TestRewritesCSS(t *testing.T) {
	t.Parallel()
	svc := backend(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		_, _ = io.WriteString(w, `@font-face{src:url("/static/f.woff2")}`)
	})
	r := newRouter(t)
	_ = r.AddRoute(context.Background(), "wiki", "", svc)
	if got := body(t, get(t, r, "http://x/s/wiki/a.css", nil)); got != `@font-face{src:url("/s/wiki/static/f.woff2")}` {
		t.Fatalf("css = %q", got)
	}
}

func TestStoppedRoute(t *testing.T) {
	t.Parallel()
	mgmt := backend(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = fmt.Fprintf(w, "stopped page %s", r.URL.Path)
	})
	_, port, _ := strings.Cut(mgmt, ":")
	r := newRouter(t)
	ctx := context.Background()
	_ = r.RegisterMgmtRoute(ctx, "try.bas.es", port)
	_ = r.AddRoute(ctx, "wiki", "wiki.try.bas.es", "127.0.0.1:1")
	if err := r.AddStoppedRoute(ctx, "wiki.try.bas.es", "wiki", port); err != nil {
		t.Fatal(err)
	}
	resp := get(t, r, "http://try.bas.es/s/wiki/anything", nil)
	if got := body(t, resp); resp.StatusCode != http.StatusServiceUnavailable || got != "stopped page /stopped/wiki" {
		t.Fatalf("%d %q", resp.StatusCode, got)
	}
}

func TestRemoveRouteAndPersistence(t *testing.T) {
	t.Parallel()
	svc := backend(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	path := filepath.Join(t.TempDir(), "routes.json")
	ctx := context.Background()
	r := New(path)
	_ = r.AddRoute(ctx, "wiki", "wiki.try.bas.es", svc)
	_ = r.AddRoute(ctx, "files", "files.try.bas.es", svc)
	if err := r.RemoveRoute(ctx, "files"); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveRoute(ctx, "missing"); err != nil {
		t.Fatalf("removing missing route: %v", err)
	}
	r2 := New(path)
	if got := body(t, get(t, r2, "http://x/s/wiki/", nil)); got != "ok" {
		t.Fatalf("persisted route body = %q", got)
	}
	if resp := get(t, r2, "http://x/s/files/", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("removed route status = %d", resp.StatusCode)
	}
}

func TestServiceURL(t *testing.T) {
	t.Parallel()
	if got := ServiceURL("https://try.bas.es/", "wiki"); got != "https://try.bas.es/s/wiki" {
		t.Fatalf("ServiceURL = %q", got)
	}
}

func TestReloadsRoutesWrittenByAnotherProcess(t *testing.T) {
	t.Parallel()
	svc := backend(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	path := filepath.Join(t.TempDir(), "routes.json")
	server := New(path)
	server.ReloadEvery = 0
	if resp := get(t, server, "http://x/s/wiki/", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("before: status %d", resp.StatusCode)
	}
	cli := New(path) // e.g. `bases install` in another process
	if err := cli.AddRoute(context.Background(), "wiki", "", svc); err != nil {
		t.Fatal(err)
	}
	if got := body(t, get(t, server, "http://x/s/wiki/", nil)); got != "ok" {
		t.Fatalf("after: body %q", got)
	}
}

// In relay mode (requests from the browser page's Service Worker relay, which
// cannot set or read cookies), cookies travel in X-Bases-* headers.
func TestRelayModeCookieBridge(t *testing.T) {
	t.Parallel()
	mgmt := backend(t, func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc", Path: "/", HttpOnly: true, Expires: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)})
		http.SetCookie(w, &http.Cookie{Name: "theme", Value: "dark"})
		_, _ = fmt.Fprintf(w, "cookie=%s", r.Header.Get("Cookie"))
	})
	svc := backend(t, func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "1", Path: "/"})
		_, _ = fmt.Fprintf(w, "cookie=%s", r.Header.Get("Cookie"))
	})
	_, port, _ := strings.Cut(mgmt, ":")
	r := newRouter(t)
	ctx := context.Background()
	_ = r.RegisterMgmtRoute(ctx, "try.bas.es", port)
	_ = r.AddRoute(ctx, "wiki", "", svc)

	relay := map[string]string{RelayHeader: "1", RelayCookieHeader: "a=1; b=2"}
	resp := get(t, r, "http://x/", relay)
	if got := body(t, resp); got != "cookie=a=1; b=2" {
		t.Fatalf("mgmt saw %q", got)
	}
	if len(resp.Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("Set-Cookie leaked in relay mode: %v", resp.Header.Values("Set-Cookie"))
	}
	cookies, err := DecodeSetCookies(resp.Header.Get(RelaySetCookieHeader))
	if err != nil || len(cookies) != 2 || !strings.Contains(cookies[0], "Expires=Wed, 02 Jan 2030") || !strings.Contains(cookies[0], "HttpOnly") {
		t.Fatalf("relayed cookies = %q, %v", cookies, err)
	}

	resp = get(t, r, "http://x/s/wiki/", relay)
	if got := body(t, resp); got != "cookie=a=1; b=2" {
		t.Fatalf("service saw %q", got)
	}
	cookies, _ = DecodeSetCookies(resp.Header.Get(RelaySetCookieHeader))
	if len(cookies) != 1 || !strings.Contains(cookies[0], "Path=/s/wiki") {
		t.Fatalf("service cookie not rewritten before relay encoding: %q", cookies)
	}

	// Without the relay header, cookies pass as usual and X-Bases-Cookie is ignored.
	resp = get(t, r, "http://x/", map[string]string{RelayCookieHeader: "evil=1"})
	if got := body(t, resp); got != "cookie=" {
		t.Fatalf("non-relay request honoured %s: %q", RelayCookieHeader, got)
	}
	if len(resp.Header.Values("Set-Cookie")) != 2 {
		t.Fatalf("plain Set-Cookie missing: %v", resp.Header)
	}
}
