package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"bases/internal/auth"
)

// T-004: BuildAuthURL returns a URL with all required query parameters.
func TestBuildAuthURL_ContainsRequiredParams(t *testing.T) {
	t.Parallel()

	cfg := auth.OIDCConfig{
		Issuer:       "https://auth.example.com",
		ClientID:     "bases-client",
		ClientSecret: "secret",
		RedirectURI:  "https://bases.example.com/auth/callback",
	}

	raw := auth.BuildAuthURL(cfg, "state-abc")

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("BuildAuthURL returned unparseable URL: %v", err)
	}

	q := u.Query()

	if q.Get("client_id") != "bases-client" {
		t.Errorf("client_id: got %q, want %q", q.Get("client_id"), "bases-client")
	}
	if q.Get("redirect_uri") != "https://bases.example.com/auth/callback" {
		t.Errorf("redirect_uri: got %q, want %q", q.Get("redirect_uri"), "https://bases.example.com/auth/callback")
	}
	if q.Get("state") != "state-abc" {
		t.Errorf("state: got %q, want %q", q.Get("state"), "state-abc")
	}
	if q.Get("response_type") != "code" {
		t.Errorf("response_type: got %q, want %q", q.Get("response_type"), "code")
	}

	scope := q.Get("scope")
	for _, required := range []string{"openid", "profile", "groups"} {
		if scope == "" {
			t.Errorf("scope: got empty, want contains %q", required)
		}
	}
}

// T-004: ExchangeCode returns the access token on a 200 response.
func TestExchangeCode_ReturnsTokenOn200(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok123"})
	}))
	defer srv.Close()

	cfg := auth.OIDCConfig{
		Issuer:       srv.URL,
		ClientID:     "bases-client",
		ClientSecret: "secret",
		RedirectURI:  "https://bases.example.com/auth/callback",
	}

	token, err := auth.ExchangeCode(context.Background(), cfg, "auth-code-xyz")
	if err != nil {
		t.Fatalf("ExchangeCode: unexpected error: %v", err)
	}
	if token != "tok123" {
		t.Errorf("token: got %q, want %q", token, "tok123")
	}
}

// T-004: ExchangeCode wraps ErrTokenExchange on a 400 response.
func TestExchangeCode_ReturnsErrOnBadRequest(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad request", http.StatusBadRequest)
	}))
	defer srv.Close()

	cfg := auth.OIDCConfig{
		Issuer:       srv.URL,
		ClientID:     "bases-client",
		ClientSecret: "secret",
		RedirectURI:  "https://bases.example.com/auth/callback",
	}

	_, err := auth.ExchangeCode(context.Background(), cfg, "bad-code")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, auth.ErrTokenExchange) {
		t.Errorf("expected ErrTokenExchange in chain, got %v", err)
	}
}

// T-004: FetchUserinfo parses the userinfo response correctly and sends Bearer token.
func TestFetchUserinfo_ParsesResponseAndSendsBearer(t *testing.T) {
	t.Parallel()

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sub":                "u1",
			"preferred_username": "alice",
			"groups":             []string{"bases-admins"},
		})
	}))
	defer srv.Close()

	info, err := auth.FetchUserinfo(context.Background(), srv.URL, "tok-abc")
	if err != nil {
		t.Fatalf("FetchUserinfo: unexpected error: %v", err)
	}
	if info.Sub != "u1" {
		t.Errorf("Sub: got %q, want %q", info.Sub, "u1")
	}
	if info.Username != "alice" {
		t.Errorf("Username: got %q, want %q", info.Username, "alice")
	}
	if len(info.Groups) != 1 || info.Groups[0] != "bases-admins" {
		t.Errorf("Groups: got %v, want [bases-admins]", info.Groups)
	}
	if gotAuth != "Bearer tok-abc" {
		t.Errorf("Authorization header: got %q, want %q", gotAuth, "Bearer tok-abc")
	}
}

// T-004: FetchUserinfo wraps ErrUserinfoFetch on a 500 response.
func TestFetchUserinfo_ReturnsErrOnServerError(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	_, err := auth.FetchUserinfo(context.Background(), srv.URL, "tok-xyz")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, auth.ErrUserinfoFetch) {
		t.Errorf("expected ErrUserinfoFetch in chain, got %v", err)
	}
}

// BackchannelURL, when set, is used for the server-to-server token and
// userinfo calls instead of the public issuer URL (the guest runtime, where
// the public URL is the browser's origin and not reachable from bases).
func TestBackchannelURL(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok"})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]string{"sub": "u1", "preferred_username": "demo"})
		}
	}))
	defer srv.Close()
	cfg := auth.OIDCConfig{
		Issuer:         "https://unreachable.invalid",
		BackchannelURL: srv.URL,
		ClientID:       "c",
		ClientSecret:   "s",
		RedirectURI:    "https://unreachable.invalid/auth/callback",
	}
	tok, err := auth.ExchangeCode(context.Background(), cfg, "code")
	if err != nil || tok != "tok" {
		t.Fatalf("ExchangeCode = %q, %v", tok, err)
	}
	info, err := auth.FetchUserinfo(context.Background(), cfg.Backchannel(), tok)
	if err != nil || info.Username != "demo" {
		t.Fatalf("FetchUserinfo = %+v, %v", info, err)
	}
	if (auth.OIDCConfig{Issuer: "https://x"}).Backchannel() != "https://x" {
		t.Fatal("Backchannel() should default to Issuer")
	}
}
