package slack

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBoundedBody(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		tooLarge   bool
	}{
		{"under limit", "abc", false},
		{"at limit", "abcd", false},
		{"over limit", "abcde", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &boundedBody{ReadCloser: io.NopCloser(strings.NewReader(tc.body)), remaining: 4}
			data, err := io.ReadAll(body)
			if errors.Is(err, errResponseTooLarge) != tc.tooLarge || len(data) > 4 {
				t.Fatalf("length=%d err=%v", len(data), err)
			}
		})
	}
}

func TestTransportRemovesEmptySDKToken(t *testing.T) {
	calls := 0
	transport := boundedTransport{next: oauthTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if _, present := req.PostForm["token"]; present || req.PostForm.Get("channel") != "C123" || req.PostForm.Get("text") != "hello" {
			t.Error("unexpected Slack form")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Header: make(http.Header)}, nil
	})}
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{"token=&channel=C123&text=hello", true},
		{"token=unexpected&channel=C123&text=hello", false},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://slack.com/api/chat.postMessage", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := transport.RoundTrip(req)
		if (err == nil) != tc.ok {
			t.Fatalf("unexpected result: %v", err)
		}
		if resp != nil {
			_ = resp.Body.Close()
		}
	}
	if calls != 1 {
		t.Fatalf("unexpected number of provider calls: %d", calls)
	}
}
