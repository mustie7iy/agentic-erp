package web

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// stepUpForm is a form of access administration whose write the API may
// answer with the step-up challenge (ADR-0031 and ADR-0052 As built
// (step-up)): the page that draws it, where it posts, what is typed in it
// (sent with the CSRF token, a key and, where the form has one, the
// version), how the test sets the write's answer, how many writes the
// API was sent, and, for a form that changes what exists, how its object
// moves to another version (nil for one that makes something).
type stepUpForm struct {
	page, action string
	typed        url.Values
	answerWith   func(http.HandlerFunc)
	writes       func() int32
	move         func()
}

// stepUpChallenge answers the API's step-up challenge: a sign-in within
// five minutes (RFC 9470), with the provider's acr values when it names
// any (the stand-in provider proves none, so the sign-in it starts would
// be refused).
func stepUpChallenge(acr string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		challenge := `Bearer error="insufficient_user_authentication", max_age="300"`
		if acr != "" {
			challenge += `, acr_values="` + acr + `"`
		}
		w.Header().Set("WWW-Authenticate", challenge)
		answer(401, problemJSON(401, "identity.step_up_required"))(w, r)
	}
}

// checkStepUpForm sends the form while the API asks for a step-up: the
// person is sent to sign in again for it (max_age),
// coming back to the form's own page, where the form is drawn again as
// typed, said so, under a new key and the new session's CSRF token, and
// not sent; once only. Sent again while the API still asks, right after
// the sign-in, the form says so rather than loop; the provider that can
// prove no second factor is explained in place.
func checkStepUpForm(t *testing.T, b *browser, token string, f stepUpForm) {
	t.Helper()
	f.answerWith(stepUpChallenge(""))
	sent, key := url.Values{}, uuid.NewString()
	for k, v := range f.typed {
		sent[k] = v
	}
	sent.Set("csrf_token", token)
	sent.Set("idempotency_key", key)
	r := b.do(http.MethodPost, f.action, sent)
	to, err := url.Parse(r.next(t))
	if err != nil || r.status != http.StatusOK {
		t.Fatalf("challenged: got %d to %q, want the continue page to a sign-in", r.status, r.next(t))
	}
	for name, want := range map[string]string{"return": f.page, "max_age": "300"} {
		if got := to.Query().Get(name); got != want {
			t.Errorf("the sign-in's %s: got %q, want %q", name, got, want)
		}
	}
	writes := f.writes()
	if done := b.follow(r.next(t)); continueTarget(t, done.body) != f.page {
		t.Fatalf("after the sign-in: got %d %s, want the continue page to the form's page %q", done.status, done.body[:min(len(done.body), 600)], f.page)
	}
	p := b.get(f.page).page(t)
	holds(t, "back", p.mainText(), "Sign-in confirmed. Check and submit again.")
	drawn := agentAdminValues(formTo(p, f.action))
	for name := range f.typed {
		if got, want := drawn.Get(name), f.typed.Get(name); got != want {
			t.Errorf("kept %s: got %q, want %q", name, got, want)
		}
	}
	if got := drawn.Get("idempotency_key"); got == key || got == "" {
		t.Errorf("the key: got %q, want a new one", got)
	}
	if got := drawn.Get("csrf_token"); got == token || got == "" {
		t.Errorf("the CSRF token: got %q, want the new session's", got)
	}
	if f.writes() != writes {
		t.Errorf("writes after the return: got %d more, want none: never sent by itself", f.writes()-writes)
	}
	if again := b.get(f.page).page(t); strings.Contains(again.mainText(), "Sign-in confirmed") {
		t.Error("kept twice: want it read once")
	}
	r = b.do(http.MethodPost, f.action, drawn)
	status(t, "asked again right after", r, http.StatusUnauthorized)
	holds(t, "asked again right after", r.page(t).mainText(), "did not confirm a recent sign-in with a second factor")
	if got := agentAdminValues(formTo(r.page(t), f.action)); !sameTyped(got, f.typed) {
		t.Errorf("asked again right after: got %v, want what was typed %v kept", got, f.typed)
	}
	f.answerWith(answer(403, problemJSON(403, "identity.step_up_unprovable")))
	r = b.do(http.MethodPost, f.action, drawn)
	status(t, "unprovable", r, http.StatusForbidden)
	holds(t, "unprovable", r.page(t).mainText(), "cannot confirm a second factor", "Ask an administrator")
	if f.move != nil {
		checkMovedMeanwhile(t, b, f, drawn)
	}
}

