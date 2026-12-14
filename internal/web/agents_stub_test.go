package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// agentAdminStub is a stub API holding an agent's two sessions (one
// completed with its cost, one running), the first's two tool calls (the
// second failed) and its two recommendations (one open on a supplier
// invoice, one accepted on an asset), and the AI policy (on, capped at
// 500.00 USD, a route of the tenant's, two models allowed) with a month's
// usage. perms are the person's permissions, down names the one call
// that answers 503 ("" for none); the policy's change answers by answer,
// and body, key and match are what it was last sent.
type agentAdminStub struct {
	st                  *stubbed
	perms, down         atomic.Value
	mu                  sync.Mutex
	answer              http.HandlerFunc
	body, key, match    string
	writes              atomic.Int32
	done, running       gen.AgentSession
	open, accepted      gen.Recommendation
	policy              gen.AiPolicy
	agent, human, other uuid.UUID
	token               string
}

// agentAdminPerms are every permission the lane's screens hide by, with
// the invoices' read and the recommendations' decision the
// recommendation's page leads by.
var agentAdminPerms = []string{permReadRecommendations, permAgentAdminPolicyRead, permAgentAdminPolicyManage, permDecideRecommendations,
	permReadInvoices}

// newAgentAdminStub is the stub behind a signed-in browser; the policy's
// change answers as done until a test says otherwise.
func newAgentAdminStub(t *testing.T) (*agentAdminStub, *browser) {
	t.Helper()
	as := &agentAdminStub{agent: uuid.New(), human: uuid.New(), other: uuid.New()}
	as.perms.Store(agentAdminPerms)
	as.down.Store("")
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	as.done = gen.AgentSession{ID: uuid.New(), Version: 2, AgentID: as.agent, Purpose: "Review AP exceptions", Model: "claude-opus", Status: "completed",
		InputTokens: 12000, OutputTokens: 800, Cost: gen.NewOptMoney(gen.Money{Amount: "0.42", Currency: "USD"}), StartedAt: at,
		EndedAt: gen.NewOptDateTime(at.Add(time.Hour)), UpdatedAt: at.Add(time.Hour)}
	as.running = gen.AgentSession{ID: uuid.New(), Version: 1, AgentID: as.agent, Purpose: "Propose accruals", Model: "claude-haiku", Status: "running",
		StartedAt: at, UpdatedAt: at}
	as.open = gen.Recommendation{ID: uuid.New(), Version: 1, SessionID: as.done.ID, AgentID: as.agent, ObjectType: "supplier_invoice",
		ObjectID: uuid.New(), Kind: "release_hold", Content: "Release the hold: the price list says so.", CreatedAt: at, UpdatedAt: at}
	as.accepted = as.open
	as.accepted.ID, as.accepted.ObjectType, as.accepted.Kind, as.accepted.Outcome, as.accepted.DecidedBy = uuid.New(), "asset", "retire",
		gen.NewOptString("accepted"), gen.NewOptUUID(as.human)
	as.policy = gen.AiPolicy{Version: 3, Enabled: true, Active: true, MonthlyCap: gen.NewOptMoney(gen.Money{Amount: "500.00", Currency: "USD"}),
		Routes: gen.AiPolicyRoutes{"erp-fast": "claude-haiku"}, EffectiveRoutes: gen.AiPolicyEffectiveRoutes{"erp-default": "claude-opus",
			"erp-fast": "claude-haiku"}, AllowedModels: []string{"claude-opus", "claude-haiku"}, UpdatedAt: gen.NewOptDateTime(at),
		UpdatedBy: gen.NewOptUUID(as.human)}
	as.answer = answer(200, mustJSON(t, &as.policy))
	as.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	for key, h := range as.routes(t) {
		as.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if as.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, as.st)
	as.token = token
	return as, b
}

