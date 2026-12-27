package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

// Needs AREA_TEST_DATABASE_URL (see package dbtest).

const validWorkflow = `{
  "name": "Bug mails to GitHub and Slack",
  "trigger": {"id": "mail", "service_id": "gmail", "capability_id": "message.received", "parameters": {}},
  "reactions": [
    {"id": "issue", "service_id": "github", "capability_id": "issue.create",
     "parameters": {"repository": "area/area", "title": "{{ mail.subject }}", "body": "{{ mail.body }}"}}
  ],
  "condition": {
    "id": "urgent", "left": "{{ mail.subject }}", "operator": "contains", "right": "urgent",
    "then": [{"id": "notify", "service_id": "slack", "capability_id": "message.post",
              "parameters": {"channel": "#oncall", "message": "{{ issue.url }}"}}],
    "else": []
  }
}`

func TestWorkflowsHTTP(t *testing.T) {
	pool := accountTestPool(t)
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	server := api.NewServer(health.NewChecker(), services, slog.New(slog.DiscardHandler)).
		WithAccounts(pool, nil).WithWorkflows(pool)
	handler := server.Handler()
	_, router := loadRouter(t)

	// Two users, each with a session, and the subscriptions of the first.
	signIn := func(email string, subscribed ...string) string {
		t.Helper()
		var userID string
		if err := pool.QueryRow(t.Context(),
			`INSERT INTO users (email) VALUES ($1) RETURNING id`, email).Scan(&userID); err != nil {
			t.Fatal(err)
		}
		token := "token-of-" + email
		hash := sha256.Sum256([]byte(token))
		if _, err := pool.Exec(t.Context(),
			`INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
			userID, hash[:], time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		for _, service := range subscribed {
			if _, err := pool.Exec(t.Context(),
				`INSERT INTO connections (user_id, service) VALUES ($1, $2)`, userID, service); err != nil {
				t.Fatal(err)
			}
		}
		return token
	}
	ada := signIn("ada@example.test", "gmail", "github", "slack")
	grace := signIn("grace@example.test", "slack")

	request := func(method, path, body, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: status %d, want %d (body %s)", method, path, rec.Code, want, rec.Body)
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
			t.Fatalf("%s %s breaks the contract: %v", method, path, err)
		}
		return rec
	}
	decode := func(rec *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	// canonical makes two JSON documents comparable.
	canonical := func(document string) string {
		t.Helper()
		var v any
		if err := json.Unmarshal([]byte(document), &v); err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(v)
		return string(out)
	}
	withoutIdentity := func(workflow map[string]any) string {
		delete(workflow, "id")
		delete(workflow, "enabled")
		out, _ := json.Marshal(workflow)
		return string(out)
	}

	// countWorkflows is how many workflows the user has, so that a test does
	// not depend on the subtests that ran before it.
	countWorkflows := func(token string) int {
		t.Helper()
		listed := decode(request(http.MethodGet, "/workflows", "", token, http.StatusOK))
		return len(listed["workflows"].([]any))
	}

	t.Run("a valid definition is saved disabled and reloaded as it was sent", func(t *testing.T) {
		created := decode(request(http.MethodPost, "/workflows", validWorkflow, ada, http.StatusCreated))
		id := created["id"].(string)
		if created["enabled"] != false {
			t.Fatalf("a new workflow is enabled: %v", created)
		}
		reloaded := decode(request(http.MethodGet, "/workflows/"+id, "", ada, http.StatusOK))
		if got, want := withoutIdentity(reloaded), canonical(validWorkflow); got != want {
			t.Fatalf("reloaded definition:\n got  %s\n want %s", got, want)
		}
		listed := decode(request(http.MethodGet, "/workflows", "", ada, http.StatusOK))
		if workflows := listed["workflows"].([]any); len(workflows) != 1 {
			t.Fatalf("list = %v", listed)
		}
	})

	t.Run("a Slack channel trigger needs a channel ID", func(t *testing.T) {
		const body = `{"name":"acknowledge",
		  "trigger":{"id":"report","service_id":"slack","capability_id":"message.posted","parameters":{"channel":"C123"}},
		  "reactions":[{"id":"ack","service_id":"slack","capability_id":"message.post",
		    "parameters":{"channel":"{{ report.channel }}","message":"Thanks {{ report.user }}"}}]}`
		bad := strings.Replace(body, "C123", "#reports", 1)
		rejected := decode(request(http.MethodPost, "/workflows", bad, ada, http.StatusUnprocessableEntity))
		if got, _ := json.Marshal(rejected["errors"]); string(got) != `[{"code":"invalid_format","field":"channel","node_id":"report"}]` {
			t.Fatalf("unexpected validation errors: %s", got)
		}
		created := decode(request(http.MethodPost, "/workflows", body, ada, http.StatusCreated))
		if withoutIdentity(created) != canonical(body) {
			t.Fatal("Slack trigger or reference changed")
		}
	})

	t.Run("a linear chain keeps its order", func(t *testing.T) {
		body := `{"name":"chain",
		  "trigger":{"id":"issue","service_id":"github","capability_id":"issue.opened","parameters":{"repository":"area/area"}},
		  "reactions":[
		    {"id":"a","service_id":"slack","capability_id":"message.post","parameters":{"channel":"#a","message":"{{ issue.title }}"}},
		    {"id":"b","service_id":"slack","capability_id":"message.post","parameters":{"channel":"#b","message":"{{ a.message_id }}"}},
		    {"id":"c","service_id":"slack","capability_id":"message.post","parameters":{"channel":"#c","message":"{{ b.message_id }}"}}
		  ]}`
		created := decode(request(http.MethodPost, "/workflows", body, ada, http.StatusCreated))
		reloaded := decode(request(http.MethodGet, "/workflows/"+created["id"].(string), "", ada, http.StatusOK))
		if got, want := withoutIdentity(reloaded), canonical(body); got != want {
			t.Fatalf("reloaded definition:\n got  %s\n want %s", got, want)
		}
	})

	t.Run("five reactions are saved: four is not a maximum", func(t *testing.T) {
		var reactions []string
		for i := range 5 {
			message := "{{ issue.title }}"
			if i > 0 {
				message = fmt.Sprintf("{{ step%d.message_id }}", i-1)
			}
			reactions = append(reactions, fmt.Sprintf(
				`{"id":"step%d","service_id":"slack","capability_id":"message.post","parameters":{"channel":"#c","message":%q}}`, i, message))
		}
		body := `{"name":"five","trigger":{"id":"issue","service_id":"github","capability_id":"issue.opened","parameters":{"repository":"area/area"}},"reactions":[` +
			strings.Join(reactions, ",") + `]}`
		created := decode(request(http.MethodPost, "/workflows", body, ada, http.StatusCreated))
		reloaded := decode(request(http.MethodGet, "/workflows/"+created["id"].(string), "", ada, http.StatusOK))
		if n := len(reloaded["reactions"].([]any)); n != 5 {
			t.Fatalf("reactions = %d, want 5", n)
		}
	})

	t.Run("a reference to the other branch is refused with the node and the field", func(t *testing.T) {
		body := `{"name":"crossed",
		  "trigger":{"id":"mail","service_id":"gmail","capability_id":"message.received","parameters":{}},
		  "reactions":[],
		  "condition":{"id":"urgent","left":"{{ mail.subject }}","operator":"contains","right":"urgent",
		    "then":[{"id":"upload","service_id":"slack","capability_id":"message.post","parameters":{"channel":"#a","message":"x"}}],
		    "else":[{"id":"notify","service_id":"slack","capability_id":"message.post","parameters":{"channel":"#b","message":"{{ upload.message_id }}"}}]}}`
		before := countWorkflows(ada)
		rejected := decode(request(http.MethodPost, "/workflows", body, ada, http.StatusUnprocessableEntity))
		want := `[{"code":"unreachable_output","field":"message","node_id":"notify","reference":"{{ upload.message_id }}"}]`
		got, _ := json.Marshal(rejected["errors"])
		if string(got) != want {
			t.Fatalf("errors = %s, want %s", got, want)
		}
		if after := countWorkflows(ada); after != before {
			t.Fatalf("a refused workflow was saved: %d workflows before, %d after", before, after)
		}
	})

	t.Run("a service the user has not subscribed to is refused", func(t *testing.T) {
		rejected := decode(request(http.MethodPost, "/workflows", validWorkflow, grace, http.StatusUnprocessableEntity))
		got, _ := json.Marshal(rejected["errors"])
		want := `[{"code":"not_subscribed","field":"service_id","node_id":"mail"},` +
			`{"code":"not_subscribed","field":"service_id","node_id":"issue"}]`
		if string(got) != want {
			t.Fatalf("errors = %s, want %s", got, want)
		}
	})

	t.Run("an edit keeps the enabled state, and a refused edit keeps the workflow usable", func(t *testing.T) {
		created := decode(request(http.MethodPost, "/workflows", validWorkflow, ada, http.StatusCreated))
		id := created["id"].(string)
		if _, err := pool.Exec(t.Context(), `UPDATE workflows SET enabled = true WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}

		renamed := strings.Replace(validWorkflow, "Bug mails to GitHub and Slack", "Renamed", 1)
		replaced := decode(request(http.MethodPut, "/workflows/"+id, renamed, ada, http.StatusOK))
		if replaced["name"] != "Renamed" || replaced["enabled"] != true {
			t.Fatalf("replaced = %v", replaced)
		}

		broken := strings.Replace(validWorkflow, "{{ issue.url }}", "{{ nowhere.url }}", 1)
		broken = strings.Replace(broken, "Bug mails to GitHub and Slack", "Broken", 1)
		request(http.MethodPut, "/workflows/"+id, broken, ada, http.StatusUnprocessableEntity)

		reloaded := decode(request(http.MethodGet, "/workflows/"+id, "", ada, http.StatusOK))
		if reloaded["name"] != "Renamed" || reloaded["enabled"] != true {
			t.Fatalf("a refused edit changed the workflow: %v", reloaded)
		}
		reloaded["name"] = "Bug mails to GitHub and Slack"
		if got, want := withoutIdentity(reloaded), canonical(validWorkflow); got != want {
			t.Fatalf("reloaded definition:\n got  %s\n want %s", got, want)
		}
	})

	t.Run("another user cannot read or edit the workflow", func(t *testing.T) {
		created := decode(request(http.MethodPost, "/workflows", validWorkflow, ada, http.StatusCreated))
		path := "/workflows/" + created["id"].(string)
		request(http.MethodGet, path, "", grace, http.StatusNotFound)
		request(http.MethodPut, path, validWorkflow, grace, http.StatusNotFound)
		mine := decode(request(http.MethodGet, path, "", ada, http.StatusOK))
		if mine["name"] != "Bug mails to GitHub and Slack" {
			t.Fatalf("the workflow was changed: %v", mine)
		}
		listed := decode(request(http.MethodGet, "/workflows", "", grace, http.StatusOK))
		if n := len(listed["workflows"].([]any)); n != 0 {
			t.Fatalf("grace sees %d workflows of ada", n)
		}
	})

	t.Run("a property the contract does not describe is refused, not dropped", func(t *testing.T) {
		// A nested condition has no field in a node: decoding would discard
		// it and save a different graph than the one the builder sent.
		nested := strings.Replace(validWorkflow,
			`"parameters": {"channel": "#oncall", "message": "{{ issue.url }}"}}`,
			`"parameters": {"channel": "#oncall", "message": "x"},
              "condition": {"id": "inner", "left": "a", "operator": "equals", "right": "b", "then": [], "else": []}}`, 1)
		if nested == validWorkflow {
			t.Fatal("the fixture was not changed")
		}
		want := `[{"code":"unknown_field","field":"condition"}]`

		before := countWorkflows(ada)
		rejected := decode(request(http.MethodPost, "/workflows", nested, ada, http.StatusUnprocessableEntity))
		if got, _ := json.Marshal(rejected["errors"]); string(got) != want {
			t.Fatalf("errors = %s, want %s", got, want)
		}
		if after := countWorkflows(ada); after != before {
			t.Fatalf("a refused workflow was saved: %d workflows before, %d after", before, after)
		}

		// A refused replacement leaves the saved graph as it was.
		created := decode(request(http.MethodPost, "/workflows", validWorkflow, ada, http.StatusCreated))
		path := "/workflows/" + created["id"].(string)
		rejected = decode(request(http.MethodPut, path, nested, ada, http.StatusUnprocessableEntity))
		if got, _ := json.Marshal(rejected["errors"]); string(got) != want {
			t.Fatalf("errors = %s, want %s", got, want)
		}
		reloaded := decode(request(http.MethodGet, path, "", ada, http.StatusOK))
		if got, want := withoutIdentity(reloaded), canonical(validWorkflow); got != want {
			t.Fatalf("the workflow was changed:\n got  %s\n want %s", got, want)
		}
	})

	t.Run("a required property left out is refused, not saved as an empty text", func(t *testing.T) {
		const right = `"right": "urgent",`
		if !strings.Contains(validWorkflow, right) {
			t.Fatal("the fixture has no right to remove")
		}
		for _, c := range []struct{ name, body, want string }{
			{"right left out", strings.Replace(validWorkflow, right, "", 1),
				`[{"code":"required","field":"right","node_id":"urgent"}]`},
			{"right null", strings.Replace(validWorkflow, right, `"right": null,`, 1),
				`[{"code":"required","field":"right","node_id":"urgent"}]`},
			{"parameters of the trigger left out", strings.Replace(validWorkflow,
				`"capability_id": "message.received", "parameters": {}`, `"capability_id": "message.received"`, 1),
				`[{"code":"required","field":"parameters","node_id":"mail"}]`},
			{"name left out", strings.Replace(validWorkflow, `"name": "Bug mails to GitHub and Slack",`, "", 1),
				`[{"code":"required","field":"name"}]`},
		} {
			if c.body == validWorkflow {
				t.Fatalf("%s: the fixture was not changed", c.name)
			}
			before := countWorkflows(ada)
			rejected := decode(request(http.MethodPost, "/workflows", c.body, ada, http.StatusUnprocessableEntity))
			if got, _ := json.Marshal(rejected["errors"]); string(got) != c.want {
				t.Fatalf("POST, %s: errors = %s, want %s", c.name, got, c.want)
			}
			if after := countWorkflows(ada); after != before {
				t.Fatalf("POST, %s: a refused workflow was saved: %d workflows before, %d after", c.name, before, after)
			}

			// A refused replacement leaves the saved workflow as it was.
			created := decode(request(http.MethodPost, "/workflows", validWorkflow, ada, http.StatusCreated))
			path := "/workflows/" + created["id"].(string)
			rejected = decode(request(http.MethodPut, path, c.body, ada, http.StatusUnprocessableEntity))
			if got, _ := json.Marshal(rejected["errors"]); string(got) != c.want {
				t.Fatalf("PUT, %s: errors = %s, want %s", c.name, got, c.want)
			}
			reloaded := decode(request(http.MethodGet, path, "", ada, http.StatusOK))
			if got, want := withoutIdentity(reloaded), canonical(validWorkflow); got != want {
				t.Fatalf("PUT, %s: the workflow was changed:\n got  %s\n want %s", c.name, got, want)
			}
		}
	})

	t.Run("a NUL character is refused, not answered with a server error", func(t *testing.T) {
		body := strings.Replace(validWorkflow, `"{{ issue.url }}"`, `"hello\u0000"`, 1)
		rejected := decode(request(http.MethodPost, "/workflows", body, ada, http.StatusUnprocessableEntity))
		got, _ := json.Marshal(rejected["errors"])
		want := `[{"code":"invalid_character","field":"message","node_id":"notify"}]`
		if string(got) != want {
			t.Fatalf("errors = %s, want %s", got, want)
		}
	})

	t.Run("an unknown workflow is not found", func(t *testing.T) {
		request(http.MethodGet, "/workflows/0b8e6a52-3f1d-4a97-b2c4-9e5d7f1a6c38", "", ada, http.StatusNotFound)
		request(http.MethodPut, "/workflows/0b8e6a52-3f1d-4a97-b2c4-9e5d7f1a6c38", validWorkflow, ada, http.StatusNotFound)
	})
	t.Run("only the owner can enable a subscribed workflow", func(t *testing.T) {
		created := decode(request(http.MethodPost, "/workflows", validWorkflow, ada, http.StatusCreated))
		path := "/workflows/" + created["id"].(string)
		const on = `{"enabled":true}`
		request(http.MethodPatch, path, on, grace, http.StatusNotFound)
		for _, body := range []string{"{}", `{"enabled":null}`, `{"enabled":true,"other":true}`} {
			request(http.MethodPatch, path, body, ada, http.StatusUnprocessableEntity)
		}
		if decode(request(http.MethodPatch, path, on, ada, http.StatusOK))["enabled"] != true {
			t.Fatal("not enabled")
		}
		request(http.MethodPatch, path, `{} {}`, ada, http.StatusBadRequest)
		if decode(request(http.MethodGet, path, "", ada, http.StatusOK))["enabled"] != true {
			t.Fatal("malformed patch changed enabled state")
		}
		if _, err := pool.Exec(t.Context(), `DELETE FROM connections WHERE service='gmail'`); err != nil {
			t.Fatal(err)
		}
		request(http.MethodPatch, path, `{"enabled":false}`, ada, http.StatusOK)
		request(http.MethodPatch, path, on, ada, http.StatusUnprocessableEntity)
		if decode(request(http.MethodGet, path, "", ada, http.StatusOK))["enabled"] != false {
			t.Fatal("enabled without grant")
		}
	})

	t.Run("trigger availability follows API and live worker configuration", func(t *testing.T) {
		if _, err := pool.Exec(t.Context(), `INSERT INTO connections(user_id,service)
			SELECT id,'gmail' FROM users WHERE email='ada@example.test' ON CONFLICT DO NOTHING`); err != nil {
			t.Fatal(err)
		}
		source := hooks.Source{Service: "gmail", Capability: "message.received"}
		server.WithWorkflowPollers(hooks.Pollers{})
		created := decode(request(http.MethodPost, "/workflows", validWorkflow, ada, http.StatusCreated))
		path := "/workflows/" + created["id"].(string)
		if created["trigger_availability"] != "unavailable" {
			t.Fatal(created)
		}
		request(http.MethodPatch, path, `{"enabled":true}`, ada, http.StatusUnprocessableEntity)
		server.WithWorkflowPollers(hooks.Pollers{source: func(context.Context, hooks.PollRequest) (hooks.Page, error) {
			return hooks.Page{}, nil
		}})
		enabled := decode(request(http.MethodPatch, path, `{"enabled":true}`, ada, http.StatusOK))
		if enabled["enabled"] != true || enabled["trigger_availability"] != "waiting_worker" {
			t.Fatal(enabled)
		}
		const unavailable = `{"name":"unavailable",
		  "trigger":{"id":"report","service_id":"slack","capability_id":"message.posted","parameters":{"channel":"C123"}},
		  "reactions":[{"id":"ack","service_id":"slack","capability_id":"message.post",
		    "parameters":{"channel":"{{ report.channel }}","message":"Thanks"}}]}`
		denied := decode(request(http.MethodPut, path, unavailable, ada, http.StatusUnprocessableEntity))
		if got, _ := json.Marshal(denied["errors"]); string(got) != `[{"code":"trigger_unavailable","field":"capability_id","node_id":"report"}]` {
			t.Fatalf("unexpected trigger validation errors: %s", got)
		}
		if _, err := pool.Exec(t.Context(), `INSERT INTO poll_worker_capabilities(worker_id,queues) VALUES (uuidv7(),$1)`, []string{source.Queue()}); err != nil {
			t.Fatal(err)
		}
		if got := decode(request(http.MethodGet, path, "", ada, http.StatusOK))["trigger_availability"]; got != "available" {
			t.Fatalf("availability = %v", got)
		}
		second := decode(request(http.MethodPost, "/workflows", validWorkflow, ada, http.StatusCreated))
		assertListed := func(want string) {
			t.Helper()
			listed := decode(request(http.MethodGet, "/workflows", "", ada, http.StatusOK))["workflows"].([]any)
			found := 0
			for _, item := range listed {
				w := item.(map[string]any)
				if w["id"] == created["id"] || w["id"] == second["id"] {
					found++
					if w["trigger_availability"] != want {
						t.Fatalf("listed availability = %v, want %s", w["trigger_availability"], want)
					}
				}
			}
			if found != 2 {
				t.Fatalf("found %d workflows, want 2", found)
			}
		}
		assertListed("available")
		if _, err := pool.Exec(t.Context(), `UPDATE poll_worker_capabilities SET beat_at=clock_timestamp()-interval '1 minute'`); err != nil {
			t.Fatal(err)
		}
		assertListed("waiting_worker")
	})

	t.Run("integer parameters retain their exact HTTP values", func(t *testing.T) {
		body := `{"name":"exact number","trigger":{"id":"issue","service_id":"github","capability_id":"issue.opened","parameters":{"repository":"area/area"}},"reactions":[{"id":"comment","service_id":"github","capability_id":"issue.comment","parameters":{"repository":"area/area","number":9007199254740993,"body":"hello"}}]}`
		created := request(http.MethodPost, "/workflows", body, ada, http.StatusCreated)
		if !bytes.Contains(created.Body.Bytes(), []byte(`9007199254740993`)) {
			t.Fatalf("rounded number: %s", created.Body)
		}
		id := decode(created)["id"].(string)
		reloaded := request(http.MethodGet, "/workflows/"+id, "", ada, http.StatusOK)
		if !bytes.Contains(reloaded.Body.Bytes(), []byte(`9007199254740993`)) {
			t.Fatalf("rounded persisted number: %s", reloaded.Body)
		}
		fraction := strings.Replace(body, "9007199254740993", "1.0000000000000001", 1)
		request(http.MethodPost, "/workflows", fraction, ada, http.StatusUnprocessableEntity)
	})

}
