// Architecture POC: the same AREA behaviours under several architectures.
//
// One binary plays every role so that the topologies differ only in how processes are split:
//
//	go run . bench [scenario ...]   orchestrator: starts, kills and measures the processes below
//	go run . serve -role all|api|worker -queue inproc|river|nats ...
//	                                async execution (ENG-ASYNC): monolith or API + separate worker
//	go run . svc -kind mono|identity|workflow|history ...
//	                                modular monolith vs database-per-service (SEC-GDPR, coupling)
//
// Scenarios: async, gdpr, coupling (default: all three).
package main

import (
	"fmt"
	"os"
)

// Connection settings. The defaults match docker-compose.yml.
var (
	pgBase  = envOr("BENCH_PG", "postgres://area:area@localhost:55433/")
	natsURL = envOr("BENCH_NATS", "nats://localhost:54222")
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func dsn(db string) string { return pgBase + db }

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: bench [async|gdpr|coupling ...] | serve ... | svc ...")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "bench":
		err = benchCmd(os.Args[2:])
	case "serve":
		err = serveCmd(os.Args[2:])
	case "svc":
		err = svcCmd(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
