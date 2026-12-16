package eval_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/eval"
)

// cell is a fake cell: a control plane that creates and offboards tenants,
// a development issuer and a gateway answering with its headers.
type cell struct {
	mu         sync.Mutex
	created    []map[string]any
	offboarded []string
	fail       map[string]int // path → the status to answer
	tokens     []string
}

func newCell(t *testing.T) (*cell, *httptest.Server) {
	t.Helper()
	c := &cell{fail: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(srv.Close)
	return c, srv
}

func (c *cell) serve(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if status, ok := c.fail[r.URL.Path]; ok {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"code": "x"}`))
		return
	}
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.URL.Path == "/dev/token":
		var in map[string]string
		_ = json.Unmarshal(body, &in)
		c.tokens = append(c.tokens, in["tenant_id"]+"|"+in["subject"])
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "tok-" + in["subject"]})
	case r.URL.Path == "/control/v1/tenants":
		if r.Header.Get("Idempotency-Key") == "" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok-") {
			w.WriteHeader(400)
			return
		}
		var in map[string]any
		_ = json.Unmarshal(body, &in)
		c.created = append(c.created, in)
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "0192a000-0000-7000-8000-000000000001", "version": 1})
	case strings.HasSuffix(r.URL.Path, ":offboard"):
		c.offboarded = append(c.offboarded, r.URL.Path+" "+r.Header.Get("If-Match"))
		_, _ = w.Write([]byte(`{}`))
	case r.URL.Path == "/v1/model/v1/messages":
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Erp-Model", "claude-test-1")
		w.Header().Set("Erp-Model-Cost", "1500")
		_, _ = w.Write([]byte(`{"id": "m", "type": "message", "role": "assistant", "model": "claude-test-1", "content": [{"type": "text", "text": "ok"}],
			"stop_reason": "end_turn", "usage": {"input_tokens": 1, "output_tokens": 1}}`))
	default:
		w.WriteHeader(404)
	}
}

func controlPlane(srv *httptest.Server) *eval.ControlPlane {
	return &eval.ControlPlane{ControlURL: srv.URL, APIURL: srv.URL + "/api", Mint: eval.DevIssuer(srv.URL, srv.Client()), HTTP: srv.Client()}
}

var tenantBody = map[string]any{"administrator": map[string]any{"subject": "eval|admin"}, "region": "eu-west"}

// TestControlPlane: a throwaway tenant is created under a name of its own
// from the suite's body, as an operator; its administrator and agent get
// tokens from the development issuer; closing offboards it.
func TestControlPlane(t *testing.T) {
	c, srv := newCell(t)
	cp := controlPlane(srv)
	ten, err := cp.New(context.Background(), tenantBody)
	if err != nil {
		t.Fatal(err)
	}
	if name, _ := c.created[0]["name"].(string); !strings.HasPrefix(name, "eval-") {
		t.Errorf("name: got %q, want eval-<uuid>", name)
	}
	if _, ok := tenantBody["name"]; ok {
		t.Error("the suite's body was changed")
	}
	if admin, err := ten.Admin(context.Background()); err != nil || admin.Token != "tok-eval|admin" || admin.BaseURL != srv.URL+"/api" {
		t.Errorf("administrator: got %+v, %v", admin, err)
	}
	agent, err := ten.As(context.Background(), "eval|agent")
	if err != nil || agent.Token != "tok-eval|agent" {
		t.Fatalf("agent: got %v %v", agent, err)
	}
	if want := "0192a000-0000-7000-8000-000000000001|eval|agent"; c.tokens[len(c.tokens)-1] != want {
		t.Errorf("agent token: got %s, want %s", c.tokens[len(c.tokens)-1], want)
	}
	if err := ten.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c.offboarded) != 1 || !strings.HasSuffix(c.offboarded[0], ":offboard *") {
		t.Errorf("offboarded: got %v", c.offboarded)
	}
}

// TestControlPlaneFailures: a body without an administrator, the control
// plane or the issuer refusing, fail the tenant; a tenant whose
// administrator gets no token is offboarded at once.
func TestControlPlaneFailures(t *testing.T) {
	for _, c := range []struct {
		name string
		body any
		fail map[string]int
		mint eval.Mint
		want string
	}{
		{"not an object", "acme", nil, nil, "not an object"},
		{"no administrator", map[string]any{"region": "eu-west"}, nil, nil, "administrator subject"},
		{"creation refused", tenantBody, map[string]int{"/control/v1/tenants": 409}, nil, "answered 409"},
		{"no operator token", tenantBody, map[string]int{"/dev/token": 500}, nil, "operator's token"},
		{"no administrator token", tenantBody, nil, func(_ context.Context, ten, _ string) (string, error) {
			if ten == "" {
				return "tok-op", nil
			}
			return "", errors.New("issuer down")
		}, "administrator's token"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cl, srv := newCell(t)
			cl.fail = c.fail
			if cl.fail == nil {
				cl.fail = map[string]int{}
			}
			cp := controlPlane(srv)
			if c.mint != nil {
				cp.Mint = c.mint
			}
			_, err := cp.New(context.Background(), c.body)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error with %q", err, c.want)
			}
		})
	}
	t.Run("offboarding refused", func(t *testing.T) {
		cl, srv := newCell(t)
		ten, err := controlPlane(srv).New(context.Background(), tenantBody)
		if err != nil {
			t.Fatal(err)
		}
		cl.fail["/control/v1/tenants/0192a000-0000-7000-8000-000000000001:offboard"] = 409
		if err := ten.Close(context.Background()); err == nil {
			t.Error("got no error")
		}
	})
	t.Run("no agent token", func(t *testing.T) {
		cl, srv := newCell(t)
		ten, err := controlPlane(srv).New(context.Background(), tenantBody)
		if err != nil {
			t.Fatal(err)
		}
		cl.fail["/dev/token"] = 500
		if _, err := ten.As(context.Background(), "eval|agent"); err == nil {
			t.Error("got no error")
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		cp := &eval.ControlPlane{ControlURL: "http://127.0.0.1:1", Mint: eval.DevIssuer("http://127.0.0.1:1", nil)}
		if _, err := cp.New(context.Background(), tenantBody); err == nil {
			t.Error("got no error")
		}
		cp.Mint = func(context.Context, string, string) (string, error) { return "t", nil }
		if _, err := cp.New(context.Background(), tenantBody); err == nil {
			t.Error("an unreachable control plane: got no error")
		}
		cp.ControlURL = "http://bad host"
		if _, err := cp.New(context.Background(), tenantBody); err == nil {
			t.Error("a bad URL: got no error")
		}
		if _, err := eval.DevIssuer("http://bad host", nil)(context.Background(), "", "s"); err == nil {
			t.Error("a bad issuer URL: got no error")
		}
	})
	t.Run("an answer not JSON", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/dev/token" {
				_, _ = w.Write([]byte(`{"token": "t"}`))
				return
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{`))
		}))
		t.Cleanup(srv.Close)
		if _, err := controlPlane(srv).New(context.Background(), tenantBody); err == nil {
			t.Error("got no error")
		}
	})
	t.Run("a body cut short", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/dev/token" {
				_, _ = w.Write([]byte(`{"token": "t"}`))
				return
			}
			w.Header().Set("Content-Length", "100")
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":`))
		}))
		t.Cleanup(srv.Close)
		if _, err := controlPlane(srv).New(context.Background(), tenantBody); err == nil {
			t.Error("got no error")
		}
	})
}