// routes are the stub's answers by method and path.
func (as *agentAdminStub) routes(t *testing.T) map[string]http.HandlerFunc {
	t.Helper()
	notFound := answer(404, problemJSON(404, "request.not_found"))
	calls := gen.AgentToolCallPage{Items: []gen.AgentToolCall{
		{SessionID: as.done.ID, Seq: 1, Tool: "getSupplierInvoice", Input: gen.AgentToolCallInput{"id": jx.Raw(`"i1"`), "a": jx.Raw(`1`)},
			ResultSummary: gen.NewOptString("200 OK"), CalledAt: as.done.StartedAt},
		{SessionID: as.done.ID, Seq: 2, Tool: "createRecommendation", Input: gen.AgentToolCallInput{"note": jx.Raw(`"` + strings.Repeat("x", 400) + `"`)},
			IsError: true, CalledAt: as.done.StartedAt}},
		NextPageToken: gen.NewOptString("c2")}
	return map[string]http.HandlerFunc{
		"GET /v1/me": func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(as.perms.Load().([]string)...))(w, r) },
		"GET /v1/principal-names": answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: as.agent, DisplayName: "AP agent", Kind: "agent"},
			{ID: as.human, DisplayName: "Ada Approver", Kind: "human"}}}),
		"GET /v1/agent-sessions": answerOf(t, &gen.AgentSessionPage{Items: []gen.AgentSession{as.done, as.running}, NextPageToken: gen.NewOptString("s2")}),
		"GET /v1/agent-sessions/": func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/tool-calls"):
				answerOf(t, &calls)(w, r)
			case strings.HasSuffix(r.URL.Path, as.done.ID.String()):
				answerOf(t, &as.done)(w, r)
			case strings.HasSuffix(r.URL.Path, as.running.ID.String()):
				answerOf(t, &as.running)(w, r)
			default:
				notFound(w, r)
			}
		},
		"GET /v1/recommendations": answerOf(t, &gen.RecommendationPage{Items: []gen.Recommendation{as.open, as.accepted}, NextPageToken: gen.NewOptString("r2")}),
		"GET /v1/recommendations/": func(w http.ResponseWriter, r *http.Request) {
			for _, v := range []gen.Recommendation{as.open, as.accepted} {
				if strings.HasSuffix(r.URL.Path, v.ID.String()) {
					answerOf(t, &v)(w, r)
					return
				}
			}
			notFound(w, r)
		},
		"GET /v1/ai-policy": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"3"`)
			answerOf(t, &as.policy)(w, r)
		},
		"GET /v1/ai-usage": func(w http.ResponseWriter, r *http.Request) {
			principals := []gen.AiUsagePrincipal{{PrincipalID: as.agent, Calls: 1200, InputTokens: 100000, OutputTokens: 20000, CacheWriteTokens: 5,
				CacheReadTokens: 7, Redactions: 2, Cost: gen.Money{Amount: "12.00", Currency: "USD"}}}
			for range agentAdminUsageMax + 2 {
				principals = append(principals, gen.AiUsagePrincipal{PrincipalID: as.other, Cost: gen.Money{Amount: "0.00", Currency: "USD"}})
			}
			month := r.URL.Query().Get("month")
			if month == "" {
				month = "2026-12"
			}
			answerOf(t, &gen.AiUsage{Month: month, Calls: 1234, Cost: gen.Money{Amount: "12.34", Currency: "USD"}, MonthlyCap: as.policy.MonthlyCap,
				Principals: principals})(w, r)
		},
		"PATCH /v1/ai-policy": func(w http.ResponseWriter, r *http.Request) {
			as.writes.Add(1)
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
			as.mu.Lock()
			as.body, as.key, as.match = string(body), r.Header.Get("Idempotency-Key"), r.Header.Get("If-Match")
			h := as.answer
			as.mu.Unlock()
			h(w, r)
		},
	}
}

// answerWith sets the answer of the policy's change.
func (as *agentAdminStub) answerWith(h http.HandlerFunc) {
	as.mu.Lock()
	defer as.mu.Unlock()
	as.answer = h
}

// sent is what the policy's change was last sent: its body, its
// idempotency key and its If-Match.
func (as *agentAdminStub) sent() (body, key, match string) {
	as.mu.Lock()
	defer as.mu.Unlock()
	return as.body, as.key, as.match
}

// queried is whether a call the stub answered had the query's key and
// value.
func (as *agentAdminStub) queried(key, value string) bool {
	as.st.mu.Lock()
	defer as.st.mu.Unlock()
	for _, q := range as.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// TestAgentAdminSessionsStubbed: the list shows every status first, each
// session with its agent named, its tokens and cost as the API wrote
// them, and the next page; a status tab and one agent's sessions are sent
// as asked, the agent named; a status or an agent that is none is refused
// before the API is asked; the list refused is explained, the API down
// fails the page.
func TestAgentAdminSessionsStubbed(t *testing.T) {
	as, b := newAgentAdminStub(t)
	done := "/agent-sessions/" + as.done.ID.String()
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the list": {"/agent-sessions?page=s1", http.StatusOK, []string{"Review AP exceptions", "AP agent", "12,000", "0.42", "Completed", "Running",
			`href="` + done + `"`, `href="/agent-sessions?page=s2"`, `href="/agent-sessions?status=failed"`}},
		"one agent":  {"/agent-sessions?status=running&agent_id=" + as.agent.String(), http.StatusOK, []string{"AP agent", as.agent.String()}},
		"bad status": {"/agent-sessions?status=x", http.StatusBadRequest, []string{"The agent sessions cannot be shown"}},
		"bad agent":  {"/agent-sessions?agent_id=x", http.StatusBadRequest, nil},
	})
	for key, value := range map[string]string{"page_token": "s1", "status": "running", "agent_id": as.agent.String()} {
		if !as.queried(key, value) {
			t.Errorf("the list: got no %s=%s, want it sent", key, value)
		}
	}
	as.st.routes["GET /v1/agent-sessions"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/agent-sessions")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The agent sessions cannot be shown")
	as.st.routes["GET /v1/agent-sessions"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get("/agent-sessions"), http.StatusServiceUnavailable)
}

// TestAgentAdminSessionStubbed: a session's page shows its figures, its
// tool calls in order (a long input cut short, the failed one said) with
// the next page's, and its recommendations with the way to all of them
// and to the agent's other sessions; a running one has no end nor cost;
// a page of calls the address names is sent; the calls or the
// recommendations refused are said in their place, either down fails the
// page; a session not found, no id, refused or down.
func TestAgentAdminSessionStubbed(t *testing.T) {
	as, b := newAgentAdminStub(t)
	done := "/agent-sessions/" + as.done.ID.String()
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"done": {done + "?calls=c1", http.StatusOK, []string{"Review AP exceptions", "AP agent", "0.42", "getSupplierInvoice", "200 OK", "Failed",
			`{&#34;a&#34;:1,&#34;id&#34;:&#34;i1&#34;}`, strings.Repeat("x", 100) + "…", `href="` + done + `?calls=c2"`, "Release the hold", `href="/agent-sessions?agent_id=` + as.agent.String() + `"`,
			`href="/recommendations?outcome=all&amp;session_id=` + as.done.ID.String() + `"`}},
		"running":   {"/agent-sessions/" + as.running.ID.String(), http.StatusOK, []string{"Propose accruals", "Running"}},
		"not found": {"/agent-sessions/" + uuid.NewString(), http.StatusNotFound, nil},
		"no id":     {"/agent-sessions/x", http.StatusNotFound, nil},
	})
	if !as.queried("page_token", "c1") || !as.queried("session_id", as.done.ID.String()) {
		t.Error("done: got no page of calls or no session's recommendations asked, want both")
	}
	recs := as.st.routes["GET /v1/recommendations"]
	as.st.routes["GET /v1/recommendations"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(done)
	status(t, "recs refused", r, http.StatusOK)
	holds(t, "recs refused", r.page(t).mainText(), "The recommendations cannot be shown", "getSupplierInvoice")
	as.st.routes["GET /v1/recommendations"] = recs
	as.down.Store("GET /v1/recommendations")
	status(t, "recs down", b.get(done), http.StatusServiceUnavailable)
	as.down.Store("")
	sessions := as.st.routes["GET /v1/agent-sessions/"]
	as.st.routes["GET /v1/agent-sessions/"] = func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/tool-calls") {
			answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
			return
		}
		sessions(w, r)
	}
	r = b.get(done)
	status(t, "calls refused", r, http.StatusOK)
	holds(t, "calls refused", r.page(t).mainText(), "The tool calls cannot be shown", "Review AP exceptions")
	as.st.routes["GET /v1/agent-sessions/"] = func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/tool-calls") {
			answer(503, problemJSON(503, "platform.unavailable"))(w, r)
			return
		}
		sessions(w, r)
	}
	status(t, "calls down", b.get(done), http.StatusServiceUnavailable)
	as.st.routes["GET /v1/agent-sessions/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r = b.get(done)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The agent session cannot be shown")
	as.st.routes["GET /v1/agent-sessions/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get(done), http.StatusServiceUnavailable)
}

