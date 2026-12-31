// Command area runs the AREA application server.
//
//	area api          serve the HTTP API
//	area worker       work the River job queue
//	area migrate up   apply the database schema (run once before api and worker)
//	area healthcheck  probe a running api or worker (used by container health checks)
//	area version      print the build information
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/identity"
	"github.com/eliottraguin/area/server/internal/platform/buildinfo"
	"github.com/eliottraguin/area/server/internal/platform/confirmation"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/health"
	"github.com/eliottraguin/area/server/internal/worker"
)

const usage = "usage: area <api|worker|migrate up|healthcheck|version>"

func main() {
	if len(os.Args) < 2 {
		_, _ = fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch os.Args[1] {
	case "api":
		err = runAPI(ctx, logger)
	case "worker":
		err = runWorker(ctx, logger)
	case "migrate":
		err = runMigrate(ctx, logger, os.Args[2:])
	case "healthcheck":
		err = runHealthcheck(ctx)
	case "version":
		info := buildinfo.Get()
		_, err = fmt.Fprintf(os.Stdout, "%s %s\n", info.Version, info.Commit)
	default:
		_, _ = fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		logger.Error("area stopped", "command", os.Args[1], "error", err)
		os.Exit(1)
	}
}

// runMigrate applies the schema as the migrate role. It is the only command
// that needs AREA_DATABASE_MIGRATE_URL; api and worker never see it.
func runMigrate(ctx context.Context, logger *slog.Logger, args []string) error {
	if len(args) != 1 || args[0] != "up" {
		return errors.New("usage: area migrate up")
	}
	url, err := database.MigrateURL()
	if err != nil {
		return err
	}
	return database.MigrateUp(ctx, url, database.RuntimeRole(), logger)
}

func httpAddr() string {
	if addr := os.Getenv("AREA_HTTP_ADDR"); addr != "" {
		return addr
	}
	return ":8080"
}

func runAPI(ctx context.Context, logger *slog.Logger) error {
	catalogue, err := connectors.EnabledCatalogue(os.Getenv)
	if err != nil {
		return err
	}
	server := api.NewServer(health.NewChecker(), catalogue, logger)
	if url := os.Getenv("AREA_DATABASE_URL"); url != "" {
		startupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		pool, err := database.Open(startupCtx, url)
		cancel()
		if err != nil {
			return errors.New("open runtime database for the API")
		}
		defer pool.Close()
		enqueue, err := worker.NewConfirmationEnqueuer(pool)
		if err != nil {
			return err
		}
		runtime, err := connectors.WorkflowConfig(pool, os.Getenv)
		if err != nil {
			return err
		}
		runtimeOIDC, err := configuredOIDC(pool, os.Getenv)
		if err != nil {
			return err
		}
		checks := healthChecks(pool, runtime.OAuthProviders)
		var oidc *identity.OIDC
		if runtimeOIDC != nil {
			oidc = runtimeOIDC.OIDC
			checks = append(checks, runtimeOIDC.checks...)
			cleanupCtx, stop := context.WithCancel(ctx)
			defer stop()
			go cleanupOIDC(cleanupCtx, oidc, logger)
		}
		checker := health.NewChecker(checks...)
		server = api.NewServer(checker, catalogue, logger).WithAccounts(pool, enqueue).WithOIDC(oidc).
			WithWorkflows(pool).WithWorkflowPollers(runtime.Pollers).
			WithModelPreview(runtime.ModelPreview).
			WithTrustedProxyHeaders(os.Getenv("AREA_TRUST_PROXY_HEADERS") == "true")
		server.WithKeyServices(connectors.KeyServices())
		// Zero when nothing on this instance stores a grant.
		if runtime.OAuthTokenKey != ([32]byte{}) {
			server.WithOAuthTokenKey(runtime.OAuthTokenKey)
		}
		for serviceID, provider := range runtime.OAuthProviders {
			server.WithOAuthProvider(serviceID, provider)
		}
	} else if oidc, err := configuredOIDC(nil, os.Getenv); err != nil {
		return err
	} else if oidc != nil {
		return errors.New("missing AREA_DATABASE_URL for OIDC sign-in")
	}
	return serve(ctx, logger, "api", server.Handler())
}

// providerHealthTTL bounds how often /health calls each identity provider,
// however often it is requested.
const providerHealthTTL = 30 * time.Second

// healthChecks lists what GET /health reports: PostgreSQL and the worker are
// required, since without them no workflow runs; an identity provider is
// optional, since only sign-in and connecting that service depend on it.
func healthChecks(pool *pgxpool.Pool, providers map[string]connections.OAuthProvider) []health.Check {
	checks := []health.Check{
		{Name: "database", Run: pool.Ping},
		{Name: "worker", Run: worker.HeartbeatCheck(pool, worker.HeartbeatMaxAge)},
	}
	client := &http.Client{
		// Never follow a redirect: the URL is the provider's fixed document.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for _, serviceID := range slices.Sorted(maps.Keys(providers)) {
		target, ok := providers[serviceID].(interface{ HealthURL() string })
		if !ok {
			continue
		}
		checks = append(checks, health.Check{
			Name:     "provider:" + serviceID,
			Optional: true,
			Run:      health.Cached(health.HTTPReachable(client, target.HealthURL()), providerHealthTTL, health.DefaultTimeout),
		})
	}
	return checks
}

// runWorker works the job queue as the runtime role. It also serves GET
// /health on AREA_HTTP_ADDR, so `area healthcheck` probes both roles alike;
// the port is never published.
func runWorker(ctx context.Context, logger *slog.Logger) error {
	url, err := database.RuntimeURL()
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()

	mailer, err := confirmationMailer()
	if err != nil {
		return err
	}
	key, err := confirmationKey(os.Getenv("AREA_CONFIRMATION_KEY"))
	if err != nil {
		return err
	}
	enqueue, err := worker.NewConfirmationEnqueuer(pool)
	if err != nil {
		return err
	}
	if err := identity.AdoptConfirmationDeliveries(ctx, pool, enqueue); err != nil {
		return fmt.Errorf("adopt pending confirmation deliveries: %w", err)
	}
	runs, err := connectors.WorkflowConfig(pool, os.Getenv)
	if err != nil {
		return err
	}
	maxWorkers, err := workerConcurrency(os.Getenv("AREA_WORKER_CONCURRENCY"))
	if err != nil {
		return err
	}
	client, err := worker.NewClient(pool, logger, key, mailer.Send, runs.Config, runs.Pollers, maxWorkers)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		pingCtx, cancel := context.WithTimeout(r.Context(), health.DefaultTimeout)
		defer cancel()
		if err := pool.Ping(pingCtx); err != nil {
			http.Error(w, "database unreachable", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok\n")
	})

	// The worker and its health endpoint stop together: whichever ends first
	// cancels the other.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	healthErr := make(chan error, 1)
	go func() {
		healthErr <- serve(ctx, logger, "worker health", mux)
		cancel()
	}()
	go worker.Heartbeat(ctx, pool, logger, worker.HeartbeatInterval)
	go worker.PollHeartbeat(ctx, pool, logger, worker.HeartbeatInterval, runs.Pollers)
	logger.Info("worker started", "max_workers", maxWorkers)
	runErr := worker.Run(ctx, client)
	cancel()
	return errors.Join(runErr, <-healthErr)
}

// serve runs handler on AREA_HTTP_ADDR until ctx is done, then shuts down.
func serve(ctx context.Context, logger *slog.Logger, name string, handler http.Handler) error {
	srv := &http.Server{
		Addr:              httpAddr(),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		// Bounds slow request bodies too; large enough for webhook payloads.
		ReadTimeout: 30 * time.Second,
		IdleTimeout: 120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		info := buildinfo.Get()
		logger.Info(name+" listening", "addr", srv.Addr, "version", info.Version, "commit", info.Commit)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errCh; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// maxWorkerConcurrency keeps a mistyped value from flooding the database and
// the providers.
const maxWorkerConcurrency = 100

// workerConcurrency reads how many runs the worker executes at a time.
func workerConcurrency(value string) (int, error) {
	if value == "" {
		return worker.DefaultMaxWorkers, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > maxWorkerConcurrency {
		return 0, fmt.Errorf("AREA_WORKER_CONCURRENCY must be a number from 1 to %d", maxWorkerConcurrency)
	}
	return n, nil
}

func confirmationKey(value string) ([32]byte, error) {
	var key [32]byte
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(raw) != len(key) {
		return key, errors.New("AREA_CONFIRMATION_KEY must be 32 bytes encoded in base64")
	}
	copy(key[:], raw)
	return key, nil
}

func confirmationMailer() (confirmation.SMTP, error) {
	mailer := confirmation.SMTP{
		Address:  os.Getenv("AREA_SMTP_ADDR"),
		From:     os.Getenv("AREA_SMTP_FROM"),
		Username: os.Getenv("AREA_SMTP_USERNAME"),
		Password: os.Getenv("AREA_SMTP_PASSWORD"),
	}
	if value := os.Getenv("AREA_SMTP_ALLOW_PLAINTEXT"); value != "" {
		allowed, err := strconv.ParseBool(value)
		if err != nil {
			return confirmation.SMTP{}, errors.New("AREA_SMTP_ALLOW_PLAINTEXT must be true or false")
		}
		mailer.AllowPlaintext = allowed
	}
	if err := mailer.Validate(); err != nil {
		return confirmation.SMTP{}, fmt.Errorf("configure confirmation mail: %w", err)
	}
	return mailer, nil
}

// healthURL turns the listen address into the URL of the local health
// endpoint. Listening on every interface (":8080", "0.0.0.0:8080",
// "[::]:8080") is probed through the loopback address.
func healthURL(listenAddr string) (string, error) {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "", fmt.Errorf("invalid AREA_HTTP_ADDR %q: %w", listenAddr, err)
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/health", nil
}

// runHealthcheck lets distroless images (no curl) report their health.
func runHealthcheck(ctx context.Context) error {
	url, err := healthURL(httpAddr())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	// A local probe must never go through HTTP(S)_PROXY from the environment.
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return err
	}
	return containerHealthy(resp.StatusCode, body)
}

// containerHealthy decides the container health check from a /health answer.
// The container is healthy when its process answers and reaches PostgreSQL.
// /health also fails when the worker or another required dependency does,
// but marking this container unhealthy would not fix them: it would only hold
// back the services that wait for it, such as web.
//
// The worker's own /health answers plain text, so for it only a 200 passes.
func containerHealthy(status int, body []byte) error {
	if status == http.StatusOK {
		return nil
	}
	failure := fmt.Errorf("health returned %d", status)
	if status != http.StatusServiceUnavailable {
		return failure
	}
	var report api.Health
	if err := json.Unmarshal(body, &report); err != nil {
		return failure
	}
	for _, check := range report.Checks {
		if check.Name == "database" && check.Status == api.Ok {
			return nil
		}
	}
	return failure
}
