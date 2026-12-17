package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gmailapi "google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"

	"github.com/eliottraguin/area/server/internal/hooks"
)

func TestExpiredHistoryResumesFromLastSync(t *testing.T) {
	req := hooks.PollRequest{Since: time.Unix(100, 0), Cursor: `{"history":"8","synced_at":"1970-01-01T00:10:00Z"}`}
	var calls int
	client := testGmailClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		respond := func(code int, data string) (*http.Response, error) {
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(data))}, nil
		}
		switch strings.TrimPrefix(r.URL.Path, "/gmail/v1/users/me/") {
		case "history":
			return respond(http.StatusNotFound, "")
		case "profile":
			return respond(http.StatusOK, `{"historyId":"50"}`)
		case "messages":
			q := r.URL.Query()
			if q.Get("q") != "after:539" || q.Get("labelIds") != "INBOX" {
				t.Fatal("incorrect recovery window")
			}
			if q.Get("pageToken") == "next" {
				return respond(http.StatusOK, `{"messages":[{"id":"gone"}]}`)
			}
			return respond(http.StatusOK, `{"nextPageToken":"next","messages":[{"id":"new"}]}`)
		case "messages/gone":
			return respond(http.StatusNotFound, "")
		case "messages/new":
			htmlBody := base64.URLEncoding.EncodeToString([]byte("<style>ignore</style><p>A &amp; B</p><p>Bug</p>"))
			return respond(http.StatusOK, fmt.Sprintf(`{"id":"new","internalDate":"550000","labelIds":["INBOX"],
    "payload":{"mimeType":"multipart/mixed","headers":[{"name":"from","value":"user@example.test"},{"name":"Subject","value":"=?UTF-8?Q?R=C3=A9sum=C3=A9?="}],
    "parts":[{"mimeType":"text/plain","filename":"notes.txt","body":{"data":"cHJpdmF0ZQ"}},
    {"mimeType":"multipart/alternative","parts":[{"mimeType":"text/html","body":{"data":%q}}]}]}}`, htmlBody))
		default:
			t.Fatalf("unexpected request %s", r.URL.Path)
			return nil, nil
		}
	})
	page, err := client.poll(t.Context(), req)
	if err != nil || !page.More || len(page.Occurrences) != 0 {
		t.Fatalf("first recovery page: %v", err)
	}
	req.Cursor = page.Next
	page, err = client.poll(t.Context(), req)
	if err != nil || !page.More || len(page.Occurrences) != 1 {
		t.Fatalf("recovered message: %v", err)
	}
	var data map[string]string
	if err := json.Unmarshal(page.Occurrences[0].Payload, &data); err != nil || data["subject"] != "Résumé" || data["body"] != "A & B Bug" || data["from"] != "user@example.test" || data["message_id"] != "new" {
		t.Fatalf("unexpected mail %v", data)
	}
	req.Cursor = page.Next
	last, err := client.poll(t.Context(), req)
	if err != nil || !last.More {
		t.Fatalf("second recovery page: %v", err)
	}
	req.Cursor = last.Next
	last, err = client.poll(t.Context(), req)
	var pos cursor
	if err != nil || last.More || len(last.Occurrences) != 0 || calls != 6 || json.Unmarshal([]byte(last.Next), &pos) != nil || pos.ScanFrom != nil || pos.History != "50" {
		t.Fatalf("last recovery page: %v %v", last, err)
	}
}

