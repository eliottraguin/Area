// Package googleoidc authenticates AREA users with Google. Connector consent
// and its access and refresh tokens are managed independently.
package googleoidc

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/identity"
)

const issuer = "https://accounts.google.com"
const HealthURL = issuer + "/.well-known/openid-configuration"

type Provider struct {
	config oauth2.Config
	keys   *oidc.RemoteKeySet
	client *http.Client
}

func New(clientID, secret, callback string) *Provider {
	client := &http.Client{
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), client), "https://www.googleapis.com/oauth2/v3/certs")
	return &Provider{
		client: client,
		config: oauth2.Config{
			ClientID: clientID, ClientSecret: secret, RedirectURL: callback,
			Scopes: []string{oidc.ScopeOpenID, "email"},
			// #nosec G101 -- Google's public OAuth endpoints contain no credentials.
			Endpoint: oauth2.Endpoint{
				AuthURL:   issuer + "/o/oauth2/v2/auth",
				TokenURL:  "https://oauth2.googleapis.com/token",
				AuthStyle: oauth2.AuthStyleInParams,
			},
		},
		keys: keys,
	}
}

func (*Provider) Issuer() string { return issuer }

func (p *Provider) AuthorizationURL(state, nonce, challenge string) string {
	return p.config.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.SetAuthURLParam("code_challenge", challenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"), oauth2.SetAuthURLParam("prompt", "select_account"))
}

// Keep the cache shared, but record fetch failures per verification.
// IDTokenVerifier formats the key set error without preserving its cause.
type verificationKeys struct {
	remote      *oidc.RemoteKeySet
	fetchFailed bool
}

func (k *verificationKeys) VerifySignature(ctx context.Context, raw string) ([]byte, error) {
	payload, err := k.remote.VerifySignature(ctx, raw)
	// go-oidc v3.22 wraps only refresh failures in RemoteKeySet.
	// An invalid signature after a successful refresh has no wrapped error.
	k.fetchFailed = errors.Unwrap(err) != nil
	return payload, err
}

func (p *Provider) Exchange(ctx context.Context, code, verifier string, nonceHash []byte) (identity.VerifiedIdentity, error) {
	ctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, p.client), 10*time.Second)
	defer cancel()
	token, err := p.config.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		var remote *oauth2.RetrieveError
		if errors.As(err, &remote) && remote.ErrorCode == "invalid_grant" {
			return identity.VerifiedIdentity{}, identity.ErrOIDCCallback
		}
		return identity.VerifiedIdentity{}, identity.ErrOIDCProvider
	}
	raw, _ := token.Extra("id_token").(string)
	keys := &verificationKeys{remote: p.keys}
	validator := oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: p.config.ClientID, SupportedSigningAlgs: []string{oidc.RS256}})
	id, err := validator.Verify(ctx, raw)
	if err != nil {
		if keys.fetchFailed {
			return identity.VerifiedIdentity{}, identity.ErrOIDCProvider
		}
		return identity.VerifiedIdentity{}, identity.ErrOIDCCallback
	}
	hash := sha256.Sum256([]byte(id.Nonce))
	if id.Subject == "" || id.Nonce == "" || subtle.ConstantTimeCompare(hash[:], nonceHash) != 1 {
		return identity.VerifiedIdentity{}, identity.ErrOIDCCallback
	}
	var claims struct {
		Email           string `json:"email"`
		Verified        bool   `json:"email_verified"`
		AuthorizedParty string `json:"azp"`
	}
	if err := id.Claims(&claims); err != nil {
		return identity.VerifiedIdentity{}, identity.ErrOIDCCallback
	}
	if (len(id.Audience) > 1 || claims.AuthorizedParty != "") && claims.AuthorizedParty != p.config.ClientID {
		return identity.VerifiedIdentity{}, identity.ErrOIDCCallback
	}
	// go-oidc also accepts Google's historical issuer without the scheme.
	return identity.VerifiedIdentity{Issuer: issuer, Subject: id.Subject, Email: claims.Email, EmailVerified: claims.Verified}, nil
}
