package web

import (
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

// agentRunStub is a stub API holding two runs of the bid comparison: the
// person's own, queued, and another person's, cancelled. perms are the
// person's permissions; the request's and the cancellation's answers are
// set by the tests, and sent is the last body, key and If-Match they got.
type agentRunStub struct {
	st                   *stubbed
	perms                atomic.Value
	mu                   sync.Mutex
	ask, cancel          http.HandlerFunc
	body, key, match     string
	me, other            uuid.UUID
	queued, cancelled    gen.AgentRun
	queuedPage, theirRun string
	// more are runs past the queue a test adds (agentruns_progress_test.go).
	more []gen.AgentRun
}

// runs are every run the stub holds.
func (as *agentRunStub) runs() []gen.AgentRun {
	return append([]gen.AgentRun{as.queued, as.cancelled}, as.more...)
}

// agentRunPerms are the permissions of a person who may read runs and
// ask for them, with the AI policy's read the AI switched off leads to.
var agentRunPerms = []string{permReadRecommendations, permAgentRunRequest, permAgentAdminPolicyRead}

// newAgentRunStub is the stub behind a signed-in browser.
func newAgentRunStub(t *testing.T) (*agentRunStub, *browser) {
	t.Helper()
	as := &agentRunStub{me: uuid.New(), other: uuid.New()}
	as.perms.Store(agentRunPerms)
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	as.queued = gen.AgentRun{ID: uuid.New(), Version: 1, Agent: "bid-compare", Parameters: gen.AgentRunParameters{"rfq": "0192", "z": "x"},
		Status: "queued", OperationID: uuid.New(), RequestedBy: as.me, RequestedByName: "Ada Asker", RequestedAt: at, UpdatedAt: at}
	as.cancelled = gen.AgentRun{ID: uuid.New(), Version: 2, Agent: "new-agent", Parameters: gen.AgentRunParameters{}, Status: "cancelled",
		OperationID: uuid.New(), RequestedBy: as.other, RequestedByName: "Otto Other", RequestedAt: at, UpdatedAt: at.Add(time.Hour),
		CancelledBy: gen.NewOptUUID(as.other), CancelledByName: gen.NewOptString("Otto Other"), CancelledAt: gen.NewOptDateTime(at.Add(time.Hour))}
	as.queuedPage, as.theirRun = "/agent-runs/"+as.queued.ID.String(), "/agent-runs/"+as.cancelled.ID.String()
	as.ask = answer(202, operationJSON(uuid.New(), "agents.run", "pending", `"/v1/agent-runs/`+as.queued.ID.String()+`"`, ""))
	as.cancel = answerOf(t, &as.cancelled)
	as.st = &stubbed{routes: as.routes(t)}
	_, b, _ := stubStack(t, as.st)
	return as, b
}

// routes are the stub's answers by method and path.
func (as *agentRunStub) routes(t *testing.T) map[string]http.HandlerFunc {
	t.Helper()
	return map[string]http.HandlerFunc{
		"GET /v1/me": func(w http.ResponseWriter, r *http.Request) {
			answer(200, fmt.Sprintf(`{"id":%q,"tenant_id":%q,"kind":"human","display_name":"Ada Asker","email":null,"all_companies":true,
				"legal_entity_ids":[],"permissions":[%s],"barred_permissions":[],"autonomy_level":null}`, as.me, uuid.NewString(),
				quoted(as.perms.Load().([]string))))(w, r)
		},
		"GET /v1/agent-runs": answerOf(t, &gen.AgentRunPage{Items: as.runs(), NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/agent-runs/": func(w http.ResponseWriter, r *http.Request) {
			for _, v := range as.runs() {
				if strings.HasSuffix(r.URL.Path, v.ID.String()) {
					w.Header().Set("ETag", fmt.Sprintf(`"%d"`, v.Version))
					answerOf(t, &v)(w, r)
					return
				}
			}
			answer(404, problemJSON(404, "request.not_found"))(w, r)
		},
		"POST /v1/agent-runs": func(w http.ResponseWriter, r *http.Request) {
			as.record(r)
			as.mu.Lock()
			h := as.ask
			as.mu.Unlock()
			h(w, r)
		},
		"POST /v1/agent-runs/": func(w http.ResponseWriter, r *http.Request) {
			as.record(r)
			as.mu.Lock()
			h := as.cancel
			as.mu.Unlock()
			h(w, r)
		},
	}
}

// record keeps what a write was sent.
func (as *agentRunStub) record(r *http.Request) {
	body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
	as.mu.Lock()
	defer as.mu.Unlock()
	as.body, as.key, as.match = string(body), r.Header.Get("Idempotency-Key"), r.Header.Get("If-Match")
}

// answers sets the request's and the cancellation's answers.
func (as *agentRunStub) answers(ask, cancel http.HandlerFunc) {
	as.mu.Lock()
	defer as.mu.Unlock()
	as.ask, as.cancel = ask, cancel
}

// sent is what the last write was sent: its body, key and If-Match.
func (as *agentRunStub) sent() (body, key, match string) {
	as.mu.Lock()
	defer as.mu.Unlock()
	return as.body, as.key, as.match
}

// queried is whether a call the stub answered had the query's key and
// value.
func (as *agentRunStub) queried(key, value string) bool {
	as.st.mu.Lock()
	defer as.st.mu.Unlock()
	for _, q := range as.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// TestAgentRunsStubbed: the list shows each run with its agent in words
// (one the workspace does not know by its name), its parameters, its
// status, who asked and when, and the next page; a status, an agent and
// the person's own runs are sent as asked; filters that are none are
// refused before the API is asked; the way to ask shows only to a person
// who may; the list refused is explained, the API down fails the page.
func TestAgentRunsStubbed(t *testing.T) {
	as, b := newAgentRunStub(t)
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the list": {"/agent-runs?page=n1", http.StatusOK, []string{"Bid comparison", "new-agent", "rfq=0192, z=x", "Queued", "Cancelled", "Ada Asker",
			"Otto Other", `href="` + as.queuedPage + `"`, `href="/agent-runs?page=n2"`, `href="/agent-runs/new"`}},
		"filtered":    {"/agent-runs?status=queued&agent=bid-compare&requested_by=me", http.StatusOK, []string{`href="/agent-runs/new?agent=bid-compare"`}},
		"bad status":  {"/agent-runs?status=x", http.StatusBadRequest, nil},
		"bad agent":   {"/agent-runs?agent=x", http.StatusBadRequest, nil},
		"bad by":      {"/agent-runs?requested_by=x", http.StatusBadRequest, nil},
		"unfiltered":  {"/agent-runs", http.StatusOK, nil},
		"not a value": {"/agent-runs?status=lost", http.StatusBadRequest, nil},
	})
	for key, value := range map[string]string{"page_token": "n1", "status": "queued", "agent": "bid-compare", "requested_by": as.me.String()} {
		if !as.queried(key, value) {
			t.Errorf("the list: got no %s=%s, want it sent", key, value)
		}
	}
	as.perms.Store([]string{permReadRecommendations})
	if p := b.get("/agent-runs").page(t); strings.Contains(p.raw, `href="/agent-runs/new"`) {
		t.Error("a reader: got the way to ask, want none")
	}
	as.st.routes["GET /v1/agent-runs"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/agent-runs")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The agent runs cannot be shown")
	as.st.routes["GET /v1/agent-runs"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get("/agent-runs"), http.StatusServiceUnavailable)
}

