package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"
	gmailapi "google.golang.org/api/gmail/v1"

	"github.com/eliottraguin/area/server/internal/hooks"
)

func header(p *gmailapi.MessagePart, name string) string {
	if p == nil {
		return ""
	}
	for _, h := range p.Headers {
		if strings.EqualFold(name, h.Name) {
			if decoded, err := new(mime.WordDecoder).DecodeHeader(h.Value); err == nil {
				return decoded
			}
			return h.Value
		}
	}
	return ""
}

// Prefer plain text in multipart/alternative. Attachments and forwarded
// messages must not trigger the workflow on their own.
func text(p *gmailapi.MessagePart, kind string) string {
	if p == nil {
		return ""
	}
	if p.Filename != "" || strings.HasPrefix(strings.ToLower(header(p, "Content-Disposition")), "attachment") {
		return ""
	}
	if strings.EqualFold(p.MimeType, kind) {
		if p.Body == nil {
			return ""
		}
		raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(p.Body.Data, "="))
		if err != nil {
			return ""
		}
		if kind == "text/html" {
			return visibleText(string(raw))
		}
		return string(raw)
	}
	if !strings.HasPrefix(p.MimeType, "multipart/") {
		return ""
	}
	var chunks []string
	for _, sub := range p.Parts {
		if s := text(sub, kind); s != "" {
			chunks = append(chunks, s)
		}
	}
	return strings.Join(chunks, "\n")
}

func visibleText(data string) string {
	z := html.NewTokenizer(strings.NewReader(data))
	var text strings.Builder
	for {
		token := z.Next()
		switch token {
		case html.ErrorToken:
			return strings.Join(strings.Fields(text.String()), " ")
		case html.StartTagToken, html.EndTagToken:
			tag, _ := z.TagName()
			switch string(tag) {
			case "style", "script", "title":
				if token == html.StartTagToken {
					z.Next()
				}
			case "br", "p", "div", "li", "tr", "td", "h1", "h2", "h3":
				text.WriteByte(' ')
			}
		case html.TextToken:
			text.Write(z.Text())
		}
	}
}

var messageID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func (c gmailClient) message(ctx context.Context, id string, since time.Time) (*hooks.Occurrence, error) {
	if !messageID.MatchString(id) {
		return nil, errInvalidResponse
	}
	msg, err := c.service.Users.Messages.Get("me", id).Format("full").Context(ctx).Do()
	err = providerFailure(err)
	if errors.Is(err, errResponseTooLarge) {
		msg, err = c.service.Users.Messages.Get("me", id).Format("metadata").MetadataHeaders("Subject", "From").Context(ctx).Do()
		err = providerFailure(err)
	}
	if errors.Is(err, errNotFound) {
		return nil, nil // Deleted since listing.
	}
	if err != nil {
		return nil, err
	}
	if msg.Id != id || msg.InternalDate <= 0 {
		return nil, errInvalidResponse
	}
	at := time.UnixMilli(msg.InternalDate)
	if at.Before(since) || !slices.Contains(msg.LabelIds, "INBOX") || slices.Contains(msg.LabelIds, "DRAFT") {
		return nil, nil
	}
	body := text(msg.Payload, "text/plain")
	if strings.TrimSpace(body) == "" {
		body = text(msg.Payload, "text/html")
	}
	payload, err := json.Marshal(map[string]string{
		"message_id": id, "subject": header(msg.Payload, "Subject"),
		"from": header(msg.Payload, "From"), "body": body,
	})
	if err != nil {
		return nil, err
	}
	return &hooks.Occurrence{ExternalID: id, OccurredAt: at, Payload: payload}, nil
}
