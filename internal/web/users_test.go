package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// userEnds finds the ways to a grant's end on a principal's page.
var userEnds = regexp.MustCompile(`href="(/role-assignments/[0-9a-f-]+/end)"`)

// TestUsers: against the real API, the list shows the tenant's people; a
// person created on the form lands on their page, which says how they
// come to sign in; a role granted from the role's form is there once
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
		"cannot sign in until an operator binds them")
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
