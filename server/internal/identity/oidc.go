package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

const (
	flowLifetime  = 10 * time.Minute
	codeLifetime  = time.Minute
	proofLifetime = 5 * time.Minute
	recentLogin   = 5 * time.Minute
)

var verifierPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

func validChallenge(value string) bool {
	if len(value) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(raw) == sha256.Size
}

type OIDC struct {
	pool      *pgxpool.Pool
	providers map[string]*OIDCFlow
	callbacks map[string]string
	cipher    cipher.AEAD

	destinations map[string]string
}

// OIDCRegistration binds a public route to a trusted provider and callback.
type OIDCRegistration struct {
	ID       string
	Provider OIDCProvider
	Callback string
}

// OIDCFlow handles the provider-specific part of a sign-in or link attempt.
type OIDCFlow struct {
	*OIDC
	provider OIDCProvider
	callback string
}

var providerID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// NewOIDC uses the deployment web URL and the fixed Android deep link. Requests select a
// client by name and can never supply an arbitrary redirect target.
func NewOIDC(pool *pgxpool.Pool, key [32]byte, web string, registrations ...OIDCRegistration) (*OIDC, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	service := &OIDC{
		pool: pool, cipher: aead, destinations: map[string]string{"web": web, "native": "area://oauth/callback"},
		providers: make(map[string]*OIDCFlow), callbacks: make(map[string]string),
	}
	for _, r := range registrations {
		if !providerID.MatchString(r.ID) || r.Provider == nil || r.Provider.Issuer() == "" || r.Callback == "" {
			return nil, errors.New("invalid OIDC provider registration")
		}
		issuer := r.Provider.Issuer()
		if service.providers[r.ID] != nil || service.callbacks[issuer] != "" {
			return nil, errors.New("duplicate OIDC provider ID or issuer")
		}
		service.providers[r.ID] = &OIDCFlow{OIDC: service, provider: r.Provider, callback: r.Callback}
		service.callbacks[issuer] = r.Callback
	}
	return service, nil
}

// Provider returns nil for disabled or unknown providers.
func (o *OIDC) Provider(id string) *OIDCFlow {
	if o == nil {
		return nil
	}
	return o.providers[id]
}

func (o *OIDCFlow) Issuer() string { return o.provider.Issuer() }

func (o *OIDCFlow) CallbackURI() string { return o.callback }

// Start binds authenticated link attempts to the exact session that started
// them. The request handle is only usable once in the system browser.
func (o *OIDCFlow) Start(ctx context.Context, client, challenge, token string) (string, error) {
	dest, ok := o.destinations[client]
	if !ok || !validChallenge(challenge) {
		return "", ErrOIDCProof
	}
	intent := "signin"
	var sessionID *string
	if token != "" {
		id, _, err := recentSession(ctx, o.pool, token)
		if err != nil {
			return "", err
		}
		sessionID = &id
		intent = "link"
	}
	handle := rand.Text()
	_, err := o.pool.Exec(ctx, `
		INSERT INTO oidc_flows
		(request_hash, issuer, intent, session_id, client, client_challenge, return_uri, callback_uri, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now() + $9::interval)
	`,
		digest(handle), o.provider.Issuer(), intent, sessionID, client, challenge, dest, o.callback, flowLifetime)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(o.callback, "/callback") + "/authorize?request=" + handle, nil
}

type BrowserAuthorization struct {
	Location, State, Cookie string
}

