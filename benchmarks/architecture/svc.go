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

// Schemas. The monolith keeps every table in one database with foreign keys; each microservice
// owns its database, so references across services are plain ids without constraints.
const (
	monoSchema = `
CREATE TABLE IF NOT EXISTS users (id BIGINT PRIMARY KEY, email TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS subscriptions (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    service TEXT   NOT NULL,
    token   TEXT   NOT NULL,
    PRIMARY KEY (user_id, service));
CREATE TABLE IF NOT EXISTS workflows (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    service TEXT NOT NULL, name TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS runs (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    payload TEXT NOT NULL);`

	identitySchema = `
CREATE TABLE IF NOT EXISTS users (id BIGINT PRIMARY KEY, email TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS subscriptions (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    service TEXT   NOT NULL,
    token   TEXT   NOT NULL,
    PRIMARY KEY (user_id, service));
-- Transactional outbox: written in the same transaction as the deletion, relayed afterwards.
CREATE TABLE IF NOT EXISTS outbox (
    id       BIGSERIAL PRIMARY KEY,
    target   TEXT   NOT NULL,
    user_id  BIGINT NOT NULL,
    attempts INT    NOT NULL DEFAULT 0);`

	workflowSchema = `
CREATE TABLE IF NOT EXISTS workflows (
    id BIGSERIAL PRIMARY KEY, user_id BIGINT NOT NULL, service TEXT NOT NULL, name TEXT NOT NULL);`

	historySchema = `
CREATE TABLE IF NOT EXISTS runs (id BIGSERIAL PRIMARY KEY, user_id BIGINT NOT NULL, payload TEXT NOT NULL);`
)

// Subscriptions is the port the workflow module uses to check that a user subscribed to a service.
// In the monolith it is a query in the same database; in microservices it is an HTTP call.
type Subscriptions interface {
	Has(ctx context.Context, userID int64, service string) (bool, error)
}

type dbSubscriptions struct{ pool *pgxpool.Pool }