// TestAgentAdminRecsStubbed: the list opens on the open recommendations
// with the next page; every outcome, one kind of object and one session's
// are sent as asked; an outcome, a kind of object or a session that is
// none is refused before the API is asked; the list refused is explained,
// the API down fails it.
func TestAgentAdminRecsStubbed(t *testing.T) {
	as, b := newAgentAdminStub(t)
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the list": {"/recommendations?page=r1", http.StatusOK, []string{"Supplier invoice", "asset", "Release the hold", "AP agent", "Accepted",
			`href="/recommendations/` + as.open.ID.String() + `"`, `href="/recommendations?page=r2"`, `href="/recommendations?outcome=ignored"`}},
		"all of one":  {"/recommendations?outcome=all&object_type=supplier_invoice&session_id=" + as.done.ID.String(), http.StatusOK, nil},
		"bad outcome": {"/recommendations?outcome=x", http.StatusBadRequest, []string{"The recommendations cannot be shown"}},
		"long type":   {"/recommendations?object_type=" + strings.Repeat("o", 101), http.StatusBadRequest, nil},
		"bad session": {"/recommendations?session_id=x", http.StatusBadRequest, nil},
	})
	for key, value := range map[string]string{"page_token": "r1", "outcome": "open", "object_type": "supplier_invoice", "session_id": as.done.ID.String()} {
		if !as.queried(key, value) {
			t.Errorf("the list: got no %s=%s, want it sent", key, value)
		}
	}
	as.st.routes["GET /v1/recommendations"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/recommendations")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The recommendations cannot be shown")
	as.st.routes["GET /v1/recommendations"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get("/recommendations"), http.StatusServiceUnavailable)
}

