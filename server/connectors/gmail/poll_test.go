package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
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
	if err != nil || !page.More || len(page.Occurrences) != 1 {
		t.Fatalf("first recovery page: %v", err)
	}
	var data map[string]string
	if err := json.Unmarshal(page.Occurrences[0].Payload, &data); err != nil || data["subject"] != "Résumé" || data["body"] != "A & B Bug" || data["from"] != "user@example.test" || data["message_id"] != "new" {
		t.Fatalf("unexpected mail %v", data)
	}
	req.Cursor = page.Next
	last, err := client.poll(t.Context(), req)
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
