package oidcprovider

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"bases/internal/authstore"
)

// errRefreshTokenNotFound is returned by GetRefreshTokenInfo for unknown tokens.
var errRefreshTokenNotFound = op.ErrInvalidRefreshToken

var errAuthCodeNotFound = errors.New("oidcprovider: auth code not found")
var errAuthCodeExpired = errors.New("oidcprovider: auth code expired")
var errAuthRequestNotFoundForCodeSave = errors.New("oidcprovider: auth request not found for code save")
var errInvalidClientCredentials = errors.New("oidcprovider: invalid client credentials")
var errUserNotFound = errors.New("oidcprovider: user not found")
var errPrivateKeyJWTNotSupported = errors.New("oidcprovider: private key JWT not supported")
var errRandomIDFailed = errors.New("oidcprovider: random ID generation failed")
var errInvalidSigningKeyType = errors.New("oidcprovider: signing key is not an ECDSA private key")

// codeExpiryDuration is the lifetime of an authorization code.
const codeExpiryDuration = 5 * time.Minute

// storage implements op.Storage using the authstore managers for tokens and
// an in-memory map for short-lived authorization requests.
type storage struct {
	client       *managementClient
	clientLookup ClientLookup
	users        *authstore.UserStore
	codes        *authstore.CodeManager
	access       *authstore.AccessTokenManager
	refresh      *authstore.RefreshTokenManager

	signingKey *signingKeyImpl

	mu           sync.RWMutex
	authRequests map[string]*authRequest // keyed by auth request ID
	// code → authRequestID  (populated by SaveAuthCode, consumed by AuthRequestByCode)
	authCodes map[string]string
	// authRequestID → code (for cleanup in DeleteAuthRequest)
	requestToCode map[string]string
}

// ── AuthStorage ────────────────────────────────────────────────────────────────

func (s *storage) CreateAuthRequest(_ context.Context, req *oidc.AuthRequest, _ string) (op.AuthRequest, error) {
	id, err := randomID()
	if err != nil {
		return nil, err
	}

	var challenge *oidc.CodeChallenge
	if req.CodeChallenge != "" {
		challenge = &oidc.CodeChallenge{
			Challenge: req.CodeChallenge,
			Method:    req.CodeChallengeMethod,
		}
	}

	ar := &authRequest{
		id:           id,
		clientID:     req.ClientID,
		redirectURI:  req.RedirectURI,
		scopes:       req.Scopes,
		state:        req.State,
		nonce:        req.Nonce,
		responseType: req.ResponseType,
		challenge:    challenge,
	}

	s.mu.Lock()
	s.authRequests[id] = ar
	s.mu.Unlock()
	return ar, nil
}

func (s *storage) AuthRequestByID(_ context.Context, id string) (op.AuthRequest, error) {
	s.mu.RLock()
	ar, ok := s.authRequests[id]
	s.mu.RUnlock()
	if !ok {
		return nil, ErrAuthRequestNotFound
	}
	return ar, nil
}

func (s *storage) AuthRequestByCode(ctx context.Context, code string) (op.AuthRequest, error) {
	// Check DB for code validity and expiry.
	dbCode, err := s.codes.Get(ctx, code)
	if errors.Is(err, authstore.ErrCodeNotFound) {
		return nil, errAuthCodeNotFound
	}
	if err != nil {
		return nil, err
	}
	if dbCode.ExpiresAt.Before(time.Now()) {
		return nil, errAuthCodeExpired
	}

	// Retrieve the full auth request from memory.
	s.mu.RLock()
	id, ok := s.authCodes[code]
	var ar *authRequest
	if ok {
		ar = s.authRequests[id]
	}
	s.mu.RUnlock()
	if !ok || ar == nil {
		return nil, ErrAuthRequestNotFound
	}
	return ar, nil
}

