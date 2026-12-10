package caddy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const serverPath = "/config/apps/http/servers/bases"
const routesPath = "/config/apps/http/servers/bases/routes"
const markiRoute = `[{"@id":"bases-route-marki","match":[{"host":["marki.bases.fismen.no"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"10.0.0.5:3000"}]}]}]`

func newTestClient(srv *httptest.Server) *Client {
	return &Client{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	}
}

// TestAddRoute_HappyPath: server exists, no existing route → GET routes returns
// empty → POST. Verify POST body has correct @id, host, and dial.
func TestAddRoute_HappyPath(t *testing.T) {
	t.Parallel()
	var gotBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Path {
			case serverPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			case routesPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`[]`))
			default:
				t.Errorf("unexpected GET: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			if r.URL.Path == routesPath {
				gotBody, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected POST: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.AddRoute(t.Context(), "marki", "marki.bases.fismen.no", "10.0.0.5:3000"); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}

	var route map[string]any
	if err := json.Unmarshal(gotBody, &route); err != nil {
		t.Fatalf("body not valid JSON: %v", err)
	}
	if route["@id"] != "bases-route-marki" {
		t.Errorf("@id: got %v", route["@id"])
	}
	matches, ok := route["match"].([]any)
	if !ok {
		t.Fatal("match is not []any")
	}
	host, ok := matches[0].(map[string]any)["host"].([]any)
	if !ok {
		t.Fatal("host is not []any")
	}
	if host[0] != "marki.bases.fismen.no" {
		t.Errorf("host: got %v", host[0])
	}
	handles, ok := route["handle"].([]any)
	if !ok {
		t.Fatal("handle is not []any")
	}
	handle0, ok := handles[0].(map[string]any)
	if !ok {
		t.Fatal("handles[0] is not map[string]any")
	}
	upstreams, ok := handle0["upstreams"].([]any)
	if !ok {
		t.Fatal("upstreams is not []any")
	}
	upstream0, ok := upstreams[0].(map[string]any)
	if !ok {
		t.Fatal("upstreams[0] is not map[string]any")
	}
	dial := upstream0["dial"]
	if dial != "10.0.0.5:3000" {
		t.Errorf("dial: got %v", dial)
	}
}

// TestAddRoute_ReplacesExistingRoute: server exists, route already in array at
// index 0 → DELETE routes/0 then POST fresh. Verifies the index-scan upsert.
func TestAddRoute_ReplacesExistingRoute(t *testing.T) {
	t.Parallel()
	var calls []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Path {
			case serverPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			case routesPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(markiRoute))
			default:
				t.Errorf("unexpected GET: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodDelete:
			if r.URL.Path == routesPath+"/0" {
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected DELETE: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			if r.URL.Path == routesPath {
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected POST: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.AddRoute(t.Context(), "marki", "marki.bases.fismen.no", "10.0.0.5:3001"); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}

	want := []string{
		"GET " + serverPath,
		"GET " + routesPath,
		"DELETE " + routesPath + "/0",
		"POST " + routesPath,
	}
	if len(calls) != len(want) {
		t.Fatalf("calls: got %v, want %v", calls, want)
	}
	for i, c := range calls {
		if c != want[i] {
			t.Errorf("call[%d]: got %q, want %q", i, c, want[i])
		}
	}
}

// TestAddRoute_BootstrapsServer: server absent (GET returns null), bootstrap,
// no existing route → GET routes returns empty → POST route.
func TestAddRoute_BootstrapsServer(t *testing.T) {
	t.Parallel()
	var calls []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Path {
			case serverPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("null"))
			case routesPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`[]`))
			default:
				t.Errorf("unexpected GET: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPut:
			if r.URL.Path == serverPath {
				body, _ := io.ReadAll(r.Body)
				var cfg map[string]any
				if err := json.Unmarshal(body, &cfg); err != nil {
					t.Errorf("bootstrap body not valid JSON: %v", err)
				}
				if _, ok := cfg["listen"]; !ok {
					t.Error("bootstrap body missing 'listen'")
				}
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected PUT: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			if r.URL.Path == routesPath {
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected POST: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.AddRoute(t.Context(), "marki", "marki.bases.fismen.no", "10.0.0.5:3000"); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}

	want := []string{
		"GET " + serverPath,
		"PUT " + serverPath,
		"GET " + routesPath,
		"POST " + routesPath,
	}
	if len(calls) != len(want) {
		t.Fatalf("calls: got %v, want %v", calls, want)
	}
	for i, c := range calls {
		if c != want[i] {
			t.Errorf("call[%d]: got %q, want %q", i, c, want[i])
		}
	}
}

// TestAddRoute_Idempotent: calling AddRoute twice succeeds both times. The
// second call finds the existing route at index 0, deletes it, then POSTs fresh.
func TestAddRoute_Idempotent(t *testing.T) {
	t.Parallel()
	callCount := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Path {
			case serverPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			case routesPath:
				callCount++
				if callCount == 1 {
					// First AddRoute: no existing route.
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`[]`))
				} else {
					// Second AddRoute: route now exists.
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(markiRoute))
				}
			}
		case http.MethodDelete:
			w.WriteHeader(http.StatusOK)
		case http.MethodPost:
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.AddRoute(t.Context(), "marki", "marki.bases.fismen.no", "10.0.0.5:3000"); err != nil {
		t.Fatalf("first AddRoute: %v", err)
	}
	if err := c.AddRoute(t.Context(), "marki", "marki.bases.fismen.no", "10.0.0.5:3000"); err != nil {
		t.Fatalf("second AddRoute: %v", err)
	}
}

