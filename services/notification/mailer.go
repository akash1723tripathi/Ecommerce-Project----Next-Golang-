package notification

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// Mailer sends one rendered email.
type Mailer interface {
	Send(to string, e Email, messageID string) error
}

// SMTPMailer sends through an SMTP server. net/smtp upgrades to TLS with
// STARTTLS when the server offers it; with a username it authenticates
// (PLAIN, which net/smtp only allows over TLS or to localhost).
type SMTPMailer struct {
	Host     string
	Port     string
	Username string
	Password string
	From     mail.Address
}

func (m SMTPMailer) Send(to string, e Email, messageID string) error {
	rcpt, err := mail.ParseAddress(to)
	if err != nil {
		return fmt.Errorf("bad recipient: %w", err)
	}
	msg, err := buildMessage(m.From, *rcpt, e, messageID, m.Host)
	if err != nil {
		return err
	}
	var auth smtp.Auth
	if m.Username != "" {
		auth = smtp.PlainAuth("", m.Username, m.Password, m.Host)
	}
	return smtp.SendMail(net.JoinHostPort(m.Host, m.Port), auth, m.From.Address, []string{rcpt.Address}, msg)
}

func qp(s string) string {
	var b bytes.Buffer
	w := quotedprintable.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return b.String()
}

// buildMessage writes a multipart/alternative message (text + HTML). The
// Message-ID is derived from the event ID, so a re-sent duplicate can be
// recognised by mail clients.
func buildMessage(from, to mail.Address, e Email, messageID, host string) ([]byte, error) {
	boundary := make([]byte, 12)
	if _, err := rand.Read(boundary); err != nil {
		return nil, err
	}
	b := "stride-" + hex.EncodeToString(boundary)
	domain := host
	if at := strings.LastIndex(from.Address, "@"); at >= 0 {
		domain = from.Address[at+1:]
	}
	var buf bytes.Buffer
	header := func(k, v string) { fmt.Fprintf(&buf, "%s: %s\r\n", k, v) }
	header("From", from.String())
	header("To", to.String())
	header("Subject", mime.QEncoding.Encode("utf-8", e.Subject))
	header("Date", time.Now().UTC().Format(time.RFC1123Z))
	header("Message-ID", fmt.Sprintf("<%s@%s>", messageID, domain))
	header("MIME-Version", "1.0")
	header("Content-Type", fmt.Sprintf(`multipart/alternative; boundary="%s"`, b))
	buf.WriteString("\r\n")
	for _, part := range []struct{ kind, body string }{{"text/plain", e.Text}, {"text/html", e.HTML}} {
		fmt.Fprintf(&buf, "--%s\r\nContent-Type: %s; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n%s\r\n", b, part.kind, qp(part.body))
	}
	fmt.Fprintf(&buf, "--%s--\r\n", b)
	return buf.Bytes(), nil
}
