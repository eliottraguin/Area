package main

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/identity"
	"github.com/eliottraguin/area/server/internal/identity/googleoidc"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

func configuredOIDC(pool *pgxpool.Pool, getenv func(string) string) (*identity.OIDC, error) {
	google := googleoidc.LoadConfig(getenv)
	web := getenv("AREA_OIDC_WEB_RETURN_URL")
	native := getenv("AREA_OIDC_NATIVE_RETURN_URL")
	encoded := getenv("AREA_OIDC_STATE_KEY")
	if google.Empty() && web == "" && native == "" && encoded == "" {
		return nil, nil
	}
	if err := google.Validate(getenv("AREA_TRUST_PROXY_HEADERS") == "true"); err != nil {
		return nil, err
	}
	if !identity.ValidOIDCURL(web, "") || native != "area://oauth/callback" {
		return nil, errors.New("invalid OIDC web or native return URL")
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, errors.New("AREA_OIDC_STATE_KEY must be 32 bytes encoded in base64")
	}
	return identity.NewOIDC(pool, googleoidc.New(google.ClientID, google.Secret, google.Callback), [32]byte(key), google.Callback, web, native)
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
