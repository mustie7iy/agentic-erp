package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestUserBindingFormStubbed: the binding's form shows how the person is
// bound and offers the tenant's active providers; unread, the provider's
// id is typed; with none, the page says so with no form; a person who may
// not bind people gets no form, nor the ways on the person's page; a
// person not found or not an id is not found.
func TestUserBindingFormStubbed(t *testing.T) {
	t.Parallel()
	us, b, _ := newUserStub(t)
	path := "/users/" + us.person.String()
	checkUserPages(t, b, map[string]userCheck{
		"the form": {path + "/binding", http.StatusOK, []string{"Jane Doe", "jane-sub", "https://idp.example", "https://login.acme.example",
			`value="` + us.provider.String() + `"`, `name="subject"`, `name="if_match"`, `value="&#34;3&#34;"`}},
		"not found": {"/users/" + uuid.New().String() + "/binding", http.StatusNotFound, nil},
		"no id":     {"/users/x/binding", http.StatusNotFound, nil},
	})
	us.set("GET /v1/identity-providers", answer(403, problemJSON(403, "identity.permission_missing")))
	if p := b.get(path + "/binding").page(t); strings.Contains(p.raw, "<select") || !strings.Contains(p.raw, `name="identity_provider_id"`) {
		t.Error("providers unread: got a choice or no field, want the id typed")
	}
	us.set("GET /v1/identity-providers", answer(200, `{"items":[]}`))
	if p := b.get(path + "/binding").page(t); !strings.Contains(p.raw, `id="user-no-provider"`) || strings.Contains(p.raw, `id="user-bind-form"`) {
		t.Error("no provider: got the form or no notice")
	}
	us.perms.Store([]string{permReadAccess, permManageAccess})
	r := b.get(path + "/binding")
	status(t, "barred", r, http.StatusForbidden)
	holds(t, "barred", r.page(t).mainText(), "You may not bind people")
	if p := b.get(path).page(t); strings.Contains(p.raw, path+"/binding") || strings.Contains(p.raw, path+"/unbind") {
		t.Error("a person who may not bind people: got a way to bind or unbind on the person's page")
	}
	us.perms.Store(userPerms)
	if p := b.get("/users/" + us.agent.String()).page(t); strings.Contains(p.raw, `id="user-sign-in"`) {
		t.Error("an agent: got how a person signs in, want nothing")
	}
}

