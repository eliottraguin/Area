// Package health runs dependency checks in parallel, each bounded by a
// timeout, and aggregates their results.
package health

import (
	"context"
	"sync"
	"time"
)

// DefaultTimeout bounds each check so the whole report fits within one second.
const DefaultTimeout = 800 * time.Millisecond

// Check probes one dependency. Run must return quickly once ctx is done.
type Check struct {
	Name string
	Run  func(ctx context.Context) error
}

// Result is the outcome of one check.
type Result struct {
	Name     string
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
// the checks were registered, plus whether all of them passed.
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
			results[i] = Result{Name: check.Name, Err: err, Duration: time.Since(start)}
		})
	}
	wg.Wait()

	healthy := true
	for _, r := range results {
		if r.Err != nil {
			healthy = false
		}
	}
	return results, healthy
}
