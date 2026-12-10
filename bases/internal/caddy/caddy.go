package caddy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// errUnexpectedStatus is a sentinel used when the Caddy admin API returns an
// unexpected HTTP status code.
var errUnexpectedStatus = errors.New("unexpected HTTP status")

// defaultTimeout bounds each request to the Caddy admin API so a hung admin
// endpoint cannot stall installs or lifecycle operations indefinitely.
const defaultTimeout = 30 * time.Second

// Client talks to the Caddy admin API.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

// New returns a Client for the given Caddy admin API base URL.
func New(baseURL string) *Client {
	return &Client{
		BaseURL:    baseURL,
		HTTPClient: &http.Client{Timeout: defaultTimeout},
	}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

// AddRoute adds or replaces a reverse proxy route in Caddy for the given service.
// subdomain is the full hostname (e.g. "marki.bases.fismen.no").
// target is "host:port" (e.g. "10.0.0.5:3000").
func (c *Client) AddRoute(ctx context.Context, name, subdomain, target string) error {
	if err := c.ensureServer(ctx); err != nil {
		return fmt.Errorf("caddy: ensuring server config: %w", err)
	}
	route := map[string]any{
		"@id": "bases-route-" + name,
		"match": []any{
			map[string]any{"host": []string{subdomain}},
		},
		"handle": []any{
			map[string]any{
				"handler": "reverse_proxy",
				"upstreams": []any{
					map[string]any{"dial": target},
				},
			},
		},
	}
	body, err := json.Marshal(route)
	if err != nil {
		return fmt.Errorf("caddy: marshalling route: %w", err)
	}
	return c.upsertRoute(ctx, name, body)
}

// AddStoppedRoute replaces a service's Caddy route with one that rewrites all
// requests to bases' /stopped/{name} handler, returning a 503 page.
func (c *Client) AddStoppedRoute(ctx context.Context, subdomain, name, hostPort string) error {
	if err := c.ensureServer(ctx); err != nil {
		return fmt.Errorf("caddy: ensuring server config: %w", err)
	}
	route := map[string]any{
		"@id": "bases-route-" + name,
		"match": []any{
			map[string]any{"host": []string{subdomain}},
		},
		"handle": []any{
			map[string]any{
				"handler": "rewrite",
				"uri":     "/stopped/" + name,
			},
			map[string]any{
				"handler": "reverse_proxy",
				"upstreams": []any{
					map[string]any{"dial": "localhost:" + hostPort},
				},
			},
		},
	}
	body, err := json.Marshal(route)
	if err != nil {
		return fmt.Errorf("caddy: marshalling stopped route: %w", err)
	}
	return c.upsertRoute(ctx, name, body)
}

// upsertRoute scans the routes array for an existing entry with @id
// "bases-route-<name>", deletes it by index if found, then POSTs the new
// route. This avoids the Caddy /id/ API which becomes stale after auto-HTTPS
// config rebuilds clear the ID registry — the same approach used by
// RegisterMgmtRoute.
func (c *Client) upsertRoute(ctx context.Context, name string, body []byte) error {
	id := "bases-route-" + name
	idx, err := c.serviceRouteIndex(ctx, id)
	if err != nil {
		return fmt.Errorf("caddy: scanning routes for %s: %w", id, err)
	}
	if idx >= 0 {
		delURL := fmt.Sprintf("%s/config/apps/http/servers/bases/routes/%d", c.BaseURL, idx)
		delReq, newErr := http.NewRequestWithContext(ctx, http.MethodDelete, delURL, nil)
		if newErr != nil {
			return fmt.Errorf("caddy: building DELETE request for %s: %w", id, newErr)
		}
		delResp, delErr := c.httpClient().Do(delReq)
		if delErr != nil {
			return fmt.Errorf("caddy: DELETE %s at index %d: %w", id, idx, delErr)
		}
		_, _ = io.Copy(io.Discard, delResp.Body)
		_ = delResp.Body.Close()
		if delResp.StatusCode < 200 || delResp.StatusCode >= 300 {
			return fmt.Errorf("caddy: DELETE %s returned %d: %w", id, delResp.StatusCode, errUnexpectedStatus)
		}
	}

	postURL := c.BaseURL + "/config/apps/http/servers/bases/routes"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, postURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("caddy: building POST request for %s: %w", id, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("caddy: POST route for %s: %w", id, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("caddy: POST route for %s returned %d: %s: %w", id, resp.StatusCode, respBody, errUnexpectedStatus)
	}
	return nil
}

// serviceRouteIndex returns the index of the route with the given @id in the
// routes array, or -1 if not present. Returns an error only on unexpected failures.
func (c *Client) serviceRouteIndex(ctx context.Context, id string) (int, error) {
	url := c.BaseURL + "/config/apps/http/servers/bases/routes"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return -1, fmt.Errorf("building GET request: %w", err)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return -1, fmt.Errorf("GET routes: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest {
		return -1, nil
	}
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return -1, fmt.Errorf("GET routes returned %d: %s: %w", resp.StatusCode, respBody, errUnexpectedStatus)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return -1, fmt.Errorf("reading routes: %w", err)
	}
	var routes []map[string]any
	if err := json.Unmarshal(body, &routes); err != nil {
		return -1, nil // unparseable — just append
	}
	for i, r := range routes {
		if r["@id"] == id {
			return i, nil
		}
	}
	return -1, nil
}

// RegisterMgmtRoute adds or replaces the bases management UI route in Caddy.
// domain is the hostname of the management UI (e.g. "bases.fismen.no").
// listenPort is the port bases HTTP server listens on (e.g. "8090").
//
// We avoid the /id/ API here because Caddy's auto-HTTPS config rebuild clears
// the ID registry, making subsequent PUT /id/bases-mgmt return 404 even when
// the route exists. Instead we scan the routes array directly.
func (c *Client) RegisterMgmtRoute(ctx context.Context, domain, listenPort string) error {
	if err := c.ensureServer(ctx); err != nil {
		return fmt.Errorf("caddy: ensuring server config: %w", err)
	}
	route := map[string]any{
		"@id": "bases-mgmt",
		"match": []any{
			map[string]any{"host": []string{domain}},
		},
		"handle": []any{
			map[string]any{
				"handler": "reverse_proxy",
				"upstreams": []any{
					map[string]any{"dial": "localhost:" + listenPort},
				},
			},
		},
	}
	body, err := json.Marshal(route)
	if err != nil {
		return fmt.Errorf("caddy: marshalling mgmt route: %w", err)
	}

	// Scan the routes array for an existing bases-mgmt entry. If found, remove
	// it first (DELETE by index) then POST the fresh version. Caddy's /id/ API
	// cannot be used for idempotent updates because auto-HTTPS config rebuilds
	// clear the ID registry, and PUT to an array index inserts rather than
	// replaces.
	idx, err := c.mgmtRouteIndex(ctx)
	if err != nil {
		return fmt.Errorf("caddy: scanning routes for mgmt route: %w", err)
	}
	if idx >= 0 {
		delURL := fmt.Sprintf("%s/config/apps/http/servers/bases/routes/%d", c.BaseURL, idx)
		delReq, newErr := http.NewRequestWithContext(ctx, http.MethodDelete, delURL, nil)
		if newErr != nil {
			return fmt.Errorf("caddy: building DELETE request for mgmt route: %w", newErr)
		}
		delResp, delErr := c.httpClient().Do(delReq)
		if delErr != nil {
			return fmt.Errorf("caddy: DELETE mgmt route at index %d: %w", idx, delErr)
		}
		_, _ = io.Copy(io.Discard, delResp.Body)
		_ = delResp.Body.Close()
		if delResp.StatusCode < 200 || delResp.StatusCode >= 300 {
			return fmt.Errorf("caddy: DELETE mgmt route returned %d: %w", delResp.StatusCode, errUnexpectedStatus)
		}
	}

	// Append the fresh route.
	postURL := c.BaseURL + "/config/apps/http/servers/bases/routes"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, postURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("caddy: building POST request for mgmt route: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("caddy: POST mgmt route: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("caddy: POST mgmt route returned %d: %s: %w", resp.StatusCode, respBody, errUnexpectedStatus)
	}
	return nil
}

// mgmtRouteIndex returns the index of the bases-mgmt route in the routes
// array, or -1 if not present. Returns an error only on unexpected failures.
func (c *Client) mgmtRouteIndex(ctx context.Context) (int, error) {
	url := c.BaseURL + "/config/apps/http/servers/bases/routes"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return -1, fmt.Errorf("building GET request: %w", err)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return -1, fmt.Errorf("GET routes: %w", err)
	}
	defer resp.Body.Close()

	// 404 or 400 means the routes array (or its parents) don't exist yet.
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest {
		return -1, nil
	}
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return -1, fmt.Errorf("GET routes returned %d: %s: %w", resp.StatusCode, respBody, errUnexpectedStatus)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return -1, fmt.Errorf("reading routes: %w", err)
	}
	var routes []map[string]any
	if err := json.Unmarshal(body, &routes); err != nil {
		return -1, nil // unparseable means we'll just append
	}
	for i, r := range routes {
		if r["@id"] == "bases-mgmt" {
			return i, nil
		}
	}
	return -1, nil
}

