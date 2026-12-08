package confirmation

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/mail"
	"net/smtp"
	"time"
)

type SMTP struct {
	Address        string
	From           string
	Username       string
	Password       string
	AllowPlaintext bool
}

func (s SMTP) Validate() error {
	if _, _, err := net.SplitHostPort(s.Address); err != nil {
		return errors.New("SMTP address must be host:port")
	}
	from, err := mail.ParseAddress(s.From)
	if err != nil || from.Address != s.From {
		return errors.New("SMTP sender must be a plain email address")
	}
	if (s.Username == "") != (s.Password == "") {
		return errors.New("SMTP username and password must be set together")
	}
	if s.AllowPlaintext && s.Username != "" {
		return errors.New("SMTP authentication requires TLS")
	}
	return nil
}

// Send delivers a confirmation code over SMTP. It returns stage-specific
// errors without copying relay replies, which may contain message details.
func (s SMTP) Send(ctx context.Context, recipient, code string, expiresAt time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", s.Address)
	if err != nil {
		return errors.New("connect to confirmation mail relay")
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return errors.New("set confirmation mail deadline")
	}
	host, _, _ := net.SplitHostPort(s.Address)
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return errors.New("initialize confirmation mail relay")
	}
	defer func() { _ = client.Close() }()
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return errors.New("secure connection to confirmation mail relay")
		}
	} else if !s.AllowPlaintext {
		return errors.New("confirmation mail relay does not offer STARTTLS")
	}
	if s.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.Username, s.Password, host)); err != nil {
			return errors.New("authenticate to confirmation mail relay")
		}
	}
	if err := client.Mail(s.From); err != nil {
		return errors.New("confirmation mail relay rejected sender")
	}
	if err := client.Rcpt(recipient); err != nil {
		return errors.New("confirmation mail relay rejected recipient")
	}
	body, err := client.Data()
	if err != nil {
		return errors.New("open confirmation mail message")
	}
	message := "From: " + s.From + "\r\nTo: " + recipient +
		"\r\nSubject: Confirm your AREA account\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" +
		"Use this six-digit code to confirm your AREA account. It expires at " +
		expiresAt.UTC().Format("15:04 UTC on 2 Jan 2006") + ".\r\n\r\n" + code + "\r\n"
	if _, err := io.WriteString(body, message); err != nil {
		return errors.New("write confirmation mail message")
	}
	if err := body.Close(); err != nil {
		return errors.New("confirmation mail relay rejected message")
	}
	// The relay has already accepted the message. A failed QUIT does not undo it.
	_ = client.Quit()
	return nil
}