// TestAgentRunStubbed: the person's own queued run shows its parameters
// in words, that it waits for the runner, and its cancellation at the
// version read; another person's cancelled run says who cancelled it and
// why it is not cancelled; a queued run of another person's or of a
// person who may no longer ask says why it cannot be cancelled; not
// found, no id, refused and down.
func TestAgentRunStubbed(t *testing.T) {
	as, b := newAgentRunStub(t)
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"queued": {as.queuedPage + "?done=asked", http.StatusOK, []string{"Bid comparison", "Request for quotation", "0192", "z", "Waiting for a runner",
			"The run is asked for.", `action="` + as.queuedPage + `/cancel"`, `value="&#34;1&#34;"`, `href="/agent-runs?agent=bid-compare"`}},
		"cancelled": {as.theirRun, http.StatusOK, []string{"new-agent", "Otto Other", "Only a queued run is cancelled.", "The agent takes no parameters."}},
		"not found": {"/agent-runs/" + uuid.NewString(), http.StatusNotFound, nil},
		"no id":     {"/agent-runs/x", http.StatusNotFound, nil},
	})
	if p := b.get(as.theirRun).page(t); strings.Contains(p.raw, "/cancel") {
		t.Error("cancelled: got the cancellation, want none")
	}
	as.queued.RequestedBy = as.other
	as.st.routes = as.routes(t)
	holds(t, "theirs", b.get(as.queuedPage).page(t).mainText(), "Only the person who asked for the run cancels it.")
	as.queued.RequestedBy = as.me
	as.st.routes = as.routes(t)
	as.perms.Store([]string{permReadRecommendations})
	holds(t, "may not", b.get(as.queuedPage).page(t).mainText(), "You may no longer ask agents for runs")
	as.st.routes["GET /v1/agent-runs/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(as.queuedPage)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The agent run cannot be shown")
	as.st.routes["GET /v1/agent-runs/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get(as.queuedPage), http.StatusServiceUnavailable)
}