func (o *OIDCFlow) Authorize(ctx context.Context, handle string) (BrowserAuthorization, error) {
	state, nonce, cookie := rand.Text(), rand.Text(), rand.Text()
	verifier := oauth2.GenerateVerifier()
	// #nosec G407 -- NewGCMWithRandomNonce generates the nonce and requires nil here.
	encrypted := o.cipher.Seal(nil, nil, []byte(verifier), digest(state))
	tag, err := o.pool.Exec(ctx, `
		UPDATE oidc_flows SET request_hash = NULL, state_hash = $2, nonce_hash = $3,
		    browser_proof_hash = $4, provider_verifier_ciphertext = $5
		WHERE request_hash = $1 AND issuer = $6 AND callback_uri = $7 AND expires_at > clock_timestamp()
	`,
		digest(handle), digest(state), digest(nonce), digest(cookie), encrypted, o.provider.Issuer(), o.callback)
	if err != nil {
		return BrowserAuthorization{}, err
	}
	if tag.RowsAffected() != 1 {
		return BrowserAuthorization{}, ErrOIDCCallback
	}
	return BrowserAuthorization{
		Location: o.provider.AuthorizationURL(state, nonce, oauth2.S256ChallengeFromVerifier(verifier)),
		State:    state, Cookie: cookie,
	}, nil
}

// Callback consumes state before any network call. A failed exchange must
// restart authorization, even when the provider's response was lost.
func (o *OIDCFlow) Callback(ctx context.Context, state, cookie, code string) (string, error) {
	if state == "" || cookie == "" {
		return "", ErrOIDCCallback
	}
	var id, client, dest string
	var encrypted, nonce []byte
	err := o.pool.QueryRow(ctx, `
		UPDATE oidc_flows SET consumed_at = clock_timestamp()
		WHERE state_hash = $1 AND browser_proof_hash = $2 AND issuer = $3 AND callback_uri = $4
		  AND expires_at > clock_timestamp() AND consumed_at IS NULL
		RETURNING id::text, client, return_uri, provider_verifier_ciphertext, nonce_hash
	`,
		digest(state), digest(cookie), o.provider.Issuer(), o.callback).Scan(&id, &client, &dest, &encrypted, &nonce)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrOIDCCallback
	}
	if err != nil {
		return "", err
	}
	if o.destinations[client] != dest {
		return "", ErrOIDCCallback
	}
	if code == "" {
		return dest + "?error=access_denied", nil
	}
	verifier, err := o.cipher.Open(nil, nil, encrypted, digest(state))
	if err != nil {
		return "", ErrOIDCCallback
	}
	user, err := o.provider.Exchange(ctx, code, string(verifier), nonce)
	if err != nil {
		return "", err
	}
	if user.Issuer != o.provider.Issuer() || user.Subject == "" {
		return "", ErrOIDCCallback
	}
	ticket, _, err := saveTicket(ctx, o.pool, id, "exchange", user, codeLifetime)
	if err != nil {
		return "", err
	}
	return dest + "?code=" + url.QueryEscape(ticket), nil
}

type OIDCResult struct {
	Status       string
	Session      *AuthenticatedSession
	Proof, Email string
	ExpiresAt    time.Time
}

// Exchange returns a session only for a known sign-in. A link intent can
// never log the browser into a different account.
func (o *OIDC) Exchange(ctx context.Context, code, verifier string) (OIDCResult, error) {
	var result OIDCResult
	err := pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) error {
		ticket, err := o.consume(ctx, tx, code, verifier, "exchange")
		if err != nil {
			return err
		}
		if ticket.SessionID == nil {
			account, err := externalAccount(ctx, tx, ticket.VerifiedIdentity)
			if err != nil {
				return err
			}
			if account != nil {
				session, err := issueSession(ctx, tx, *account, time.Now().UTC())
				if err != nil {
					return err
				}
				result = OIDCResult{Status: "authenticated", Session: &session}
				return nil
			}
		}
		if !verifiedAddress(ticket.VerifiedIdentity) {
			return ErrOIDCEmail
		}
		owner, err := emailOwner(ctx, tx, ticket.Email)
		if err != nil {
			return err
		}
		purpose, status := "choice", "account_choice_required"
		if owner != "" || ticket.SessionID != nil {
			purpose, status = "link", "account_link_required"
		}
		proof, expires, err := saveTicket(ctx, tx, ticket.FlowID, purpose, ticket.VerifiedIdentity, proofLifetime)
		if err != nil {
			return err
		}
		result = OIDCResult{Status: status, Email: ticket.Email, Proof: proof, ExpiresAt: expires}
		return nil
	})
	if err != nil {
		return OIDCResult{}, err
	}
	return result, nil
}
