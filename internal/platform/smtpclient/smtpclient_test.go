package smtpclient_test

import (
	"context"
	"errors"
	"mime"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/egress"
	"github.com/mustie7iy/agentic-erp/internal/platform/smtpclient"
	"github.com/mustie7iy/agentic-erp/internal/platform/smtpclient/smtptest"
)

// server is the account of the stand-in s, reached as tests reach
// loopback.
func server(t *testing.T, s *smtptest.Server, security string) smtpclient.Server {
	t.Helper()
	host, port, err := net.SplitHostPort(s.Addr)
	if err != nil {
		t.Fatal(err)
	}
	p, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	return smtpclient.Server{Host: host, Port: p, Security: security, Username: "dunning@maple.example", Password: "s3cret",
		Control: egress.LoopbackDialForTests, Roots: s.Pool}
}

var account = smtptest.Config{Username: "dunning@maple.example", Password: "s3cret"}

// message is a letter to Northwind.
func message() smtpclient.Message {
	return smtpclient.Message{ID: "0193-1@maple.example", From: "dunning@maple.example", FromName: "Maple Manufacturing",
		To: "ap@northwind.example", Subject: "Rappel : total dû", Body: "Madame, Monsieur,\n\nTotal dû : 250.00 CAD\n.\nFin",
		Date: time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC)}
}

// TestSend: over STARTTLS and over TLS from the start, the message
// reaches the server signed in, with its headers, its subject encoded
// and its body quoted-printable, a line of one dot kept.
func TestSend(t *testing.T) {
	for _, security := range []string{smtpclient.StartTLS, smtpclient.TLS} {
		t.Run(security, func(t *testing.T) {
			cfg := account
			cfg.Implicit = security == smtpclient.TLS
			s := smtptest.NewServer(t, cfg)
			if err := smtpclient.Send(context.Background(), server(t, s, security), message()); err != nil {
				t.Fatalf("send: got %v, want nil", err)
			}
			got := s.Messages()
			if len(got) != 1 {
				t.Fatalf("messages: got %d, want 1", len(got))
			}
			if env := got[0].From + " > " + got[0].To; env != "dunning@maple.example > ap@northwind.example" {
				t.Errorf("envelope: got %s, want dunning@maple.example > ap@northwind.example", env)
			}
			data := string(got[0].Data)
			// The stand-in reads DATA as textproto's dot reader does: lines
			// ended by a line feed alone, a line of one dot unstuffed.
			for _, want := range []string{"From: \"Maple Manufacturing\" <dunning@maple.example>\n", "To: <ap@northwind.example>\n",
				"Subject: =?utf-8?q?Rappel_:_total_d=C3=BB?=\n", "Date: Mon, 21 Dec 2026 09:30:00 +0000\n",
				"Message-ID: <0193-1@maple.example>\n", "Content-Type: text/plain; charset=utf-8\n",
				"\n\nMadame, Monsieur,\n\nTotal d=C3=BB : 250.00 CAD\n.\nFin"} {
				if !strings.Contains(data, want) {
					t.Errorf("message: got %q, want it to hold %q", data, want)
				}
			}
		})
	}
}

// TestSendRefused: each refusal is an *Error at its step, permanent for a
// 5xx reply; a server without STARTTLS is never signed in to; a recipient
// or a header with a line break is refused before any connection.
func TestSendRefused(t *testing.T) {
	cases := []struct {
		name      string
		cfg       smtptest.Config
		change    func(*smtpclient.Server, *smtpclient.Message)
		step      string
		permanent bool
	}{
		{"wrong password", account, func(s *smtpclient.Server, _ *smtpclient.Message) { s.Password = "nope" }, "sign in", true},
		{"recipient refused for good", smtptest.Config{Username: account.Username, Password: account.Password, Refuse: func(string) int { return 550 }},
			func(*smtpclient.Server, *smtpclient.Message) {}, "recipient", true},
		{"recipient refused for now", smtptest.Config{Username: account.Username, Password: account.Password, Refuse: func(string) int { return 450 }},
			func(*smtpclient.Server, *smtpclient.Message) {}, "recipient", false},
		{"sender refused", refusingAt("MAIL", 553), func(*smtpclient.Server, *smtpclient.Message) {}, "mail from", true},
		{"data refused for now", refusingAt("DATA", 451), func(*smtpclient.Server, *smtpclient.Message) {}, "data", false},
		{"message refused", refusingAt("END", 554), func(*smtpclient.Server, *smtpclient.Message) {}, "message", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := smtptest.NewServer(t, tc.cfg)
			srv, m := server(t, s, smtpclient.StartTLS), message()
			tc.change(&srv, &m)
			err := smtpclient.Send(context.Background(), srv, m)
			var e *smtpclient.Error
			if !errors.As(err, &e) {
				t.Fatalf("error: got %v, want a refusal", err)
			}
			if e.Step != tc.step || !strings.Contains(e.Error(), tc.step) {
				t.Errorf("step: got %q (%v), want %q", e.Step, e, tc.step)
			}
			if e.Permanent != tc.permanent {
				t.Errorf("permanent: got %v, want %v", e.Permanent, tc.permanent)
			}
		})
	}
	t.Run("no STARTTLS", func(t *testing.T) {
		cfg := account
		cfg.NoStartTLS = true
		s := smtptest.NewServer(t, cfg)
		if err := smtpclient.Send(context.Background(), server(t, s, smtpclient.StartTLS), message()); !errors.Is(err, smtpclient.ErrInsecure) {
			t.Errorf("error: got %v, want ErrInsecure", err)
		}
	})
	s := smtptest.NewServer(t, account)
	for name, change := range map[string]func(*smtpclient.Message){
		"a recipient that is no address": func(m *smtpclient.Message) { m.To = "northwind" },
		"a subject with a line break":    func(m *smtpclient.Message) { m.Subject = "Reminder\r\nBcc: x@example.com" },
	} {
		t.Run(name, func(t *testing.T) {
			m := message()
			change(&m)
			if err := smtpclient.Send(context.Background(), server(t, s, smtpclient.StartTLS), m); err == nil {
				t.Error("send: got nil, want an error")
			}
		})
	}
	if n := len(s.Messages()); n != 0 {
		t.Errorf("messages taken: got %d, want 0", n)
	}
}