// TestRemoveRoute_HappyPath: DELETE returns 200.
func TestRemoveRoute_HappyPath(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/id/bases-route-marki" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.RemoveRoute(t.Context(), "marki"); err != nil {
		t.Fatalf("RemoveRoute: %v", err)
	}
}

// TestRemoveRoute_NotFound: DELETE returns 404 — treated as success.
func TestRemoveRoute_NotFound(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.RemoveRoute(t.Context(), "marki"); err != nil {
		t.Fatalf("RemoveRoute on 404 should return nil, got: %v", err)
	}
}

// TestCaddyUnreachable: both methods return error when admin API is down.
func TestCaddyUnreachable(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Close() // close immediately

	c := newTestClient(srv)
	if err := c.AddRoute(t.Context(), "marki", "marki.bases.fismen.no", "10.0.0.5:3000"); err == nil {
		t.Error("AddRoute: expected error when Caddy unreachable, got nil")
	}
	if err := c.RemoveRoute(t.Context(), "marki"); err == nil {
		t.Error("RemoveRoute: expected error when Caddy unreachable, got nil")
	}
}

// TestCaddyAPIError: 500 response from Caddy returns a non-nil error.
func TestCaddyAPIError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"internal error"}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	err := c.AddRoute(t.Context(), "marki", "marki.bases.fismen.no", "10.0.0.5:3000")
	if err == nil {
		t.Fatal("expected error on 500 response, got nil")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error should mention status code: %v", err)
	}
}

// TestAddStoppedRoute_CallsMadeCorrectly: no existing route → POST, verify route JSON structure.
func TestAddStoppedRoute_CallsMadeCorrectly(t *testing.T) {
	t.Parallel()
	var gotBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Path {
			case serverPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			case routesPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`[]`))
			default:
				t.Errorf("unexpected GET: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			if r.URL.Path == routesPath {
				gotBody, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected POST: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.AddStoppedRoute(t.Context(), "marki.bases.fismen.no", "marki", "8090"); err != nil {
		t.Fatalf("AddStoppedRoute: %v", err)
	}

	var route map[string]any
	if err := json.Unmarshal(gotBody, &route); err != nil {
		t.Fatalf("body not valid JSON: %v", err)
	}
	if route["@id"] != "bases-route-marki" {
		t.Errorf("@id: got %v, want bases-route-marki", route["@id"])
	}
	matches, ok := route["match"].([]any)
	if !ok {
		t.Fatal("match is not []any")
	}
	match0, ok := matches[0].(map[string]any)
	if !ok {
		t.Fatal("matches[0] is not map[string]any")
	}
	host, ok := match0["host"].([]any)
	if !ok {
		t.Fatal("host is not []any")
	}
	if host[0] != "marki.bases.fismen.no" {
		t.Errorf("host: got %v, want marki.bases.fismen.no", host[0])
	}
	handles, ok := route["handle"].([]any)
	if !ok {
		t.Fatal("handle is not []any")
	}
	rewrite, ok := handles[0].(map[string]any)
	if !ok {
		t.Fatal("handles[0] is not map[string]any")
	}
	if rewrite["handler"] != "rewrite" {
		t.Errorf("first handler: got %v, want rewrite", rewrite["handler"])
	}
	if rewrite["uri"] != "/stopped/marki" {
		t.Errorf("rewrite uri: got %v, want /stopped/marki", rewrite["uri"])
	}
	proxy, ok := handles[1].(map[string]any)
	if !ok {
		t.Fatal("handles[1] is not map[string]any")
	}
	upstreams, ok := proxy["upstreams"].([]any)
	if !ok {
		t.Fatal("upstreams is not []any")
	}
	upstream0, ok := upstreams[0].(map[string]any)
	if !ok {
		t.Fatal("upstreams[0] is not map[string]any")
	}
	dial := upstream0["dial"]
	if dial != "localhost:8090" {
		t.Errorf("dial: got %v, want localhost:8090", dial)
	}
}