// TestAgentAdminRecStubbed: an open recommendation on a supplier invoice
// leads to the invoice, where it is decided, and to its session; a person
// who may not decide is led to the invoice only, one who may not read
// invoices to neither; an accepted one on an object the workspace has no
// page for says who decided and offers no decision; not found, no id,
// refused and down.
func TestAgentAdminRecStubbed(t *testing.T) {
	as, b := newAgentAdminStub(t)
	open, accepted := "/recommendations/"+as.open.ID.String(), "/recommendations/"+as.accepted.ID.String()
	invoice := `href="/invoices/` + as.open.ObjectID.String() + `"`
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"open": {open, http.StatusOK, []string{"Release the hold: the price list says so.", "Supplier invoice", invoice, "Decide on the object&#39;s page",
			`href="/agent-sessions/` + as.done.ID.String() + `"`}},
		"accepted":  {accepted, http.StatusOK, []string{"Ada Approver", "Accepted", as.accepted.ObjectID.String()}},
		"not found": {"/recommendations/" + uuid.NewString(), http.StatusNotFound, nil},
		"no id":     {"/recommendations/x", http.StatusNotFound, nil},
	})
	if p := b.get(accepted).page(t); strings.Contains(p.raw, "Decide on the object") {
		t.Error("accepted: got the way to decide, want none")
	}
	as.perms.Store([]string{permReadRecommendations, permReadInvoices})
	if p := b.get(open).page(t); !strings.Contains(p.raw, invoice) || strings.Contains(p.raw, "Decide on the object") {
		t.Error("a reader of invoices: got no invoice or the way to decide, want the invoice alone")
	}
	as.perms.Store([]string{permReadRecommendations})
	if p := b.get(open).page(t); strings.Contains(p.raw, invoice) {
		t.Error("no invoices' read: got the invoice's link, want none")
	}
	as.st.routes["GET /v1/recommendations/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(open)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The recommendation cannot be shown")
	as.st.routes["GET /v1/recommendations/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get(open), http.StatusServiceUnavailable)
}