// TestAgentRunCancelStubbed: the cancellation sends the version the page
// read under the form's key and leads back to the run, which says so;
// refused, the run is drawn as it now stands with why; a form without
// its version, no id, and the API down.
func TestAgentRunCancelStubbed(t *testing.T) {
	as, b := newAgentRunStub(t)
	action := as.queuedPage + "/cancel"
	form := formValues(formTo(b.get(as.queuedPage).page(t), action))
	r := b.do(http.MethodPost, action, form)
	status(t, "done", r, http.StatusSeeOther)
	if got, want := r.location(), as.queuedPage+"?done=cancelled"; got != want {
		t.Errorf("done: got %q, want %q", got, want)
	}
	if _, key, match := as.sent(); key == "" || match != `"1"` {
		t.Errorf("done: got key %q and If-Match %q, want a key and \"1\"", key, match)
	}
	as.answers(as.ask, answer(412, problemJSON(412, "request.version_mismatch")))
	r = b.do(http.MethodPost, action, form)
	status(t, "stale", r, http.StatusPreconditionFailed)
	holds(t, "stale", r.page(t).mainText(), "The run was not cancelled", "The run changed meanwhile", "Cancel the run")
	as.answers(as.ask, answer(409, problemJSON(409, "agents.run_not_cancellable")))
	status(t, "ended", b.do(http.MethodPost, action, form), http.StatusConflict)
	as.answers(as.ask, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", b.do(http.MethodPost, action, form), http.StatusServiceUnavailable)
	form.Del("if_match")
	status(t, "no version", b.do(http.MethodPost, action, form), http.StatusBadRequest)
	status(t, "no id", b.do(http.MethodPost, "/agent-runs/x/cancel", form), http.StatusNotFound)
}

// TestAgentRunFormStubbed: the form opens on the agents to choose from;
// an agent the address names opens its fields, filled in as the address
// says, a period as two days; an agent that is none is said above the
// choice; a person who may not ask is told so with no form.
func TestAgentRunFormStubbed(t *testing.T) {
	as, b := newAgentRunStub(t)
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"choose": {"/agent-runs/new", http.StatusOK, []string{"Bid comparison", "Request for quotation", "Risk register review", "Nothing",
			`href="/agent-runs/new?agent=savings"`}},
		"savings": {"/agent-runs/new?agent=savings&parameters.company=1000", http.StatusOK, []string{"Savings opportunities", `name="parameters.company"`,
			`value="1000"`, `name="parameters.period.from"`, `name="parameters.period.to"`, `name="parameters.max"`, "A whole number from 1 to 100."}},
		"none":    {"/agent-runs/new?agent=risk", http.StatusOK, []string{"The agent takes no parameters."}},
		"unknown": {"/agent-runs/new?agent=x", http.StatusBadRequest, []string{"That agent cannot be asked for", "Bid comparison"}},
	})
	as.perms.Store([]string{permReadRecommendations})
	r := b.get("/agent-runs/new?agent=risk")
	status(t, "barred", r, http.StatusForbidden)
	holds(t, "barred", r.page(t).mainText(), "You may not ask agents for runs")
}

// agentRunAsk sends the agent's form as drawn with the fields set.
func agentRunAsk(b *browser, agent string, fields url.Values) response {
	b.s.t.Helper()
	v := formValues(formTo(b.get("/agent-runs/new?agent="+agent).page(b.s.t), "/agent-runs/new"))
	for k, x := range fields {
		v[k] = x
	}
	return b.do(http.MethodPost, "/agent-runs/new", v)
}

