package gmail

import (
	"mime"
	"net/mail"
	"strings"

	gmailapi "google.golang.org/api/gmail/v1"
)

// Delivery reports are new messages from the mail server. They need not
// carry the trace of the original message that failed to reach its recipient.
func isDeliveryReport(p *gmailapi.MessagePart) bool {
	if p == nil {
		return false
	}
	kind, params, _ := mime.ParseMediaType(header(p, "Content-Type"))
	if kind == "" {
		kind = p.MimeType
	}
	if isStatusPart(kind) {
		return true
	}
	if strings.EqualFold(kind, "multipart/report") {
		report := params["report-type"]
		if strings.EqualFold(report, "delivery-status") || strings.EqualFold(report, "global-delivery-status") {
			return true
		}
		// Inspect only the report itself, never a forwarded message.
		for _, part := range p.Parts {
			if part != nil && isStatusPart(part.MimeType) {
				return true
			}
		}
	}
	// Some mail servers send plain-text bounces. Avoid matching ordinary
	// automatic replies or a human message based on its subject alone.
	if strings.TrimSpace(header(p, "X-Failed-Recipients")) != "" {
		return true
	}
	from, err := mail.ParseAddress(header(p, "From"))
	if err != nil {
		return false
	}
	local, _, _ := strings.Cut(from.Address, "@")
	if !strings.EqualFold(local, "mailer-daemon") && !strings.EqualFold(local, "postmaster") {
		return false
	}
	submitted, _, _ := strings.Cut(header(p, "Auto-Submitted"), ";")
	return strings.TrimSpace(header(p, "Return-Path")) == "<>" ||
		strings.EqualFold(strings.TrimSpace(submitted), "auto-generated")
}

func isStatusPart(kind string) bool {
	return strings.EqualFold(kind, "message/delivery-status") || strings.EqualFold(kind, "message/global-delivery-status")
}
