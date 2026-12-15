package main

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/identity"
	"github.com/eliottraguin/area/server/internal/identity/googleoidc"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

func configuredOIDC(pool *pgxpool.Pool, getenv func(string) string) (*identity.OIDC, error) {
	clientID := getenv("AREA_OIDC_GOOGLE_CLIENT_ID")
	secret := getenv("AREA_OIDC_GOOGLE_CLIENT_SECRET")
	callback := getenv("AREA_OIDC_GOOGLE_REDIRECT_URL")
	web := getenv("AREA_OIDC_WEB_RETURN_URL")
	native := getenv("AREA_OIDC_NATIVE_RETURN_URL")
	encoded := getenv("AREA_OIDC_STATE_KEY")
	if clientID == "" && secret == "" && callback == "" && web == "" && native == "" && encoded == "" {
		return nil, nil
	}
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(secret) == "" {
		return nil, errors.New("missing client ID or secret for Google OIDC")
	}
	path := "/oidc/google/callback"
	if getenv("AREA_TRUST_PROXY_HEADERS") == "true" {
		path = "/api" + path
	}
	if !validOIDCURL(callback, path) {
		return nil, errors.New("invalid AREA_OIDC_GOOGLE_REDIRECT_URL")
	}
	if !validOIDCURL(web, "") || native != "area://oauth/callback" {
		return nil, errors.New("invalid OIDC web or native return URL")
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, errors.New("AREA_OIDC_STATE_KEY must be 32 bytes encoded in base64")
	}
	return identity.NewOIDC(pool, googleoidc.New(clientID, secret, callback), [32]byte(key), callback, web, native)
}

func validOIDCURL(raw, requiredPath string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#\\") {
		return false
	}
	if requiredPath != "" && u.EscapedPath() != requiredPath {
		return false
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	return u.Scheme == "https" || (u.Scheme == "http" && local)
}

func oidcHealth(discoveryURL string) health.Check {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return health.Check{Name: "provider:google-oidc", Optional: true,
		Run: health.Cached(health.HTTPReachable(client, discoveryURL), providerHealthTTL, health.DefaultTimeout)}
}

func cleanupOIDC(ctx context.Context, service *identity.OIDC, logger *slog.Logger) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := service.Cleanup(run)
			cancel()
			if err != nil && ctx.Err() == nil {
				logger.Warn("OIDC cleanup failed")
			}
		}
	}
}