// TestAgentRunAskStubbed: the run asked for is sent with the parameters
// typed, a period's two days as one, under the form's key, and the
// person goes to its page; an Operation naming no run leads to the list.
func TestAgentRunAskStubbed(t *testing.T) {
	as, b := newAgentRunStub(t)
	r := agentRunAsk(b, "savings", url.Values{"parameters.company": {" 1000 "}, "parameters.period.from": {"2026-01-01"},
		"parameters.period.to": {"2026-06-30"}})
	status(t, "asked", r, http.StatusSeeOther)
	if got, want := r.location(), as.queuedPage+"?done=asked"; got != want {
		t.Errorf("asked: got %q, want %q", got, want)
	}
	body, key, _ := as.sent()
	holds(t, "asked", body, `"agent":"savings"`, `"company":"1000"`, `"period":"2026-01-01..2026-06-30"`)
	if key == "" || strings.Contains(body, `"max"`) {
		t.Errorf("asked: got key %q and body %s, want a key and no max", key, body)
	}
	agentRunAsk(b, "access-sod", url.Values{"parameters.role": {"AP-CLERK"}, "parameters.add": {" payables.invoice.post , payments.run.release "}})
	if body, _, _ := as.sent(); !strings.Contains(body, `"add":"payables.invoice.post,payments.run.release"`) {
		t.Errorf("codes with spaces after their commas: got %s, want them sent without", body)
	}
	agentRunAsk(b, "risk", nil)
	if body, _, _ := as.sent(); strings.Contains(body, "parameters") {
		t.Errorf("no parameters: got %s, want none sent", body)
	}
	as.answers(answer(202, operationJSON(uuid.New(), "agents.run", "pending", "null", "")), as.cancel)
	if got := agentRunAsk(b, "risk", nil).location(); got != "/agent-runs" {
		t.Errorf("no run named: got %q, want the list", got)
	}
	v := formValues(formTo(b.get("/agent-runs/new?agent=risk").page(t), "/agent-runs/new"))
	v.Set("agent", "x")
	other := b.do(http.MethodPost, "/agent-runs/new", v)
	status(t, "not the form's agent", other, http.StatusBadRequest)
	holds(t, "not the form's agent", other.page(t).mainText(), "That agent cannot be asked for", "Choose one of the agents below.", "Risk")
	if strings.Contains(other.page(t).raw, "The form could not be read") {
		t.Errorf("not the form's agent: got the unreadable form's words, want the unknown agent's")
	}
	as.perms.Store([]string{permReadRecommendations})
	status(t, "barred", b.do(http.MethodPost, "/agent-runs/new", v), http.StatusForbidden)
}

// agentRunRefused is a problem with the API's detail and field errors.
func agentRunRefused(status int, code, rest string) http.HandlerFunc {
	return answer(status, fmt.Sprintf(`{"type":"about:blank","title":"Stubbed","status":%d,"code":%q%s}`, status, code, rest))
}

// TestAgentRunAskRefusedStubbed: each refusal of the request is said on
// the form with what was typed kept and a new key: the field errors at
// their fields (a period's at its first day), the permissions lacking in
// the API's words, the AI switched off with the way to its policy, the
// queued run linked when it can be found, the day's number reached with
// when to ask again; a rate limit and the API down fail the page.
func TestAgentRunAskRefusedStubbed(t *testing.T) {
	as, b := newAgentRunStub(t)
	typed := url.Values{"parameters.company": {"1000"}, "parameters.period.from": {"2026-07-01"}, "parameters.period.to": {"2026-01-01"},
		"parameters.max": {"500"}}
	as.answers(agentRunRefused(422, "agents.invalid_parameters", `,"errors":[{"field":"parameters.period","code":"invalid","message":"m"},
		{"field":"parameters.max","code":"invalid","message":"m"},{"field":"parameters.company","code":"required","message":"m"},
		{"field":"parameters.other","code":"unknown","message":"m"},{"field":"agent","code":"invalid","message":"m"}]`), as.cancel)
	r := agentRunAsk(b, "savings", typed)
	status(t, "invalid", r, http.StatusUnprocessableEntity)
	_, key, _ := as.sent()
	holds(t, "invalid", r.page(t).raw, "Enter both days, the first on or before the second.", "Enter a whole number from 1 to 100.",
		"Enter this: the agent needs it.", `value="500"`, `value="2026-07-01"`)
	if strings.Contains(r.page(t).raw, `value="`+key+`"`) {
		t.Error("invalid: got the refused key again, want a new one")
	}
	cases := map[string]struct {
		code  int
		prob  string
		rest  string
		wants []string
	}{
		"permissions": {403, "identity.permission_missing", `,"detail":"missing: sourcing.rfq.read"`, []string{"sourcing.rfq.read", "every permission"}},
		"ai off":      {403, "agents.ai_disabled", "", []string{"AI is switched off", "Open the AI policy"}},
		"in progress": {409, "agents.run_in_progress", "", []string{"already queued", "Open the queued run", `href="` + as.queuedPage + `"`}},
		"not askable": {422, "agents.agent_not_askable", "", []string{"This agent cannot be asked for."}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			as.answers(agentRunRefused(tc.code, tc.prob, tc.rest), as.cancel)
			r := agentRunAsk(b, "savings", typed)
			status(t, name, r, tc.code)
			holds(t, name, r.page(t).raw, append(tc.wants, `value="1000"`)...)
		})
	}
	as.answers(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3600")
		agentRunRefused(429, "agents.run_limit_reached", "")(w, r)
	}, as.cancel)
	r = agentRunAsk(b, "risk", nil)
	status(t, "limit", r, http.StatusTooManyRequests)
	holds(t, "limit", r.page(t).mainText(), "as many agent runs today", "You may ask again from")
	as.answers(agentRunRefused(429, "agents.run_limit_reached", ""), as.cancel)
	if p := agentRunAsk(b, "risk", nil).page(t); strings.Contains(p.mainText(), "You may ask again from") {
		t.Error("limit without Retry-After: got when to ask again, want nothing said")
	}
	as.answers(agentRunRefused(429, "request.rate_limited", ""), as.cancel)
	if r := agentRunAsk(b, "risk", nil); r.status < 500 {
		t.Errorf("rate limited: got status %d, want the page failed", r.status)
	}
	as.answers(answer(503, problemJSON(503, "platform.unavailable")), as.cancel)
	status(t, "down", agentRunAsk(b, "risk", nil), http.StatusServiceUnavailable)
}