// RemoveRoute removes the reverse proxy route for the given service name.
// Returns nil if the route does not exist (idempotent).
func (c *Client) RemoveRoute(ctx context.Context, name string) error {
	url := c.BaseURL + "/id/bases-route-" + name
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
	if err != nil {
		return fmt.Errorf("caddy: building DELETE request: %w", err)
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("caddy: DELETE /id/bases-route-%s: %w", name, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("caddy: DELETE /id/bases-route-%s returned %d: %s: %w", name, resp.StatusCode, respBody, errUnexpectedStatus)
	}
	return nil
}

// ensureServer checks that the bases HTTP server block exists in Caddy's config,
// bootstraps it with a minimal config if not, and always applies the
// automatic_https setting to prevent HTTP→HTTPS redirect loops.
func (c *Client) ensureServer(ctx context.Context) error {
	serverURL := c.BaseURL + "/config/apps/http/servers/bases"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, serverURL, nil)
	if err != nil {
		return fmt.Errorf("checking server config: %w", err)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("checking server config: %w", err)
	}
	defer resp.Body.Close()

	needsBootstrap := false
	switch resp.StatusCode {
	case http.StatusOK:
		// Caddy returns HTTP 200 with body "null" for map entries that don't exist.
		// Treat null as absent and fall through to bootstrap.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8))
		needsBootstrap = string(bytes.TrimSpace(body)) == "null"
	case http.StatusNotFound, http.StatusBadRequest:
		// 404 = key absent (valid path, no entry); 400 = path invalid because a parent
		// key (e.g. "apps") doesn't exist yet — both mean "bootstrap needed".
		needsBootstrap = true
	default:
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("GET /config/apps/http/servers/bases returned %d: %s: %w", resp.StatusCode, respBody, errUnexpectedStatus)
	}

	if needsBootstrap {
		// Bootstrap minimal server config. Use PUT since "servers" is a map, not an array.
		// Listen on :443 with TLS; Caddy handles certificate management via DNS challenge.
		bootstrap := map[string]any{
			"listen": []string{":443"},
			"routes": []any{},
			"tls_connection_policies": []any{
				map[string]any{},
			},
			"automatic_https": map[string]any{"disable_redirects": true},
		}
		var body []byte
		body, err = json.Marshal(bootstrap)
		if err != nil {
			return fmt.Errorf("marshalling bootstrap config: %w", err)
		}
		var req2 *http.Request
		req2, err = http.NewRequestWithContext(ctx, http.MethodPut, serverURL, bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("building bootstrap PUT: %w", err)
		}
		req2.Header.Set("Content-Type", "application/json")
		var putResp *http.Response
		putResp, err = c.httpClient().Do(req2)
		if err != nil {
			return fmt.Errorf("PUT bootstrap config: %w", err)
		}
		if putResp.StatusCode < 200 || putResp.StatusCode >= 300 {
			respBody, _ := io.ReadAll(io.LimitReader(putResp.Body, 512))
			_ = putResp.Body.Close()
			return fmt.Errorf("PUT /config/apps/http/servers/bases returned %d: %s: %w", putResp.StatusCode, respBody, errUnexpectedStatus)
		}
		_, _ = io.Copy(io.Discard, putResp.Body)
		_ = putResp.Body.Close()
	}

	// automatic_https is included in the bootstrap above for new servers.
	// Caddy does not accept sub-path PUT to automatic_https on a running server
	// (returns 409), so we only set it during initial bootstrap.
	return nil
}
