package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ErrTokenExchange is returned when the token exchange with the OIDC provider fails.
var ErrTokenExchange = errors.New("auth: token exchange failed")

// ErrUserinfoFetch is returned when fetching userinfo from the OIDC provider fails.
var ErrUserinfoFetch = errors.New("auth: userinfo fetch failed")

// OIDCConfig holds the configuration for bases as an OIDC relying party.
type OIDCConfig struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURI  string
	// BackchannelURL, if set, replaces Issuer for server-to-server calls (token,
	// userinfo): the guest runtime's public URL is not reachable from bases.
	BackchannelURL string `yaml:"-"`
}

// Backchannel returns the base URL for server-to-server calls to the provider.
func (c OIDCConfig) Backchannel() string {
	if c.BackchannelURL != "" {
		return c.BackchannelURL
	}
	return c.Issuer
}

// UserInfo holds the fields bases cares about from the OIDC userinfo endpoint.
type UserInfo struct {
	Sub      string   `json:"sub"`
	Username string   `json:"preferred_username"`
	Groups   []string `json:"groups"`
}

// BuildAuthURL constructs the authorization URL to redirect the user to for login.
func BuildAuthURL(cfg OIDCConfig, state string) string {
	params := url.Values{}
	params.Set("client_id", cfg.ClientID)
	params.Set("redirect_uri", cfg.RedirectURI)
	params.Set("response_type", "code")
	params.Set("scope", "openid profile groups")
	params.Set("state", state)
	return cfg.Issuer + "/authorize?" + params.Encode()
}

// ExchangeCode exchanges the authorization code for an access token.
// Returns ErrTokenExchange on a non-2xx response.
func ExchangeCode(ctx context.Context, cfg OIDCConfig, code string) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", cfg.RedirectURI)
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", cfg.ClientSecret)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		cfg.Backchannel()+"/token",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", fmt.Errorf("%w: building request: %w", ErrTokenExchange, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrTokenExchange, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%w: status %d", ErrTokenExchange, resp.StatusCode)
	}

	var result struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("%w: decoding response: %w", ErrTokenExchange, err)
	}
	return result.AccessToken, nil
}

// FetchUserinfo retrieves user information from the OIDC userinfo endpoint.
// Returns ErrUserinfoFetch on a non-2xx response.
func FetchUserinfo(ctx context.Context, baseURL, accessToken string) (UserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		baseURL+"/userinfo", nil,
	)
	if err != nil {
		return UserInfo{}, fmt.Errorf("%w: building request: %w", ErrUserinfoFetch, err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return UserInfo{}, fmt.Errorf("%w: %w", ErrUserinfoFetch, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return UserInfo{}, fmt.Errorf("%w: status %d", ErrUserinfoFetch, resp.StatusCode)
	}

	var info UserInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return UserInfo{}, fmt.Errorf("%w: decoding response: %w", ErrUserinfoFetch, err)
	}
	return info, nil
}
