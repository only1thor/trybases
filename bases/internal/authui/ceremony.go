package authui

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"bases/internal/authstore"
)

// Sentinel errors for RealCeremony operations.
var (
	ErrSessionNotFound = errors.New("authui: session key not found in store")
	ErrSessionExpired  = errors.New("authui: session expired")
	ErrSessionInvalid  = errors.New("authui: invalid session entry type")
)

const sessionTTL = 2 * time.Minute

type sessionEntry struct {
	data      *webauthn.SessionData
	expiresAt time.Time
}

// RealCeremony implements Ceremony using the go-webauthn library.
type RealCeremony struct {
	wa       *webauthn.WebAuthn
	creds    *authstore.CredentialStore
	users    *authstore.UserStore
	logger   *log.Logger
	sessions sync.Map // string → *sessionEntry
}

// truncateKey returns the first 8 characters of a key followed by "..." for safe logging.
func truncateKey(key string) string {
	if len(key) > 8 {
		return key[:8] + "..."
	}
	return key
}

// NewRealCeremony constructs a RealCeremony configured for the given RP parameters.
func NewRealCeremony(rpID, rpDisplayName, origin string, creds *authstore.CredentialStore, users *authstore.UserStore, logger *log.Logger) (*RealCeremony, error) {
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: rpDisplayName,
		RPOrigins:     []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationPreferred,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("authui: creating webauthn instance: %w", err)
	}
	return &RealCeremony{
		wa:     wa,
		creds:  creds,
		users:  users,
		logger: logger,
	}, nil
}

// BeginLogin begins a discoverable (passkey) login ceremony.
func (c *RealCeremony) BeginLogin(_ context.Context) ([]byte, string, error) {
	assertion, session, err := c.wa.BeginDiscoverableLogin()
	if err != nil {
		c.logger.Printf("authui: BeginLogin: webauthn error: %v", err)
		return nil, "", fmt.Errorf("authui: begin discoverable login: %w", err)
	}

	optJSON, err := json.Marshal(assertion)
	if err != nil {
		return nil, "", fmt.Errorf("authui: marshalling login options: %w", err)
	}

	key, err := randomSessionKey()
	if err != nil {
		return nil, "", err
	}

	c.sessions.Store(key, &sessionEntry{data: session, expiresAt: time.Now().Add(sessionTTL)})
	c.logger.Printf("authui: BeginLogin: session created (key=%s)", truncateKey(key))
	return optJSON, key, nil
}

// FinishLogin completes a discoverable login ceremony.
func (c *RealCeremony) FinishLogin(ctx context.Context, sessionKey string, body io.Reader) ([]byte, uint32, error) {
	c.logger.Printf("authui: FinishLogin: starting (key=%s)", truncateKey(sessionKey))

	entry, err := c.loadAndDeleteSession(sessionKey)
	if err != nil {
		c.logger.Printf("authui: FinishLogin: session error (key=%s): %v", truncateKey(sessionKey), err)
		return nil, 0, err
	}
	c.logger.Printf("authui: FinishLogin: session loaded")

	r := buildFakeRequest(ctx, body)

	handler := func(rawID, _ []byte) (webauthn.User, error) {
		c.logger.Printf("authui: FinishLogin: credential lookup (rawID=%x)", rawID)

		cred, credErr := c.creds.GetByID(ctx, rawID)
		if credErr != nil {
			c.logger.Printf("authui: FinishLogin: credential lookup failed: %v", credErr)
			return nil, fmt.Errorf("authui: looking up credential: %w", credErr)
		}
		user, userErr := c.users.GetByID(ctx, cred.UserID)
		if userErr != nil {
			c.logger.Printf("authui: FinishLogin: user lookup failed (userID=%s): %v", cred.UserID, userErr)
			return nil, fmt.Errorf("authui: looking up user: %w", userErr)
		}

		storeCreds, listErr := c.creds.GetByUserID(ctx, user.ID)
		if listErr != nil {
			return nil, fmt.Errorf("authui: listing user credentials: %w", listErr)
		}

		c.logger.Printf("authui: FinishLogin: user resolved (userID=%s, credCount=%d)", user.ID, len(storeCreds))
		return &webauthnUser{user: user, creds: storeCreds}, nil
	}

	waCred, err := c.wa.FinishDiscoverableLogin(handler, *entry.data, r)
	if err != nil {
		c.logger.Printf("authui: FinishLogin: webauthn verification failed: %v", err)
		return nil, 0, fmt.Errorf("authui: finish discoverable login: %w", err)
	}

	c.logger.Printf("authui: FinishLogin: success (credID=%x, signCount=%d)", waCred.ID, waCred.Authenticator.SignCount)
	return waCred.ID, waCred.Authenticator.SignCount, nil
}

