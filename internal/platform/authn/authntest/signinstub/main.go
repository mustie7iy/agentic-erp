// Command signinstub is the sign-in service of the product owner's
// try-out (scripts/try-it.sh, docs/try-it.md), as vaultstub is the
// walkthrough's vault: the tests' identity provider (authntest), served on
// a loopback address, with a page where the person picks which of the
// story's people they are. erp-web signs people in through it as it does
// through a company's real provider (ADR-0052 §5): try-it.sh registers it
// as the story's tenant's identity provider with the control plane
// (registerIdentityProvider) and binds the people to it (bindPrincipal), so
// nothing in erp-server or erp-web is relaxed for it. No production image
// builds it (it lives under authntest, test support) and it listens on,
// and sends people back to, loopback addresses alone.
//
//	signinstub -addr 127.0.0.1:39191 -web https://127.0.0.1:39192 -key web-clients/maple.pem -people people.json -ready signin.url
//	signinstub -directory postgres://...   make the directory's schema as its owner, then exit
//
// The people file is read on each visit to the page:
//
//	{"tenant_id": "…", "people": [{"subject": "carla", "name": "Carla Controller"}]}
//
// With -directory it makes the global directory's schema in that database
// as its owner, as development and the tests do (directory.Open), and
// exits: the directory erp-server projects the web client into and
// erp-web keeps its sessions in.
//
// A step-up (the authorization request asks max_age or acr_values, as
// erp-web does when the API asks for a recent sign-in with a second
// factor; ADR-0031 As built: step-up) shows a second page after the
// person is chosen, where they confirm the second factor: nothing is
// checked, as nothing is on the first page. Its tokens then show the
// sign-in at that moment (auth_time) and a second factor (amr "pwd" and
// "mfa"), which try-it.sh registers the stand-in to prove it by. A sign-in
// that asks neither is as before: no amr, so the API asks such a person to
// sign in again before a step-up operation.
package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/directory"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
)

// ClientID is erp-web's client id at the stand-in.
const ClientID = "erp-web"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := cli(ctx, os.Args[1:], os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "signinstub:", err)
		os.Exit(1)
	}
}

func cli(ctx context.Context, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("signinstub", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:39191", "where to listen: a loopback address and port")
	web := fs.String("web", "", "the web workspace's public URL, on a loopback address (its /callback and /signed-out)")
	key := fs.String("key", "", "where to write the web client's private key (PEM), which erp-web signs its client assertions with")
	people := fs.String("people", "", "the JSON file of the tenant and the people who may sign in")
	ready := fs.String("ready", "", "where to write the issuer's URL once it listens")
	dir := fs.String("directory", "", "make the directory's schema in this database as its owner, then exit")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("flags: %w", err)
	}
	if *dir != "" {
		d, err := directory.Open(ctx, *dir)
		if err != nil {
			return fmt.Errorf("directory: %w", err)
		}
		d.Close()
		return nil
	}
	return serve(ctx, *addr, *web, *key, *people, *ready)
}

// loopback reports whether host is a loopback IP address.
func loopback(host string) bool {
	a, err := netip.ParseAddr(host)
	return err == nil && a.IsLoopback()
}

func serve(ctx context.Context, addr, web, keyFile, people, ready string) error {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || !ap.Addr().IsLoopback() {
		return errors.New("addr: the try-out's sign-in listens on a loopback address and port only")
	}
	u, err := url.Parse(web)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !loopback(u.Hostname()) || (u.Path != "" && u.Path != "/") {
		return errors.New("web: the web workspace's URL must be http(s) on a loopback address, with no path")
	}
	if keyFile == "" || people == "" || ready == "" {
		return errors.New("-key, -people and -ready are required")
	}
	is, h, err := standIn("http://"+addr, u.Scheme+"://"+u.Host, keyFile, people)
	if err != nil {
		return err
	}
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	if err := os.WriteFile(ready, []byte(is.URL+"\n"), 0o600); err != nil {
		_ = srv.Close() // the ready file's failure is the one reported
		return fmt.Errorf("ready: %w", err)
	}
	select {
	case <-ctx.Done():
		if err := srv.Shutdown(context.Background()); err != nil {
			return fmt.Errorf("stop: %w", err)
		}
		return nil
	case err := <-errc:
		return fmt.Errorf("serve: %w", err)
	}
}

