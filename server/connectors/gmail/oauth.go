package gmail

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
)

// OAuthProvider reads the Gmail configuration and returns its consent flow.
// A nil provider means Gmail authorization has not been configured.
func OAuthProvider(getenv func(string) string) (connections.OAuthProvider, error) {
	clientID := getenv("AREA_GOOGLE_CLIENT_ID")
	if clientID == "" {
		return nil, nil
	}
	clientSecret := getenv("AREA_GOOGLE_CLIENT_SECRET")
	if clientSecret == "" {
		return nil, errors.New("AREA_GOOGLE_CLIENT_SECRET is required")
	}
	key, err := base64.StdEncoding.DecodeString(getenv("AREA_OAUTH_STATE_KEY"))
	if err != nil || len(key) != 32 {
		return nil, errors.New("AREA_OAUTH_STATE_KEY must be 32 bytes encoded in base64")
	}
	redirectURL, returnURL := getenv("AREA_GOOGLE_REDIRECT_URL"), getenv("AREA_OAUTH_RETURN_URL")
	if redirectURL == "" || returnURL == "" {
		return nil, errors.New("AREA_GOOGLE_REDIRECT_URL and AREA_OAUTH_RETURN_URL are required")
	}
	var stateKey [32]byte
	copy(stateKey[:], key)
	config := oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		Scopes:       []string{"https://www.googleapis.com/auth/gmail.readonly"},
		// #nosec G101 -- These are public OAuth endpoint URLs, not credentials.
		Endpoint: oauth2.Endpoint{
			AuthURL:   "https://accounts.google.com/o/oauth2/v2/auth",
			TokenURL:  "https://oauth2.googleapis.com/token",
			AuthStyle: oauth2.AuthStyleInParams,
		},
	}
	return &oauthProvider{config: config, returnURL: returnURL, stateKey: stateKey}, nil
}

type oauthProvider struct {
	config    oauth2.Config
	returnURL string
	stateKey  [32]byte
}

func (p *oauthProvider) ReturnURL() string { return p.returnURL }

// HealthURL is Google's OpenID discovery document: /health fetches it to tell
// whether the identity provider answers.
func (p *oauthProvider) HealthURL() string {
	return "https://accounts.google.com/.well-known/openid-configuration"
}

func (p *oauthProvider) AuthorizationURL(state string) string {
	return p.config.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"), oauth2.S256ChallengeOption(p.verifier(state)))
}

func (p *oauthProvider) verifier(state string) string {
	mac := hmac.New(sha256.New, p.stateKey[:])
	_, _ = mac.Write([]byte("area:gmail:pkce:" + state))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// ExchangeCode exchanges the callback code using the original PKCE verifier.
func (p *oauthProvider) ExchangeCode(ctx context.Context, state, code string) (*oauth2.Token, error) {
	if p.config.ClientSecret == "" {
		return nil, errors.New("google OAuth client secret is not configured")
	}
	token, err := p.config.Exchange(ctx, code, oauth2.VerifierOption(p.verifier(state)))
	if err != nil {
		return nil, err
	}
	if token.RefreshToken == "" {
		return nil, connections.ErrRefreshTokenMissing
	}
	return token, nil
}

// RefreshToken renews an expired grant with Google's token endpoint.
func (p *oauthProvider) RefreshToken(ctx context.Context, token *oauth2.Token) (*oauth2.Token, error) {
	return p.config.TokenSource(ctx, token).Token()
}

// RevokeToken removes the Google project's grant for this account.
func (p *oauthProvider) RevokeToken(ctx context.Context, token *oauth2.Token) error {
	value := token.RefreshToken
	if value == "" {
		value = token.AccessToken
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/revoke", strings.NewReader(url.Values{"token": {value}}.Encode()))
	if err != nil {
		return errors.New("create Google revocation request")
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := http.DefaultClient
	if configured, ok := ctx.Value(oauth2.HTTPClient).(*http.Client); ok && configured != nil {
		client = configured
	}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("google revocation request failed")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusBadRequest {
		var body struct {
			Error string `json:"error"`
		}
		if json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&body) == nil && body.Error == "invalid_token" {
			return nil
		}
	}
	if response.StatusCode != http.StatusOK {
		return errors.New("google rejected revocation")
	}
	return nil
}
