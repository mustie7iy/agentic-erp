// Package smtpclient submits a plain-text e-mail to a tenant's own SMTP
// submission server (V071, ADR-0065 As built V071; ADR-0017 As built for
// its credentials): over TLS from the start (port 465) or upgraded by
// STARTTLS (port 587), never in the clear, signed in with the account's
// user and password (AUTH PLAIN, only over TLS), the connection dialled
// through the egress control, which refuses addresses that are not public
// (ADR-0033, ADR-0041). The message is one text/plain part in UTF-8,
// quoted-printable: no attachment, no HTML (product owner 2026-12-21).
package smtpclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The ways a connection is secured: TLS from the start, or STARTTLS.
const (
	TLS      = "tls"
	StartTLS = "starttls"
)

// DialTimeout bounds the connection and the TLS handshake; the whole
// exchange is bounded by the caller's context.
const DialTimeout = 10 * time.Second

// Server is a tenant's SMTP submission server and the account it signs
// in with.
type Server struct {
	Host     string
	Port     int
	Security string // TLS or StartTLS
	Username string
	Password string
	// Control judges every address dialled (a net.Dialer Control): the
	// server is a tenant's, so egress.DialControl's. A server without one
	// is never dialled.
	Control func(network, address string, c syscall.RawConn) error
	// Roots are the certificates the server's must chain to; nil: the
	// system's.
	Roots *x509.CertPool
}

// Settings are a tenant's server as its connector names it (integration,
// kind email): the connector's name, the server and the account, the
// address mail comes from with its display name, and the password by
// reference alone, resolved into a Server where it is dialled.
type Settings struct {
	Connector string
	Host      string
	Port      int
	Security  string
	Username  string
	From      string
	FromName  string
	SecretRef string
}

// Message is an e-mail: its Message-ID (without angle brackets), its
// sender's address and display name, its one recipient, its subject, its
// plain-text body, lines separated by line feeds, and its date.
type Message struct {
	ID       string
	From     string
	FromName string
	To       string
	Subject  string
	Body     string
	Date     time.Time
}

// Error is the server refusing a command: Permanent for a 5xx reply,
// which sending again would meet again (a recipient refused, the
// sign-in refused), else a 4xx one, worth another attempt.
type Error struct {
	Code      int
	Permanent bool
	Step      string
	Msg       string
}

func (e *Error) Error() string { return fmt.Sprintf("smtpclient: %s: %d %s", e.Step, e.Code, e.Msg) }

// The steps a refusal is named by that the caller tells apart: the
// account's sign-in and the sender (MAIL FROM), which the server's
// configuration answers, not the recipient.
const (
	StepSignIn   = "sign in"
	StepMailFrom = "mail from"
)

// ErrInsecure is a server offering no STARTTLS where it is asked for: the
// password is never sent in the clear.
var ErrInsecure = errors.New("smtpclient: the server offers no STARTTLS")

// Send submits m to the server. Cancelling ctx closes the connection, so
// a server that stops answering does not hold the caller. A refusal is
// an *Error; anything else (the address refused by the control, the
// connection, TLS, a time-out) is a plain error, worth another attempt.
func Send(ctx context.Context, s Server, m Message) error {
	if s.Control == nil {
		return errors.New("smtpclient: no dial control: a tenant's server is reached through the egress control alone")
	}
	content, err := m.content()
	if err != nil {
		return err
	}
	d := net.Dialer{Timeout: DialTimeout, Control: s.Control}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if err != nil {
		return fmt.Errorf("smtpclient: connect to %s: %w", s.Host, err)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() }) // closing unblocks the exchange; its error is the exchange's
	defer stop()
	defer func() { _ = conn.Close() }() // closed after QUIT or on failure; nothing is lost by closing
	tc := &tls.Config{ServerName: s.Host, RootCAs: s.Roots, MinVersion: tls.VersionTLS12}
	if s.Security == TLS {
		conn = tls.Client(conn, tc)
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return refusal("greeting", err)
	}
	if err := secure(c, s, tc); err != nil {
		return err
	}
	return submit(c, m.From, m.To, content)
}

