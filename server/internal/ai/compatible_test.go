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

func TestCompatibleSendsInstructionsApartFromInput(t *testing.T) {
	var body struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	var path, authorization string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"short"},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()
	provider := ai.Compatible{BaseURL: server.URL + "/v1/", Model: "some-model"}

	answer, err := provider.Generate(t.Context(), ai.Request{Instructions: "rules", Input: "untrusted", APIKey: "sk-test"})
	if err != nil || answer != "short" {
		t.Fatal(answer, err)
	}
	if path != "/v1/chat/completions" || authorization != "Bearer sk-test" || body.Model != "some-model" {
		t.Fatal(path, authorization, body.Model)
	}
	if len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[0].Content != "rules" ||
		body.Messages[1].Role != "user" || body.Messages[1].Content != "untrusted" {
		t.Fatal(body.Messages)
	}
	if _, err := provider.Generate(t.Context(), ai.Request{}); err != nil || authorization != "" {
		t.Fatal("a keyless request has an Authorization header", authorization, err)
	}
}

func TestCompatibleFailures(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   ai.Failure
	}{
		{401, `{"error":"bad key sk-test"}`, ai.KeyRejected},
		{404, ``, ai.BadRequest},
		{429, ``, ai.RateLimited},
		{503, ``, ai.Unavailable},
		{302, ``, ai.BadRequest},
		{200, `not json`, ai.Unavailable},
		{200, `{"choices":[]}`, ai.Unavailable},
		{200, `{"choices":[{"message":{"content":"cu"},"finish_reason":"length"}]}`, ai.Truncated},
		{200, `{"choices":[{"message":{},"finish_reason":"content_filter"}]}`, ai.Refused},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "http://elsewhere.test")
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		}))
		_, err := ai.Compatible{BaseURL: server.URL, Model: "m"}.Generate(t.Context(), ai.Request{APIKey: "sk-test"})
		server.Close()
		if !errors.Is(err, c.want) || strings.Contains(err.Error(), "sk-test") {
			t.Errorf("%d %s: %v, want %v", c.status, c.body, err, c.want)
		}
	}
}
