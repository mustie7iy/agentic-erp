package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/session"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// TestServeRefusesAnythingButLoopback: the stand-in listens on, and sends
// people back to, loopback addresses alone.
func TestServeRefusesAnythingButLoopback(t *testing.T) {
	dir := t.TempDir()
	key, people, ready := filepath.Join(dir, "k.pem"), filepath.Join(dir, "p.json"), filepath.Join(dir, "ready")
	cases := map[string]struct{ addr, web string }{
		"a wildcard listener":       {"0.0.0.0:39191", "https://127.0.0.1:39192"},
		"another host's listener":   {"192.0.2.1:39191", "https://127.0.0.1:39192"},
		"a name, not an address":    {"localhost:39191", "https://127.0.0.1:39192"},
		"a workspace elsewhere":     {"127.0.0.1:0", "https://app.example.com"},
		"a workspace URL with path": {"127.0.0.1:0", "https://127.0.0.1:39192/x"},
		"a workspace not http(s)":   {"127.0.0.1:0", "ftp://127.0.0.1:39192"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if err := serve(context.Background(), c.addr, c.web, key, people, ready); err == nil {
				t.Errorf("serve(%s, %s): got nil, want a refusal", c.addr, c.web)
			}
		})
	}
	if err := serve(context.Background(), "127.0.0.1:0", "https://127.0.0.1:39192", "", people, ready); err == nil {
		t.Error("serve without -key: got nil, want a refusal")
	}
}

// TestServeStopsWithItsContext: it writes its URL once it listens and
// stops when its context ends.
func TestServeStopsWithItsContext(t *testing.T) {
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- cli(ctx, []string{"-addr", "127.0.0.1:0", "-web", "https://127.0.0.1:39192", "-key", filepath.Join(dir, "k.pem"),
			"-people", filepath.Join(dir, "p.json"), "-ready", ready}, io.Discard)
	}()
	tick, deadline := time.NewTicker(10*time.Millisecond), time.After(10*time.Second)
	defer tick.Stop()
	for b, err := os.ReadFile(ready); err != nil || !strings.HasPrefix(string(b), "http://127.0.0.1:"); b, err = os.ReadFile(ready) {
		select {
		case err := <-done:
			t.Fatalf("serve ended before it listened: %v", err)
		case <-deadline:
			t.Fatal("no ready file after 10 seconds")
		case <-tick.C:
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("serve after its context ended: got %v, want nil", err)
	}
	if err := cli(ctx, []string{"-nonsense"}, io.Discard); err == nil {
		t.Error("an unknown flag: got nil, want an error")
	}
	if err := cli(ctx, []string{"-directory", "postgres://127.0.0.1:1/none?connect_timeout=1"}, io.Discard); err == nil {
		t.Error("an unreachable directory: got nil, want an error")
	}
}

