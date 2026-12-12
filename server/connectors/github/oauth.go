package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"
	ghoauth "golang.org/x/oauth2/github"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/connections"
)

const repositoryScope = "public_repo"

// OAuthProvider connects a GitHub OAuth App to an existing AREA account.
func OAuthProvider(getenv func(string) string) (connections.OAuthProvider, error) {
	flow, err := oauthflow.New(getenv, Descriptor().ID, "AREA_GITHUB", ghoauth.Endpoint, []string{repositoryScope})
	if err != nil || flow == nil {
		return nil, err
	}
	return &oauthProvider{flow}, nil
}

type oauthProvider struct {
	*oauthflow.Flow
}

// This public endpoint does not consume GitHub's REST API quota.
func (p *oauthProvider) HealthURL() string { return "https://api.github.com/rate_limit" }

func (p *oauthProvider) ExchangeCode(ctx context.Context, state, code string) (*oauth2.Token, error) {
	token, err := p.Flow.ExchangeCode(ctx, state, code)
	if err != nil {
		return nil, connections.ErrCodeExchange
	}
	// GitHub normalizes public_repo to repo when a broader grant already exists.
	scopes, _ := token.Extra("scope").(string)
	for _, scope := range strings.FieldsFunc(scopes, func(r rune) bool { return r == ',' || r == ' ' }) {
		if scope == repositoryScope || scope == "repo" {
			return token, nil
		}
	}
	// Do not keep a token that cannot be used for repository reactions.
	if err := p.RevokeToken(ctx, token); err != nil {
		return nil, err
	}
	return nil, connections.ErrCodeExchange
}

// OAuth Apps can issue either long-lived tokens or rotating token pairs.
func (p *oauthProvider) RefreshToken(ctx context.Context, token *oauth2.Token) (*oauth2.Token, error) {
	refreshed, err := p.Flow.RefreshToken(ctx, token)
	var providerErr *oauth2.RetrieveError
	if errors.As(err, &providerErr) && (providerErr.ErrorCode == "bad_refresh_token" || providerErr.ErrorCode == "invalid_grant") {
		return nil, connections.ErrReconnectRequired
	}
	if err != nil {
		return nil, connections.ErrTokenRefresh
	}
	return refreshed, nil
}

// RevokeToken targets just this token. Deleting the entire application grant
// would also disconnect other sessions using the same GitHub account.
func (p *oauthProvider) RevokeToken(ctx context.Context, token *oauth2.Token) error {
	status, err := p.tokenRequest(ctx, http.MethodDelete, token.AccessToken)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusNoContent:
		return nil
	case http.StatusNotFound, http.StatusUnprocessableEntity:
		// Only the check endpoint documents 404 as an invalid token.
		status, err = p.tokenRequest(ctx, http.MethodPost, token.AccessToken)
		if err == nil && status == http.StatusNotFound {
			return nil
		}
	}
	return connections.ErrRevocationFailed
}

func (p *oauthProvider) tokenRequest(ctx context.Context, method, accessToken string) (int, error) {
	endpoint := "https://api.github.com/applications/" + url.PathEscape(p.Config.ClientID) + "/token"
	body, err := json.Marshal(map[string]string{"access_token": accessToken})
	if err != nil {
		return 0, connections.ErrRevocationFailed
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, connections.ErrRevocationFailed
	}
	req.SetBasicAuth(p.Config.ClientID, p.Config.ClientSecret)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	res, err := oauthflow.Client(ctx).Do(req)
	if err != nil {
		return 0, connections.ErrRevocationFailed
	}
	defer res.Body.Close()
	return res.StatusCode, nil
}
