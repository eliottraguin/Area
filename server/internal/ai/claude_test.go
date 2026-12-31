package ai_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eliottraguin/area/server/internal/ai"
)

func claudeAnswer(stop string) string {
	return `{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-6",` +
		`"content":[{"type":"thinking","thinking":"","signature":"s"},{"type":"text","text":"short"}],` +
		`"stop_reason":"` + stop + `","usage":{"input_tokens":1,"output_tokens":1}}`
}

func TestClaudeRequest(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-server")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "server-token")
	var body map[string]any
	var headers http.Header
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, headers, body = r.URL.Path, r.Header.Clone(), nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(claudeAnswer("end_turn")))
	}))
	defer server.Close()
	request := ai.Request{Instructions: "rules", Input: "untrusted", APIKey: "sk-user"}

	answer, err := ai.Claude{Model: ai.DefaultClaudeModel, BaseURL: server.URL}.Generate(t.Context(), request)
	if err != nil || answer != "short" {
		t.Fatal(answer, err)
	}
	if path != "/v1/messages" || headers.Get("X-Api-Key") != "" || headers.Get("Authorization") != "Bearer sk-user" {
		t.Fatalf("%s: key=%q authorization=%q", path, headers.Get("X-Api-Key"), headers.Get("Authorization"))
	}
	sent, _ := json.Marshal(body)
	for _, want := range []string{`"model":"claude-opus-5-6"`, `"fallbacks":"default"`, `"effort":"low"`, `"rules"`, `"untrusted"`} {
		if !strings.Contains(string(sent), want) {
			t.Errorf("request lacks %s: %s", want, sent)
		}
	}
	if !strings.Contains(headers.Get("Anthropic-Beta"), "server-side-fallback") {
		t.Error("fallback beta missing")
	}

	if _, err := (ai.Claude{Model: "claude-haiku-4-5", BaseURL: server.URL}).Generate(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	if body["fallbacks"] != nil || body["output_config"] != nil {
		t.Fatal("an older model got settings it rejects", body)
	}
}

func TestClaudeFailures(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   ai.Failure
	}{
		{401, `{"type":"error","error":{"type":"authentication_error","message":"sk-user"}}`, ai.KeyRejected},
		{404, `{}`, ai.BadRequest},
		{429, `{}`, ai.RateLimited},
		{529, `{}`, ai.Unavailable},
		{200, `not json`, ai.Unavailable},
		{200, claudeAnswer("refusal"), ai.Refused},
		{200, claudeAnswer("max_tokens"), ai.Truncated},
	} {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		}))
		_, err := ai.Claude{Model: "m", BaseURL: server.URL}.Generate(t.Context(), ai.Request{Input: "x", APIKey: "sk-user"})
		server.Close()
		if !errors.Is(err, c.want) || strings.Contains(err.Error(), "sk-user") || calls != 1 {
			t.Errorf("%d: %v after %d calls, want %v", c.status, err, calls, c.want)
		}
	}
	if _, err := (ai.Claude{}).Generate(t.Context(), ai.Request{}); !errors.Is(err, ai.KeyRejected) {
		t.Fatal("a request without key was sent", err)
	}
}