// checkMovedMeanwhile: a form whose object another person changed while
// the person signed in again is drawn as the object is now, saying so,
// without what was typed: sent at the version read now, it would undo
// that change unseen. Nothing is sent.
func checkMovedMeanwhile(t *testing.T, b *browser, f stepUpForm, drawn url.Values) {
	t.Helper()
	b.s.clock.Advance(stepUpGrace) // the last step-up a while ago: sent to sign in again
	f.answerWith(stepUpChallenge(""))
	r := b.do(http.MethodPost, f.action, drawn)
	status(t, "challenged before the move", r, http.StatusOK)
	f.move()
	writes := f.writes()
	b.follow(r.next(t))
	p := b.get(f.page).page(t)
	holds(t, "moved meanwhile", p.mainText(), "this was changed in the meantime, so what you typed was not kept")
	if strings.Contains(p.mainText(), "Sign-in confirmed") {
		t.Error("moved meanwhile: got the form said to be kept, want it not")
	}
	if strings.Contains(p.mainText(), "request.version_mismatch") {
		t.Error("moved meanwhile: got a problem code the API never returned, want none")
	}
	again := agentAdminValues(formTo(p, f.action))
	for _, name := range []string{"reason", "subject", "monthly_cap", "valid_to"} {
		if typed := f.typed.Get(name); typed != "" && again.Get(name) == typed {
			t.Errorf("moved meanwhile: %s got %q, want what was typed not kept", name, typed)
		}
	}
	if got := again.Get("if_match"); got != `"4"` {
		t.Errorf("moved meanwhile: the version got %q, want the one read now", got)
	}
	if f.writes() != writes {
		t.Error("moved meanwhile: got a write, want none")
	}
}

// sameTyped reports whether the form as drawn holds what was typed.
func sameTyped(drawn, typed url.Values) bool {
	for name := range typed {
		if drawn.Get(name) != typed.Get(name) {
			return false
		}
	}
	return true
}

