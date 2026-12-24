package gmail

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"testing"

	"golang.org/x/oauth2"
	gmailapi "google.golang.org/api/gmail/v1"

	"github.com/eliottraguin/area/server/internal/engine"
)

func TestResponseLoadsOnlySourceHeaders(t *testing.T) {
	client := testGmailClient(t, func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/gmail/v1/users/me/messages/a1" || q.Get("format") != "metadata" ||
			!slices.Equal(q["metadataHeaders"], []string{"From", "Reply-To", "Subject", "Message-ID", "References", "In-Reply-To"}) {
			t.Fatalf("unexpected metadata request: %s", r.URL)
		}
		body := `{"id":"a1","threadId":"t1","payload":{"headers":[
			{"name":"from","value":"Customer <customer@example.org>"},
			{"name":"subject","value":"=?UTF-8?Q?R=C3=A9sum=C3=A9?="},
			{"name":"Message-Id","value":"<parent@example.org>"},
			{"name":"In-Reply-To","value":"<root@example.org>"}
		]}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	draft, err := responseMail(t.Context(), client.service, "a1")
	if err != nil {
		t.Fatal(err)
	}
	sent, err := draft.message("Bonjour", "trace")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(sent.Raw)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || sent.ThreadId != "t1" || subject != "Résumé" || msg.Header.Get("To") != "<customer@example.org>" ||
		msg.Header.Get("References") != "<root@example.org> <parent@example.org>" || msg.Header.Get("In-Reply-To") != "<parent@example.org>" {
		t.Errorf("incorrect reply headers: %v", msg.Header)
	}
}

func TestResponseRejectsAmbiguousOrUnsafeHeaders(t *testing.T) {
	for name, value := range map[string]string{
		"Reply-To":   "a@example.org, b@example.org",
		"Subject":    "Hello\r\nBcc: other@example.org",
		"References": "<valid@example.org>\r\nBcc: other@example.org",
		"Message-ID": "<second@example.org>",
		"From":       "other@example.org",
	} {
		t.Run(name, func(t *testing.T) {
			source := &gmailapi.Message{ThreadId: "thread", Payload: &gmailapi.MessagePart{
				Headers: []*gmailapi.MessagePartHeader{
					{Name: "from", Value: "alice@example.org"},
					{Name: "message-id", Value: "<id@example.org>"},
					{Name: name, Value: value},
				},
			}}
			draft, err := replyHeaders(source)
			if err == nil {
				_, err = draft.message("reply", "trace")
			}
			var failure *engine.NodeError
			if !errors.As(err, &failure) || !failure.Permanent || strings.Contains(err.Error(), "example.org") {
				t.Fatalf("unsafe header accepted or exposed: %v", err)
			}
		})
	}
}

func TestResponseRejectsInvalidSourceIDBeforeFetching(t *testing.T) {
	client := testGmailClient(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid source identifier reached Gmail")
		return nil, nil
	})
	for _, id := range []string{"", "a/b", "one?format=full", "<rfc@example.test>"} {
		var failure *engine.NodeError
		if _, err := responseMail(t.Context(), client.service, id); !errors.As(err, &failure) || !failure.Permanent {
			t.Fatalf("invalid source ID: %v", err)
		}
	}
}

func TestResponseRefusesMissingSource(t *testing.T) {
	for _, body := range []string{
		`{}`,
		`{"id":"other","threadId":"t","payload":{}}`,
		`{"id":"abc","payload":{}}`,
		`{"id":"abc","threadId":"t"}`,
		`{"id":"abc","threadId":"t","payload":{"headers":[{"name":"From","value":"a@example.org"}]}}`,
		`{"id":"abc","threadId":"t","payload":{"headers":[{"name":"Message-ID","value":"abc"}]}}`,
	} {
		client := testGmailClient(t, func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		if _, err := responseMail(t.Context(), client.service, "abc"); err == nil {
			t.Errorf("accepted incomplete source: %s", body)
		}
	}
}

func TestReplyDoesNotRepeatUnconfirmedDelivery(t *testing.T) {
	c, r := deliveryFixture(t)
	r.Capability = "mail.response"
	r.Parameters = map[string]any{"message_id": "abc", "body": "Received"}
	for _, tc := range []struct {
		name, response, code string
	}{
		{"wrong-thread", `{"id":"result","threadId":"other"}`, "gmail_thread_unconfirmed"},
		{"no-thread", `{"id":"result"}`, "gmail_thread_unconfirmed"},
		{"missing-id", `{"threadId":"original"}`, "message_outcome_unknown"},
		{"response-lost", "", "message_outcome_unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			step := r
			step.IdempotencyKey += "-" + tc.name
			sends := 0
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
						`{"id":"abc","threadId":"original","payload":{"headers":[{"name":"From","value":"user@example.org"},{"name":"Message-ID","value":"<parent@example.org>"}]}}`))}, nil
				}
				sends++
				if tc.response == "" {
					return nil, io.ErrUnexpectedEOF
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})}
			ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
			for _, code := range []string{tc.code, "message_outcome_unknown"} {
				var failure *engine.NodeError
				if _, err := c.React(ctx, step); !errors.As(err, &failure) || !failure.Permanent || failure.Code != code {
					t.Fatalf("expected %s: %v", code, err)
				}
			}
			if sends != 1 {
				t.Fatalf("sent %d replies", sends)
			}
		})
	}
}
