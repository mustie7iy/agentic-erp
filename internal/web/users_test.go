package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// userEnds finds the ways to a grant's end on a principal's page.
var userEnds = regexp.MustCompile(`href="(/role-assignments/[0-9a-f-]+/end)"`)

// TestUsers: against the real API, the list shows the tenant's people; a
// person created on the form lands on their page, which says how they
// sign in; a role granted from the role's form is there once
// though the form is sent twice with its key, and a company granted
// beside it; the role's end is set from its end's page to tomorrow (it
// started today); the person is renamed
// and then blocked with a reason; blocking oneself is the API's to refuse,
// and the page shows its code. Each route calls only what its inventory
// lists. The signed-in person's own access is never changed.
func TestUsers(t *testing.T) {
	t.Parallel()
	var company string
	s := newStack(t, stackOptions{permissions: []string{permReadAccess, permManageAccess}, seed: func(f fixture.Env) {
		company = f.DE.String()
	}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	list := b.get("/users")
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /users", rec.take())

	form := formTo(b.get("/users/new").page(t), "/users/new")
	inventoried(t, "GET /users/new", rec.take())
	created := b.do(http.MethodPost, "/users/new", url.Values{"csrf_token": {field(form, "csrf_token")},
		"idempotency_key": {field(form, "idempotency_key")}, "kind": {"human"}, "display_name": {"Ruth Tester"},
		"email": {"ruth@example.com"}, "external_subject": {"ruth-" + company}})
	inventoried(t, "POST /users/new", rec.take())
	status(t, "created", created, http.StatusSeeOther)
	path, _, _ := strings.Cut(created.location(), "?")
	holds(t, "created", b.get(created.location()).page(t).mainText(), "The user was created.", "Ruth Tester", "ruth@example.com",
		"signs in with the sign-in subject above")
	inventoried(t, "GET /users/{id}", rec.take())

	grant := b.get(path + "/roles/new").page(t)
	inventoried(t, "GET /users/{id}/roles/new", rec.take())
	role := attrOf(grant.all("option", "")[1], "value")
	f := formTo(grant, path+"/roles/new")
	v := url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")}, "role_id": {role}}
	for _, name := range []string{"granted", "sent again"} {
		r := b.do(http.MethodPost, path+"/roles/new", v)
		inventoried(t, "POST /users/{id}/roles/new", rec.take())
		status(t, name, r, http.StatusSeeOther)
	}
	f = formTo(b.get(path+"/companies/new").page(t), path+"/companies/new")
	inventoried(t, "GET /users/{id}/companies/new", rec.take())
	status(t, "a company", b.do(http.MethodPost, path+"/companies/new", url.Values{"csrf_token": {field(f, "csrf_token")},
		"idempotency_key": {field(f, "idempotency_key")}, "legal_entity_id": {company}}), http.StatusSeeOther)
	inventoried(t, "POST /users/{id}/companies/new", rec.take())
	page := b.get(path).page(t)
	rec.take()
	holds(t, "granted", page.mainText(), "Acme GmbH", "Holds")
	ends := userEnds.FindAllStringSubmatch(page.raw, -1)
	if len(ends) != 1 {
		t.Fatalf("granted: got %d roles to end, want the one granted once", len(ends))
	}

	end := ends[0][1]
	f = formTo(b.get(end).page(t), end)
	inventoried(t, "GET /role-assignments/{id}/end", rec.take())
	ended := b.do(http.MethodPost, end, url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
		"if_match": {field(f, "if_match")}, "valid_to": {time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)}})
	inventoried(t, "POST /role-assignments/{id}/end", rec.take())
	status(t, "ended", ended, http.StatusSeeOther)
	holds(t, "ended", b.get(ended.location()).page(t).mainText(), "The role's end was set.")
	rec.take()

	f = formTo(b.get(path+"/edit").page(t), path+"/edit")
	inventoried(t, "GET /users/{id}/edit", rec.take())
	renamed := b.do(http.MethodPost, path+"/edit", url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
		"if_match": {field(f, "if_match")}, "kind": {"human"}, "display_name": {"Ruth Roe"}, "email": {"ruth@example.com"}})
	inventoried(t, "POST /users/{id}/edit", rec.take())
	status(t, "renamed", renamed, http.StatusSeeOther)
	f = formTo(b.get(renamed.location()).page(t), path+"/block")
	rec.take()
	blocked := b.do(http.MethodPost, path+"/block", url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
		"if_match": {field(f, "if_match")}, "reason": {"Left the company"}})
	inventoried(t, "POST /users/{id}/block", rec.take())
	status(t, "blocked", blocked, http.StatusSeeOther)
	holds(t, "blocked", b.get(blocked.location()).page(t).mainText(), "The user was blocked.", "Ruth Roe", "Blocked")

	self := "/users/" + s.person.ID.String()
	f = formTo(b.get(self).page(t), self+"/block")
	refused := b.do(http.MethodPost, self+"/block", url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
		"if_match": {field(f, "if_match")}, "reason": {"Testing"}})
	status(t, "oneself", refused, http.StatusConflict)
	holds(t, "oneself", refused.page(t).mainText(), "You cannot block yourself.", "identity.cannot_block_self")
}