// BeginRegistration begins a WebAuthn registration ceremony for the given user.
func (c *RealCeremony) BeginRegistration(_ context.Context, userID, username string) ([]byte, string, error) {
	u := &webauthnUser{
		user: authstore.User{
			ID:       userID,
			Username: username,
		},
		creds: nil,
	}

	creation, session, err := c.wa.BeginRegistration(u)
	if err != nil {
		c.logger.Printf("authui: BeginRegistration: webauthn error (userID=%s): %v", userID, err)
		return nil, "", fmt.Errorf("authui: begin registration: %w", err)
	}

	optJSON, err := json.Marshal(creation)
	if err != nil {
		return nil, "", fmt.Errorf("authui: marshalling registration options: %w", err)
	}

	key, err := randomSessionKey()
	if err != nil {
		return nil, "", err
	}

	c.sessions.Store(key, &sessionEntry{data: session, expiresAt: time.Now().Add(sessionTTL)})
	c.logger.Printf("authui: BeginRegistration: session created (key=%s, userID=%s)", truncateKey(key), userID)
	return optJSON, key, nil
}

// FinishRegistration completes a WebAuthn registration ceremony.
func (c *RealCeremony) FinishRegistration(ctx context.Context, sessionKey, username, email string, body io.Reader) (authstore.Credential, error) {
	c.logger.Printf("authui: FinishRegistration: starting (key=%s)", truncateKey(sessionKey))

	entry, err := c.loadAndDeleteSession(sessionKey)
	if err != nil {
		c.logger.Printf("authui: FinishRegistration: session error (key=%s): %v", truncateKey(sessionKey), err)
		return authstore.Credential{}, err
	}
	c.logger.Printf("authui: FinishRegistration: session loaded (userID=%s)", string(entry.data.UserID))

	// The user handle stored in the session is the user ID bytes.
	u := &webauthnUser{
		user: authstore.User{
			ID:       string(entry.data.UserID),
			Username: username,
			Email:    email,
		},
		creds: nil,
	}

	r := buildFakeRequest(ctx, body)

	waCred, err := c.wa.FinishRegistration(u, *entry.data, r)
	if err != nil {
		c.logger.Printf("authui: FinishRegistration: webauthn verification failed: %v", err)
		return authstore.Credential{}, fmt.Errorf("authui: finish registration: %w", err)
	}

	c.logger.Printf("authui: FinishRegistration: success (credID=%x)", waCred.ID)

	transports := make([]string, len(waCred.Transport))
	for i, t := range waCred.Transport {
		transports[i] = string(t)
	}

	return authstore.Credential{
		ID:             waCred.ID,
		PublicKey:      waCred.PublicKey,
		SignCount:      waCred.Authenticator.SignCount,
		AAGUID:         waCred.Authenticator.AAGUID,
		Transports:     transports,
		BackupEligible: waCred.Flags.BackupEligible,
		BackupState:    waCred.Flags.BackupState,
		CreatedAt:      time.Now().UTC().Truncate(time.Second),
	}, nil
}

// loadAndDeleteSession retrieves and removes a session entry, returning an error if not found or expired.
func (c *RealCeremony) loadAndDeleteSession(key string) (*sessionEntry, error) {
	val, ok := c.sessions.LoadAndDelete(key)
	if !ok {
		return nil, ErrSessionNotFound
	}
	entry, ok := val.(*sessionEntry)
	if !ok {
		return nil, ErrSessionInvalid
	}
	if time.Now().After(entry.expiresAt) {
		return nil, ErrSessionExpired
	}
	return entry, nil
}

// webauthnUser adapts authstore.User to implement webauthn.User.
type webauthnUser struct {
	user  authstore.User
	creds []authstore.Credential
}

func (u *webauthnUser) WebAuthnID() []byte {
	return []byte(u.user.ID)
}

func (u *webauthnUser) WebAuthnName() string {
	return u.user.Username
}

func (u *webauthnUser) WebAuthnDisplayName() string {
	return u.user.Username
}

func (u *webauthnUser) WebAuthnCredentials() []webauthn.Credential {
	result := make([]webauthn.Credential, len(u.creds))
	for i, c := range u.creds {
		transports := make([]protocol.AuthenticatorTransport, len(c.Transports))
		for j, t := range c.Transports {
			transports[j] = protocol.AuthenticatorTransport(t)
		}
		result[i] = webauthn.Credential{
			ID:        c.ID,
			PublicKey: c.PublicKey,
			Flags: webauthn.CredentialFlags{
				BackupEligible: c.BackupEligible,
				BackupState:    c.BackupState,
			},
			Authenticator: webauthn.Authenticator{
				AAGUID:    c.AAGUID,
				SignCount: c.SignCount,
			},
			Transport: transports,
		}
	}
	return result
}

// buildFakeRequest wraps body in a minimal POST *http.Request with JSON content type.
func buildFakeRequest(ctx context.Context, body io.Reader) *http.Request {
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/", body)
	r.Header.Set("Content-Type", "application/json")
	return r
}

// randomSessionKey generates a cryptographically random 32-byte key encoded as base64.
func randomSessionKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("authui: generating session key: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