func TestOversizedMailKeepsSubject(t *testing.T) {
	client := testGmailClient(t, func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Query().Get("format") {
		case "full":
			body = `{"payload":{"body":{"data":"` + strings.Repeat("x", 8<<20) + `"}}}`
		case "metadata":
			body = `{"id":"large","internalDate":"10000","labelIds":["INBOX"],
				"payload":{"headers":[{"name":"Subject","value":"Bug report"}]}}`
		default:
			t.Fatal("unexpected message format")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	event, err := client.message(t.Context(), "large", time.Unix(1, 0))
	if err != nil || event == nil {
		t.Fatalf("lost oversized mail: %v", err)
	}
	var data map[string]string
	if err := json.Unmarshal(event.Payload, &data); err != nil || data["subject"] != "Bug report" || data["body"] != "" {
		t.Fatalf("unexpected metadata %v", data)
	}
}

func testGmailClient(t *testing.T, send func(*http.Request) (*http.Response, error)) gmailClient {
	t.Helper()
	service, err := gmailapi.NewService(context.Background(), option.WithHTTPClient(&http.Client{Transport: boundedTransport{send: send}}))
	if err != nil {
		t.Fatal(err)
	}
	return gmailClient{service: service}
}

func TestLimitedBodyBoundary(t *testing.T) {
	for _, tc := range []struct {
		size     int
		tooLarge bool
	}{{7, false}, {8, false}, {9, true}} {
		b := &limitedBody{ReadCloser: io.NopCloser(strings.NewReader(strings.Repeat("x", tc.size))), remaining: 8}
		_, err := io.ReadAll(b)
		if errors.Is(err, errResponseTooLarge) != tc.tooLarge {
			t.Fatalf("size %d: %v", tc.size, err)
		}
	}
}

func TestVisibleTextIgnoresHidden(t *testing.T) {
	got := visibleText(`<div hidden><p>bug</p></div><p>Routine <span hidden>secret</span> update</p>`)
	if got != "Routine update" {
		t.Fatalf("got %q", got)
	}
}

func TestMessageCharsets(t *testing.T) {
	mk := func(charset string, body []byte) *gmailapi.MessagePart {
		return &gmailapi.MessagePart{MimeType: "text/plain", Headers: []*gmailapi.MessagePartHeader{{Name: "Content-Type", Value: "text/plain; charset=" + charset}}, Body: &gmailapi.MessagePartBody{Data: base64.RawURLEncoding.EncodeToString(body)}}
	}
	got, err := text(mk("windows-1252", []byte{0x63, 0x61, 0x66, 0xe9}), "text/plain")
	if err != nil || got != "café" {
		t.Fatalf("got %q, %v", got, err)
	}
	got, err = text(mk("utf-8", []byte("bug �")), "text/plain")
	if err != nil || got != "bug �" {
		t.Fatalf("valid replacement character: got %q, %v", got, err)
	}
	if _, err = text(mk("utf-8", []byte{0xff}), "text/plain"); !errors.Is(err, errInvalidCharset) {
		t.Fatalf("malformed UTF-8: got %v", err)
	}
	_, err = text(mk("unknown-charset", []byte("abc")), "text/plain")
	if !errors.Is(err, errInvalidCharset) {
		t.Fatalf("got %v", err)
	}
}

func TestInvalidMessageEncodingDoesNotExposeContent(t *testing.T) {
	client := testGmailClient(t, func(_ *http.Request) (*http.Response, error) {
		body := `{"id":"invalid","internalDate":"10000","labelIds":["INBOX"],
			"payload":{"mimeType":"text/plain","headers":[{"name":"Subject","value":"private"},{"name":"Content-Type","value":"text/plain; charset=unknown-charset"}],"body":{"data":"cHJpdmF0ZQ"}}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	event, err := client.message(t.Context(), "invalid", time.Unix(1, 0))
	if err != nil || event == nil || string(event.Payload) != `{"_area_trigger_error":"invalid_message_encoding"}` {
		t.Fatalf("invalid message: %#v, %v", event, err)
	}
}

func TestSelfDelivery(t *testing.T) {
	for _, automated := range []bool{false, true} {
		client := testGmailClient(t, func(r *http.Request) (*http.Response, error) {
			headers := "[]"
			if automated {
				headers = `[{"name":"x-area-automated","value":"yes"}]`
			}
			data := fmt.Sprintf(`{"id":"abc","internalDate":"1000","labelIds":["INBOX","SENT"],"payload":{"headers":%s}}`, headers)
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(data))}, nil
		})
		event, err := client.message(t.Context(), "abc", time.Time{})
		if err != nil || (event == nil) != automated {
			t.Fatalf("automated=%t event=%v err=%v", automated, event, err)
		}
	}
}
