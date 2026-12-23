package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/text/encoding/htmlindex"
	gmailapi "google.golang.org/api/gmail/v1"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
)

func header(p *gmailapi.MessagePart, name string) string {
	if p == nil {
		return ""
	}
	for _, h := range p.Headers {
		if h != nil && strings.EqualFold(name, h.Name) {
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
var errInvalidCharset = errors.New("invalid or unsupported message charset")

func text(p *gmailapi.MessagePart, kind string) (string, error) {
	if p == nil {
		return "", nil
	}
	if p.Filename != "" || strings.HasPrefix(strings.ToLower(header(p, "Content-Disposition")), "attachment") {
		return "", nil
	}
	if strings.EqualFold(p.MimeType, kind) {
		if p.Body == nil {
			return "", nil
		}
		raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(p.Body.Data, "="))
		if err != nil {
			return "", errInvalidCharset
		}
		charset := "utf-8"
		if contentType := header(p, "Content-Type"); contentType != "" {
			_, params, err := mime.ParseMediaType(contentType)
			if err != nil {
				return "", errInvalidCharset
			}
			if params["charset"] != "" {
				charset = params["charset"]
			}
		}
		encoding, err := htmlindex.Get(charset)
		if err != nil {
			return "", errInvalidCharset
		}
		name, err := htmlindex.Name(encoding)
		if err != nil || (name == "utf-8" && !utf8.Valid(raw)) {
			return "", errInvalidCharset
		}
		decoded, err := io.ReadAll(encoding.NewDecoder().Reader(strings.NewReader(string(raw))))
		if err != nil || !utf8.Valid(decoded) || (name != "utf-8" && strings.ContainsRune(string(decoded), '\uFFFD')) {
			return "", errInvalidCharset
		}
		if kind == "text/html" {
			return visibleText(string(decoded)), nil
		}
		return string(decoded), nil
	}
	if !strings.HasPrefix(p.MimeType, "multipart/") {
		return "", nil
	}
	var chunks []string
	for _, sub := range p.Parts {
		s, err := text(sub, kind)
		if err != nil {
			return "", err
		}
		if s != "" {
			chunks = append(chunks, s)
		}
	}
	return strings.Join(chunks, "\n"), nil
}

func visibleText(data string) string {
	root, err := html.Parse(strings.NewReader(data))
	if err != nil {
		return ""
	}
	var text strings.Builder
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch node.Data {
			case "style", "script", "title", "template":
				return
			}
			for _, attr := range node.Attr {
				if strings.EqualFold(attr.Key, "hidden") {
					return
				}
			}
		}
		if node.Type == html.TextNode {
			text.WriteString(node.Data)
		}
		if node.Type == html.ElementNode {
			switch node.Data {
			case "br", "p", "div", "li", "tr", "td", "h1", "h2", "h3":
				text.WriteByte(' ')
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
		if node.Type == html.ElementNode {
			switch node.Data {
			case "p", "div", "li", "tr", "td", "h1", "h2", "h3":
				text.WriteByte(' ')
			}
		}
	}
	visit(root)
	return strings.Join(strings.Fields(text.String()), " ")
}

var messageID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func (c gmailClient) message(ctx context.Context, id string, since time.Time) (*hooks.Occurrence, error) {
	if !messageID.MatchString(id) {
		return nil, errInvalidResponse
	}
	msg, err := c.service.Users.Messages.Get("me", id).Format("full").Context(ctx).Do()
	err = providerFailure(err)
	if errors.Is(err, errResponseTooLarge) {
		msg, err = c.service.Users.Messages.Get("me", id).Format("metadata").
			MetadataHeaders("Subject", "From", automationHeader, traceHeader,
				"Content-Type", "Return-Path", "Auto-Submitted", "X-Failed-Recipients").Context(ctx).Do()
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
	if isDeliveryReport(msg.Payload) {
		return nil, nil
	}
	// Another AREA mailbox can act on this delivery. Stop only when the
	// automation returns to a sender, including a self-addressed message.
	trace := strings.TrimSpace(header(msg.Payload, traceHeader))
	path := c.trace.parse(trace)
	if path != nil && c.trace.visited(path) {
		return nil, nil
	}
	// Older AREA messages have only the marker. Trust it only on a sent copy.
	if slices.Contains(msg.LabelIds, "SENT") && strings.EqualFold(strings.TrimSpace(header(msg.Payload, automationHeader)), "yes") {
		return nil, nil
	}
	body, bodyErr := text(msg.Payload, "text/plain")
	if bodyErr == nil && strings.TrimSpace(body) == "" {
		body, bodyErr = text(msg.Payload, "text/html")
	}
	if bodyErr != nil {
		payload := []byte(`{"_area_trigger_error":"invalid_message_encoding"}`)
		return &hooks.Occurrence{ExternalID: id, OccurredAt: at, Payload: payload}, nil
	}
	fields := map[string]string{
		"message_id": id, "subject": header(msg.Payload, "Subject"),
		"from": header(msg.Payload, "From"), "body": body,
	}
	if path != nil {
		fields[engine.TriggerTraceKey] = trace
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return &hooks.Occurrence{ExternalID: id, OccurredAt: at, Payload: payload}, nil
}
