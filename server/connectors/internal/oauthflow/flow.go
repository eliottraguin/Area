// Package oauthflow shares the web authorization code flow between connectors.
package oauthflow

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"

	"golang.org/x/oauth2"
)

type Flow struct {
	Config    oauth2.Config
	service   string
	returnURL string
	stateKey  [32]byte
	options   []oauth2.AuthCodeOption
}

// New returns nil when the connector is disabled. Credentials are sent in the
// form for these providers, so oauth2 never retries a single-use code to probe
// the endpoint's authentication style.
func New(getenv func(string) string, service, prefix string, endpoint oauth2.Endpoint, scopes []string, options ...oauth2.AuthCodeOption) (*Flow, error) {
	clientID := getenv(prefix + "_CLIENT_ID")
	if clientID == "" {
		return nil, nil
	}
	secret := getenv(prefix + "_CLIENT_SECRET")
	if secret == "" {
		return nil, fmt.Errorf("%s_CLIENT_SECRET is required", prefix)
	}
	key, err := base64.StdEncoding.DecodeString(getenv("AREA_OAUTH_STATE_KEY"))
	if err != nil || len(key) != 32 {
		return nil, errors.New("AREA_OAUTH_STATE_KEY must be 32 bytes encoded in base64")
	}
	redirectURL, returnURL := getenv(prefix+"_REDIRECT_URL"), getenv("AREA_OAUTH_RETURN_URL")
	if redirectURL == "" || returnURL == "" {
		return nil, fmt.Errorf("%s_REDIRECT_URL and AREA_OAUTH_RETURN_URL are required", prefix)
	}
	if endpoint.AuthStyle == oauth2.AuthStyleAutoDetect {
		endpoint.AuthStyle = oauth2.AuthStyleInParams
	}
	return &Flow{
		Config: oauth2.Config{
			ClientID:     clientID,
			ClientSecret: secret,
			RedirectURL:  redirectURL,
			Endpoint:     endpoint,
			Scopes:       scopes,
		},
		service:   service,
		returnURL: returnURL,
		stateKey:  [32]byte(key),
		options:   options,
	}, nil
}

func (f *Flow) ReturnURL() string { return f.returnURL }

func (f *Flow) verifier(state string) string {
	mac := hmac.New(sha256.New, f.stateKey[:])
	_, _ = mac.Write([]byte("area:" + f.service + ":pkce:" + state))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Verifier returns the PKCE verifier for providers with a custom token response.
func (f *Flow) Verifier(state string) string { return f.verifier(state) }

func (f *Flow) AuthorizationURL(state string) string {
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(f.verifier(state))}
	return f.Config.AuthCodeURL(state, append(opts, f.options...)...)
}

func (f *Flow) ExchangeCode(ctx context.Context, state, code string) (*oauth2.Token, error) {
	return f.Config.Exchange(withClient(ctx), code, oauth2.VerifierOption(f.verifier(state)))
}

func (f *Flow) RefreshToken(ctx context.Context, token *oauth2.Token) (*oauth2.Token, error) {
	return f.Config.TokenSource(withClient(ctx), token).Token()
}

func withClient(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, Client(ctx))
}

// Client keeps codes, secrets and tokens on the configured endpoint even if
// the provider responds with a redirect that would replay the request body.
func Client(ctx context.Context) *http.Client {
	client, _ := ctx.Value(oauth2.HTTPClient).(*http.Client)
	if client == nil {
		client = http.DefaultClient
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}
