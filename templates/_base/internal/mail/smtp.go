// Package mail renders outbox mail from embedded templates and delivers it
// over SMTP.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strings"
	"text/template"
	"time"

	"example.com/starter/internal/biz"
)

//go:embed templates
var files embed.FS

// kind describes one mail kind. Every kind has templates/<kind>.txt and
// templates/<kind>.html; a kind with a link path mails a single-use token as
// WEB_APP_URL + path + "?token=...".
type kind struct {
	subject  string
	linkPath string
	text     *template.Template
	html     *htmltemplate.Template
}

var kinds = map[string]*kind{
	biz.MailVerifyEmail:     {subject: "Verify your email address", linkPath: "/verify-email"},
	biz.MailResetPassword:   {subject: "Reset your password", linkPath: "/reset-password"},
	biz.MailPasswordChanged: {subject: "Your password was changed"},
}

// Templates are embedded, so a parse failure is a build defect.
func init() {
	for name, k := range kinds {
		k.text = template.Must(template.ParseFS(files, "templates/"+name+".txt"))
		k.html = htmltemplate.Must(htmltemplate.ParseFS(files, "templates/layout.html", "templates/"+name+".html"))
	}
}

// LinkChecker reports whether a token mailed for kind can still be redeemed.
// Senders skip mail whose token was used or replaced by a newer one.
type LinkChecker interface {
	LinkValid(ctx context.Context, kind, token string) (bool, error)
}

// SMTPSender delivers mail outbox events to an SMTP server. It upgrades the
// connection with STARTTLS whenever the server offers it and authenticates
// only when Username is set. It is safe for concurrent use.
type SMTPSender struct {
	Addr               string // host:port
	Username, Password string
	From               string // RFC 5322 address, such as "Starter <no-reply@example.com>"
	WebAppURL          string // base of mailed links, without a trailing slash
	// Links rejects superseded tokens. Nil relies on event expiry alone.
	Links LinkChecker
}

// templateData is what the templates can use.
type templateData struct {
	Subject, Name, Link string
}

// Send renders the event and hands it to the SMTP server. It wraps
// biz.ErrUndeliverable for unknown kinds, malformed payloads and permanent
// recipient rejections, and biz.ErrStale for superseded links. Error text
// never contains the recipient or the content.
func (s *SMTPSender) Send(ctx context.Context, e biz.OutboxEvent) error {
	k, ok := kinds[e.Kind]
	if !ok {
		return fmt.Errorf("unknown mail kind %q: %w", e.Kind, biz.ErrUndeliverable)
	}
	var p biz.MailPayload
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return fmt.Errorf("decode mail payload: %w", biz.ErrUndeliverable)
	}
	to, err := mail.ParseAddress(p.To)
	if err != nil {
		return fmt.Errorf("invalid recipient address: %w", biz.ErrUndeliverable)
	}
	to.Name = p.Name
	data := templateData{Subject: k.subject, Name: p.Name}
	if k.linkPath != "" {
		if p.Token == "" {
			return fmt.Errorf("%s mail without a token: %w", e.Kind, biz.ErrUndeliverable)
		}
		if s.Links != nil {
			valid, err := s.Links.LinkValid(ctx, e.Kind, p.Token)
			if err != nil {
				return fmt.Errorf("check link: %w", err)
			}
			if !valid {
				return biz.ErrStale
			}
		}
		data.Link = s.WebAppURL + k.linkPath + "?" + url.Values{"token": {p.Token}}.Encode()
	}
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return fmt.Errorf("invalid sender address: %w", err)
	}
	msg, err := compose(e, from, to, k, data)
	if err != nil {
		return err
	}
	defer clear(msg)
	return s.deliver(ctx, from.Address, to.Address, msg)
}

// compose builds a multipart/alternative message. Its Message-ID derives from
// the event ID so duplicate deliveries of one event can be recognised.
func compose(e biz.OutboxEvent, from, to *mail.Address, k *kind, data templateData) ([]byte, error) {
	var text, html bytes.Buffer
	if err := k.text.Execute(&text, data); err != nil {
		return nil, fmt.Errorf("render %s text: %w", e.Kind, err)
	}
	if err := k.html.ExecuteTemplate(&html, "layout", data); err != nil {
		return nil, fmt.Errorf("render %s html: %w", e.Kind, err)
	}
	defer clear(text.Bytes())
	defer clear(html.Bytes())

	var msg bytes.Buffer
	body := multipart.NewWriter(&msg)
	domain := from.Address[strings.LastIndexByte(from.Address, '@')+1:]
	for _, h := range [][2]string{
		{"From", from.String()},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", k.subject)},
		{"Date", time.Now().Format(time.RFC1123Z)},
		{"Message-ID", "<" + e.ID + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "multipart/alternative; boundary=" + body.Boundary()},
	} {
		fmt.Fprintf(&msg, "%s: %s\r\n", h[0], h[1])
	}
	msg.WriteString("\r\n")
	for _, part := range []struct {
		contentType string
		content     []byte
	}{{"text/plain; charset=utf-8", text.Bytes()}, {"text/html; charset=utf-8", html.Bytes()}} {
		w, err := body.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.contentType},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := qp.Write(part.content); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
	}
	if err := body.Close(); err != nil {
		return nil, err
	}
	return msg.Bytes(), nil
}

// deliver runs one SMTP transaction bounded by ctx. Once the server accepts
// the data the mail counts as sent, even if closing the session fails.
func (s *SMTPSender) deliver(ctx context.Context, from, to string, msg []byte) error {
	host, _, err := net.SplitHostPort(s.Addr)
	if err != nil {
		return fmt.Errorf("invalid SMTP address: %w", err)
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", s.Addr)
	if err != nil {
		return fmt.Errorf("smtp connect: %w", err)
	}
	defer conn.Close()
	// net/smtp has no context support: expire the connection with ctx instead.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return fmt.Errorf("smtp connect: %w", err)
		}
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return smtpError("greeting", err)
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}
	if s.Username != "" {
		// PlainAuth refuses to send credentials without TLS except to localhost.
		if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, host)); err != nil {
			return smtpError("auth", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return smtpError("mail from", err)
	}
	if err := c.Rcpt(to); err != nil {
		return smtpError("rcpt to", err)
	}
	w, err := c.Data()
	if err != nil {
		return smtpError("data", err)
	}
	if _, err := w.Write(msg); err != nil {
		return smtpError("data", err)
	}
	if err := w.Close(); err != nil {
		return smtpError("data", err)
	}
	_ = c.Quit() // Accepted already; a failed goodbye changes nothing.
	return nil
}

// smtpError keeps only the stage and reply code, since server text can echo
// the recipient. A permanent (5xx) reply to the recipient is undeliverable;
// every other failure is retried.
func smtpError(stage string, err error) error {
	reply, ok := errors.AsType[*textproto.Error](err)
	if !ok {
		return fmt.Errorf("smtp %s: %w", stage, err)
	}
	if stage == "rcpt to" && reply.Code >= 500 {
		return fmt.Errorf("smtp %s rejected with %d: %w", stage, reply.Code, biz.ErrUndeliverable)
	}
	return fmt.Errorf("smtp %s failed with %d", stage, reply.Code)
}