// secure upgrades a STARTTLS connection and signs in.
func secure(c *smtp.Client, s Server, tc *tls.Config) error {
	if s.Security != TLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return ErrInsecure
		}
		if err := c.StartTLS(tc); err != nil {
			return refusal("starttls", err)
		}
	}
	if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
		return refusal(StepSignIn, err)
	}
	return nil
}

// submit sends the envelope and the content and ends the session.
func submit(c *smtp.Client, from, to string, content []byte) error {
	if err := c.Mail(from); err != nil {
		return refusal(StepMailFrom, err)
	}
	if err := c.Rcpt(to); err != nil {
		return refusal("recipient", err)
	}
	w, err := c.Data()
	if err != nil {
		return refusal("data", err)
	}
	// A failed write shows again at Close, which also reads the server's
	// reply to the message: the two are judged together.
	_, werr := w.Write(content)
	if err := errors.Join(werr, w.Close()); err != nil {
		return refusal("message", err)
	}
	_ = c.Quit() // the server took the message (DATA was answered 250): a failed QUIT loses nothing of it
	return nil
}

// refusal is a server's reply refusing a step as an *Error, or the
// step's other failure as it is.
func refusal(step string, err error) error {
	var te *textproto.Error
	if errors.As(err, &te) {
		return &Error{Code: te.Code, Permanent: te.Code >= 500, Step: step, Msg: te.Msg}
	}
	return fmt.Errorf("smtpclient: %s: %w", step, err)
}

// headerSafe refuses a header value holding a line break, which would
// start another header.
func headerSafe(name, v string) error {
	if strings.ContainsAny(v, "\r\n") {
		return fmt.Errorf("smtpclient: the %s holds a line break", name)
	}
	return nil
}

// content is the message as submitted: its headers and its body,
// quoted-printable, lines ended CRLF.
func (m Message) content() ([]byte, error) {
	for name, v := range map[string]string{"message id": m.ID, "sender": m.From, "sender's name": m.FromName, "recipient": m.To, "subject": m.Subject} {
		if err := headerSafe(name, v); err != nil {
			return nil, err
		}
	}
	if _, err := mail.ParseAddress(m.To); err != nil {
		// The address is left out: errors are logged, and it is personal data.
		return nil, fmt.Errorf("smtpclient: the recipient is no address: %w", err)
	}
	var b bytes.Buffer
	from := (&mail.Address{Name: m.FromName, Address: m.From}).String()
	for _, h := range [][2]string{{"From", from}, {"To", "<" + m.To + ">"}, {"Subject", mime.QEncoding.Encode("utf-8", m.Subject)},
		{"Date", m.Date.Format(time.RFC1123Z)}, {"Message-ID", "<" + m.ID + ">"}, {"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"}, {"Content-Transfer-Encoding", "quoted-printable"}} {
		b.WriteString(fold(h[0]+": "+h[1]) + "\r\n")
	}
	b.WriteString("\r\n")
	w := quotedprintable.NewWriter(&b)
	_, _ = w.Write([]byte(m.Body)) // into a bytes.Buffer, which never fails
	_ = w.Close()                  // as Write
	return b.Bytes(), nil
}

// foldAt is the length a header line is folded at where it can be (RFC
// 5322 §2.1.1: 78 recommended, 998 at most).
const foldAt = 78

// fold breaks a header line at its spaces into lines of at most foldAt
// characters where a space allows (runs of spaces, and those at either
// end, made one or none, so no continuation line is blank), each continued by a space (RFC 5322
// §2.2.3): a long subject, or one encoded word after another of a
// non-ASCII one, never makes a line a server refuses. Unfolding gives the
// line back.
func fold(line string) string {
	var b strings.Builder
	n := 0
	for i, word := range strings.Fields(line) {
		switch {
		case i == 0:
		case n+1+len(word) > foldAt:
			b.WriteString("\r\n")
			n = 0
			fallthrough
		default:
			b.WriteByte(' ')
			n++
		}
		b.WriteString(word)
		n += len(word)
	}
	return b.String()
}
