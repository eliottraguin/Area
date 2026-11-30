package main

import "testing"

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
