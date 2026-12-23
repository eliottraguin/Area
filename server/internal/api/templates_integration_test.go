package api_test

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

// Needs AREA_TEST_DATABASE_URL (see package dbtest).

func TestWorkflowTemplatesHTTP(t *testing.T) {
	pool := accountTestPool(t)
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	handler := api.NewServer(health.NewChecker(), services, slog.New(slog.DiscardHandler)).
		WithAccounts(pool, nil).WithWorkflows(pool).Handler()

	signIn := func(email string, subscribed ...string) string {
		t.Helper()
		var userID string
		if err := pool.QueryRow(t.Context(), `INSERT INTO users (email) VALUES ($1) RETURNING id`, email).Scan(&userID); err != nil {
			t.Fatal(err)
		}
		token := "token-of-" + email
		hash := sha256.Sum256([]byte(token))
		if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
			userID, hash[:], time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		for _, service := range subscribed {
			if _, err := pool.Exec(t.Context(), `INSERT INTO connections (user_id, service) VALUES ($1, $2)`, userID, service); err != nil {
				t.Fatal(err)
			}
		}
		return token
	}
	ada := signIn("ada@example.test", "gmail", "github", "slack")
	grace := signIn("grace@example.test", "gmail", "github")

	request := func(method, path, body, token string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		out, _ := io.ReadAll(rec.Body)
		if rec.Code != want {
			t.Fatalf("%s %s: status %d, want %d (body %s)", method, path, rec.Code, want, out)
		}
		return string(out)
	}
	decode := func(document string) map[string]any {
		t.Helper()
		var out map[string]any
		if err := json.Unmarshal([]byte(document), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	count := func() int {
		t.Helper()
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM workflows w JOIN users u ON u.id = w.user_id
			WHERE u.email = 'grace@example.test'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	id := decode(request(http.MethodPost, "/workflows", validWorkflow, ada, http.StatusCreated))["id"].(string)
	file := request(http.MethodGet, "/workflows/"+id+"/export", "", ada, http.StatusOK)
	for _, private := range []string{"area/area", "#oncall", id, "ada@example.test"} {
		if strings.Contains(file, private) {
			t.Fatalf("the file holds %q: %s", private, file)
		}
	}
	request(http.MethodGet, "/workflows/"+id+"/export", "", grace, http.StatusNotFound)

	// completed is what the recipient sends: the workflow of the file with its
	// blanks filled in.
	completed := func(template string) string {
		t.Helper()
		workflow := decode(template)["workflow"].(map[string]any)
		condition := workflow["condition"].(map[string]any)
		for _, node := range []struct {
			of          any
			name, value string
		}{
			{workflow["reactions"].([]any)[0], "repository", "grace/triage"},
			{condition["then"].([]any)[0], "channel", "#grace"},
		} {
			node.of.(map[string]any)["parameters"].(map[string]any)[node.name] = node.value
		}
		out, err := json.Marshal(workflow)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	body := func(template, workflow string) string {
		return `{"template":` + template + `,"workflow":` + workflow + `}`
	}
	ready := completed(file)
	refused := func(name, body, want string) {
		t.Helper()
		before := count()
		got := request(http.MethodPost, "/workflows/import", body, grace, http.StatusUnprocessableEntity)
		if !strings.Contains(got, want) {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
		if after := count(); after != before {
			t.Errorf("%s: %d workflows, want %d", name, after, before)
		}
	}
	// edited is the file with one change, and its checksum left as it was.
	edited := func(old, replacement string) string {
		t.Helper()
		if !strings.Contains(file, old) {
			t.Fatalf("the file has no %s: %s", old, file)
		}
		return strings.Replace(file, old, replacement, 1)
	}

	refused("missing subscription", body(file, ready),
		`{"code":"not_subscribed","field":"service_id","node_id":"notify","reference":"slack"}`)
	refused("altered value", body(edited(`"right":"urgent"`, `"right":"invoice"`), ready), `"checksum_mismatch"`)
	refused("added property", body(edited(`"format":`, `"owner":"ada","format":`), ready), `"unknown_field"`)
	refused("newer version", body(edited(`"version":1`, `"version":2`), ready), `"unsupported_version"`)
	refused("not a template", body(edited(`area.workflow-template`, `something.else`), ready), `"invalid_template"`)
	refused("no checksum", `{"template":{}}`, `"field":"checksum"`)
	// What the recipient changed is checked like any new workflow.
	refused("invalid graph", body(file, strings.Replace(ready, `"left":"{{ mail.subject }}"`, `"left":"{{ notify.message_id }}"`, 1)), `"forward_reference"`)
	refused("added step property", body(file, strings.Replace(ready, `"name":`, `"owner":"ada","name":`, 1)), `"unknown_field"`)

	if _, err := pool.Exec(t.Context(), `INSERT INTO connections (user_id, service)
		SELECT id, 'slack' FROM users WHERE email = 'grace@example.test'`); err != nil {
		t.Fatal(err)
	}
	refused("blank left", body(file, strings.Replace(ready, `"channel":"#grace"`, `"channel":""`, 1)), `"code":"required"`)

	// Reformatting the file, as a browser does, keeps it valid.
	reformatted, err := json.MarshalIndent(decode(file), "", "    ")
	if err != nil {
		t.Fatal(err)
	}
	before := count()
	created := decode(request(http.MethodPost, "/workflows/import", body(string(reformatted), ready), grace, http.StatusCreated))
	if created["enabled"] != false || count() != before+1 {
		t.Fatalf("imported = %v, %d workflows", created, count())
	}
	saved := request(http.MethodGet, "/workflows/"+created["id"].(string), "", grace, http.StatusOK)
	for _, value := range []string{"grace/triage", "#grace"} {
		if !strings.Contains(saved, value) {
			t.Errorf("the import lost %q: %s", value, saved)
		}
	}
}