// TestStepUpUserForms: a role grant, a block, a binding, a binding's
// removal and the end of a role's or a company's grant the API answers
// with the step-up challenge come back filled in on their own pages after
// the sign-in (the role grant's, not its parent's, which is no page),
// never sent by themselves.
func TestStepUpUserForms(t *testing.T) {
	t.Parallel()
	for name, form := range map[string]func(us *userStub) stepUpForm{
		"role grant": func(us *userStub) stepUpForm {
			page := "/users/" + us.person.String() + "/roles/new"
			return stepUpForm{page: page, action: page, typed: url.Values{"role_id": {us.role.String()}, "valid_from": {"2099-01-01"},
				"valid_to": {"2099-12-31"}}}
		},
		"block": func(us *userStub) stepUpForm {
			page := "/users/" + us.person.String()
			return stepUpForm{page: page, action: page + "/block", typed: url.Values{"reason": {"Left <b>the</b> company"}, "if_match": {`"3"`}}}
		},
		"binding": func(us *userStub) stepUpForm {
			page := "/users/" + us.person.String() + "/binding"
			return stepUpForm{page: page, action: page, typed: url.Values{"identity_provider_id": {us.provider.String()}, "subject": {"00u-jane"},
				"if_match": {`"3"`}}}
		},
		"binding's removal": func(us *userStub) stepUpForm {
			page := "/users/" + us.person.String()
			return stepUpForm{page: page, action: page + "/unbind", typed: url.Values{"reason": {"Joins next month"}, "if_match": {`"3"`}}}
		},
		"role's end": func(us *userStub) stepUpForm {
			page := "/role-assignments/" + us.grant.String() + "/end"
			return stepUpForm{page: page, action: page, typed: url.Values{"valid_to": {"2099-06-30"}, "if_match": {`"g"`}}}
		},
		"company's end": func(us *userStub) stepUpForm {
			page := "/company-access/" + us.access.String() + "/end"
			return stepUpForm{page: page, action: page, typed: url.Values{"valid_to": {"2099-06-30"}, "if_match": {`"a"`}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			us, b, token := newUserStub(t)
			f := form(us)
			op := map[string]string{"role grant": "createRoleAssignment", "block": "block", "binding": "bind", "binding's removal": "unbind",
				"role's end": "endRole", "company's end": "endCompany"}[name]
			f.answerWith = func(h http.HandlerFunc) { us.answerWith(op, h) }
			f.writes = us.writes.Load
			switch name {
			case "role grant":
			case "role's end":
				f.move = func() { us.set("GET /v1/role-assignments/", userTagged(t, us.roleGrant(), `"4"`)) }
			case "company's end":
				f.move = func() { us.set("GET /v1/company-access/", userTagged(t, us.companyGrant(), `"4"`)) }
			default:
				f.move = func() { us.set("GET /v1/principals/", userTagged(t, us.principals()[us.person.String()], `"4"`)) }
			}
			checkStepUpForm(t, b, token, f)
		})
	}
}

// roleStepUp is the roles' stub (accessRoleStubs) whose writes are
// counted and answered as a test sets them (nil: as the stub does).
type roleStepUp struct {
	id     accessRoleStubIDs
	st     *stubbed
	writes atomic.Int32
	mu     sync.Mutex
	answer http.HandlerFunc
}

// newRoleStepUp is the roles' stub behind a signed-in browser who may
// manage access, and its CSRF token.
func newRoleStepUp(t *testing.T) (*roleStepUp, *browser, string) {
	t.Helper()
	rs := &roleStepUp{id: newAccessRoleStubIDs()}
	rs.st = accessRoleStubs(t, rs.id, permReadAccess, permManageAccess)
	for key, h := range rs.st.routes {
		if !strings.HasPrefix(key, "POST ") {
			continue
		}
		rs.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			rs.writes.Add(1)
			rs.mu.Lock()
			a := rs.answer
			rs.mu.Unlock()
			if a != nil {
				a(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, rs.st)
	return rs, b, token
}

// answerWith sets the answer of every write.
func (rs *roleStepUp) answerWith(h http.HandlerFunc) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.answer = h
}

// set replaces a route's answer.
func (rs *roleStepUp) set(route string, h http.HandlerFunc) {
	rs.st.mu.Lock()
	defer rs.st.mu.Unlock()
	rs.st.routes[route] = h
}

// TestStepUpRoleForms: a permission granted to a role or ended, and a
// segregation-of-duties rule made or ended, that the API answers with the
// step-up challenge come back filled in on their own pages after the
// sign-in (an end on the rule's page), never sent by themselves; an end
// whose grant or rule changed meanwhile is drawn as it is now.
func TestStepUpRoleForms(t *testing.T) {
	t.Parallel()
	for name, form := range map[string]func(t *testing.T, rs *roleStepUp) stepUpForm{
		"permission's grant": func(_ *testing.T, rs *roleStepUp) stepUpForm {
			page := ui.RoleGrantPath(rs.id.role.String())
			return stepUpForm{page: page, action: page, typed: url.Values{"permission_code": {"payables.invoice.hold"}, "valid_from": {"2099-01-01"},
				"valid_to": {"2099-12-31"}}}
		},
		"permission's end": func(t *testing.T, rs *roleStepUp) stepUpForm {
			t.Helper()
			page := ui.RoleGrantEndPath(rs.id.role.String(), rs.id.grant.String())
			f := stepUpForm{page: page, action: page, typed: url.Values{"valid_to": {"2099-06-30"}, "if_match": {`"g"`}}}
			f.move = func() {
				rs.set("GET /v1/roles/"+rs.id.role.String()+"/permissions/", accessRoleTagged(t, accessRoleGrantJSON(rs.id, stubDay), `"4"`))
			}
			return f
		},
		"rule": func(_ *testing.T, _ *roleStepUp) stepUpForm {
			return stepUpForm{page: ui.NewSodRulePath, action: ui.NewSodRulePath, typed: url.Values{"permission_a": {"payables.invoice.post"},
				"permission_b": {"payments.run.release"}, "description": {"Who posts <b>does not</b> pay"}, "valid_from": {"2099-01-01"}}}
		},
		"rule's end": func(t *testing.T, rs *roleStepUp) stepUpForm {
			t.Helper()
			f := stepUpForm{page: ui.SodRulePath(rs.id.rule.String()), action: ui.SodRuleEndPath(rs.id.rule.String()),
				typed: url.Values{"valid_to": {"2099-06-30"}, "if_match": {`"s"`}}}
			f.move = func() {
				open := *accessRoleSodJSON(rs.id)
				open.ValidTo, open.EndedAt, open.EndedBy = gen.OptDate{}, gen.OptDateTime{}, gen.OptUUID{}
				rs.set("GET /v1/sod-rules/", accessRoleTagged(t, &open, `"4"`))
			}
			return f
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs, b, token := newRoleStepUp(t)
			f := form(t, rs)
			f.answerWith, f.writes = rs.answerWith, rs.writes.Load
			checkStepUpForm(t, b, token, f)
		})
	}
}

// TestStepUpAIPolicy: a change of the AI policy the API answers with the
// step-up challenge comes back filled in on the policy's form, with what
// it widens to confirm again (the confirmation is not kept), never sent
// by itself.
func TestStepUpAIPolicy(t *testing.T) {
	as, b := newAgentAdminStub(t)
	typed := url.Values{"monthly_cap": {"250.00"}, "allowed_models": {"claude-haiku"}, "routes": {"erp-fast = claude-haiku"}}
	f := stepUpForm{page: "/ai-policy/edit", action: "/ai-policy/edit", typed: typed, answerWith: as.answerWith, writes: as.writes.Load}
	f.move = func() {
		as.st.mu.Lock()
		defer as.st.mu.Unlock()
		as.st.routes["GET /v1/ai-policy"] = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"4"`)
			answerOf(t, &as.policy)(w, r)
		}
	}
	drawn := agentAdminValues(formTo(b.get(f.page).page(t), f.action))
	f.typed.Set("if_match", drawn.Get("if_match"))
	f.typed.Set("enabled", drawn.Get("enabled"))
	checkStepUpForm(t, b, drawn.Get("csrf_token"), f)

	as.answerWith(stepUpChallenge(""))
	widen := agentAdminValues(formTo(b.get(f.page).page(t), f.action))
	widen.Set("documents_to_models", "true")
	widen.Set("confirm_widening", "true")
	b.s.clock.Advance(stepUpGrace) // a step-up a while ago: sent to sign in again
	r := b.do(http.MethodPost, f.action, widen)
	status(t, "widening challenged", r, http.StatusOK)
	b.follow(r.next(t))
	back := b.get(f.page).page(t)
	holds(t, "widening kept", back.mainText(), "Sign-in confirmed", "Documents (PDFs and images) will go to models.")
	if v := agentAdminValues(formTo(back, f.action)); v.Get("documents_to_models") != "true" || v.Get("confirm_widening") != "" {
		t.Errorf("widening kept: got %v, want the documents ticked and the confirmation asked again", v)
	}
}

// TestStepUpAsksTheProvidersValues: the sign-in a step-up starts asks
// the provider for the acr values the API's challenge names, and comes
// back to the form's page.
func TestStepUpAsksTheProvidersValues(t *testing.T) {
	t.Parallel()
	us, b, token := newUserStub(t)
	page := "/users/" + us.person.String() + "/roles/new"
	us.answerWith("createRoleAssignment", stepUpChallenge("urn:erp:mfa"))
	r := userPost(b, token, page, url.Values{"role_id": {us.role.String()}})
	to, err := url.Parse(r.next(t))
	if err != nil || r.status != http.StatusOK {
		t.Fatalf("challenged: got %d to %q, want the continue page to a sign-in", r.status, r.next(t))
	}
	for name, want := range map[string]string{"return": page, "max_age": "300", "acr": "urn:erp:mfa"} {
		if got := to.Query().Get(name); got != want {
			t.Errorf("the sign-in's %s: got %q, want %q", name, got, want)
		}
	}
}
