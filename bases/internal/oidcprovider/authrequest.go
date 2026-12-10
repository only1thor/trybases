package oidcprovider

import (
	"time"

	"github.com/zitadel/oidc/v3/pkg/oidc"
)

// authRequest is the in-memory representation of an OIDC authorization request.
// It implements op.AuthRequest and is stored until the code is exchanged.
type authRequest struct {
	id           string
	clientID     string
	redirectURI  string
	scopes       []string
	state        string
	nonce        string
	responseType oidc.ResponseType
	challenge    *oidc.CodeChallenge

	// Set by CompleteLogin after the user authenticates.
	userID   string
	authTime time.Time
	done     bool
}

func (a *authRequest) GetID() string              { return a.id }
func (a *authRequest) GetACR() string             { return "" }
func (a *authRequest) GetAMR() []string           { return []string{"passkey"} }
func (a *authRequest) GetAudience() []string      { return []string{a.clientID} }
func (a *authRequest) GetAuthTime() time.Time     { return a.authTime }
func (a *authRequest) GetClientID() string        { return a.clientID }
func (a *authRequest) GetCodeChallenge() *oidc.CodeChallenge { return a.challenge }
func (a *authRequest) GetNonce() string           { return a.nonce }
func (a *authRequest) GetRedirectURI() string     { return a.redirectURI }
func (a *authRequest) GetResponseType() oidc.ResponseType { return a.responseType }
func (a *authRequest) GetResponseMode() oidc.ResponseMode { return "" }
func (a *authRequest) GetScopes() []string        { return a.scopes }
func (a *authRequest) GetState() string           { return a.state }
func (a *authRequest) GetSubject() string         { return a.userID }
func (a *authRequest) Done() bool                 { return a.done }