// TestAddStoppedRoute_ErrorPropagated: 500 from Caddy returns a non-nil error.
func TestAddStoppedRoute_ErrorPropagated(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.AddStoppedRoute(t.Context(), "marki.bases.fismen.no", "marki", "8090"); err == nil {
		t.Fatal("expected error on 500 response, got nil")
	}
}

// TestEnsureServer_TLS: server absent (GET returns null), bootstrap PUT body must
// contain ":443" in listen and a "tls_connection_policies" key.
func TestEnsureServer_TLS(t *testing.T) {
	t.Parallel()
	var bootstrapBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Path {
			case serverPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("null"))
			case routesPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`[]`))
			default:
				t.Errorf("unexpected GET: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPut:
			if r.URL.Path == serverPath {
				bootstrapBody, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected PUT: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.AddRoute(t.Context(), "marki", "marki.bases.fismen.no", "10.0.0.5:3000"); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}

	var cfg map[string]any
	if err := json.Unmarshal(bootstrapBody, &cfg); err != nil {
		t.Fatalf("bootstrap body not valid JSON: %v", err)
	}
	listen, ok := cfg["listen"].([]any)
	if !ok {
		t.Fatalf("listen is not []any: %v", cfg["listen"])
	}
	if len(listen) == 0 || listen[0] != ":443" {
		t.Errorf("listen[0]: got %v, want \":443\"", listen[0])
	}
	if _, ok := cfg["tls_connection_policies"]; !ok {
		t.Error("bootstrap body missing \"tls_connection_policies\"")
	}
}

