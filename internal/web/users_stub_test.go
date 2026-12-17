package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// userStub is a stub API holding a person (Jane Doe, active, granted role
// ACC from 2026-01-01, an ended role and a company from a later day) and an
// agent (Clerk bot, with its profile and budget), the roles ACC (active)
// and OLD (inactive), and company 2000. perms are the person's
// permissions, down names the one call that answers 503 ("" for none),
// answers the writes by operation, and bodies keeps what each write was
// sent.
type userStub struct {
	st                      *stubbed
	perms, down             atomic.Value
	mu                      sync.Mutex
	answers                 map[string]http.HandlerFunc
	bodies                  map[string]string
	writes                  atomic.Int32
	person, agent, company  uuid.UUID
	role, old, grant, ended uuid.UUID
	access, provider        uuid.UUID
}

// userPerms are every permission the users' screens hide by.
var userPerms = []string{permReadAccess, permManageAccess, permBindPeople, permReadCompanies, permReadAudit}

// userAt is when the stub's principals were made.
var userAt = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

// userTagged answers 200 with v's JSON and its ETag.
func userTagged(t *testing.T, v json.Marshaler, tag string) http.HandlerFunc {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", tag)
		_, _ = w.Write(b) // a test's own stub
	}
}

// newUserStub is the stub behind a signed-in browser, and its CSRF token;
// every write answers 200 or 201 until a test says otherwise.
func newUserStub(t *testing.T) (*userStub, *browser, string) {
	t.Helper()
	us := &userStub{person: uuid.New(), agent: uuid.New(), company: uuid.New(), role: uuid.New(), old: uuid.New(), grant: uuid.New(),
		ended: uuid.New(), access: uuid.New(), provider: uuid.New(), bodies: map[string]string{}}
	us.perms.Store(userPerms)
	us.down.Store("")
	principals := us.principals()
	jan, past := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	grant := *us.roleGrant()
	ended := gen.RoleAssignment{ID: us.ended, ValidFrom: jan, ValidTo: gen.NewOptDate(past), CreatedAt: userAt, CreatedBy: us.person,
		PrincipalID: us.person, RoleID: uuid.New()}
	access := *us.companyGrant()
	role := func(id uuid.UUID, code, status string) gen.Role {
		return gen.Role{ID: id, Version: 1, CreatedAt: userAt, CreatedBy: id, UpdatedAt: userAt, Code: code, Name: "Role " + code, Status: status,
			PermissionCodes: []string{}}
	}
	acc := role(us.role, "ACC", "active")
	us.answers = map[string]http.HandlerFunc{
		"createPrincipal":      answer(201, mustJSON(t, principals[us.person.String()])),
		"updatePrincipal":      answerOf(t, principals[us.person.String()]),
		"block":                answerOf(t, principals[us.person.String()]),
		"bind":                 answerOf(t, principals[us.person.String()]),
		"unbind":               answerOf(t, principals[us.person.String()]),
		"createRoleAssignment": answer(201, mustJSON(t, &grant)),
		"createCompanyAccess":  answer(201, mustJSON(t, &access)),
		"endRole":              answerOf(t, &grant),
		"endCompany":           answerOf(t, &access),
	}
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":             func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(us.perms.Load().([]string)...))(w, r) },
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(us.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/principals": answerOf(t, &gen.PrincipalPage{Items: []gen.Principal{*principals[us.person.String()],
			*principals[us.agent.String()]}, NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/principals/": func(w http.ResponseWriter, r *http.Request) {
			if p, ok := principals[strings.TrimPrefix(r.URL.Path, "/v1/principals/")]; ok {
				userTagged(t, p, `"3"`)(w, r)
				return
			}
			answer(404, problemJSON(404, "request.not_found"))(w, r)
		},
		"POST /v1/principals":   us.write("createPrincipal"),
		"PATCH /v1/principals/": us.write("updatePrincipal"),
		"POST /v1/principals/": func(w http.ResponseWriter, r *http.Request) {
			op := "block"
			if _, verb, ok := strings.Cut(r.URL.Path, ":"); ok && verb != "block" {
				op = verb
			}
			us.write(op)(w, r)
		},
		"GET /v1/identity-providers": answerOf(t, &gen.IdentityProviderPage{Items: []gen.IdentityProvider{{ID: us.provider,
			Issuer: "https://login.acme.example", CreatedAt: userAt}}}),
		"GET /v1/roles":            answerOf(t, &gen.RolePage{Items: []gen.Role{acc, role(us.old, "OLD", "inactive")}}),
		"GET /v1/roles/":           answerOf(t, &acc),
		"GET /v1/role-assignments": answerOf(t, &gen.RoleAssignmentPage{Items: []gen.RoleAssignment{grant, ended}}),
		"GET /v1/role-assignments/": func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, us.ended.String()) {
				userTagged(t, &ended, `"e"`)(w, r)
				return
			}
			userTagged(t, &grant, `"g"`)(w, r)
		},
		"POST /v1/role-assignments/": us.write("endRole"),
		"POST /v1/role-assignments":  us.write("createRoleAssignment"),
		"GET /v1/company-access":     answerOf(t, &gen.CompanyAccessPage{Items: []gen.CompanyAccess{access}}),
		"GET /v1/company-access/":    userTagged(t, &access, `"a"`),
		"POST /v1/company-access/":   us.write("endCompany"),
		"POST /v1/company-access":    us.write("createCompanyAccess"),
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	us.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range routes {
		us.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if us.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, us.st)
	return us, b, token
}

