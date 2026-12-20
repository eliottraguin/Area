package identity

import (
	"context"
	"crypto/sha256"
	"errors"
)

// OIDCProvider must check the ID token and the SHA-256 digest of its nonce.
// The application never receives provider credentials.
type OIDCProvider interface {
	Issuer() string
	AuthorizationURL(state, nonce, challenge string) string
	Exchange(ctx context.Context, code, verifier string, nonceHash []byte) (VerifiedIdentity, error)
}

type VerifiedIdentity struct {
	Issuer, Subject, Email string
	EmailVerified          bool
}

var (
	ErrOIDCCallback   = errors.New("invalid_oidc_callback")
	ErrOIDCProvider   = errors.New("oidc_provider_error")
	ErrOIDCProof      = errors.New("invalid_oidc_proof")
	ErrOIDCEmail      = errors.New("oidc_email_unverified")
	ErrOIDCRecent     = errors.New("reauthentication_required")
	ErrIdentityLinked = errors.New("identity_already_linked")
	ErrProviderLinked = errors.New("provider_already_linked")
	ErrLinkRequired   = errors.New("account_link_required")
	ErrOIDCExpired    = errors.New("oidc_flow_expired")
)

func digest(value string) []byte {
	h := sha256.Sum256([]byte(value))
	return h[:]
}
