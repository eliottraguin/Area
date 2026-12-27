package slack

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	slackapi "github.com/slack-go/slack"
)

func TestMessageParameters(t *testing.T) {
	for _, tc := range []struct {
		channel, message string
		valid            bool
	}{
		{"C123ABC", "Bug report", true}, {"G123ABC", strings.Repeat("é", 4000), true},
		{"#general", "x", false}, {"C123", " ", false}, {"C123", strings.Repeat("🐛", 4001), false},
	} {
		_, _, err := messageParameters(map[string]any{"channel": tc.channel, "message": tc.message})
		if (err == nil) != tc.valid {
			t.Errorf("channel %q: validation error %v", tc.channel, err)
		}
	}
}

func TestPostMessageDoesNotRetryFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response string
		failure  error
	}{
		{name: "slack denial", response: `{"ok":false,"error":"not_in_channel"}`},
		{name: "missing timestamp", response: `{"ok":true,"channel":"C123"}`},
		{name: "missing channel", response: `{"ok":true,"ts":"1730000000.000001"}`},
		{name: "malformed receipt", response: `{`},
		{name: "timeout", failure: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := slackapi.New("test-token", slackapi.OptionHTTPClient(&http.Client{Transport: oauthTransport(func(*http.Request) (*http.Response, error) {
				calls++
				if tc.failure != nil {
					return nil, tc.failure
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})}))
			_, err := postMessage(t.Context(), client, "C123", "Bug")
			if err == nil || calls != 1 {
				t.Fatalf("expected one failed request, calls=%d err=%v", calls, err)
			}
			if tc.failure != nil && !errors.Is(err, tc.failure) {
				t.Fatalf("lost timeout error: %v", err)
			}
		})
	}
}

func TestPostMessageUsesSlackClient(t *testing.T) {
	calls := 0
	client := slackapi.New("test-token", slackapi.OptionHTTPClient(&http.Client{Transport: oauthTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if strings.Contains(req.Header.Get("Content-Type"), "application/json") {
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatal(err)
			}
		} else {
			values, err := url.ParseQuery(string(body))
			if err != nil {
				t.Fatal(err)
			}
			payload = map[string]any{"channel": values.Get("channel"), "text": values.Get("text")}
		}
		if req.URL.Path != "/api/chat.postMessage" || payload["channel"] != "C123" || payload["text"] != "Bug report" {
			t.Errorf("unexpected Slack request")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"ok":true,"channel":"C123","ts":"123.456"}`))}, nil
	})}))
	out, err := postMessage(t.Context(), client, "C123", "Bug report")
	if err != nil || calls != 1 || out["message_id"] != "123.456" || out["channel"] != "C123" {
		t.Fatalf("post result: %v", err)
	}
}

func TestNotificationBlocks(t *testing.T) {
	for _, message := range []string{"hello", strings.Repeat("🐛", 3000), strings.Repeat("é", 4000)} {
		var got strings.Builder
		seen := map[string]bool{}
		for _, block := range notificationBlocks(message) {
			section := block.(*slackapi.SectionBlock)
			if !strings.HasPrefix(block.ID(), notificationPrefix) || seen[block.ID()] {
				t.Fatal("missing or repeated notification marker")
			}
			seen[block.ID()] = true
			if len([]rune(section.Text.Text)) > 3000 || section.Text.Type != slackapi.MarkdownType {
				t.Fatal("invalid section")
			}
			got.WriteString(section.Text.Text)
		}
		if got.String() != message {
			t.Fatal("notification text changed")
		}
	}
}