// standIn makes the identity provider at issuer with erp-web, at web,
// registered as its client by the key it writes to keyFile, and the
// handler that serves it with the page where a person picks who they are.
func standIn(issuer, web, keyFile, people string) (*authntest.Issuer, http.Handler, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, fmt.Errorf("key: %w", err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key) // an RSA key just made always marshals
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		return nil, nil, fmt.Errorf("key: %w", err)
	}
	is, h, err := authntest.Handler(issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("issuer: %w", err)
	}
	is.RegisterClient(authntest.Client{ID: ClientID, RedirectURI: web + "/callback", PostLogoutRedirectURI: web + "/signed-out", Key: &key.PublicKey, Refresh: true})
	is.AskSecondFactor()
	p := &picker{is: is, next: h, people: people, web: web}
	mux := http.NewServeMux()
	mux.Handle(authntest.AuthorizePath, p)
	mux.Handle("/", h)
	return is, mux, nil
}

// roster is the people file.
type roster struct {
	TenantID uuid.UUID `json:"tenant_id"`
	People   []person  `json:"people"`
}

type person struct {
	Subject string `json:"subject"`
	Name    string `json:"name"`
}

// picker is the authorization endpoint with a page in front: without a
// person it shows the story's people; with one it signs that person in
// and lets the provider answer the authorization request.
type picker struct {
	is     *authntest.Issuer
	next   http.Handler
	people string
	web    string     // the workspace's origin, where the chosen person's authorization redirects
	mu     sync.Mutex // one sign-in at a time: SignIn names whom the next authorization signs in
}

func (p *picker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, err := os.ReadFile(p.people)
	var ro roster
	if err == nil {
		err = json.Unmarshal(b, &ro)
	}
	if err != nil || ro.TenantID == uuid.Nil {
		http.Error(w, "The try-out's people are not ready yet: wait for scripts/try-it.sh to print the address, then try again.", http.StatusServiceUnavailable)
		return
	}
	q := r.URL.Query()
	subject := q.Get("person")
	if subject == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// form-action names the workspace too: browsers apply it to the
		// redirect that answers the form, which goes to the workspace's
		// callback (web is a checked loopback origin).
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self' "+p.web+"; frame-ancestors 'none'")
		q.Del("person")
		_ = page.Execute(w, pageData{People: ro.People, Query: q}) // a failed write means the browser is gone: no one is left to tell
		return
	}
	if !slices.ContainsFunc(ro.People, func(x person) bool { return x.Subject == subject }) {
		http.Error(w, "No such person in the story.", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.is.SignIn(authntest.User{Tenant: ro.TenantID, Subject: subject, StepUp: secondFactor})
	p.next.ServeHTTP(w, r)
}

// secondFactor is what a step-up's tokens show once the person confirmed
// the second factor: a password and a second factor (RFC 8176's "pwd" and
// "mfa"); try-it.sh registers the stand-in with the amr value "mfa".
var secondFactor = map[string]any{"amr": []string{"pwd", "mfa"}}

type pageData struct {
	People []person
	Query  url.Values
}

var page = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>Sign in to the try-out</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
body { font-family: system-ui, sans-serif; max-width: 34rem; margin: 3rem auto; padding: 0 1rem; color: #1b1b1b; }
p { color: #444; }
button { display: block; width: 100%; margin: .4rem 0; padding: .7rem 1rem; font-size: 1rem; text-align: left; border: 1px solid #bbb; border-radius: 6px; background: #fff; cursor: pointer; }
button:hover { background: #eef4ff; border-color: #6a8fd8; }
small { color: #666; }
</style></head><body>
<h1>Sign in to the try-out</h1>
<p>This page stands in for your company's sign-in service (Microsoft, Okta, Google and the like). It runs on this Mac only. Choose who you are: you will see the workspace as that person, with what their job lets them do.</p>
<form method="get" action="">
{{range $k, $vs := .Query}}{{range $vs}}<input type="hidden" name="{{$k}}" value="{{.}}">
{{end}}{{end}}{{range .People}}<button type="submit" name="person" value="{{.Subject}}">{{.Name}} <small>({{.Subject}})</small></button>
{{end}}</form>
</body></html>
`))