// TestGateway: the live model is the cell's gateway with the agent's own
// token, on the suite's alias.
func TestGateway(t *testing.T) {
	_, srv := newCell(t)
	for _, agent := range []*apitools.Client{{BaseURL: srv.URL, Token: "a", HTTP: srv.Client()}, {BaseURL: srv.URL, Token: "a"}} {
		runner, err := eval.Gateway{Alias: "erp-analytics"}.For(context.Background(), agent, eval.Case{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		msg, err := runner.Client.Beta.Messages.New(context.Background(), runner.Params("system"))
		if err != nil {
			t.Fatal(err)
		}
		if runner.Model != "erp-analytics" {
			t.Errorf("alias: got %s, want the suite's", runner.Model)
		}
		if msg.Model != "claude-test-1" {
			t.Errorf("model: got %s", msg.Model)
		}
	}
}

// TestDevIssuerSignIn: the sign-in's age and methods reach the admin
// listener; no methods named asks for a token naming none, not the
// default pair.
func TestDevIssuerSignIn(t *testing.T) {
	for _, tc := range []struct {
		name string
		amr  []string
		want string
	}{
		{"none named", nil, `{"amr":[],"auth_age_seconds":600,"subject":"ada","tenant_id":"t"}`},
		{"password", []string{"pwd"}, `{"amr":["pwd"],"auth_age_seconds":600,"subject":"ada","tenant_id":"t"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body) // a short local body; a failed read shows in the comparison
				got = strings.TrimSpace(string(body))
				_, _ = w.Write([]byte(`{"token": "tok"}`)) // the client reads it; a failed write fails the call below
			}))
			defer srv.Close()
			tok, err := eval.DevIssuerSignIn(srv.URL, srv.Client(), 10*time.Minute, tc.amr)(context.Background(), "t", "ada")
			if err != nil {
				t.Fatalf("mint: got %v, want a token", err)
			}
			if tok != "tok" {
				t.Errorf("token: got %q, want tok", tok)
			}
			if got != tc.want {
				t.Errorf("request body: got %s, want %s", got, tc.want)
			}
		})
	}
}

// TestAdminSignsInAgain: the administrator's token is minted with the
// tenant and used while it is under 30 seconds old, by the run's clock;
// older, Admin mints another, so a step-up call late in a long run shows
// a recent sign-in. A token that cannot be minted then is the error.
func TestAdminSignsInAgain(t *testing.T) {
	c, srv := newCell(t)
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	cp := controlPlane(srv)
	cp.Now = func() time.Time { return now }
	ten, err := cp.New(context.Background(), tenantBody)
	if err != nil {
		t.Fatal(err)
	}
	minted := func() int {
		c.mu.Lock()
		defer c.mu.Unlock()
		n := 0
		for _, tok := range c.tokens {
			if strings.HasSuffix(tok, "|eval|admin") {
				n++
			}
		}
		return n
	}
	for _, step := range []struct {
		name    string
		advance time.Duration
		want    int
	}{
		{"with the tenant", 0, 1},
		{"29 seconds on", 29 * time.Second, 1},
		{"30 seconds on", time.Second, 2},
		{"again at once", 0, 2},
		{"a while on", 10 * time.Minute, 3},
	} {
		now = now.Add(step.advance)
		if _, err := ten.Admin(context.Background()); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got := minted(); got != step.want {
			t.Errorf("%s: administrator's tokens minted: got %d, want %d", step.name, got, step.want)
		}
	}
	now = now.Add(time.Minute)
	c.mu.Lock()
	c.fail["/dev/token"] = 500
	c.mu.Unlock()
	if _, err := ten.Admin(context.Background()); err == nil || !strings.Contains(err.Error(), "the administrator's token") {
		t.Errorf("a token that cannot be minted: got %v, want the administrator's token's error", err)
	}
}