// principals are the stub's person and agent by id.
func (us *userStub) principals() map[string]*gen.Principal {
	person := gen.Principal{ID: us.person, Version: 3, CreatedAt: userAt, CreatedBy: us.person, UpdatedAt: userAt, Kind: "human",
		ExternalSubject: gen.NewOptString("jane-sub"), ExternalIssuer: gen.NewOptString("https://idp.example"), DisplayName: "Jane Doe",
		Email: gen.NewOptString("jane@example.com"), Status: "active"}
	agent := gen.Principal{ID: us.agent, Version: 2, CreatedAt: userAt, CreatedBy: us.person, UpdatedAt: userAt, Kind: "agent",
		DisplayName: "Clerk bot", AllCompanies: true, Status: "blocked", AgentProfile: gen.NewOptAgentProfile(gen.AgentProfile{AutonomyLevel: 1,
			AgentType: gen.NewOptString("ap_exceptions"), Model: "erp-default", Description: "Matches invoices",
			MonthlyBudget: gen.NewOptMoney(gen.Money{Amount: "500.00", Currency: "EUR"})})}
	return map[string]*gen.Principal{us.person.String(): &person, us.agent.String(): &agent}
}

// roleGrant is the person's role ACC from 2026-01-01, open-ended;
// companyGrant their company 2000 from 2099-01-01.
func (us *userStub) roleGrant() *gen.RoleAssignment {
	return &gen.RoleAssignment{ID: us.grant, ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), CreatedAt: userAt, CreatedBy: us.person,
		PrincipalID: us.person, RoleID: us.role}
}

func (us *userStub) companyGrant() *gen.CompanyAccess {
	return &gen.CompanyAccess{ID: us.access, ValidFrom: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC), CreatedAt: userAt, CreatedBy: us.person,
		PrincipalID: us.person, LegalEntityID: us.company}
}

// set replaces a route's answer.
func (us *userStub) set(route string, h http.HandlerFunc) {
	us.st.mu.Lock()
	defer us.st.mu.Unlock()
	us.st.routes[route] = h
}

// write answers a write of op as the test set it, keeping its body.
func (us *userStub) write(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		us.writes.Add(1)
		body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
		us.mu.Lock()
		us.bodies[op] = string(body)
		h := us.answers[op]
		us.mu.Unlock()
		h(w, r)
	}
}

// answerWith sets the answer of a write.
func (us *userStub) answerWith(op string, h http.HandlerFunc) {
	us.mu.Lock()
	defer us.mu.Unlock()
	us.answers[op] = h
}

// body is what the write was last sent.
func (us *userStub) body(op string) string {
	us.mu.Lock()
	defer us.mu.Unlock()
	return us.bodies[op]
}

