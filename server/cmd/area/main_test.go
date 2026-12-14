package main

import (
	"testing"

	"github.com/eliottraguin/area/server/internal/worker"
)

func TestHealthURL(t *testing.T) {
	cases := map[string]string{
		":8080":          "http://127.0.0.1:8080/health",
		"0.0.0.0:8080":   "http://127.0.0.1:8080/health",
		"[::]:8080":      "http://127.0.0.1:8080/health",
		"127.0.0.1:9090": "http://127.0.0.1:9090/health",
		"[::1]:9090":     "http://[::1]:9090/health",
		"api.local:8080": "http://api.local:8080/health",
	}
	for addr, want := range cases {
		got, err := healthURL(addr)
		if err != nil || got != want {
			t.Errorf("healthURL(%q) = %q, %v; want %q", addr, got, err, want)
		}
	}
	if _, err := healthURL("8080"); err == nil {
		t.Error("healthURL accepted an address without a port separator")
	}
}

func TestContainerHealthy(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		healthy bool
	}{
		{"every check ok", 200, `{"status":"ok","checks":[]}`, true},
		{"worker plain text ok", 200, "ok\n", true},
		{"worker stale, database ok", 503, `{"status":"failing","checks":[{"name":"database","required":true,"status":"ok","duration_ms":0},{"name":"worker","required":true,"status":"failing","error":"stale","duration_ms":0}]}`, true},
		{"database failing", 503, `{"status":"failing","checks":[{"name":"database","required":true,"status":"failing","error":"timeout","duration_ms":800}]}`, false},
		{"no database check", 503, `{"status":"failing","checks":[{"name":"worker","required":true,"status":"failing","duration_ms":0}]}`, false},
		{"worker plain text unreachable", 503, "database unreachable\n", false},
		{"server error", 500, `{"status":"ok","checks":[]}`, false},
	}
	for _, c := range cases {
		err := containerHealthy(c.status, []byte(c.body))
		if (err == nil) != c.healthy {
			t.Errorf("%s: containerHealthy = %v, want healthy %v", c.name, err, c.healthy)
		}
	}
}

func TestWorkerConcurrency(t *testing.T) {
	for value, want := range map[string]int{"": worker.DefaultMaxWorkers, "1": 1, "100": 100} {
		if got, err := workerConcurrency(value); err != nil || got != want {
			t.Errorf("workerConcurrency(%q) = %d, %v, want %d", value, got, err, want)
		}
	}
	for _, value := range []string{"0", "-1", "101", "ten"} {
		if _, err := workerConcurrency(value); err == nil {
			t.Errorf("workerConcurrency(%q) accepted", value)
		}
	}
}
