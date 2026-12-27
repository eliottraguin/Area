package slack

import (
	"context"
	"errors"
	"strings"
	"time"

	slackapi "github.com/slack-go/slack"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/connections"
)

const userScopes = "chat:write,channels:history,groups:history"

// oauthProvider requests a user grant, so messages are sent as the member who
// authorized AREA.
type oauthProvider struct{ *oauthflow.Flow }

func OAuthProvider(getenv func(string) string) (connections.OAuthProvider, error) {
	provider, err := newOAuthProvider(getenv)
	if err != nil || provider == nil {
		return nil, err
	}
	return provider, nil
}

func newOAuthProvider(getenv func(string) string) (*oauthProvider, error) {
	// #nosec G101 -- Slack's public OAuth endpoints are not credentials.
	flow, err := oauthflow.New(getenv, "slack", "AREA_SLACK", oauth2.Endpoint{
		AuthURL:  "https://slack.com/oauth/v2/authorize",
		TokenURL: "https://slack.com/api/oauth.v2.access",
	}, nil, oauth2.SetAuthURLParam("user_scope", userScopes))
	if err != nil || flow == nil {
		return nil, err
	}
	return &oauthProvider{Flow: flow}, nil
}

func (p *oauthProvider) ExchangeCode(ctx context.Context, state, code string) (*oauth2.Token, error) {
	r, err := slackapi.GetOAuthV2ResponseContext(ctx, oauthflow.Client(ctx), p.Config.ClientID,
		p.Config.ClientSecret, code, p.Config.RedirectURL, slackapi.OAuthOptionCodeVerifier(p.Verifier(state)))
	if err != nil || r == nil || !r.Ok || r.Team.ID == "" || r.AuthedUser.ID == "" ||
		r.AuthedUser.AccessToken == "" || r.AuthedUser.RefreshToken == "" || r.AuthedUser.ExpiresIn <= 0 {
		return nil, connections.ErrCodeExchange
	}
	if !hasUserScopes(r.AuthedUser.Scope) {
		return nil, connections.ErrInsufficientScope
	}
	token := &oauth2.Token{AccessToken: r.AuthedUser.AccessToken, TokenType: "Bearer",
		RefreshToken: r.AuthedUser.RefreshToken, Expiry: time.Now().Add(time.Duration(r.AuthedUser.ExpiresIn) * time.Second)}
	return connections.WithSharedIdentity(token, connections.SharedIdentity{Tenant: r.Team.ID, Subject: r.AuthedUser.ID}), nil
}

func hasUserScopes(granted string) bool {
	scopes := make(map[string]bool)
	for _, scope := range strings.Split(granted, ",") {
		scopes[strings.TrimSpace(scope)] = true
	}
	for _, scope := range strings.Split(userScopes, ",") {
		if !scopes[scope] {
			return false
		}
	}
	return true
}

func (p *oauthProvider) RefreshToken(ctx context.Context, token *oauth2.Token) (*oauth2.Token, error) {
	if token == nil || token.RefreshToken == "" {
		return nil, connections.ErrReconnectRequired
	}
	r, err := slackapi.RefreshOAuthV2TokenContext(ctx, oauthflow.Client(ctx), p.Config.ClientID,
		p.Config.ClientSecret, token.RefreshToken)
	var slackErr slackapi.SlackErrorResponse
	if errors.As(err, &slackErr) {
		switch slackErr.Err {
		case "invalid_refresh_token", "token_revoked", "invalid_auth", "account_inactive":
			return nil, connections.ErrReconnectRequired
		}
	}
	if err != nil || r == nil || !r.Ok || r.AccessToken == "" || r.RefreshToken == "" || r.ExpiresIn <= 0 {
		return nil, connections.ErrTokenRefresh
	}
	return &oauth2.Token{AccessToken: r.AccessToken, TokenType: "Bearer", RefreshToken: r.RefreshToken,
		Expiry: time.Now().Add(time.Duration(r.ExpiresIn) * time.Second)}, nil
}

// RevokeToken revokes only the current access token, leaving the app installed.
func (p *oauthProvider) RevokeToken(ctx context.Context, token *oauth2.Token) error {
	if token == nil || token.AccessToken == "" {
		return connections.ErrRevocationFailed
	}
	client := slackapi.New(token.AccessToken, slackapi.OptionHTTPClient(oauthflow.Client(ctx)))
	r, err := client.SendAuthRevokeContext(ctx, token.AccessToken)
	var slackErr slackapi.SlackErrorResponse
	if errors.As(err, &slackErr) && (slackErr.Err == "token_revoked" || slackErr.Err == "token_expired") {
		return nil
	}
	if err != nil || r == nil || !r.Ok || !r.Revoked {
		return connections.ErrRevocationFailed
	}
	return nil
}