// TestPicker: the page lists the people and carries the authorization
// request on; a chosen person is signed in and sent back to the workspace
// with a code; anyone else is refused, and so is any visit before the
// people file exists.
func TestPicker(t *testing.T) {
	dir := t.TempDir()
	people := filepath.Join(dir, "people.json")
	srv := httptest.NewUnstartedServer(nil)
	t.Cleanup(srv.Close)
	issuer := "http://" + srv.Listener.Addr().String()
	_, h, err := standIn(issuer, "https://127.0.0.1:39192", filepath.Join(dir, "k.pem"), people)
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = h
	srv.Start()
	if b, err := os.ReadFile(filepath.Join(dir, "k.pem")); err != nil || !strings.Contains(string(b), "PRIVATE KEY") {
		t.Fatalf("the client key: got %q, %v, want a PEM private key", b, err)
	}
	sum := sha256.Sum256([]byte("verifier"))
	q := url.Values{"response_type": {"code"}, "client_id": {ClientID}, "redirect_uri": {"https://127.0.0.1:39192/callback"}, "scope": {"openid erp-api"},
		"state": {"s<1>"}, "nonce": {"n"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// fetch asks for path (the authorization endpoint with the request and
	// extra) and returns the status, the redirect's target and the body.
	var csp string
	fetch := func(path string, extra url.Values) (int, string, string) {
		t.Helper()
		v := url.Values{}
		for k, vs := range q {
			v[k] = vs
		}
		for k, vs := range extra {
			v[k] = vs
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, issuer+path+"?"+v.Encode(), nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close() // read in full above
		if err != nil {
			t.Fatal(err)
		}
		csp = resp.Header.Get("Content-Security-Policy")
		return resp.StatusCode, resp.Header.Get("Location"), string(b)
	}
	if status, _, _ := fetch("/auth", nil); status != http.StatusServiceUnavailable {
		t.Errorf("before the people file: got %d, want 503", status)
	}
	if err := os.WriteFile(people, []byte(`{"tenant_id": "0192a000-0000-7000-8000-000000000001", "people": [{"subject": "carla", "name": "Carla <Controller>"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	status, _, body := fetch("/auth", nil)
	if status != http.StatusOK {
		t.Errorf("the page: got %d, want 200", status)
	}
	for _, want := range []string{`value="carla"`, "Carla &lt;Controller&gt;", `name="state" value="s&lt;1&gt;"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the page: got %s, want %s (the people and the request carried on, escaped)", body, want)
		}
	}
	if want := "form-action 'self' https://127.0.0.1:39192;"; !strings.Contains(csp, want) {
		t.Errorf("the page's policy: got %q, want %q (the chosen person's redirect goes to the workspace)", csp, want)
	}
	if status, _, _ := fetch("/auth", url.Values{"person": {"mallory"}}); status != http.StatusBadRequest {
		t.Errorf("someone not in the story: got %d, want 400", status)
	}
	status, target, _ := fetch("/auth", url.Values{"person": {"carla"}})
	if status != http.StatusFound {
		t.Errorf("Carla chosen: got %d, want 302", status)
	}
	if loc, err := url.Parse(target); err != nil || loc.Host+loc.Path != "127.0.0.1:39192/callback" || loc.Query().Get("code") == "" {
		t.Errorf("Carla chosen: got %s, want the workspace's callback with a code", target)
	}
	if status, _, _ := fetch(authntest.DiscoveryPath, nil); status != http.StatusOK {
		t.Errorf("discovery: got %d, want 200", status)
	}
	if claims := exchange(t, issuer, filepath.Join(dir, "k.pem"), target); claims["amr"] != nil {
		t.Errorf("a sign-in without a step-up: amr %v, want none", claims["amr"])
	}
	checkStepUp(t, issuer, filepath.Join(dir, "k.pem"), fetch, &csp)
}

// checkStepUp: a sign-in that asks a step-up (max_age, or acr_values)
// shows the second factor's page once the person is chosen, carrying the
// request and the person on; confirmed, the person is sent back with a
// code whose tokens show the sign-in now and a second factor (amr).
func checkStepUp(t *testing.T, issuer, key string, fetch func(string, url.Values) (int, string, string), csp *string) {
	t.Helper()
	for name, ask := range map[string]url.Values{"max_age": {"max_age": {"300"}}, "acr_values": {"acr_values": {"urn:erp:mfa"}}} {
		t.Run(name, func(t *testing.T) {
			ask.Set("person", "carla")
			status, _, body := fetch("/auth", ask)
			if status != http.StatusOK {
				t.Fatalf("the second factor's page: got %d, want 200", status)
			}
			for _, want := range []string{"Confirm second factor", `name="person" value="carla"`, `name="` + name + `"`, `name="second_factor" value="confirmed"`} {
				if !strings.Contains(body, want) {
					t.Errorf("the second factor's page: got %s, want %s", body, want)
				}
			}
			if want := "form-action 'self' https://127.0.0.1:39192;"; !strings.Contains(*csp, want) {
				t.Errorf("the second factor's policy: got %q, want %q", *csp, want)
			}
			ask.Set("second_factor", "confirmed")
			status, target, _ := fetch("/auth", ask)
			if status != http.StatusFound {
				t.Fatalf("confirmed: got %d, want 302", status)
			}
			claims := exchange(t, issuer, key, target)
			if got, ok := claims["amr"].([]any); !ok || len(got) != 2 || got[0] != "pwd" || got[1] != "mfa" {
				t.Errorf("confirmed: amr %v, want [pwd mfa]", claims["amr"])
			}
			if at, ok := claims["auth_time"].(float64); !ok || time.Since(time.Unix(int64(at), 0)) > time.Minute {
				t.Errorf("confirmed: auth_time %v, want now", claims["auth_time"])
			}
		})
	}
}

// exchange trades the code of the redirect target for tokens at the
// stand-in's token endpoint, as erp-web does (private_key_jwt, PKCE), and
// returns the access token's claims.
func exchange(t *testing.T, issuer, keyFile, target string) map[string]any {
	t.Helper()
	loc, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(b)
	if block == nil {
		t.Fatal("the client key: no PEM block")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{"iss": ClientID, "sub": ClientID, "aud": issuer + authntest.TokenPath, "jti": rand.Text(),
		"exp": time.Now().Add(time.Minute).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	jws, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	assertion, err := jws.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {loc.Query().Get("code")}, "redirect_uri": {"https://127.0.0.1:39192/callback"},
		"code_verifier": {"verifier"}, "client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"}, "client_assertion": {assertion}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, issuer+authntest.TokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close() // read in full above
	var tokens struct {
		AccessToken string `json:"access_token"`
	}
	if err == nil {
		err = json.Unmarshal(body, &tokens)
	}
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("the token endpoint: got %d, %v, want tokens", resp.StatusCode, err)
	}
	parts := strings.Split(tokens.AccessToken, ".")
	if len(parts) != 3 {
		t.Fatalf("the access token: got %q, want a JWS", tokens.AccessToken)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

// TestStandInNeedsAWritableKey: a key that cannot be written stops it.
func TestStandInNeedsAWritableKey(t *testing.T) {
	if _, _, err := standIn("http://127.0.0.1:1", "https://127.0.0.1:2", filepath.Join(t.TempDir(), "none", "k.pem"), "p.json"); err == nil {
		t.Error("an unwritable key: got nil, want an error")
	}
}

// TestDirectory: -directory makes the directory's schema, as erp-server
// and erp-web then find it, and a second run changes nothing.
func TestDirectory(t *testing.T) {
	db := pgtest.EmptyDatabase(t)
	for i := range 2 {
		if err := cli(context.Background(), []string{"-directory", db}, io.Discard); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	st, err := session.Open(context.Background(), db, nil, nil)
	if err != nil {
		t.Fatalf("the web schema: got %v, want it there", err)
	}
	st.Close()
}

// TestServeFailures: a port in use and a ready file that cannot be
// written stop it.
func TestServeFailures(t *testing.T) {
	dir := t.TempDir()
	taken := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(taken.Close)
	key, people := filepath.Join(dir, "k.pem"), filepath.Join(dir, "p.json")
	if err := serve(context.Background(), taken.Listener.Addr().String(), "https://127.0.0.1:39192", key, people, filepath.Join(dir, "ready")); err == nil {
		t.Error("a port in use: got nil, want an error")
	}
	if err := serve(context.Background(), "127.0.0.1:0", "https://127.0.0.1:39192", key, people, filepath.Join(dir, "none", "ready")); err == nil {
		t.Error("an unwritable ready file: got nil, want an error")
	}
}
