package health_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/internal/platform/health"
)

func TestRunReportsEveryCheckInOrder(t *testing.T) {
	c := health.NewChecker(
		health.Check{Name: "a", Run: func(context.Context) error { return nil }},
		health.Check{Name: "b", Run: func(context.Context) error { return errors.New("down") }},
	)
	results, healthy := c.Run(context.Background())
	if healthy {
		t.Fatal("healthy = true with a failing check")
	}
	if len(results) != 2 || results[0].Name != "a" || results[1].Name != "b" {
		t.Fatalf("unexpected results %+v", results)
	}
	if results[0].Err != nil || results[1].Err == nil {
		t.Fatalf("errors not attributed to the right check: %+v", results)
	}
}

func TestRunBoundsSlowChecks(t *testing.T) {
	c := health.NewChecker(
		health.Check{Name: "hang", Run: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
		health.Check{Name: "hang2", Run: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
	)
	start := time.Now()
	_, healthy := c.Run(context.Background())
	if healthy {
		t.Fatal("healthy = true with hanging checks")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("checks ran sequentially or unbounded: %s", elapsed)
	}
}

func TestOptionalFailureKeepsTheAnswerHealthy(t *testing.T) {
	c := health.NewChecker(
		health.Check{Name: "database", Run: func(context.Context) error { return nil }},
		health.Check{Name: "provider", Optional: true, Run: func(context.Context) error { return errors.New("down") }},
	)
	results, healthy := c.Run(context.Background())
	if !healthy {
		t.Fatal("healthy = false although only an optional check failed")
	}
	if results[1].Err == nil || !results[1].Optional {
		t.Fatalf("optional failure not reported: %+v", results[1])
	}
}

func TestCachedProbesOncePerTTL(t *testing.T) {
	var calls atomic.Int32
	run := health.Cached(func(context.Context) error {
		calls.Add(1)
		time.Sleep(20 * time.Millisecond)
		return errors.New("down")
	}, time.Hour, time.Second)

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if err := run(context.Background()); err == nil {
				t.Error("cached failure not returned")
			}
		})
	}
	wg.Wait()
	if err := run(context.Background()); err == nil {
		t.Error("cached failure not returned after the probe")
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("probe ran %d times, want 1", n)
	}
}

func TestCachedProbeAgainAfterTTL(t *testing.T) {
	var calls atomic.Int32
	run := health.Cached(func(context.Context) error { calls.Add(1); return nil }, time.Millisecond, time.Second)
	_ = run(context.Background())
	time.Sleep(5 * time.Millisecond)
	_ = run(context.Background())
	if n := calls.Load(); n != 2 {
		t.Fatalf("probe ran %d times, want 2", n)
	}
}

// A caller that gives up must not record its own cancellation: the probe
// keeps running and its real result is cached for the next caller.
func TestCachedProbeOutlivesItsCaller(t *testing.T) {
	release := make(chan struct{})
	run := health.Cached(func(context.Context) error { <-release; return nil }, time.Hour, time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the caller's deadline", err)
	}
	close(release)
	if err := run(context.Background()); err != nil {
		t.Fatalf("err = %v, want the probe's own result", err)
	}
}

func TestHTTPReachable(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	check := health.HTTPReachable(srv.Client(), srv.URL)

	if err := check(context.Background()); err != nil {
		t.Fatalf("200: err = %v", err)
	}
	status = http.StatusBadGateway
	if err := check(context.Background()); err == nil {
		t.Fatal("502: err = nil")
	}
	srv.Close()
	if err := check(context.Background()); err == nil {
		t.Fatal("closed server: err = nil")
	}
}

func TestHTTPReachableFailsOnAStalledBody(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{"))
		w.(http.Flusher).Flush()
		<-release
	}))
	defer srv.Close()
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := health.HTTPReachable(srv.Client(), srv.URL)(ctx); err == nil {
		t.Fatal("a body that stalls past the deadline passed the check")
	}
}