func (s *storage) SaveAuthCode(ctx context.Context, id, code string) error {
	s.mu.Lock()
	ar, ok := s.authRequests[id]
	s.mu.Unlock()
	if !ok {
		return errAuthRequestNotFoundForCodeSave
	}

	challenge := ""
	method := ""
	if ar.challenge != nil {
		challenge = ar.challenge.Challenge
		method = string(ar.challenge.Method)
	}

	if err := s.codes.Store(ctx, authstore.AuthCode{
		Code:                code,
		ClientID:            ar.clientID,
		UserID:              ar.userID,
		RedirectURI:         ar.redirectURI,
		Scope:               strings.Join(ar.scopes, " "),
		Nonce:               ar.nonce,
		CodeChallenge:       challenge,
		CodeChallengeMethod: method,
		ExpiresAt:           time.Now().Add(codeExpiryDuration),
		CreatedAt:           time.Now(),
	}); err != nil {
		return err
	}

	s.mu.Lock()
	s.authCodes[code] = id
	s.requestToCode[id] = code
	s.mu.Unlock()
	return nil
}

func (s *storage) DeleteAuthRequest(_ context.Context, id string) error {
	s.mu.Lock()
	if code, ok := s.requestToCode[id]; ok {
		delete(s.authCodes, code)
		delete(s.requestToCode, id)
	}
	delete(s.authRequests, id)
	s.mu.Unlock()
	return nil
}

func (s *storage) CreateAccessToken(ctx context.Context, req op.TokenRequest) (string, time.Time, error) {
	token, err := randomID()
	if err != nil {
		return "", time.Time{}, err
	}
	expiry := time.Now().Add(time.Hour)
	clientID := ""
	if aud := req.GetAudience(); len(aud) > 0 {
		clientID = aud[0]
	}
	if err := s.access.Store(ctx, authstore.AccessToken{
		Token:     token,
		ClientID:  clientID,
		UserID:    req.GetSubject(),
		Scope:     strings.Join(req.GetScopes(), " "),
		ExpiresAt: expiry,
		CreatedAt: time.Now(),
	}); err != nil {
		return "", time.Time{}, err
	}
	return token, expiry, nil
}

func (s *storage) CreateAccessAndRefreshTokens(ctx context.Context, req op.TokenRequest, _ string) (string, string, time.Time, error) {
	accessToken, expiry, err := s.CreateAccessToken(ctx, req)
	if err != nil {
		return "", "", time.Time{}, err
	}

	refreshToken, err := randomID()
	if err != nil {
		return "", "", time.Time{}, err
	}
	clientID := ""
	if aud := req.GetAudience(); len(aud) > 0 {
		clientID = aud[0]
	}
	if err := s.refresh.Store(ctx, authstore.RefreshToken{
		Token:     refreshToken,
		ClientID:  clientID,
		UserID:    req.GetSubject(),
		Scope:     strings.Join(req.GetScopes(), " "),
		ExpiresAt: time.Now().Add(30 * 24 * time.Hour),
		CreatedAt: time.Now(),
	}); err != nil {
		return "", "", time.Time{}, err
	}
	return accessToken, refreshToken, expiry, nil
}

func (s *storage) TokenRequestByRefreshToken(ctx context.Context, refreshToken string) (op.RefreshTokenRequest, error) {
	rt, err := s.refresh.Get(ctx, refreshToken)
	if errors.Is(err, authstore.ErrRefreshTokenNotFound) {
		return nil, op.ErrInvalidRefreshToken
	}
	if err != nil {
		return nil, err
	}
	if rt.ExpiresAt.Before(time.Now()) {
		return nil, op.ErrInvalidRefreshToken
	}
	return &refreshTokenRequest{rt: rt}, nil
}

func (s *storage) TerminateSession(_ context.Context, _, _ string) error { return nil }

func (s *storage) RevokeToken(ctx context.Context, tokenOrTokenID, _, _ string) *oidc.Error {
	_ = s.access.Delete(ctx, tokenOrTokenID)
	_ = s.refresh.Delete(ctx, tokenOrTokenID)
	return nil
}