// TestAgentAdminPolicyStubbed: the policy's page shows the switch, the
// cap, the routes (the tenant's marked), the models, who changed it last
// and the current month's usage, the most costly first and how many more
// called; a month asked is sent; a person who may manage it is offered
// the change, a reader not; a month that is none is said in its place;
// the usage refused is said in its place, down fails the page; the policy
// refused or down; suspended by the operators, their reason is shown.
func TestAgentAdminPolicyStubbed(t *testing.T) {
	as, b := newAgentAdminStub(t)
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the policy": {"/ai-policy?done=changed", http.StatusOK, []string{"AI on", "500.00", "erp-fast", "claude-haiku", "Tenant", "Platform",
			"Ada Approver", "2026-12", "12.34", "1,200", "AP agent", "3 more principals", "The AI policy was changed.", `href="/ai-policy/edit"`}},
		"a month":   {"/ai-policy?month=2026-10", http.StatusOK, []string{"2026-10"}},
		"bad month": {"/ai-policy?month=2026-13", http.StatusBadRequest, []string{"Type the month as YYYY-MM"}},
	})
	if !as.queried("month", "2026-10") {
		t.Error("a month: got no month=2026-10, want it sent")
	}
	as.perms.Store([]string{permAgentAdminPolicyRead})
	if p := b.get("/ai-policy").page(t); strings.Contains(p.raw, `href="/ai-policy/edit"`) {
		t.Error("a reader: got the way to change the policy, want none")
	}
	as.st.routes["GET /v1/ai-usage"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/ai-policy")
	status(t, "usage refused", r, http.StatusOK)
	holds(t, "usage refused", r.page(t).mainText(), "The usage cannot be shown", "erp-fast")
	as.st.routes["GET /v1/ai-usage"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "usage down", b.get("/ai-policy"), http.StatusServiceUnavailable)
	as.policy.Suspended, as.policy.Active, as.policy.SuspendedReason = true, false, gen.NewOptString("Billing dispute")
	as.policy.UpdatedAt, as.policy.UpdatedBy = gen.OptDateTime{}, gen.OptUUID{}
	as.st.routes["GET /v1/ai-policy"] = answerOf(t, &as.policy)
	holds(t, "suspended", b.get("/ai-policy?month=x").page(t).mainText(), "AI suspended", "Billing dispute", "Never: the defaults")
	as.st.routes["GET /v1/ai-policy"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r = b.get("/ai-policy")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The AI policy cannot be shown")
	as.st.routes["GET /v1/ai-policy"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get("/ai-policy"), http.StatusServiceUnavailable)
}

// agentAdminPost sends the policy's form as the page drew it, with the
// fields set (an empty value removes one).
func agentAdminPost(b *browser, fields url.Values) response {
	b.s.t.Helper()
	v := agentAdminValues(formTo(b.get("/ai-policy/edit").page(b.s.t), "/ai-policy/edit"))
	for k, x := range fields {
		v.Del(k)
		if len(x) > 0 && x[0] != "" {
			v[k] = x
		}
	}
	return b.do(http.MethodPost, "/ai-policy/edit", v)
}

// agentAdminValues are what the policy's form sends as drawn: formValues
// with its text areas' text.
func agentAdminValues(form *html.Node) url.Values {
	v := formValues(form)
	walk(form, func(n *html.Node) {
		if n.Data == "textarea" {
			text := ""
			if n.FirstChild != nil {
				text = n.FirstChild.Data
			}
			v.Set(attrOf(n, "name"), text)
		}
	})
	return v
}

// TestAgentAdminPolicyEditStubbed: the form shows the policy as it is; a
// change that narrows (AI switched off, the cap lowered, a model dropped)
// is sent at once, only what differs, at the form's ETag under its key,
// and the policy's page says so; one that widens is sent only once
// confirmed, its button the dangerous kind, and the confirmed form sends
// the routes and the documents' switch; nothing changed, or what is
// wrong, is said before the API is asked and the form keeps its key; the
// API's refusal is explained beside its field with a fresh key; the API
// down fails the form; a form without its version or key is refused.
func TestAgentAdminPolicyEditStubbed(t *testing.T) {
	as, b := newAgentAdminStub(t)
	form := b.get("/ai-policy/edit").page(t)
	holds(t, "the form", form.mainText(), "erp-default, erp-fast", "Save the policy")
	if v := agentAdminValues(formTo(form, "/ai-policy/edit")); v.Get("routes") != "erp-fast = claude-haiku" || v.Get("monthly_cap") != "500.00" ||
		v.Get("if_match") != `"3"` {
		t.Errorf("the form: got %v, want the policy as it is at its ETag", v)
	}
	r := agentAdminPost(b, url.Values{"enabled": {""}, "monthly_cap": {"250.00"}, "allowed_models": {"claude-haiku"}})
	status(t, "narrowed", r, http.StatusSeeOther)
	body, key, match := as.sent()
	if r.location() != "/ai-policy?done=changed" || key == "" || match != `"3"` {
		t.Errorf("narrowed: got %q with key %q at %q, want the policy saying so, a key and the ETag", r.location(), key, match)
	}
	for _, want := range []string{`"enabled":false`, `"monthly_cap":{"amount":"250.00","currency":"USD"}`, `"allowed_models":["claude-haiku"]`} {
		if !strings.Contains(body, want) || strings.Contains(body, "routes") {
			t.Errorf("narrowed: got %s, want %s and no routes", body, want)
		}
	}
	agentAdminPost(b, url.Values{"monthly_cap": {""}})
	if body, _, _ = as.sent(); body != `{"monthly_cap":null}` {
		t.Errorf("no cap: got %s, want the cap removed", body)
	}
	checkAgentAdminWiden(t, as, b)
	checkAgentAdminWrong(t, as, b)
	as.answerWith(answer(422, `{"type":"about:blank","title":"x","status":422,"code":"agents.invalid_policy",
		"errors":[{"field":"routes.erp-fast","code":"invalid","message":"x"},{"field":"other","code":"x","message":"x"}]}`))
	key = uuid.NewString()
	r = agentAdminPost(b, url.Values{"enabled": {""}, "idempotency_key": {key}})
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The AI policy was not changed", "names an alias the platform does not have")
	if got := field(formTo(r.page(t), "/ai-policy/edit"), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: got key %q, want a fresh one (the API keeps its refusal under %q)", got, key)
	}
	as.answerWith(answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", agentAdminPost(b, url.Values{"enabled": {""}}), http.StatusServiceUnavailable)
	status(t, "no version", agentAdminPost(b, url.Values{"if_match": {""}}), http.StatusBadRequest)
	status(t, "no key", agentAdminPost(b, url.Values{"idempotency_key": {""}}), http.StatusBadRequest)
}

// checkAgentAdminWiden sends a change that widens: unconfirmed, nothing
// is sent, the form says what it widens with the dangerous button and
// keeps its key; confirmed, it is sent.
func checkAgentAdminWiden(t *testing.T, as *agentAdminStub, b *browser) {
	t.Helper()
	writes, key := as.writes.Load(), uuid.NewString()
	widen := url.Values{"documents_to_models": {"true"}, "routes": {"erp-fast = claude-opus\nerp-default = claude-opus"}, "allowed_models": {""},
		"idempotency_key": {key}}
	r := agentAdminPost(b, widen)
	status(t, "unconfirmed", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, "unconfirmed", p.mainText(), "Documents (PDFs and images) will go to models.", "Aliases will route to other models.",
		"More models will be allowed.", "Tick to confirm")
	if got := field(formTo(p, "/ai-policy/edit"), "idempotency_key"); got != key || as.writes.Load() != writes || !strings.Contains(p.raw, "erp-btn--danger") {
		t.Errorf("unconfirmed: got key %q and %d writes, want %q kept, none sent and the dangerous button", got, as.writes.Load()-writes, key)
	}
	confirmed := agentAdminValues(formTo(p, "/ai-policy/edit"))
	confirmed.Set("confirm_widening", "true")
	r = b.do(http.MethodPost, "/ai-policy/edit", confirmed)
	status(t, "confirmed", r, http.StatusSeeOther)
	body, sentKey, _ := as.sent()
	for _, want := range []string{`"documents_to_models":true`, `"erp-default":"claude-opus"`, `"allowed_models":[]`} {
		if !strings.Contains(body, want) || sentKey != key {
			t.Errorf("confirmed: got %s under %q, want %s under %q", body, sentKey, want, key)
		}
	}
}

// checkAgentAdminWrong sends forms the workspace refuses before the API
// is asked: each says what is wrong and keeps the form's key.
func checkAgentAdminWrong(t *testing.T, as *agentAdminStub, b *browser) {
	t.Helper()
	writes := as.writes.Load()
	for name, tc := range map[string]struct {
		set   url.Values
		wants []string
	}{
		"unchanged":   {url.Values{}, []string{"Nothing was changed"}},
		"cap":         {url.Values{"monthly_cap": {"lots"}}, []string{"Type the cap as an amount"}},
		"negative":    {url.Values{"monthly_cap": {"-1.00"}}, []string{"Type the cap as an amount"}},
		"route":       {url.Values{"routes": {"erp-fast"}}, []string{"Write each route as alias = model"}},
		"twice":       {url.Values{"routes": {"a = b\na = c"}}, []string{"Write each route as alias = model"}},
		"long route":  {url.Values{"routes": {"a = " + strings.Repeat("m", 101)}}, []string{"Write each route as alias = model"}},
		"many routes": {url.Values{"routes": {agentAdminManyLines(17, " = m")}}, []string{"Write each route as alias = model"}},
		"long model":  {url.Values{"allowed_models": {strings.Repeat("m", 101)}}, []string{"Write at most 50 models"}},
		"many models": {url.Values{"allowed_models": {agentAdminManyLines(51, "")}}, []string{"Write at most 50 models"}},
	} {
		t.Run(name, func(t *testing.T) {
			key := uuid.NewString()
			v := url.Values{"idempotency_key": {key}}
			for k, x := range tc.set {
				v[k] = x
			}
			r := agentAdminPost(b, v)
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.wants...)
			if got := field(formTo(p, "/ai-policy/edit"), "idempotency_key"); got != key {
				t.Errorf("got key %q, want the one sent, %q (nothing was sent under it)", got, key)
			}
		})
	}
	if as.writes.Load() != writes {
		t.Errorf("wrong forms: got %d writes, want none", as.writes.Load()-writes)
	}
}

// agentAdminManyLines are n distinct lines, each a name and then suffix.
func agentAdminManyLines(n int, suffix string) string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = "m" + strings.Repeat("x", i) + suffix
	}
	return strings.Join(lines, "\n")
}