func (s dbSubscriptions) Has(ctx context.Context, userID int64, service string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM subscriptions WHERE user_id = $1 AND service = $2)`,
		userID, service).Scan(&ok)
	return ok, err
}

type httpSubscriptions struct {
	base   string
	client *http.Client
}

func (s httpSubscriptions) Has(ctx context.Context, userID int64, service string) (bool, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("%s/users/%d/subscriptions/%s", s.base, userID, service), nil)
	resp, err := s.client.Do(req)
	if err != nil {
		return false, err
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("identity: status %d", resp.StatusCode)
}

// svcCmd runs one service of the GDPR / coupling scenarios.
//
//	-kind mono      users, subscriptions, workflows and runs in one process and one database
//	-kind identity  users + subscriptions (+ outbox relay with -outbox)
//	-kind workflow  workflows; checks subscriptions through identity over HTTP
//	-kind history   execution records
func svcCmd(args []string) error {
	fs := flag.NewFlagSet("svc", flag.ExitOnError)
	kind := fs.String("kind", "mono", "mono | identity | workflow | history")
	addr := fs.String("addr", "127.0.0.1:18090", "listen address")
	outbox := fs.Bool("outbox", false, "identity: propagate deletions through a transactional outbox")
	identityURL := fs.String("identity-url", "http://127.0.0.1:18091", "")
	workflowURL := fs.String("workflow-url", "http://127.0.0.1:18092", "")
	historyURL := fs.String("history-url", "http://127.0.0.1:18093", "")
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db := map[string]string{"mono": "area_mono", "identity": "area_identity",
		"workflow": "area_workflow", "history": "area_history"}[*kind]
	if db == "" {
		return fmt.Errorf("unknown kind %q", *kind)
	}
	pool, err := pgxpool.New(ctx, dsn(db))
	if err != nil {
		return err
	}
	defer pool.Close()

	// Bounded outbound calls: a stopped peer must not hold a request for long.
	client := &http.Client{Timeout: time.Second}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"status":"ok"}`))
	})

	switch *kind {
	case "mono":
		// GDPR: one transaction, foreign keys cascade to every table.
		mux.HandleFunc("DELETE /users/{id}", func(w http.ResponseWriter, r *http.Request) {
			tag, err := pool.Exec(r.Context(), `DELETE FROM users WHERE id = $1`, r.PathValue("id"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if tag.RowsAffected() == 0 {
				http.Error(w, "no such account", http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("POST /workflows", saveWorkflow(pool, dbSubscriptions{pool}))

	case "identity":
		mux.HandleFunc("GET /users/{id}/subscriptions/{service}", func(w http.ResponseWriter, r *http.Request) {
			id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
			ok, err := dbSubscriptions{pool}.Has(r.Context(), id, r.PathValue("service"))
			switch {
			case err != nil:
				w.WriteHeader(http.StatusInternalServerError)
			case !ok:
				w.WriteHeader(http.StatusNotFound)
			}
		})
		targets := []string{*workflowURL, *historyURL}
		mux.HandleFunc("DELETE /users/{id}", func(w http.ResponseWriter, r *http.Request) {
			id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
			found, err := deleteIdentity(r.Context(), pool, id, *outbox, targets)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			// The account is the authentication anchor: once it is gone, a retry is rejected and
			// nothing is propagated (in production the user could not even log in to retry).
			if !found {
				http.Error(w, "no such account", http.StatusNotFound)
				return
			}
			if *outbox {
				w.WriteHeader(http.StatusAccepted) // the rest is propagated asynchronously
				return
			}
			// Naive orchestration: the local deletion is already committed, then each peer is called.
			for _, t := range targets {
				if err := callDelete(r.Context(), client, t, id); err != nil {
					http.Error(w, err.Error(), http.StatusBadGateway)
					return
				}
			}
			w.WriteHeader(http.StatusNoContent)
		})
		if *outbox {
			go relayOutbox(ctx, pool, client)
		}

	case "workflow":
		mux.HandleFunc("DELETE /users/{id}", deleteWhere(pool, `DELETE FROM workflows WHERE user_id = $1`))
		mux.HandleFunc("POST /workflows", saveWorkflow(pool, httpSubscriptions{*identityURL, client}))

	case "history":
		mux.HandleFunc("DELETE /users/{id}", deleteWhere(pool, `DELETE FROM runs WHERE user_id = $1`))
	}

	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, "http:", err)
			stop()
		}
	}()
	<-ctx.Done()
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shut)
}

// saveWorkflow is the same business rule in both topologies; only the Subscriptions adapter differs.
func saveWorkflow(pool *pgxpool.Pool, subs Subscriptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			UserID  int64  `json:"user_id"`
			Service string `json:"service"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		ok, err := subs.Has(r.Context(), in.UserID, in.Service)
		if err != nil {
			http.Error(w, "subscription check unavailable", http.StatusBadGateway)
			return
		}
		if !ok {
			http.Error(w, "missing subscription", http.StatusUnprocessableEntity)
			return
		}
		if _, err := pool.Exec(r.Context(),
			`INSERT INTO workflows (user_id, service, name) VALUES ($1, $2, 'saved')`,
			in.UserID, in.Service); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}
}

func deleteWhere(pool *pgxpool.Pool, query string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := pool.Exec(r.Context(), query, r.PathValue("id")); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// deleteIdentity deletes the user locally. With the outbox, the instructions for the other services
// are stored in the same transaction, so they cannot be lost even if the process dies right after.
func deleteIdentity(ctx context.Context, pool *pgxpool.Pool, id int64, outbox bool, targets []string) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	if outbox {
		for _, t := range targets {
			if _, err := tx.Exec(ctx, `INSERT INTO outbox (target, user_id) VALUES ($1, $2)`, t, id); err != nil {
				return false, err
			}
		}
	}
	return true, tx.Commit(ctx)
}

func callDelete(ctx context.Context, client *http.Client, base string, id int64) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodDelete, fmt.Sprintf("%s/users/%d", base, id), nil)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s: status %d", base, resp.StatusCode)
	}
	return nil
}

// relayOutbox delivers pending outbox rows until each peer acknowledges them.
func relayOutbox(ctx context.Context, pool *pgxpool.Pool, client *http.Client) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		rows, err := pool.Query(ctx, `SELECT id, target, user_id FROM outbox ORDER BY id LIMIT 100`)
		if err != nil {
			continue
		}
		type item struct {
			id, user int64
			target   string
		}
		var items []item
		for rows.Next() {
			var it item
			if rows.Scan(&it.id, &it.target, &it.user) == nil {
				items = append(items, it)
			}
		}
		rows.Close()
		for _, it := range items {
			if err := callDelete(ctx, client, it.target, it.user); err != nil {
				pool.Exec(ctx, `UPDATE outbox SET attempts = attempts + 1 WHERE id = $1`, it.id)
				continue
			}
			pool.Exec(ctx, `DELETE FROM outbox WHERE id = $1`, it.id)
		}
	}
}