func (s *storage) GetRefreshTokenInfo(ctx context.Context, _, token string) (string, string, error) {
	rt, err := s.refresh.Get(ctx, token)
	if errors.Is(err, authstore.ErrRefreshTokenNotFound) {
		return "", "", errRefreshTokenNotFound
	}
	if err != nil {
		return "", "", err
	}
	return rt.UserID, rt.Token, nil
}

func (s *storage) SigningKey(_ context.Context) (op.SigningKey, error) {
	return s.signingKey, nil
}

func (s *storage) SignatureAlgorithms(_ context.Context) ([]jose.SignatureAlgorithm, error) {
	return []jose.SignatureAlgorithm{jose.ES256}, nil
}

func (s *storage) KeySet(_ context.Context) ([]op.Key, error) {
	privKey, ok := s.signingKey.key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errInvalidSigningKeyType
	}
	return []op.Key{&publicKeyImpl{
		id:  s.signingKey.id,
		key: &privKey.PublicKey,
	}}, nil
}

// ── OPStorage ──────────────────────────────────────────────────────────────────

func (s *storage) GetClientByClientID(ctx context.Context, clientID string) (op.Client, error) {
	if clientID == s.client.id {
		return s.client, nil
	}
	if s.clientLookup != nil {
		creds, err := s.clientLookup.GetByClientID(ctx, clientID)
		if err == nil {
			return &serviceClient{id: creds.ClientID, secret: creds.ClientSecret, redirectURIs: creds.RedirectURIs}, nil
		}
		if !errors.Is(err, ErrClientNotFound) {
			return nil, fmt.Errorf("oidcprovider: looking up client %q: %w", clientID, err)
		}
	}
	return nil, ErrClientNotFound
}

func (s *storage) AuthorizeClientIDSecret(ctx context.Context, clientID, clientSecret string) error {
	if clientID == s.client.id {
		if clientSecret == s.client.secret {
			return nil
		}
		return errInvalidClientCredentials
	}
	if s.clientLookup != nil {
		creds, err := s.clientLookup.GetByClientID(ctx, clientID)
		if err == nil {
			if creds.ClientSecret == clientSecret {
				return nil
			}
			return errInvalidClientCredentials
		}
		if !errors.Is(err, ErrClientNotFound) {
			return fmt.Errorf("oidcprovider: authorizing client %q: %w", clientID, err)
		}
	}
	return errInvalidClientCredentials
}

// SetUserinfoFromScopes is deprecated in zitadel/oidc v3. Use SetUserinfoFromRequest instead.
func (s *storage) SetUserinfoFromScopes(_ context.Context, _ *oidc.UserInfo, _, _ string, _ []string) error {
	return nil
}

func (s *storage) SetUserinfoFromToken(ctx context.Context, userinfo *oidc.UserInfo, _, subject, _ string) error {
	return s.fillUserinfo(ctx, userinfo, subject)
}

func (s *storage) SetIntrospectionFromToken(ctx context.Context, response *oidc.IntrospectionResponse, _, subject, _ string) error {
	user, err := s.users.GetByID(ctx, subject)
	if errors.Is(err, authstore.ErrUserNotFound) {
		return errUserNotFound
	}
	if err != nil {
		return err
	}
	response.SetUserInfo(buildUserInfo(user))
	return nil
}

func (s *storage) GetPrivateClaimsFromScopes(ctx context.Context, userID, _ string, _ []string) (map[string]any, error) {
	user, err := s.users.GetByID(ctx, userID)
	if errors.Is(err, authstore.ErrUserNotFound) {
		return nil, errUserNotFound
	}
	if err != nil {
		return nil, err
	}
	claims := BuildClaims(user)
	return map[string]any{"groups": claims["groups"]}, nil
}

func (s *storage) GetKeyByIDAndClientID(_ context.Context, _, _ string) (*jose.JSONWebKey, error) {
	return nil, errPrivateKeyJWTNotSupported
}

