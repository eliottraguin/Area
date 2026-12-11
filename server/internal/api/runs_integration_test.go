package api_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

// Needs AREA_TEST_DATABASE_URL (see package dbtest).

func TestRunsHTTP(t *testing.T) {
	pool := accountTestPool(t)
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	handler := api.NewServer(health.NewChecker(), services, slog.New(slog.DiscardHandler)).
		WithAccounts(pool, nil).WithWorkflows(pool).Handler()
	_, router := loadRouter(t)

	scalar := func(query string, args ...any) string {
		t.Helper()
		var v string
		if err := pool.QueryRow(t.Context(), query, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return v
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	signIn := func(email string) (userID, token string) {
		t.Helper()
		userID = scalar(`INSERT INTO users (email) VALUES ($1) RETURNING id`, email)
		token = "token-of-" + email
		hash := sha256.Sum256([]byte(token))
		exec(`INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
			userID, hash[:], time.Now().Add(time.Hour))
		return userID, token
	}
	adaID, ada := signIn("ada@example.test")
	_, grace := signIn("grace@example.test")

	workflowID := scalar(`INSERT INTO workflows (user_id, name) VALUES ($1, 'w') RETURNING id`, adaID)
	// A trigger, a reaction, then a condition with one reaction per branch.
	exec(`INSERT INTO nodes (workflow_id, key, kind, service, type, params) VALUES
		($1, 'mail', 'trigger', 'gmail', 'message.received', '{}'),
		($1, 'issue', 'reaction', 'github', 'issue.create', '{}'),
		($1, 'urgent', 'condition', NULL, 'contains', '{"left":"a","right":"a"}'),
		($1, 'yes', 'reaction', 'slack', 'message.post', '{}'),
		($1, 'no', 'reaction', 'slack', 'message.post', '{}')`, workflowID)
	link := func(from, to string, branch any) {
		t.Helper()
		exec(`INSERT INTO edges (workflow_id, from_node_id, to_node_id, branch)
			SELECT $1, a.id, b.id, $4 FROM nodes a, nodes b
			WHERE a.workflow_id = $1 AND a.key = $2 AND b.workflow_id = $1 AND b.key = $3`, workflowID, from, to, branch)
	}
	link("mail", "issue", nil)
	link("issue", "urgent", nil)
	link("urgent", "yes", "true")
	link("urgent", "no", "false")

	newRun := func(status, createdAt string) string {
		t.Helper()
		eventID := scalar(`INSERT INTO hook_events (workflow_id, external_id, payload)
			VALUES ($1, uuidv7()::text, '{}') RETURNING id`, workflowID)
		return scalar(`INSERT INTO runs (workflow_id, event_id, status, created_at)
			VALUES ($1, $2, $3, $4) RETURNING id`, workflowID, eventID, status, createdAt)
	}
	succeeded := newRun("succeeded", "2027-01-06T12:00:00Z")
	// Two runs created at the same instant: pages must not skip one.
	failed := newRun("failed", "2027-01-06T13:00:00Z")
	queued := newRun("queued", "2027-01-06T13:00:00Z")
	exec(`INSERT INTO run_checkpoints (run_id, node_key, position, status, branch, output, attempts, started_at) VALUES
		($1, 'mail', 0, 'succeeded', NULL, '{"subject":"Bug"}', 1, now()),
		($1, 'issue', 1, 'succeeded', NULL, '{"url":"https://example.test/1"}', 1, now()),
		($1, 'urgent', 2, 'succeeded', 'then', '{"branch":"then"}', 1, now()),
		($1, 'yes', 3, 'succeeded', NULL, '{}', 2, now()),
		($1, 'no', 4, 'skipped', NULL, '{}', 0, NULL)`, succeeded)
	exec(`INSERT INTO run_checkpoints (run_id, node_key, position, status, error_code, error, attempts, started_at) VALUES
		($1, 'mail', 0, 'succeeded', NULL, NULL, 1, now()),
		($1, 'issue', 1, 'failed', 'reconnect_required', 'Reconnect GitHub', 3, now())`, failed)

	get := func(path, token string, want int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("GET %s: status %d, want %d (body %s)", path, rec.Code, want, rec.Body)
		}
		route, params, err := router.FindRoute(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := openapi3filter.ValidateResponse(t.Context(), &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, Route: route, PathParams: params},
			Status:                 rec.Code,
			Header:                 rec.Header(),
			Body:                   io.NopCloser(bytes.NewReader(rec.Body.Bytes())),
			Options:                &openapi3filter.Options{IncludeResponseStatus: true},
		}); err != nil {
			t.Fatalf("GET %s breaks the contract: %v", path, err)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	// nodes summarizes each node of a run: id, status, attempts, then the
	// branch, the error code and the outputs when present.
	nodes := func(runID string) []string {
		t.Helper()
		var out []string
		for _, item := range get("/runs/"+runID, ada, http.StatusOK)["nodes"].([]any) {
			n := item.(map[string]any)
			line, _ := json.Marshal([]any{n["node_id"], n["status"], n["attempts"]})
			text := string(line)
			if branch, ok := n["branch"]; ok {
				text += " " + branch.(string)
			}
			if failure, ok := n["error"].(map[string]any); ok {
				text += " " + failure["code"].(string)
			}
			if outputs, ok := n["outputs"]; ok {
				encoded, _ := json.Marshal(outputs)
				text += " " + string(encoded)
			}
			out = append(out, text)
		}
		return out
	}

	t.Run("a run shows every node in order, with its branch and outputs", func(t *testing.T) {
		want := []string{
			`["mail","succeeded",1] {"subject":"Bug"}`,
			`["issue","succeeded",1] {"url":"https://example.test/1"}`,
			`["urgent","succeeded",1] then`,
			`["yes","succeeded",2]`,
			`["no","skipped",0]`,
		}
		if got := nodes(succeeded); !slices.Equal(got, want) {
			t.Errorf("nodes = %q", got)
		}
	})

	t.Run("the nodes a failed run never reached are skipped", func(t *testing.T) {
		want := []string{
			`["mail","succeeded",1]`,
			`["issue","failed",3] reconnect_required`,
			`["urgent","skipped",0]`,
			`["yes","skipped",0]`,
			`["no","skipped",0]`,
		}
		if got := nodes(failed); !slices.Equal(got, want) {
			t.Errorf("nodes = %q", got)
		}
	})

	t.Run("the nodes of a queued run are pending", func(t *testing.T) {
		got := nodes(queued)
		if len(got) != 5 || got[0] != `["mail","pending",0]` || got[2] != `["urgent","pending",0]` {
			t.Errorf("nodes = %q", got)
		}
	})

	t.Run("runs come newest first, page by page", func(t *testing.T) {
		path := "/workflows/" + workflowID + "/runs"
		var seen []string
		cursor := ""
		for range 4 {
			page := get(path+"?limit=1"+cursor, ada, http.StatusOK)
			for _, item := range page["runs"].([]any) {
				seen = append(seen, item.(map[string]any)["id"].(string))
			}
			next, more := page["next_cursor"].(string)
			if !more {
				break
			}
			cursor = "&cursor=" + next
		}
		// queued was created after failed, so its identifier sorts higher.
		if want := []string{queued, failed, succeeded}; !slices.Equal(seen, want) {
			t.Errorf("runs = %q, want %q", seen, want)
		}
		if all := get(path, ada, http.StatusOK); len(all["runs"].([]any)) != 3 || all["next_cursor"] != nil {
			t.Errorf("default page = %v", all)
		}
	})

	t.Run("a bad limit or cursor is refused", func(t *testing.T) {
		path := "/workflows/" + workflowID + "/runs"
		for _, query := range []string{"?limit=0", "?limit=101", "?cursor=nope", "?cursor=bm9wZQ"} {
			get(path+query, ada, http.StatusBadRequest)
		}
	})

	t.Run("another user sees neither the list nor a run", func(t *testing.T) {
		get("/workflows/"+workflowID+"/runs", grace, http.StatusNotFound)
		get("/runs/"+succeeded, grace, http.StatusNotFound)
	})
}