// TestAgentAdminBarredStubbed: a person who may read the policy but not
// change it is told so with 403, and a form sent anyway writes nothing;
// the policy unread fails the form and its sending.
func TestAgentAdminBarredStubbed(t *testing.T) {
	as, b := newAgentAdminStub(t)
	token := as.token
	as.perms.Store([]string{permAgentAdminPolicyRead})
	r := b.get("/ai-policy/edit")
	status(t, "barred", r, http.StatusForbidden)
	holds(t, "barred", r.page(t).mainText(), "You may not change the AI policy")
	status(t, "barred post", b.do(http.MethodPost, "/ai-policy/edit", url.Values{"csrf_token": {token}, "if_match": {`"3"`},
		"idempotency_key": {uuid.NewString()}, "enabled": {""}}), http.StatusForbidden)
	if as.writes.Load() != 0 {
		t.Error("barred: got a write, want none")
	}
	as.perms.Store(agentAdminPerms)
	as.st.routes["GET /v1/ai-policy"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "unread", b.get("/ai-policy/edit"), http.StatusForbidden)
	status(t, "unread post", b.do(http.MethodPost, "/ai-policy/edit", url.Values{"csrf_token": {token}, "if_match": {`"3"`},
		"idempotency_key": {uuid.NewString()}}), http.StatusForbidden)
}

// TestAgentAdminWhoDownStubbed: each page fails when the person cannot be
// read.
func TestAgentAdminWhoDownStubbed(t *testing.T) {
	as, b := newAgentAdminStub(t)
	token := as.token
	as.down.Store("GET /v1/me")
	for _, path := range []string{"/agent-sessions", "/agent-sessions/" + as.done.ID.String(), "/recommendations",
		"/recommendations/" + as.open.ID.String(), "/ai-policy", "/ai-policy/edit"} {
		status(t, path, b.get(path), http.StatusServiceUnavailable)
	}
	status(t, "post", b.do(http.MethodPost, "/ai-policy/edit", url.Values{"csrf_token": {token}, "if_match": {`"3"`},
		"idempotency_key": {uuid.NewString()}}), http.StatusServiceUnavailable)
}