// refusingAt is the account's stand-in answering step with code.
func refusingAt(step string, code int) smtptest.Config {
	cfg := account
	cfg.RefuseAt = map[string]int{step: code}
	return cfg
}

// TestLongSubjectFolded: a long subject, encoded word after encoded word,
// is folded into header lines of at most 78 characters, read back whole.
func TestLongSubjectFolded(t *testing.T) {
	s := smtptest.NewServer(t, account)
	m := message()
	m.Subject = strings.Repeat("تذكير بالدفع للعميل ", 12) + "Northwind"
	if err := smtpclient.Send(context.Background(), server(t, s, smtpclient.StartTLS), m); err != nil {
		t.Fatalf("send: got %v, want nil", err)
	}
	head, _, _ := strings.Cut(string(s.Messages()[0].Data), "\n\n")
	for _, line := range strings.Split(head, "\n") {
		if len(line) > 78 {
			t.Errorf("header line of %d characters: %q, want at most 78", len(line), line)
		}
	}
	_, subject, _ := strings.Cut(head, "Subject:")
	subject, _, _ = strings.Cut(subject, "\nDate:")
	got, err := new(mime.WordDecoder).DecodeHeader(strings.TrimSpace(strings.ReplaceAll(subject, "\n ", " ")))
	if err != nil || got != m.Subject {
		t.Errorf("subject read back: got %q, %v, want %q", got, err, m.Subject)
	}
}

// TestSendUnreached: without a dial control nothing is dialled; an
// address the control refuses, nobody listening, a server that is not
// trusted and a context ended are plain errors, worth another attempt.
func TestSendUnreached(t *testing.T) {
	s := smtptest.NewServer(t, account)
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	cases := map[string]struct {
		ctx    context.Context
		change func(*smtpclient.Server)
	}{
		"no control":            {context.Background(), func(srv *smtpclient.Server) { srv.Control = nil }},
		"refused address":       {context.Background(), func(srv *smtpclient.Server) { srv.Control = egress.RefusePrivate }},
		"nobody listening":      {context.Background(), func(srv *smtpclient.Server) { srv.Port = 1 }},
		"untrusted certificate": {context.Background(), func(srv *smtpclient.Server) { srv.Roots = nil }},
		"context ended":         {ended, func(*smtpclient.Server) {}},
	}
	t.Run("untrusted certificate over TLS", func(t *testing.T) {
		cfg := account
		cfg.Implicit = true
		srv := server(t, smtptest.NewServer(t, cfg), smtpclient.TLS)
		srv.Roots = nil
		var e *smtpclient.Error
		if err := smtpclient.Send(context.Background(), srv, message()); err == nil || errors.As(err, &e) {
			t.Errorf("error: got %v, want a plain error", err)
		}
	})
	t.Run("context ended mid-message", func(t *testing.T) {
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		returned := make(chan struct{})
		cfg := account
		// The server takes the message, the caller's context ends, and the
		// server holds its reply until Send has returned: only closing the
		// connection on the context's end lets it return.
		cfg.Kept = func(smtptest.Received) { stop(); <-returned }
		err := smtpclient.Send(ctx, server(t, smtptest.NewServer(t, cfg), smtpclient.StartTLS), message())
		close(returned)
		if err == nil {
			t.Error("error: got nil, want the exchange cut")
		}
	})
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := server(t, s, smtpclient.StartTLS)
			tc.change(&srv)
			err := smtpclient.Send(tc.ctx, srv, message())
			var e *smtpclient.Error
			if err == nil || errors.As(err, &e) {
				t.Errorf("error: got %v, want a plain error", err)
			}
		})
	}
}
