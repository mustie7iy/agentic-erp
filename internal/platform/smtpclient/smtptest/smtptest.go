// Package smtptest is a stand-in SMTP submission server for tests and the
// walkthrough (V071): it listens on a loopback address with its own
// certificate, offers STARTTLS (or speaks TLS from the start), signs one
// account in with AUTH PLAIN and keeps the messages it is given. It never
// relays anything anywhere.
package smtptest

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/tlsconf/tlstest"
)

// Received is a message the stand-in took: its envelope and its content.
type Received struct {
	From, To string
	Data     []byte
}

// Config is how the stand-in behaves.
type Config struct {
	Username, Password string
	// Implicit speaks TLS from the start (port 465's way) instead of
	// offering STARTTLS.
	Implicit bool
	// NoStartTLS offers no STARTTLS: a server a client must not sign in to.
	NoStartTLS bool
	// Refuse answers a recipient with a reply code (550 refuses it for
	// good, 450 for now); 0 accepts it.
	Refuse func(to string) int
	// RefuseAt answers a step with a reply code instead of accepting it:
	// "MAIL" (MAIL FROM), "DATA" (the DATA command) or "END" (the end of
	// the message); none: every step accepted.
	RefuseAt map[string]int
	// Kept is told of every message taken; nil: none.
	Kept func(Received)
}

// Server is a running stand-in.
type Server struct {
	Addr string         // the address it listens on, 127.0.0.1:port
	Cert []byte         // its certificate, PEM
	Pool *x509.CertPool // its certificate as the roots a client trusts
	cfg  Config
	tls  *tls.Config
	ln   net.Listener
	mu   sync.Mutex
	got  []Received
	wg   sync.WaitGroup
}

// NewServer starts a stand-in for the test on a free loopback port and
// stops it when the test ends.
func NewServer(tb testing.TB, cfg Config) *Server {
	tb.Helper()
	s, err := Start("127.0.0.1:0", cfg)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(s.Close)
	return s
}

// Start starts a stand-in on addr, a loopback address and port.
func Start(addr string, cfg Config) (*Server, error) {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || !ap.Addr().IsLoopback() {
		return nil, fmt.Errorf("smtptest: %q is not a loopback address and port", addr)
	}
	cert, pemCert, err := tlstest.SelfSigned(ap.Addr(), "smtp stand-in")
	if err != nil {
		return nil, fmt.Errorf("smtptest: %w", err)
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("smtptest: listen on %s: %w", addr, err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pemCert)
	s := &Server{Addr: ln.Addr().String(), Cert: pemCert, Pool: pool, cfg: cfg, ln: ln,
		tls: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	s.wg.Go(s.serve)
	return s, nil
}

// Close stops the stand-in and waits for its sessions.
func (s *Server) Close() {
	_ = s.ln.Close() // a stand-in's listener; closing ends serve
	s.wg.Wait()
}

// Messages are the messages taken so far, in order.
func (s *Server) Messages() []Received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Received(nil), s.got...)
}

func (s *Server) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.wg.Go(func() { s.session(conn) })
	}
}

// session is one client's conversation.
type session struct {
	*Server
	conn   net.Conn
	r      *textproto.Reader
	w      *bufio.Writer
	secure bool
	authed bool
	from   string
	to     []string
}

func (s *Server) session(conn net.Conn) {
	defer func() { _ = conn.Close() }() // the session is over
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	ss := &session{Server: s, conn: conn}
	if s.cfg.Implicit {
		ss.conn, ss.secure = tls.Server(conn, s.tls), true
	}
	ss.reset()
	ss.reply("220 stand-in ESMTP")
	for {
		line, err := ss.r.ReadLine()
		if err != nil {
			return
		}
		verb, arg, _ := strings.Cut(line, " ")
		if !ss.handle(strings.ToUpper(verb), arg) {
			return
		}
	}
}

// reset reads and writes the session's connection anew (after STARTTLS).
func (ss *session) reset() {
	ss.r, ss.w = textproto.NewReader(bufio.NewReader(ss.conn)), bufio.NewWriter(ss.conn)
}

