package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// standInStack is newStack's stack for a test whose API is a stub
// (stubStack): sign-in is the same (the tenant's provider, the directory
// database with its web client, erp-web itself), but erp-web starts in
// front of a stand-in that answers the home page's two calls instead of
// the cell. The stub replaces it before the test's first call, so the
// cell, half a stack's time under -race (its country packs above all),
// was built for one home page and thrown away, hundreds of times a run.
func standInStack(t *testing.T) *stack {
	t.Helper()
	s := &stack{t: t, is: authntest.NewSeparate(t), clock: &testClock{now: time.Now()}, logs: &pgtest.SyncBuffer{}}
	s.ten = pgtest.NewTenant(t, "tenancy.org.read")
	s.person = s.ten.Human
	pgtest.Exec(t, `UPDATE identity.principal SET external_issuer = $2, version = version + 1 WHERE tenant_id = $1`, s.ten.ID, s.is.URL)
	// Who the person is, and no company to list: the home page the
	// browser's CSRF token is read from.
	s.api = httptest.NewServer(&stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(http.StatusOK, meJSON("tenancy.org.read")),
		"GET /v1/legal-entities": answer(http.StatusForbidden, problemJSON(http.StatusForbidden, "identity.permission_missing")),
	}})
	t.Cleanup(s.api.Close)
	s.web = httptest.NewUnstartedServer(nil)
	t.Cleanup(s.web.Close)
	s.public = "https://" + s.web.Listener.Addr().String()
	creds := t.TempDir()
	s.key = writeKey(t, filepath.Join(creds, "acme.pem"))
	s.directory(stackOptions{}, creds)
	s.client = authntest.Client{ID: "erp-web", RedirectURI: s.public + "/callback", PostLogoutRedirectURI: s.public + "/signed-out", Key: &s.key.PublicKey, Refresh: true}
	s.is.RegisterClient(s.client)
	s.is.SignIn(authntest.User{Tenant: s.ten.ID, Subject: s.person.Subject})
	s.start(context.Background(), creds)
	return s
}
