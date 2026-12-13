// Package health runs dependency checks in parallel, each bounded by a
// timeout, and aggregates their results.
package health

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// DefaultTimeout bounds each check so the whole report fits within one second.
const DefaultTimeout = 800 * time.Millisecond

// WorkerHeartbeatInterval and WorkerHeartbeatMaxAge define the shared policy
// for worker health and polling capability availability.
const (
	WorkerHeartbeatInterval = 5 * time.Second
	WorkerHeartbeatMaxAge   = 3 * WorkerHeartbeatInterval
)

// ErrStale means a dependency reports through a timestamp that is too old,
// such as a worker that stopped writing its heartbeat.
var ErrStale = errors.New("stale")

// Check probes one dependency. Run must return quickly once ctx is done.
//
// A failing Optional check is reported but leaves the overall answer healthy:
// it degrades one feature, while a required one stops the product.
type Check struct {
	Name     string
	Optional bool
	Run      func(ctx context.Context) error
}

// Result is the outcome of one check.
type Result struct {
	Name     string
	Optional bool
	Err      error
	Duration time.Duration
}

// Checker runs a fixed set of checks.
type Checker struct {
	checks  []Check
	timeout time.Duration
}

// NewChecker returns a Checker running checks with DefaultTimeout each.
func NewChecker(checks ...Check) *Checker {
	return &Checker{checks: checks, timeout: DefaultTimeout}
}

// Run executes every check concurrently and returns the results in the order
// the checks were registered, plus whether every required check passed.
func (c *Checker) Run(ctx context.Context) ([]Result, bool) {
	results := make([]Result, len(c.checks))
	var wg sync.WaitGroup
	for i, check := range c.checks {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, c.timeout)
			defer cancel()
			start := time.Now()
			err := check.Run(ctx)
			if err == nil && ctx.Err() != nil {
				err = ctx.Err()
			}
			results[i] = Result{Name: check.Name, Optional: check.Optional, Err: err, Duration: time.Since(start)}
		})
	}
	wg.Wait()

	healthy := true
	for _, r := range results {
		if r.Err != nil && !r.Optional {
			healthy = false
		}
	}
	return results, healthy
}

// Cached wraps run so that it is called at most once per ttl, whatever the
// number of health requests: /health is public, and each request must not
// turn into a request to a third party.
//
// A probe runs detached from the caller, bounded by timeout, so a caller that
// gives up early does not record its own cancellation as the dependency's
// state. Callers arriving during a probe wait for it, or for their own ctx.
func Cached(run func(context.Context) error, ttl, timeout time.Duration) func(context.Context) error {
	c := &cached{run: run, ttl: ttl, timeout: timeout}
	return c.get
}

type cached struct {
	run     func(context.Context) error
	ttl     time.Duration
	timeout time.Duration

	mu      sync.Mutex
	at      time.Time
	err     error
	pending chan struct{}
}

func (c *cached) get(ctx context.Context) error {
	c.mu.Lock()
	if !c.at.IsZero() && time.Since(c.at) < c.ttl {
		err := c.err
		c.mu.Unlock()
		return err
	}
	if c.pending == nil {
		done := make(chan struct{})
		c.pending = done
		// Detached from the caller's cancellation, bounded by c.timeout.
		go c.probe(context.WithoutCancel(ctx), done)
	}
	done := c.pending
	c.mu.Unlock()

	select {
	case <-done:
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *cached) probe(ctx context.Context, done chan struct{}) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	err := c.run(ctx)
	cancel()
	c.mu.Lock()
	c.err, c.at, c.pending = err, time.Now(), nil
	c.mu.Unlock()
	close(done)
}

// HTTPReachable returns a check that GETs url and passes on a 2xx answer.
// It is meant for fixed, public provider URLs, never for user input.
func HTTPReachable(client *http.Client, url string) func(context.Context) error {
	return func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return fmt.Errorf("status %d", resp.StatusCode)
		}
		// A body that stalls after the headers is a failed probe, not a
		// success to cache.
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return err
	}
}
