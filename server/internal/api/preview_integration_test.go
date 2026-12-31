package api_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

func TestPreviewReaction(t *testing.T) {
	pool, _ := modelSession(t)
	getenv := func(k string) string {
		return map[string]string{"AREA_AI_PROVIDERS": "claude", "AREA_OAUTH_TOKEN_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}[k]
	}
	runtime, err := connectors.WorkflowConfig(pool, getenv)
	if err != nil {
		t.Fatal(err)
	}
	handler := api.NewServer(health.NewChecker(), runtime.Services, slog.New(slog.NewTextHandler(io.Discard, nil))).
		WithAccounts(pool, nil).WithModelPreview(runtime.ModelPreview).Handler()
	const path = "/services/claude/reactions/summarize/preview"

	answer := call(t, handler, http.MethodPost, path, `{"text":"The button does nothing."}`, http.StatusOK)
	for _, want := range []string{`"model":"claude-opus-5-6"`, `"input":"The button does nothing."`, "Summarize the bug report"} {
		if !strings.Contains(answer, want) {
			t.Errorf("preview lacks %s: %s", want, answer)
		}
	}
	for _, body := range []string{`{"text":""}`, `{"text":"  \n"}`} {
		call(t, handler, http.MethodPost, path, body, http.StatusUnprocessableEntity)
	}
	call(t, handler, http.MethodPost, path, `{}`, http.StatusUnprocessableEntity)
	for _, unknown := range []string{
		"/services/openai/reactions/summarize/preview", "/services/claude/reactions/translate/preview",
		"/services/gmail/reactions/mail.send/preview",
	} {
		call(t, handler, http.MethodPost, unknown, `{"text":"x"}`, http.StatusNotFound)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"text":"x"}`)))
	if res.Code != http.StatusUnauthorized {
		t.Fatal("an anonymous caller got a preview", res.Code)
	}
}