// TestAgentRunQueuedLink: the run already queued is linked only when it
// can be found: none listed, the list down, or a person who may not read
// runs gets the refusal without the link.
func TestAgentRunQueuedLink(t *testing.T) {
	as, b := newAgentRunStub(t)
	as.answers(agentRunRefused(409, "agents.run_in_progress", ""), as.cancel)
	cases := map[string]func(){
		"none listed": func() { as.st.routes["GET /v1/agent-runs"] = answerOf(t, &gen.AgentRunPage{}) },
		"list down":   func() { as.st.routes["GET /v1/agent-runs"] = answer(503, problemJSON(503, "platform.unavailable")) },
		"no read":     func() { as.perms.Store([]string{permAgentRunRequest}) },
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			as.st.routes = as.routes(t)
			as.perms.Store(agentRunPerms)
			set()
			r := agentRunAsk(b, "risk", nil)
			status(t, name, r, http.StatusConflict)
			if p := r.page(t); !strings.Contains(p.mainText(), "already queued") || strings.Contains(p.raw, "Open the queued run") {
				t.Errorf("%s: got %s, want the refusal without the link", name, p.mainText())
			}
		})
	}
	as.st.routes = as.routes(t)
	as.perms.Store([]string{permReadRecommendations, permAgentRunRequest})
	as.answers(agentRunRefused(403, "agents.ai_disabled", ""), as.cancel)
	if p := agentRunAsk(b, "risk", nil).page(t); strings.Contains(p.raw, "Open the AI policy") {
		t.Error("AI off, no policy read: got the way to the policy, want none")
	}
}

// TestAgentRunPersonUnread: with the person unread every page and form
// fails, before the API is asked for anything else; a form sent without
// its key is not the page's.
func TestAgentRunPersonUnread(t *testing.T) {
	as, b := newAgentRunStub(t)
	cancel := formValues(formTo(b.get(as.queuedPage).page(t), as.queuedPage+"/cancel"))
	ask := formValues(formTo(b.get("/agent-runs/new?agent=risk").page(t), "/agent-runs/new"))
	as.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	for _, path := range []string{"/agent-runs", "/agent-runs/new", as.queuedPage} {
		status(t, path, b.get(path), http.StatusServiceUnavailable)
	}
	status(t, "cancel", b.do(http.MethodPost, as.queuedPage+"/cancel", cancel), http.StatusServiceUnavailable)
	status(t, "ask", b.do(http.MethodPost, "/agent-runs/new", ask), http.StatusServiceUnavailable)
	ask.Del("idempotency_key")
	status(t, "no key", b.do(http.MethodPost, "/agent-runs/new", ask), http.StatusBadRequest)
}