func (ss *session) reply(lines ...string) {
	for _, l := range lines {
		_, _ = ss.w.WriteString(l + "\r\n") // a client gone is the session's end, which the next read sees
	}
	_ = ss.w.Flush()
}

// handle answers one command; false ends the session.
func (ss *session) handle(verb, arg string) bool {
	switch verb {
	case "EHLO", "HELO":
		lines := []string{"250-stand-in", "250-AUTH PLAIN"}
		if !ss.secure && !ss.cfg.NoStartTLS {
			lines = append(lines, "250-STARTTLS")
		}
		ss.reply(append(lines, "250 8BITMIME")...)
	case "STARTTLS":
		ss.reply("220 2.0.0 ready")
		ss.conn, ss.secure = tls.Server(ss.conn, ss.tls), true
		ss.reset()
	case "AUTH":
		ss.auth(arg)
	case "MAIL":
		ss.mail(arg)
	case "RCPT":
		ss.rcpt(arg)
	case "DATA":
		return ss.data()
	case "RSET", "NOOP":
		ss.from, ss.to = "", nil
		ss.reply("250 2.0.0 ok")
	case "QUIT":
		ss.reply("221 2.0.0 bye")
		return false
	default:
		ss.reply("502 5.5.1 not implemented")
	}
	return true
}

// auth signs the account in with AUTH PLAIN's initial response, over TLS
// alone.
func (ss *session) auth(arg string) {
	mech, resp, _ := strings.Cut(arg, " ")
	raw, err := base64.StdEncoding.DecodeString(resp)
	want := "\x00" + ss.cfg.Username + "\x00" + ss.cfg.Password
	switch {
	case !ss.secure:
		ss.reply("538 5.7.11 encryption required")
	case strings.ToUpper(mech) != "PLAIN" || err != nil || string(raw) != want:
		ss.reply("535 5.7.8 authentication failed")
	default:
		ss.authed = true
		ss.reply("235 2.7.0 authenticated")
	}
}

func (ss *session) mail(arg string) {
	if !ss.authed {
		ss.reply("530 5.7.0 authentication required")
		return
	}
	if code := ss.cfg.RefuseAt["MAIL"]; code != 0 {
		ss.reply(fmt.Sprintf("%d sender refused", code))
		return
	}
	ss.from = address(arg)
	ss.reply("250 2.1.0 ok")
}

func (ss *session) rcpt(arg string) {
	to := address(arg)
	if ss.from == "" {
		ss.reply("503 5.5.1 mail first")
		return
	}
	if ss.cfg.Refuse != nil {
		if code := ss.cfg.Refuse(to); code != 0 {
			ss.reply(fmt.Sprintf("%d recipient refused", code))
			return
		}
	}
	ss.to = append(ss.to, to)
	ss.reply("250 2.1.5 ok")
}

// data takes the message and keeps it once per recipient.
func (ss *session) data() bool {
	if len(ss.to) == 0 {
		ss.reply("503 5.5.1 recipient first")
		return true
	}
	if code := ss.cfg.RefuseAt["DATA"]; code != 0 {
		ss.reply(fmt.Sprintf("%d data refused", code))
		return true
	}
	ss.reply("354 end with <CRLF>.<CRLF>")
	content, err := io.ReadAll(ss.r.DotReader())
	if err != nil {
		return false
	}
	if code := ss.cfg.RefuseAt["END"]; code != 0 {
		ss.from, ss.to = "", nil
		ss.reply(fmt.Sprintf("%d message refused", code))
		return true
	}
	ss.mu.Lock()
	for _, to := range ss.to {
		m := Received{From: ss.from, To: to, Data: content}
		ss.got = append(ss.got, m)
		if ss.cfg.Kept != nil {
			ss.cfg.Kept(m)
		}
	}
	ss.mu.Unlock()
	ss.from, ss.to = "", nil
	ss.reply("250 2.0.0 queued")
	return true
}

// address is the address of a MAIL FROM:<a> or RCPT TO:<a> argument.
func address(arg string) string {
	_, a, _ := strings.Cut(arg, ":")
	a, _, _ = strings.Cut(strings.TrimSpace(a), " ")
	return strings.Trim(a, "<>")
}