// TestUserBindStubbed: the binding sends the provider chosen and the
// subject typed at the version read and lands on the page saying so;
// nothing chosen or typed stays on the form with its key and nothing
// sent; the API's refusal is said above the form and beside the field it
// names, with a new key; a form without its If-Match is refused; the API
// down fails the page; a person who may not bind people sends nothing.
func TestUserBindStubbed(t *testing.T) {
	t.Parallel()
	us, b, token := newUserStub(t)
	path := "/users/" + us.person.String()
	bind := func(v url.Values) response {
		v.Set("if_match", `"3"`)
		return userPost(b, token, path+"/binding", v)
	}
	done := bind(url.Values{"identity_provider_id": {us.provider.String()}, "subject": {" 00u-jane "}})
	status(t, "bound", done, http.StatusSeeOther)
	if got, want := done.location(), path+"?done=bound"; got != want {
		t.Errorf("bound: got %q, want %q", got, want)
	}
	if got, want := us.body("bind"), `{"identity_provider_id":"`+us.provider.String()+`","subject":"00u-jane"}`; got != want {
		t.Errorf("bound: sent %s, want %s", got, want)
	}
	holds(t, "bound", b.get(done.location()).page(t).mainText(), "The person was bound to the identity provider.")
	writes, key := us.writes.Load(), uuid.NewString()
	r := bind(url.Values{"identity_provider_id": {"x"}, "subject": {strings.Repeat("s", 256)}, "idempotency_key": {key}})
	status(t, "not valid", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, "not valid", p.mainText(), "Choose an identity provider.", "at most 255 characters")
	if f := formTo(p, path+"/binding"); field(f, "idempotency_key") != key || field(f, "if_match") != `"3"` {
		t.Errorf("not valid: the key %q and version %q, want the ones sent kept (nothing was sent)", field(f, "idempotency_key"), field(f, "if_match"))
	}
	if us.writes.Load() != writes {
		t.Error("not valid: got a write, want none")
	}
	us.answerWith("bind", answer(409, userRefusedJSON(409, "identity.subject_taken", "subject")))
	r = bind(url.Values{"identity_provider_id": {us.provider.String()}, "subject": {"taken"}, "idempotency_key": {key}})
	status(t, "refused", r, http.StatusConflict)
	p = r.page(t)
	holds(t, "refused", p.mainText(), "The person was not bound", "Another user already has this sign-in subject.")
	if got := field(formTo(p, path+"/binding"), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: the key %q, want a new one", got)
	}
	us.answerWith("bind", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", bind(url.Values{"identity_provider_id": {us.provider.String()}, "subject": {"s"}}), http.StatusServiceUnavailable)
	status(t, "no If-Match", userPost(b, token, path+"/binding", url.Values{"subject": {"s"}}), http.StatusBadRequest)
	status(t, "not an id", b.do(http.MethodPost, "/users/x/binding", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	us.perms.Store([]string{permReadAccess, permManageAccess})
	writes = us.writes.Load()
	status(t, "barred", bind(url.Values{"identity_provider_id": {us.provider.String()}, "subject": {"s"}}), http.StatusForbidden)
	if us.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}

// TestUserUnbindStubbed: the removal sends the reason at the version read
// and lands on the page saying so; no reason stays on the page with the
// form's key and nothing sent; the API's refusal (oneself) is explained
// with a new key; a form without its If-Match is refused; the API down
// fails the page; a person who may not bind people sends nothing.
func TestUserUnbindStubbed(t *testing.T) {
	t.Parallel()
	us, b, token := newUserStub(t)
	path := "/users/" + us.person.String()
	unbind := func(v url.Values) response {
		v.Set("if_match", `"3"`)
		return userPost(b, token, path+"/unbind", v)
	}
	done := unbind(url.Values{"reason": {"Joins next month"}})
	status(t, "unbound", done, http.StatusSeeOther)
	if got, want := done.location(), path+"?done=unbound"; got != want {
		t.Errorf("unbound: got %q, want %q", got, want)
	}
	holds(t, "unbound", us.body("unbind"), `"reason":"Joins next month"`)
	writes, key := us.writes.Load(), uuid.NewString()
	r := unbind(url.Values{"reason": {" "}, "idempotency_key": {key}})
	status(t, "no reason", r, http.StatusUnprocessableEntity)
	if got := field(formTo(r.page(t), path+"/unbind"), "idempotency_key"); got != key {
		t.Errorf("no reason: the key %q, want the one sent kept (nothing was sent)", got)
	}
	if us.writes.Load() != writes {
		t.Error("no reason: got a write, want none")
	}
	us.answerWith("unbind", answer(409, problemJSON(409, "identity.cannot_bind_self")))
	r = unbind(url.Values{"reason": {"r"}, "idempotency_key": {key}})
	status(t, "refused", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The binding was not removed", "You cannot change how you sign in yourself")
	if got := field(formTo(p, path+"/unbind"), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: the key %q, want a new one", got)
	}
	us.answerWith("unbind", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", unbind(url.Values{"reason": {"r"}}), http.StatusServiceUnavailable)
	status(t, "no If-Match", userPost(b, token, path+"/unbind", url.Values{"reason": {"r"}}), http.StatusBadRequest)
	status(t, "not an id", b.do(http.MethodPost, "/users/x/unbind", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	us.perms.Store([]string{permReadAccess, permManageAccess})
	writes = us.writes.Load()
	status(t, "barred", unbind(url.Values{"reason": {"r"}}), http.StatusForbidden)
	if us.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
	us.perms.Store(userPerms)
	us.down.Store("GET /v1/me")
	status(t, "the person unread", unbind(url.Values{"reason": {"r"}}), http.StatusServiceUnavailable)
	us.down.Store("")
}