// TestEnsureServer_TLS_400: GET returns 400 (apps key absent in fresh Caddy),
// treated as absent and bootstrap proceeds.
func TestEnsureServer_TLS_400(t *testing.T) {
	t.Parallel()
	var bootstrapBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Path {
			case serverPath:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid traversal path at: config/apps/http"}`))
			case routesPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`[]`))
			default:
				t.Errorf("unexpected GET: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPut:
			if r.URL.Path == serverPath {
				bootstrapBody, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected PUT: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.AddRoute(t.Context(), "marki", "marki.bases.fismen.no", "10.0.0.5:3000"); err != nil {
		t.Fatalf("AddRoute on fresh Caddy config: %v", err)
	}

	var cfg map[string]any
	if err := json.Unmarshal(bootstrapBody, &cfg); err != nil {
		t.Fatalf("bootstrap body not valid JSON: %v", err)
	}
	listen, ok := cfg["listen"].([]any)
	if !ok {
		t.Fatalf("listen is not []any: %v", cfg["listen"])
	}
	if len(listen) == 0 || listen[0] != ":443" {
		t.Errorf("listen[0]: got %v, want \":443\"", listen[0])
	}
	if _, ok := cfg["tls_connection_policies"]; !ok {
		t.Error("bootstrap body missing \"tls_connection_policies\"")
	}
}

// TestAddRoute_IdempotentWhenIDRegistryCleared demonstrates FIX-005: when
// Caddy's /id/ registry has been cleared (e.g. after auto-HTTPS config rebuild),
// AddRoute must not accumulate a duplicate route. It must scan the routes array
// by @id, delete the existing entry by index, and POST exactly once.
//
// This test FAILS before T-002 (index-scan fix) is applied.
func TestAddRoute_IdempotentWhenIDRegistryCleared(t *testing.T) {
	t.Parallel()

	// One existing proxy route is already in the array — simulates "route was
	// registered on last bases start" but the /id/ registry has since been cleared.
	var calls []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Path {
			case serverPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			case routesPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(markiRoute))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case http.MethodPut:
			// Buggy path: /id/ registry has been cleared — return 404 so
			// upsertRouteByID falls through to purge+POST.
			w.WriteHeader(http.StatusNotFound)
		case http.MethodDelete:
			if strings.HasPrefix(r.URL.Path, routesPath+"/") {
				// Correct index-scan path.
				w.WriteHeader(http.StatusOK)
			} else {
				// Buggy /id/ path: registry cleared, nothing to delete.
				w.WriteHeader(http.StatusNotFound)
			}
		case http.MethodPost:
			if r.URL.Path == routesPath {
				w.WriteHeader(http.StatusOK)
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.AddRoute(t.Context(), "marki", "marki.bases.fismen.no", "10.0.0.5:3001"); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}

	// After the index-scan fix the sequence must be:
	//   GET server (ensureServer)
	//   GET routes (scan for existing @id)
	//   DELETE routes/0 (remove existing at index)
	//   POST routes (add fresh)
	// The current /id/-based code produces a different sequence and registers a
	// duplicate instead.
	want := []string{
		"GET " + serverPath,
		"GET " + routesPath,
		"DELETE " + routesPath + "/0",
		"POST " + routesPath,
	}
	if len(calls) != len(want) {
		t.Fatalf("calls: got %v\nwant %v", calls, want)
	}
	for i, call := range calls {
		if call != want[i] {
			t.Errorf("call[%d]: got %q, want %q", i, call, want[i])
		}
	}
}

// TestRegisterMgmtRoute_Create: routes GET returns empty array → no existing
// route → POST. Verify POST body has correct @id, host, and dial.
func TestRegisterMgmtRoute_Create(t *testing.T) {
	t.Parallel()
	var calls []string
	var postBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Path {
			case serverPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			case routesPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`[]`))
			default:
				t.Errorf("unexpected GET: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			if r.URL.Path == routesPath {
				postBody, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected POST: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.RegisterMgmtRoute(t.Context(), "bases.fismen.no", "8090"); err != nil {
		t.Fatalf("RegisterMgmtRoute: %v", err)
	}

	want := []string{
		"GET " + serverPath,
		"GET " + routesPath,
		"POST " + routesPath,
	}
	if len(calls) != len(want) {
		t.Fatalf("calls: got %v, want %v", calls, want)
	}
	for i, call := range calls {
		if call != want[i] {
			t.Errorf("call[%d]: got %q, want %q", i, call, want[i])
		}
	}

	var route map[string]any
	if err := json.Unmarshal(postBody, &route); err != nil {
		t.Fatalf("POST body not valid JSON: %v", err)
	}
	if route["@id"] != "bases-mgmt" {
		t.Errorf("@id: got %v, want \"bases-mgmt\"", route["@id"])
	}
	matches, ok := route["match"].([]any)
	if !ok {
		t.Fatal("match is not []any")
	}
	host, ok := matches[0].(map[string]any)["host"].([]any)
	if !ok {
		t.Fatal("host is not []any")
	}
	if host[0] != "bases.fismen.no" {
		t.Errorf("host[0]: got %v, want \"bases.fismen.no\"", host[0])
	}
	handles, ok := route["handle"].([]any)
	if !ok {
		t.Fatal("handle is not []any")
	}
	upstreams, ok := handles[0].(map[string]any)["upstreams"].([]any)
	if !ok {
		t.Fatal("upstreams is not []any")
	}
	upstream0, ok := upstreams[0].(map[string]any)
	if !ok {
		t.Fatal("upstreams[0] is not map[string]any")
	}
	dial := upstream0["dial"]
	if dial != "localhost:8090" {
		t.Errorf("dial: got %v, want \"localhost:8090\"", dial)
	}
}

// TestRegisterMgmtRoute_Idempotent: routes GET returns existing bases-mgmt at
// index 0 → DELETE /routes/0 then POST fresh route (idempotent upsert).
func TestRegisterMgmtRoute_Idempotent(t *testing.T) {
	t.Parallel()
	var calls []string

	existingRoute := `[{"@id":"bases-mgmt","match":[{"host":["bases.fismen.no"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"localhost:8090"}]}]}]`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Path {
			case serverPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			case routesPath:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(existingRoute))
			default:
				t.Errorf("unexpected GET: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodDelete:
			if r.URL.Path == routesPath+"/0" {
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected DELETE: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			if r.URL.Path == routesPath {
				w.WriteHeader(http.StatusOK)
			} else {
				t.Errorf("unexpected POST: %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			}
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.RegisterMgmtRoute(t.Context(), "bases.fismen.no", "8090"); err != nil {
		t.Fatalf("RegisterMgmtRoute: %v", err)
	}

	want := []string{
		"GET " + serverPath,
		"GET " + routesPath,
		"DELETE " + routesPath + "/0",
		"POST " + routesPath,
	}
	if len(calls) != len(want) {
		t.Fatalf("calls: got %v, want %v", calls, want)
	}
	for i, call := range calls {
		if call != want[i] {
			t.Errorf("call[%d]: got %q, want %q", i, call, want[i])
		}
	}
}
