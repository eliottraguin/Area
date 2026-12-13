package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/connections"
)

// OAuthProvider reads the Gmail configuration and returns its consent flow.
// A nil provider means Gmail authorization has not been configured.
func OAuthProvider(getenv func(string) string) (connections.OAuthProvider, error) {
	// #nosec G101 -- These are public OAuth endpoint URLs, not credentials.
	endpoint := oauth2.Endpoint{
		AuthURL:  "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL: "https://oauth2.googleapis.com/token",
	}
	flow, err := oauthflow.New(getenv, Descriptor().ID, "AREA_GOOGLE", endpoint,
		[]string{"https://www.googleapis.com/auth/gmail.readonly"},
		oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"))
	if err != nil || flow == nil {
		return nil, err
	}
	return &oauthProvider{flow}, nil
}

type oauthProvider struct {
	*oauthflow.Flow
}

// HealthURL is Google's OpenID discovery document: /health fetches it to tell
// whether the identity provider answers.
func (p *oauthProvider) HealthURL() string {
	return "https://accounts.google.com/.well-known/openid-configuration"
}

// Gmail needs a refresh token for background access to the mailbox.
func (p *oauthProvider) ExchangeCode(ctx context.Context, state, code string) (*oauth2.Token, error) {
	token, err := p.Flow.ExchangeCode(ctx, state, code)
	if err != nil {
		return nil, err
	}
	if token.RefreshToken == "" {
		return nil, connections.ErrRefreshTokenMissing
	}
	return token, nil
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
	response, err := oauthflow.Client(ctx).Do(request)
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
