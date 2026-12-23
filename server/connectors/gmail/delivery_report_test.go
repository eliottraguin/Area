package gmail

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	gmailapi "google.golang.org/api/gmail/v1"
)

func TestDeliveryReports(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, child, from, path, submitted, failed string
		want                                                    bool
	}{
		{name: "delivery status", contentType: `Multipart/Report; report-type="Delivery-Status"; boundary=b`, want: true},
		{name: "international", contentType: "multipart/report; report-type=global-delivery-status", want: true},
		{name: "status part", contentType: "multipart/report", child: "message/delivery-status", want: true},
		{name: "standalone", contentType: "message/global-delivery-status", want: true},
		{name: "failed recipient", failed: "unknown@example.org", want: true},
		{name: "null sender", from: "Mail Delivery Subsystem <MAILER-DAEMON@example.org>", path: "<>", want: true},
		{name: "automated postmaster", from: "postmaster@example.org", submitted: "auto-generated; owner-email=root", want: true},
		{name: "forward", contentType: "multipart/mixed", child: "message/delivery-status"},
		{name: "read receipt", contentType: "multipart/report; report-type=disposition-notification"},
		{name: "vacation", from: "user@example.org", path: "<>", submitted: "auto-replied"},
		{name: "newsletter", from: "news@example.org", submitted: "auto-generated"},
		{name: "human postmaster", from: "postmaster@example.org"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			part := &gmailapi.MessagePart{
				Headers: []*gmailapi.MessagePartHeader{
					{Name: "Content-Type", Value: tc.contentType}, {Name: "From", Value: tc.from},
					{Name: "Return-Path", Value: tc.path}, {Name: "Auto-Submitted", Value: tc.submitted},
					{Name: "X-Failed-Recipients", Value: tc.failed}, {Name: "Subject", Value: "Delivery Status Notification (Failure)"},
				},
				Parts: []*gmailapi.MessagePart{nil, {MimeType: tc.child}},
			}
			if got := isDeliveryReport(part); got != tc.want {
				t.Errorf("isDeliveryReport = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestOversizedDeliveryReportIgnored(t *testing.T) {
	metadata := false
	client := testGmailClient(t, func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		body := `{"payload":{"body":{"data":"` + strings.Repeat("x", 8<<20) + `"}}}`
		if q.Get("format") == "metadata" {
			metadata = true
			for _, name := range []string{"From", "Return-Path", "Content-Type", "Auto-Submitted", "X-Failed-Recipients"} {
				if !slices.Contains(q["metadataHeaders"], name) {
					t.Errorf("missing %s", name)
				}
			}
			body = `{"id":"large","internalDate":"10000","labelIds":["INBOX"],"payload":{"headers":[{"name":"Content-Type","value":"multipart/report; report-type=delivery-status"}]}}`
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	event, err := client.message(t.Context(), "large", time.Unix(1, 0))
	if err != nil || event != nil || !metadata {
		t.Fatalf("report returned event=%v metadata=%v err=%v", event != nil, metadata, err)
	}
}
