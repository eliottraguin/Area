package gmail

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"testing"
)

func TestOutgoingMail(t *testing.T) {
	params := map[string]any{"to": "Alice <alice@example.org>", "subject": "Résumé", "body": "Bonjour,\nÇa va ?"}
	draft, err := newMail(params)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := draft.message("Bonjour,\nÇa va ?", "trace")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(msg.Raw)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Header.Get("X-AREA-Automated") != "yes" || parsed.Header.Get("Auto-Submitted") != "auto-generated" {
		t.Fatal("missing automation headers")
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject"))
	if err != nil || subject != "Résumé" || parsed.Header.Get("To") != "<alice@example.org>" {
		t.Fatalf("headers %v", parsed.Header)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(parsed.Body))
	if err != nil || string(body) != "Bonjour,\r\nÇa va ?" {
		t.Fatalf("body %q", body)
	}
	for key, value := range map[string]any{"to": "invalid", "subject": "Hello\r\nBcc: other@example.org"} {
		old := params[key]
		params[key] = value
		bad, err := newMail(params)
		if err == nil {
			_, err = bad.message("hello", "trace")
		}
		if err == nil {
			t.Errorf("accepted invalid %s", key)
		}
		params[key] = old
	}
}
