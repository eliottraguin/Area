package main

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/identity"
	"github.com/eliottraguin/area/server/internal/identity/oidcproviders"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

type oidcRuntime struct {
	*identity.OIDC
	checks []health.Check
}

func configuredOIDC(pool *pgxpool.Pool, getenv func(string) string) (*oidcRuntime, error) {
	providers, err := oidcproviders.Load(getenv, getenv("AREA_TRUST_PROXY_HEADERS") == "true")
	if err != nil {
		return nil, err
	}
	web := getenv("AREA_OIDC_WEB_RETURN_URL")
	native := getenv("AREA_OIDC_NATIVE_RETURN_URL")
	encoded := getenv("AREA_OIDC_STATE_KEY")
	if len(providers) == 0 && web == "" && native == "" && encoded == "" {
		return nil, nil
	}
	if len(providers) == 0 {
		return nil, errors.New("missing OIDC provider configuration")
	}
	if !identity.ValidOIDCURL(web, "") || native != "area://oauth/callback" {
		return nil, errors.New("invalid OIDC web or native return URL")
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, errors.New("AREA_OIDC_STATE_KEY must be 32 bytes encoded in base64")
	}
	service, err := identity.NewOIDC(pool, [32]byte(key), web, native, providers...)
	if err != nil {
		return nil, err
	}
	runtime := &oidcRuntime{OIDC: service}
	for _, p := range providers {
		discovery := strings.TrimSuffix(p.Provider.Issuer(), "/") + "/.well-known/openid-configuration"
		runtime.checks = append(runtime.checks, oidcHealth(p.ID, discovery))
	}
	return runtime, nil
}

func oidcHealth(id, discoveryURL string) health.Check {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return health.Check{Name: "provider:" + id + "-oidc", Optional: true,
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
