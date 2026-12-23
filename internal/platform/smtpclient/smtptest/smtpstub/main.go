// Command smtpstub is the tenant's mail server's stand-in of the pilot
// walkthrough (scripts/walkthrough.sh, V071): an SMTP submission server
// on a loopback port (smtptest), the address ERP_WALKTHROUGH_SMTP lets the
// server dial, offering STARTTLS with a self-signed certificate for its
// address, which it writes to the ca file at start (erp-server trusts it
// as ERP_WALKTHROUGH_SMTP_CA; the walkthrough waits for the file as the
// sign that it listens). It signs in one account, the user name given and
// the password in the password file; refuses for good (550) every
// recipient at the refused domain; keeps each message it takes as
// <n>-<recipient>.eml in the received directory; and relays nothing. It
// runs until it is stopped.
//
//	smtpstub -addr 127.0.0.1:18587 -ca smtp.pem -username dunning@maple.example -password password -received received -refuse refused.example
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"

	"github.com/mustie7iy/agentic-erp/internal/platform/smtpclient/smtptest"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18587", "where to listen: a loopback address and port")
	ca := flag.String("ca", "", "where to write the stand-in's certificate, PEM")
	username := flag.String("username", "", "the account's user name")
	password := flag.String("password", "", "the file holding the account's password")
	received := flag.String("received", "", "the directory of the messages taken")
	refuse := flag.String("refuse", "", "a domain whose recipients are refused for good (550)")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, *addr, *ca, *username, *password, *received, *refuse)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "smtpstub:", err)
		os.Exit(1)
	}
}

// fileSafe keeps what a file name may hold of an address.
var fileSafe = regexp.MustCompile(`[^A-Za-z0-9@._-]`)

func run(ctx context.Context, addr, ca, username, passwordFile, received, refuse string) error {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || !ap.Addr().IsLoopback() {
		return errors.New("addr: the walkthrough's mail server listens on a loopback address and port only")
	}
	if ca == "" || username == "" || received == "" {
		return errors.New("-ca, -username and -received are required")
	}
	password, err := os.ReadFile(passwordFile) // #nosec G304 G703 -- the walkthrough names its own file
	if err != nil {
		return fmt.Errorf("password: %w", err)
	}
	var mu sync.Mutex
	n := 0
	cfg := smtptest.Config{Username: username, Password: strings.TrimSpace(string(password)),
		Refuse: func(to string) int {
			if refuse != "" && strings.HasSuffix(strings.ToLower(to), "@"+strings.ToLower(refuse)) {
				return 550
			}
			return 0
		},
		Kept: func(m smtptest.Received) {
			mu.Lock()
			defer mu.Unlock()
			n++
			name := filepath.Join(received, fmt.Sprintf("%03d-%s.eml", n, fileSafe.ReplaceAllString(m.To, "_")))
			if err := os.WriteFile(name, m.Data, 0o600); err != nil { // #nosec G703 -- a name made safe above, in the walkthrough's directory
				fmt.Fprintln(os.Stderr, "smtpstub: keep", name, err)
			}
		}}
	s, err := smtptest.Start(addr, cfg)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := os.WriteFile(ca, s.Cert, 0o600); err != nil { // #nosec G703 -- the walkthrough names its own file
		return fmt.Errorf("ca file: %w", err)
	}
	fmt.Println("smtpstub: listening on", s.Addr)
	<-ctx.Done()
	return nil
}