func (s *storage) ValidateJWTProfileScopes(_ context.Context, _ string, scopes []string) ([]string, error) {
	return scopes, nil
}

func (s *storage) Health(_ context.Context) error { return nil }

// ── CanSetUserinfoFromRequest (optional) ───────────────────────────────────────

// SetUserinfoFromRequest sets claims on the ID token based on the auth request.
// This satisfies the op.CanSetUserinfoFromRequest optional interface.
func (s *storage) SetUserinfoFromRequest(ctx context.Context, userinfo *oidc.UserInfo, req op.IDTokenRequest, _ []string) error {
	return s.fillUserinfo(ctx, userinfo, req.GetSubject())
}

// ── Helpers ────────────────────────────────────────────────────────────────────

func (s *storage) fillUserinfo(ctx context.Context, userinfo *oidc.UserInfo, userID string) error {
	user, err := s.users.GetByID(ctx, userID)
	if errors.Is(err, authstore.ErrUserNotFound) {
		return errUserNotFound
	}
	if err != nil {
		return err
	}
	info := buildUserInfo(user)
	*userinfo = *info
	return nil
}

func buildUserInfo(user authstore.User) *oidc.UserInfo {
	claims := BuildClaims(user)
	// BuildClaims always sets "groups" as []string; if the claim is missing or
	// has an unexpected type, fall back to no groups.
	var groups []string
	if g, ok := claims["groups"].([]string); ok {
		groups = g
	}

	info := &oidc.UserInfo{
		Subject: user.ID,
		UserInfoProfile: oidc.UserInfoProfile{
			Name:              user.Username,
			PreferredUsername: user.Username,
		},
		UserInfoEmail: oidc.UserInfoEmail{
			Email:         user.Email,
			EmailVerified: true,
		},
	}
	info.AppendClaims("groups", groups)
	return info
}

// completeLogin marks an auth request as authenticated with the given userID.
func (s *storage) completeLogin(authRequestID, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ar, ok := s.authRequests[authRequestID]
	if !ok {
		return ErrAuthRequestNotFound
	}
	ar.userID = userID
	ar.authTime = time.Now()
	ar.done = true
	return nil
}

func (s *storage) getServiceName(ctx context.Context, authRequestID string) (string, error) {
	s.mu.RLock()
	ar, ok := s.authRequests[authRequestID]
	s.mu.RUnlock()
	if !ok {
		return "", ErrAuthRequestNotFound
	}
	if ar.clientID == s.client.id {
		return "", ErrManagementClient
	}
	if s.clientLookup == nil {
		return "", ErrClientLookupNotConfigured
	}
	creds, err := s.clientLookup.GetByClientID(ctx, ar.clientID)
	if err != nil {
		return "", fmt.Errorf("oidcprovider: looking up client %q: %w", ar.clientID, err)
	}
	return creds.ServiceName, nil
}

// randomID generates a URL-safe random string suitable for use as a token or ID.
func randomID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", errRandomIDFailed
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// refreshTokenRequest adapts authstore.RefreshToken to op.RefreshTokenRequest.
type refreshTokenRequest struct {
	rt      authstore.RefreshToken
	scopes  []string
	once    sync.Once
}

func (r *refreshTokenRequest) getScopes() []string {
	r.once.Do(func() {
		r.scopes = strings.Fields(r.rt.Scope)
	})
	return r.scopes
}

func (r *refreshTokenRequest) GetAMR() []string           { return []string{"passkey"} }
func (r *refreshTokenRequest) GetAudience() []string      { return []string{r.rt.ClientID} }
func (r *refreshTokenRequest) GetAuthTime() time.Time     { return r.rt.CreatedAt }
func (r *refreshTokenRequest) GetClientID() string        { return r.rt.ClientID }
func (r *refreshTokenRequest) GetScopes() []string        { return r.getScopes() }
func (r *refreshTokenRequest) GetSubject() string         { return r.rt.UserID }
func (r *refreshTokenRequest) SetCurrentScopes(s []string) { r.scopes = s }