// asked is whether a call the stub answered had the query's key and value.
func (us *userStub) asked(key, value string) bool {
	us.st.mu.Lock()
	defer us.st.mu.Unlock()
	for _, q := range us.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// userCheck is one page of the stub: its address, the status and what it
// holds.
type userCheck struct {
	path  string
	code  int
	wants []string
}

// checkUserPages gets each page and checks it, each named in its
// messages.
func checkUserPages(t *testing.T, b *browser, cases map[string]userCheck) {
	t.Helper()
	for name, tc := range cases {
		r := b.get(tc.path)
		status(t, name, r, tc.code)
		p := r.page(t)
		for _, want := range tc.wants {
			if !strings.Contains(p.mainText(), want) && !strings.Contains(p.raw, want) {
				t.Errorf("%s: got no %q in %s", name, want, p.mainText())
			}
		}
	}
}

// userRefusedJSON is a refusal of code naming field.
func userRefusedJSON(status int, code, field string) string {
	return fmt.Sprintf(`{"type":"about:blank","title":"Stubbed","status":%d,"code":%q,"errors":[{"field":%q,"code":"x","message":"x"}]}`,
		status, code, field)
}

// TestUsersStubbed: the list opens on the active people by name with the
// API's next page, a kind's tab and every status asked for without one;
// a kind or status that is not one is refused before the API is asked; a
// reader is offered no new user; the API's refusal is explained and the
// API down fails the page.
func TestUsersStubbed(t *testing.T) {
	t.Parallel()
	us, b, _ := newUserStub(t)
	checkUserPages(t, b, map[string]userCheck{
		"the list": {"/users?page=n1", http.StatusOK, []string{"Jane Doe", "jane@example.com", "Clerk bot", "Every company", "Those granted",
			`href="/users?page=n2"`, `href="/users/` + us.person.String() + `"`, `href="/users/new"`, `href="/users?kind=agent"`}},
		"agents, every status": {"/users?kind=agent&status=all", http.StatusOK, nil},
		"a kind":               {"/users?kind=robot", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"a status":             {"/users?status=gone", http.StatusBadRequest, nil},
	})
	for key, value := range map[string]string{"status": "active", "kind": "agent", "page_token": "n1", "order_by": "display_name"} {
		if !us.asked(key, value) {
			t.Errorf("the list: got no call with %s=%s", key, value)
		}
	}
	us.perms.Store([]string{permReadAccess})
	if p := b.get("/users").page(t); strings.Contains(p.raw, `href="/users/new"`) {
		t.Error("a reader: got the way to a new user, want none")
	}
	us.set("GET /v1/principals", answer(403, problemJSON(403, "identity.permission_missing")))
	r := b.get("/users")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The users cannot be shown", "identity.permission_missing")
	us.set("GET /v1/principals", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", b.get("/users"), http.StatusServiceUnavailable)
}

// TestUserStubbed: a person's page shows who they are, how they come to
// sign in, their roles (an ended one without its end, one unknown) and
// companies (one starting later), their block and the ways to change
// them; an agent's page shows its profile and, blocked, no block; a
// reader gets none of the ways; either grant list refused is explained in
// its place and down fails the page; the roles or companies unread leave
// the grants unnamed; a principal not found or not an id is not found,
// one refused is explained on a page of its own.
func TestUserStubbed(t *testing.T) {
	t.Parallel()
	us, b, _ := newUserStub(t)
	path := "/users/" + us.person.String()
	checkUserPages(t, b, map[string]userCheck{
		"the person": {path + "?done=created", http.StatusOK, []string{"The user was created.", "jane-sub", "https://idp.example",
			"signs in with the sign-in subject above", `href="` + path + `/binding"`, `action="` + path + `/unbind"`, "ACC", "Role ACC", "Unknown", "Ended", "Holds", "Starts later", "Acme GmbH",
			`href="/role-assignments/` + us.grant.String() + `/end"`, `href="/company-access/` + us.access.String() + `/end"`,
			`href="` + path + `/edit"`, `href="` + path + `/roles/new"`, `href="` + path + `/companies/new"`, `action="` + path + `/block"`,
			`/reports/audit?`}},
		"the agent": {"/users/" + us.agent.String(), http.StatusOK, []string{"Agent profile", "erp-default", "500.00", "ap_exceptions",
			"Matches invoices", "Blocked"}},
		"not found": {"/users/" + uuid.New().String(), http.StatusNotFound, nil},
		"no id":     {"/users/x", http.StatusNotFound, nil},
	})
	if p := b.get("/users/" + us.agent.String()).page(t); strings.Contains(p.raw, `id="user-block"`) {
		t.Error("a blocked agent: got the block, want none")
	}
	if strings.Contains(b.get(path).page(t).raw, `href="/role-assignments/`+us.ended.String()) {
		t.Error("an ended role: got the way to end it, want none")
	}
	for _, list := range []string{"GET /v1/roles", "GET /v1/legal-entities"} {
		us.down.Store(list)
		status(t, list+" unread", b.get(path), http.StatusOK)
	}
	us.down.Store("")
	refused := answer(403, problemJSON(403, "identity.permission_missing"))
	for list, want := range map[string]string{"GET /v1/role-assignments": "The roles cannot be shown",
		"GET /v1/company-access": "The company access cannot be shown"} {
		was := us.st.routes[list]
		us.set(list, refused)
		r := b.get(path)
		status(t, list+" refused", r, http.StatusOK)
		holds(t, list+" refused", r.page(t).mainText(), want)
		us.set(list, was)
		us.down.Store(list)
		status(t, list+" down", b.get(path), http.StatusServiceUnavailable)
		us.down.Store("")
	}
	us.perms.Store([]string{permReadAccess, permReadCompanies})
	if p := b.get(path).page(t); strings.Contains(p.raw, `/end"`) || !strings.Contains(p.raw, "Role ACC") {
		t.Error("a reader's grants: got a way to end one, or none named, want them named and no end")
	}
	us.perms.Store(userPerms)
	us.set("GET /v1/role-assignments", answer(200, `{"items":[]}`))
	us.set("GET /v1/company-access", answer(200, `{"items":[]}`))
	holds(t, "no grant", b.get(path).page(t).mainText(), "No role granted", "No company granted")
	us.perms.Store([]string{permReadAccess})
	if p := b.get(path).page(t); strings.Contains(p.raw, path+"/") || strings.Contains(p.raw, "/reports/audit") {
		t.Error("a reader: got a way they may not use")
	}
	us.down.Store("GET /v1/me")
	status(t, "the person unread", b.get(path), http.StatusServiceUnavailable)
	status(t, "the person unread, the list", b.get("/users"), http.StatusServiceUnavailable)
	us.down.Store("GET /v1/principals/")
	status(t, "down", b.get(path), http.StatusServiceUnavailable)
	us.down.Store("")
	us.set("GET /v1/principals/", refused)
	r := b.get(path)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The user cannot be shown", "Back to the users")
}

// userPost posts the form at path with the values, its token and a key.
func userPost(b *browser, token, path string, v url.Values) response {
	v.Set("csrf_token", token)
	if !v.Has("idempotency_key") {
		v.Set("idempotency_key", uuid.NewString())
	}
	return b.do(http.MethodPost, path, v)
}

// TestUserBlockStubbed: the block sends the reason at the version read
// and lands on the page saying so; no reason stays on the page with the
// form's key and nothing sent; the API's refusal (blocking oneself) is
// explained with a new key; a form without its If-Match is refused; the
// API down fails the page; a person who may not manage access sends
// nothing.
func TestUserBlockStubbed(t *testing.T) {
	t.Parallel()
	us, b, token := newUserStub(t)
	path := "/users/" + us.person.String()
	block := func(v url.Values) response {
		v.Set("if_match", `"3"`)
		return userPost(b, token, path+"/block", v)
	}
	done := block(url.Values{"reason": {"Left the company"}})
	status(t, "blocked", done, http.StatusSeeOther)
	if got, want := done.location(), path+"?done=blocked"; got != want {
		t.Errorf("blocked: got %q, want %q", got, want)
	}
	holds(t, "blocked", us.body("block"), `"reason":"Left the company"`)
	writes, key := us.writes.Load(), uuid.NewString()
	r := block(url.Values{"reason": {" "}, "idempotency_key": {key}})
	status(t, "no reason", r, http.StatusUnprocessableEntity)
	if got := field(formTo(r.page(t), path+"/block"), "idempotency_key"); got != key {
		t.Errorf("no reason: the key %q, want the one sent kept (nothing was sent)", got)
	}
	if us.writes.Load() != writes {
		t.Error("no reason: got a write, want none")
	}
	us.answerWith("block", answer(409, problemJSON(409, "identity.cannot_block_self")))
	r = block(url.Values{"reason": {"r"}, "idempotency_key": {key}})
	status(t, "refused", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The user was not blocked", "You cannot block yourself.")
	if got := field(formTo(p, path+"/block"), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: the key %q, want a new one", got)
	}
	us.answerWith("block", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", block(url.Values{"reason": {"r"}}), http.StatusServiceUnavailable)
	status(t, "no If-Match", userPost(b, token, path+"/block", url.Values{"reason": {"r"}}), http.StatusBadRequest)
	status(t, "not an id", b.do(http.MethodPost, "/users/x/block", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	us.down.Store("GET /v1/me")
	status(t, "the person unread", block(url.Values{"reason": {"r"}}), http.StatusServiceUnavailable)
	us.down.Store("")
}

// TestUserFormStubbed: the new user's form starts on a person; the
// change's holds the principal as it is, an agent's with its profile; a
// person who may not manage access gets no form; a change of a principal
// not found or not an id is not found.
func TestUserFormStubbed(t *testing.T) {
	t.Parallel()
	us, b, token := newUserStub(t)
	checkUserPages(t, b, map[string]userCheck{
		"new":         {"/users/new", http.StatusOK, []string{`<option selected value="human">`, `name="external_subject"`, "Create user"}},
		"edit":        {"/users/" + us.person.String() + "/edit", http.StatusOK, []string{`value="Jane Doe"`, `value="jane@example.com"`, `name="if_match"`}},
		"edit agent":  {"/users/" + us.agent.String() + "/edit", http.StatusOK, []string{`value="erp-default"`, `value="500.00"`, `value="EUR"`}},
		"not found":   {"/users/" + uuid.New().String() + "/edit", http.StatusNotFound, nil},
		"edit, no id": {"/users/x/edit", http.StatusNotFound, nil},
	})
	us.perms.Store([]string{permReadAccess})
	for _, path := range []string{"/users/new", "/users/" + us.person.String() + "/edit"} {
		r := b.get(path)
		status(t, path+" barred", r, http.StatusForbidden)
		holds(t, path+" barred", r.page(t).mainText(), "You may not manage access")
	}
	status(t, "barred send", userPost(b, token, "/users/new", url.Values{"kind": {"human"}}), http.StatusForbidden)
	if us.writes.Load() != 0 {
		t.Error("barred: got a write, want none")
	}
}

// TestUserCreateStubbed: a person is created with what was typed, an
// agent with its profile and budget, and the page says so; values the
// client cannot send stay on the form with nothing sent, a profile typed
// for a person is sent for the API to refuse; the API's refusal is said
// above the form and beside the field it names, with a new key; a form
// without its key is refused; the API down fails the page.
func TestUserCreateStubbed(t *testing.T) {
	t.Parallel()
	us, b, token := newUserStub(t)
	done := userPost(b, token, "/users/new", url.Values{"kind": {"human"}, "display_name": {" Jane Doe "}, "email": {"jane@example.com"},
		"external_subject": {"jane-sub"}, "all_companies": {"on"}})
	status(t, "created", done, http.StatusSeeOther)
	if got, want := done.location(), "/users/"+us.person.String()+"?done=created"; got != want {
		t.Errorf("created: got %q, want %q", got, want)
	}
	if got, want := us.body("createPrincipal"), `{"kind":"human","external_subject":"jane-sub","display_name":"Jane Doe",`+
		`"email":"jane@example.com","all_companies":true}`; got != want {
		t.Errorf("created: sent %s, want %s", got, want)
	}
	agent := url.Values{"kind": {"agent"}, "display_name": {"Clerk bot"}, "autonomy_level": {"1"}, "agent_type": {"tax"},
		"model": {"erp-default"}, "description": {"Files returns"}, "budget": {"1250.50"}, "budget_currency": {"eur"}}
	status(t, "an agent", userPost(b, token, "/users/new", agent), http.StatusSeeOther)
	holds(t, "an agent", us.body("createPrincipal"), `"agent_profile":{"autonomy_level":1,"agent_type":"tax","model":"erp-default",`+
		`"monthly_budget":{"amount":"1250.50","currency":"EUR"},"description":"Files returns"}`)
	writes := us.writes.Load()
	for name, v := range map[string]url.Values{
		"empty": {"kind": {"agent"}, "display_name": {""}, "email": {"not-mail"}, "external_subject": {strings.Repeat("s", 256)}},
		"a profile": {"kind": {"agent"}, "display_name": {"Bot"}, "autonomy_level": {"7"}, "budget": {"lots"},
			"budget_currency": {"euro"}},
	} {
		r := userPost(b, token, "/users/new", v)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), "Correct these fields")
	}
	if got := us.writes.Load(); got != writes {
		t.Errorf("forms not valid: got %d writes, want none", got-writes)
	}
	us.answerWith("createPrincipal", answer(422, userRefusedJSON(422, "identity.agent_profile", "agent_profile")))
	key := uuid.NewString()
	r := userPost(b, token, "/users/new", url.Values{"kind": {"human"}, "display_name": {"Jane"}, "model": {"erp-default"},
		"description": {"x"}, "autonomy_level": {"0"}, "idempotency_key": {key}})
	status(t, "refused", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The user was not created", "a person or a service may not have one")
	if got := field(formTo(p, "/users/new"), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: the key %q, want a new one", got)
	}
	holds(t, "refused", us.body("createPrincipal"), `"agent_profile"`)
	status(t, "no key", b.do(http.MethodPost, "/users/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	us.answerWith("createPrincipal", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", userPost(b, token, "/users/new", url.Values{"kind": {"human"}, "display_name": {"J"}}),
		http.StatusServiceUnavailable)
}

// TestUserUpdateStubbed: a change sends the name, e-mail (none as null)
// and companies at the version read, an agent's its profile; a change not
// valid stays on the form with nothing sent; a change refused because
// another came first is sent again at the version read again, or at the
// one sent when it cannot be read; a form without its If-Match is
// refused; the API down fails the page; a person who may not manage
// access sends nothing.
func TestUserUpdateStubbed(t *testing.T) {
	t.Parallel()
	us, b, token := newUserStub(t)
	path := "/users/" + us.person.String() + "/edit"
	send := func(path string, v url.Values) response {
		v.Set("if_match", `"2"`)
		return userPost(b, token, path, v)
	}
	done := send(path, url.Values{"kind": {"human"}, "display_name": {"Jane Roe"}, "email": {""}})
	status(t, "changed", done, http.StatusSeeOther)
	if got, want := done.location(), "/users/"+us.person.String()+"?done=updated"; got != want {
		t.Errorf("changed: got %q, want %q", got, want)
	}
	if got, want := us.body("updatePrincipal"), `{"display_name":"Jane Roe","email":null,"all_companies":false}`; got != want {
		t.Errorf("changed: sent %s, want %s", got, want)
	}
	status(t, "an agent", send("/users/"+us.agent.String()+"/edit", url.Values{"kind": {"agent"}, "display_name": {"Bot"},
		"email": {"bot@example.com"}, "autonomy_level": {"0"}, "model": {"erp-default"}, "description": {"d"}}), http.StatusSeeOther)
	holds(t, "an agent", us.body("updatePrincipal"), `"email":"bot@example.com"`, `"agent_profile":{"autonomy_level":0`)
	writes := us.writes.Load()
	status(t, "not valid", send(path, url.Values{"kind": {"human"}, "display_name": {""}}), http.StatusUnprocessableEntity)
	if us.writes.Load() != writes {
		t.Error("not valid: got a write, want none")
	}
	us.answerWith("updatePrincipal", answer(412, problemJSON(412, "request.version_mismatch")))
	r := send(path, url.Values{"kind": {"human"}, "display_name": {"Jane Roe"}})
	status(t, "another came first", r, http.StatusPreconditionFailed)
	p := r.page(t)
	holds(t, "another came first", p.mainText(), "The user was not changed", "Its current version was read again")
	if got := field(formTo(p, path), "if_match"); got != `"3"` {
		t.Errorf("another came first: If-Match %q, want the version read again", got)
	}
	us.down.Store("GET /v1/principals/")
	if got := field(formTo(send(path, url.Values{"kind": {"human"}, "display_name": {"J"}}).page(t), path), "if_match"); got != `"2"` {
		t.Errorf("unread: If-Match %q, want the one sent", got)
	}
	us.down.Store("")
	us.answerWith("updatePrincipal", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", send(path, url.Values{"kind": {"human"}, "display_name": {"J"}}), http.StatusServiceUnavailable)
	status(t, "no If-Match", userPost(b, token, path, url.Values{}), http.StatusBadRequest)
	status(t, "not an id", b.do(http.MethodPost, "/users/x/edit", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	us.perms.Store([]string{permReadAccess})
	writes = us.writes.Load()
	status(t, "barred", send(path, url.Values{"display_name": {"J"}}), http.StatusForbidden)
	if us.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}

// TestUserGrantsStubbed: the role's form offers the active roles, the
// company's the companies; with the roles unread it asks for the id; a
// role and a company are granted for the period typed and the page says
// so; nothing chosen or a day that is no date stays on the form with
// nothing sent; the API's refusal is explained beside the day it names
// with a new key; a grant of a principal not found is not found; the API
// down fails the page; a person who may not manage access gets no form.
func TestUserGrantsStubbed(t *testing.T) {
	t.Parallel()
	us, b, token := newUserStub(t)
	path := "/users/" + us.person.String()
	checkUserPages(t, b, map[string]userCheck{
		"role":      {path + "/roles/new", http.StatusOK, []string{"ACC Role ACC", "Jane Doe", "Grant"}},
		"company":   {path + "/companies/new", http.StatusOK, []string{"Acme GmbH", `name="legal_entity_id"`}},
		"not found": {"/users/" + uuid.New().String() + "/roles/new", http.StatusNotFound, nil},
		"no id":     {"/users/x/roles/new", http.StatusNotFound, nil},
	})
	if strings.Contains(b.get(path+"/roles/new").page(t).raw, "OLD") {
		t.Error("an inactive role: got it offered, want none")
	}
	us.down.Store("GET /v1/roles")
	if strings.Contains(b.get(path+"/roles/new").page(t).raw, "<select") {
		t.Error("roles unread: got a choice, want the id typed")
	}
	us.down.Store("")
	role := userPost(b, token, path+"/roles/new", url.Values{"role_id": {us.role.String()}, "valid_from": {"2099-01-01"},
		"valid_to": {"2099-02-01"}})
	status(t, "a role", role, http.StatusSeeOther)
	if got, want := role.location(), path+"?done=role"; got != want {
		t.Errorf("a role: got %q, want %q", got, want)
	}
	holds(t, "a role", us.body("createRoleAssignment"), `"role_id":"`+us.role.String()+`"`, `"valid_from":"2099-01-01"`,
		`"valid_to":"2099-02-01"`)
	company := userPost(b, token, path+"/companies/new", url.Values{"legal_entity_id": {us.company.String()}})
	status(t, "a company", company, http.StatusSeeOther)
	if got, want := company.location(), path+"?done=company"; got != want {
		t.Errorf("a company: got %q, want %q", got, want)
	}
	if got, want := us.body("createCompanyAccess"), `{"principal_id":"`+us.person.String()+`","legal_entity_id":"`+
		us.company.String()+`"}`; got != want {
		t.Errorf("a company: sent %s, want %s", got, want)
	}
	writes := us.writes.Load()
	r := userPost(b, token, path+"/roles/new", url.Values{"role_id": {""}, "valid_from": {"soon"}, "valid_to": {"later"}})
	status(t, "not valid", r, http.StatusUnprocessableEntity)
	holds(t, "not valid", r.page(t).mainText(), "Choose one of the list.", "Type a date as year-month-day.")
	if us.writes.Load() != writes {
		t.Error("not valid: got a write, want none")
	}
	us.answerWith("createRoleAssignment", answer(422, userRefusedJSON(422, "identity.backdated_grant", "valid_from")))
	key := uuid.NewString()
	r = userPost(b, token, path+"/roles/new", url.Values{"role_id": {us.role.String()}, "valid_from": {"2020-01-01"},
		"idempotency_key": {key}})
	status(t, "refused", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "Nothing was granted", "A grant cannot start in the past: the access history must stay as it was.")
	if got := field(formTo(p, path+"/roles/new"), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: the key %q, want a new one", got)
	}
	us.answerWith("createCompanyAccess", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", userPost(b, token, path+"/companies/new", url.Values{"legal_entity_id": {us.company.String()}}),
		http.StatusServiceUnavailable)
	status(t, "no key", b.do(http.MethodPost, path+"/roles/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	status(t, "post, no id", b.do(http.MethodPost, "/users/x/roles/new", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	us.perms.Store([]string{permReadAccess})
	r = b.get(path + "/companies/new")
	status(t, "barred", r, http.StatusForbidden)
	holds(t, "barred", r.page(t).mainText(), "You may not manage access")
	writes = us.writes.Load()
	status(t, "barred send", userPost(b, token, path+"/roles/new", url.Values{"role_id": {us.role.String()}}), http.StatusForbidden)
	if us.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}

// TestUserEndsStubbed: an end's form names the grant and whose it is and
// starts on today; an ended grant has no form; a role unread is unknown;
// an end is sent on the day typed at the grant's version and the
// principal's page says so; a day that is no date stays on the form with
// its key; the API's refusal is explained, beside the day when it is the
// day's, with a new key and the version read again; the grant or its
// principal not found is not found; the API down fails the page; a person
// who may not manage access gets no form and sends nothing.
func TestUserEndsStubbed(t *testing.T) {
	t.Parallel()
	us, b, token := newUserStub(t)
	role, company := "/role-assignments/"+us.grant.String()+"/end", "/company-access/"+us.access.String()+"/end"
	today := time.Now().UTC().Format(time.DateOnly)
	checkUserPages(t, b, map[string]userCheck{
		"role":    {role, http.StatusOK, []string{"Role ACC", "Jane Doe", `value="` + today + `"`, "erp-btn--danger"}},
		"company": {company, http.StatusOK, []string{"Acme GmbH"}},
		"ended":   {"/role-assignments/" + us.ended.String() + "/end", http.StatusOK, []string{"This grant has ended"}},
		"no id":   {"/role-assignments/x/end", http.StatusNotFound, nil},
	})
	if got := field(formTo(b.get(company).page(t), company), "if_match"); got != `"a"` {
		t.Errorf("the company's end: If-Match %q, want the grant's version", got)
	}
	us.down.Store("GET /v1/roles/")
	holds(t, "the role unread", b.get(role).page(t).mainText(), "Unknown")
	us.down.Store("")
	end := func(path string, v url.Values) response {
		v.Set("if_match", `"g"`)
		return userPost(b, token, path, v)
	}
	for path, done := range map[string]string{role: "role_ended", company: "company_ended"} {
		r := end(path, url.Values{"valid_to": {"2099-01-01"}})
		status(t, path, r, http.StatusSeeOther)
		if got, want := r.location(), "/users/"+us.person.String()+"?done="+done; got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
	holds(t, "a role's end", us.body("endRole"), `{"valid_to":"2099-01-01"}`)
	writes, key := us.writes.Load(), uuid.NewString()
	r := end(role, url.Values{"valid_to": {"soon"}, "idempotency_key": {key}})
	status(t, "not a date", r, http.StatusUnprocessableEntity)
	if got := field(formTo(r.page(t), role), "idempotency_key"); got != key {
		t.Errorf("not a date: the key %q, want the one sent kept", got)
	}
	if us.writes.Load() != writes {
		t.Error("not a date: got a write, want none")
	}
	for code, want := range map[string]string{"identity.invalid_end": "This end cannot be set: it must be today or later",
		"request.version_mismatch": "Its current version was read again"} {
		us.answerWith("endRole", answer(422, userRefusedJSON(422, code, "valid_to")))
		r = end(role, url.Values{"valid_to": {"2020-01-01"}, "idempotency_key": {key}})
		status(t, code, r, http.StatusUnprocessableEntity)
		p := r.page(t)
		holds(t, code, p.mainText(), "The grant's end was not set", want)
		f := formTo(p, role)
		if got := field(f, "idempotency_key"); got == key || got == "" {
			t.Errorf("%s: the key %q, want a new one", code, got)
		}
		if got := field(f, "if_match"); got != `"g"` {
			t.Errorf("%s: If-Match %q, want the version read again", code, got)
		}
	}
	us.answerWith("endCompany", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", end(company, url.Values{"valid_to": {"2099-01-01"}}), http.StatusServiceUnavailable)
	status(t, "no If-Match", userPost(b, token, role, url.Values{"valid_to": {"2099-01-01"}}), http.StatusBadRequest)
	status(t, "post, no id", b.do(http.MethodPost, "/company-access/x/end", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	for _, route := range []string{"GET /v1/company-access/", "GET /v1/principals/"} {
		was := us.st.routes[route]
		us.set(route, answer(404, problemJSON(404, "request.not_found")))
		status(t, route+" not found", b.get(company), http.StatusNotFound)
		us.set(route, was)
	}
	us.set("GET /v1/role-assignments/", answer(404, problemJSON(404, "request.not_found")))
	status(t, "a role's grant not found", b.get(role), http.StatusNotFound)
	us.perms.Store([]string{permReadAccess})
	r = b.get(role)
	status(t, "barred", r, http.StatusForbidden)
	holds(t, "barred", r.page(t).mainText(), "You may not manage access")
	writes = us.writes.Load()
	status(t, "barred send", end(company, url.Values{"valid_to": {"2099-01-01"}}), http.StatusForbidden)
	if us.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}

// TestUsersWeigh: a full page of 25 users stays well under the page
// budget.
func TestUsersWeigh(t *testing.T) {
	t.Parallel()
	us, b, _ := newUserStub(t)
	items := make([]gen.Principal, 0, userPageSize)
	for i := range userPageSize {
		items = append(items, gen.Principal{ID: uuid.New(), Version: 1, CreatedAt: userAt, CreatedBy: us.person, UpdatedAt: userAt, Kind: "human",
			DisplayName: fmt.Sprintf("%s %d", strings.Repeat("Person ", 6), i), Email: gen.NewOptString("someone@example.com"), Status: "active"})
	}
	us.set("GET /v1/principals", answerOf(t, &gen.PrincipalPage{Items: items, NextPageToken: gen.NewOptString("n")}))
	if got := len(b.get("/users").page(t).raw); got > 100_000 {
		t.Errorf("the list of 25: got %d bytes, want under 100 KB", got)
	}
}
