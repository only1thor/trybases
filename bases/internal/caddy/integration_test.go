//go:build integration

package caddy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
)

const (
	caddyAdminURL = "http://localhost:2019"
	testSvcName   = "test-svc"
	testSubdomain = "test-svc.bases.fismen.no"
	testTarget    = "127.0.0.1:9999"
)

func TestAddRemoveRoute_Integration(t *testing.T) {
	c := New(caddyAdminURL)

	// Cleanup in case of leftover from a crashed run.
	_ = c.RemoveRoute(t.Context(), testSvcName)

	defer func() {
		if err := c.RemoveRoute(context.Background(), testSvcName); err != nil {
			t.Logf("defer cleanup RemoveRoute: %v", err)
		}
	}()

	// Add route.
	if err := c.AddRoute(t.Context(), testSvcName, testSubdomain, testTarget); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}

	// Verify the route exists via the @id endpoint.
	routeJSON := getRoute(t, caddyAdminURL, testSvcName)
	if routeJSON["@id"] != "bases-route-"+testSvcName {
		t.Errorf("@id: got %v", routeJSON["@id"])
	}

	// Remove route.
	if err := c.RemoveRoute(t.Context(), testSvcName); err != nil {
		t.Fatalf("RemoveRoute: %v", err)
	}

	// Verify the route is gone.
	resp, err := http.Get(caddyAdminURL + "/id/bases-route-" + testSvcName)
	if err != nil {
		t.Fatalf("GET after delete: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404 after delete, got %d", resp.StatusCode)
	}
}

func getRoute(t *testing.T, baseURL, name string) map[string]any {
	t.Helper()
	resp, err := http.Get(fmt.Sprintf("%s/id/bases-route-%s", baseURL, name))
	if err != nil {
		t.Fatalf("GET route: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET route returned %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parsing route JSON: %v", err)
	}
	return result
}
