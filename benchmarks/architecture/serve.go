package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// serveCmd runs one process of the async scenario.
//
//	-role all    monolith: HTTP API and executor in the same process
//	-role api    HTTP API only: accepts runs and enqueues them
//	-role worker executor only (exposes /healthz so the orchestrator knows it is up)
func serveCmd(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	role := fs.String("role", "all", "all | api | worker")
	queue := fs.String("queue", "inproc", "inproc | river | nats")
	addr := fs.String("addr", "127.0.0.1:18080", "listen address")
	nodes := fs.Int("nodes", 4, "reaction nodes per run")
	nodeMS := fs.Int("node-ms", 20, "simulated third-party latency per node (ms)")
	// ENG-ASYNC: worker capacity is configuration, not source code.
	conc := fs.Int("concurrency", atoiOr(os.Getenv("WORKER_CONCURRENCY"), 8), "parallel runs per worker")
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, dsn("area"))
	if err != nil {
		return err
	}
	defer pool.Close()
	eng := &Engine{pool: pool, nodes: *nodes, delay: time.Duration(*nodeMS) * time.Millisecond}
	q, err := newQueue(ctx, *queue, pool, eng)
	if err != nil {
		return err
	}
	defer q.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"status":"ok"}`))
	})
	if *role == "all" || *role == "api" {
		// The request answers as soon as the run is accepted, before it is executed.
		mux.HandleFunc("POST /runs", func(w http.ResponseWriter, r *http.Request) {
			id, err := q.Accept(r.Context())
			if err != nil {
				http.Error(w, `{"error":"not accepted"}`, http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			json.NewEncoder(w).Encode(map[string]int64{"run_id": id})
		})
	}
	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, "http:", err)
			stop()
		}
	}()

	if *role == "all" || *role == "worker" {
		go func() {
			if err := q.Work(ctx, *conc); err != nil {
				fmt.Fprintln(os.Stderr, "worker:", err)
				stop()
			}
		}()
	}
	<-ctx.Done()
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shut)
}

func atoiOr(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return n
	}
	return def
}
