package health_test

import (
	"context"
	"errors"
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