// TestUserBinding: against the real API, a person created on the form is
// bound from their page's way to the binding's form to the tenant's
// provider with a subject typed, and the page says so; the binding is
// removed with a reason and the page says they cannot sign in; one's own
// page offers no binding, and binding oneself through the form is the
// API's to refuse, and the form shows its code. Each route
// calls only what its inventory lists.
func TestUserBinding(t *testing.T) {
	t.Parallel()
	s := newStack(t, stackOptions{permissions: []string{permReadAccess, permManageAccess, permBindPeople}, seed: func(fixture.Env) {}})
	// The tenant's provider in its registry, as the control plane registers
	// it: the one the workspace's people sign in through.
	pgtest.Exec(t, `INSERT INTO identity.identity_provider (tenant_id, id, issuer, audience, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), $2, 'erp-api', $3, $3)`, s.ten.ID, s.is.URL, s.person.ID)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	form := formTo(b.get("/users/new").page(t), "/users/new")
	created := b.do(http.MethodPost, "/users/new", url.Values{"csrf_token": {field(form, "csrf_token")},
		"idempotency_key": {field(form, "idempotency_key")}, "kind": {"human"}, "display_name": {"Bea Binder"},
		"external_subject": {"bea-" + s.person.ID.String()}})
	status(t, "created", created, http.StatusSeeOther)
	path, _, _ := strings.Cut(created.location(), "?")
	holds(t, "created", b.get(path).page(t).raw, `href="`+path+`/binding"`)
	rec.take()

	bindForm := b.get(path + "/binding").page(t)
	inventoried(t, "GET /users/{id}/binding", rec.take())
	provider := attrOf(bindForm.all("option", "")[1], "value")
	f := formTo(bindForm, path+"/binding")
	bound := b.do(http.MethodPost, path+"/binding", url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
		"if_match": {field(f, "if_match")}, "identity_provider_id": {provider}, "subject": {"00u-bea"}})
	inventoried(t, "POST /users/{id}/binding", rec.take())
	status(t, "bound", bound, http.StatusSeeOther)
	page := b.get(bound.location()).page(t)
	holds(t, "bound", page.mainText(), "The person was bound to the identity provider.", "00u-bea")
	rec.take()

	f = formTo(page, path+"/unbind")
	unbound := b.do(http.MethodPost, path+"/unbind", url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
		"if_match": {field(f, "if_match")}, "reason": {"Joins next month"}})
	inventoried(t, "POST /users/{id}/unbind", rec.take())
	status(t, "unbound", unbound, http.StatusSeeOther)
	holds(t, "unbound", b.get(unbound.location()).page(t).mainText(), "The binding was removed", "cannot sign in until they are bound")

	self := "/users/" + s.person.ID.String()
	if own := b.get(self).page(t).raw; strings.Contains(own, self+"/binding") {
		t.Error("one's own page: got the way to the binding, want none (the API refuses it)")
	}
	f = formTo(b.get(self+"/binding").page(t), self+"/binding")
	refused := b.do(http.MethodPost, self+"/binding", url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
		"if_match": {field(f, "if_match")}, "identity_provider_id": {provider}, "subject": {"me-again"}})
	status(t, "oneself", refused, http.StatusConflict)
	holds(t, "oneself", refused.page(t).mainText(), "You cannot change how you sign in yourself", "identity.cannot_bind_self")
}
