package gmail

import (
	"encoding/base64"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"unicode"

	gmailapi "google.golang.org/api/gmail/v1"
)

// Only responseMail supplies the thread and validated RFC message identifiers.
type outgoingMail struct {
	to, subject         string
	threadID, inReplyTo string
	references          []string
}

func (m outgoingMail) message(body, trace string) (*gmailapi.Message, error) {
	recipient, err := mail.ParseAddress(m.to)
	if err != nil || strings.IndexFunc(m.to, unicode.IsControl) >= 0 {
		return nil, invalidMail("Expected a single recipient address")
	}
	recipient.Name = ""
	subject := mime.QEncoding.Encode("UTF-8", m.subject)
	if strings.IndexFunc(m.subject, unicode.IsControl) >= 0 || len("Subject: ")+len(subject) > 998 {
		return nil, invalidMail("Expected a subject that fits on one email header line")
	}

	var raw strings.Builder
	fmt.Fprintf(&raw, "To: %s\r\nSubject: %s\r\n", recipient.String(), subject)
	auto := "auto-generated"
	if m.threadID != "" {
		auto = "auto-replied"
		fmt.Fprintf(&raw, "In-Reply-To: %s\r\n", m.inReplyTo)
		// Fold between IDs to keep long conversations within the line limit.
		fmt.Fprintf(&raw, "References: %s\r\n", strings.Join(m.references, "\r\n "))
	}
	fmt.Fprintf(&raw, "%s: yes\r\n%s: %s\r\nAuto-Submitted: %s\r\n", automationHeader, traceHeader, trace, auto)
	raw.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	writer := quotedprintable.NewWriter(&raw)
	if _, err := writer.Write([]byte(body)); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return &gmailapi.Message{ThreadId: m.threadID, Raw: base64.RawURLEncoding.EncodeToString([]byte(raw.String()))}, nil
}
