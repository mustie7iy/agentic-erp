package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
)

// The fake API's agent, its tenant and runs.
const (
	runnerAgent = "01a1aa00-0000-7000-8000-000000000a10"
	otherAgent  = "01a1aa00-0000-7000-8000-000000000a11"
	runnerMe    = `{"id": "` + runnerAgent + `", "kind": "agent", "tenant_id": "01a1aa00-0000-7000-8000-000000000a02"}`
	queuedPath  = "GET /v1/agent-runs?status=queued"
	claimedPath = "GET /v1/agent-runs?status=claimed"
	runningPath = "GET /v1/agent-runs?status=running"
)

// served is what the fake API of the runner was asked: each call's key,
// If-Match and body, in order.
type served struct {
	mu    sync.Mutex
	calls []string
	// then is called after the call of its key is answered, as a signal
	// arriving meanwhile would be.
	then map[string]func()
}

func (s *served) add(call string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call)
}

// asked are the calls whose key starts with prefix.
func (s *served) asked(prefix string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, c := range s.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

// runnerAPI serves routes as fakeAPI does, a list of runs keyed by its
// status ("GET /v1/agent-runs?status=queued"), with the runner's three
// lists empty unless routes says otherwise, and records each call; it
// points the command line at itself with the agent's token.
func runnerAPI(t *testing.T, r routes) *served {
	t.Helper()
	for _, list := range []string{queuedPath, claimedPath, runningPath} {
		if _, given := r[list]; !given {
			r[list] = []reply{noItems}
		}
	}
	if _, given := r["GET /v1/me"]; !given {
		r["GET /v1/me"] = []reply{ok(runnerMe)}
	}
	s := &served{then: map[string]func(){}}
	var mu sync.Mutex
	seen := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		key := req.Method + " " + req.URL.Path
		if status := req.URL.Query().Get("status"); status != "" && req.URL.Path == "/v1/agent-runs" {
			key += "?status=" + status
		}
		body, _ := io.ReadAll(req.Body) // a test server reading its own request
		s.add(key + " " + req.Header.Get("If-Match") + " " + string(bytes.TrimSpace(body)))
		mu.Lock()
		n := seen[key]
		seen[key]++
		mu.Unlock()
		replies, found := r[key]
		if !found {
			w.WriteHeader(404)
			w.Write([]byte(`{"code": "request.not_found", "detail": "` + key + `"}`))
			return
		}
		rep := replies[min(n, len(replies)-1)]
		if rep.status == 0 {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(rep.status)
		w.Write([]byte(rep.body))
		s.mu.Lock()
		then := s.then[key]
		s.mu.Unlock()
		if then != nil {
			then()
		}
	}))
	t.Cleanup(srv.Close)
	env := map[string]string{"ERP_API_URL": srv.URL, "ERP_AGENT_TOKEN": "a"}
	getenv = func(k string) string { return env[k] }
	t.Cleanup(func() { getenv = os.Getenv })
	return s
}

// paced has the runner's waits return at once, recording the polls'
// waits, until idle polls have passed: the next one ends it, as a signal
// would. The lease's renewals wait for the run's end: TestHeartbeat
// renews.
func paced(t *testing.T, idle int) *[]time.Duration {
	t.Helper()
	var waits []time.Duration
	serveWait = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		if len(waits) > idle {
			return context.Canceled
		}
		return nil
	}
	beatWait = func(ctx context.Context, _ time.Duration) error {
		<-ctx.Done()
		return ctx.Err()
	}
	t.Cleanup(func() { serveWait, beatWait = defaultWait, defaultWait })
	return &waits
}

var defaultWait = serveWait

// aRun is a run of the fake API's list or claim.
func aRun(id, agent, status, extra string) string {
	return `{"id": "` + id + `", "version": 2, "agent": "` + agent + `", "status": "` + status + `", "claimed_by": "` + runnerAgent + `", ` +
		`"updated_at": "2026-12-17T10:00:00Z", "lease_until": "2026-12-17T10:05:00Z", "lease_passed": true` + extra + `}`
}

// TestAgentServeRunsARun: the runner fails its agent's run whose lease
// passed, leaving one of another type's agent (refused) and one still held; skips a queued run
// of an agent the command line does not run and, once refused, every run
// of an agent not its token's; claims the oldest of its own, runs its
// agent as erp agent runs it with the run's parameters, its session the
// run's, and when a signal comes meanwhile settles the run before it
// stops.
func TestAgentServeRunsARun(t *testing.T) {
	t.Chdir(t.TempDir())
	paced(t, 5)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := runnerAPI(t, sessionRoutes(routes{
		claimedPath: {ok(`{"items": [` + aRun("lost", "risk", "claimed", "") + `, ` +
			strings.Replace(aRun("theirs", "plan", "claimed", ""), runnerAgent, otherAgent, 1) + `, ` +
			strings.Replace(aRun("held", "plan", "claimed", ""), `"lease_passed": true`, `"lease_passed": false`, 1) + `]}`)},
		"POST /v1/agent-runs/lost:fail":   {ok(`{"id": "lost", "agent": "risk", "status": "failed", "reason_code": "agents.runner_lost", "reason": "Lost."}`)},
		"POST /v1/agent-runs/theirs:fail": {reply{403, `{"code": "agents.not_the_agent", "detail": "Runs of agent plan are claimed by an agent of type planning."}`}},
		queuedPath: {ok(`{"items": [{"id": "odd", "version": 1, "agent": "nope"}, {"id": "c1", "version": 1, "agent": "credit-score"},
			{"id": "r1", "version": 1, "agent": "risk"}]}`)},
		"POST /v1/agent-runs/c1:claim": {reply{403, `{"code": "agents.not_the_agent", "detail": "Runs of agent credit-score are claimed by an agent of type credit_scoring."}`}},
		"POST /v1/agent-runs/r1:claim": {ok(aRun("r1", "risk", "claimed", ""))},
		"GET /v1/risks":                {ok(`{"items": [{"id": "` + risky + `", "title": "Duplicate payments", "likelihood": 2, "impact": 4, "controls": []}]}`)},
		"GET /v1/controls":             {noItems}, "GET /v1/recommendations": {noItems},
		"POST /v1/recommendations": {reply{201, `{"id": "rec1", "object_type": "risk", "object_id": "` + risky + `", "kind": "keep",
			"content": "Nothing read shows it changed."}`}}}))
	model(t, llmtest.ToolFn("createRecommendation", func(string) any {
		cancel() // the operator stops the runner while the agent works
		return map[string]any{"body": map[string]any{"session_id": agentSession, "object_type": "risk", "object_id": risky, "kind": "keep",
			"content": "Nothing read shows it changed."}}
	}), llmtest.Final("Kept the risk."))
	var buf bytes.Buffer
	out, errOut = &buf, &buf
	t.Cleanup(func() { out, errOut = os.Stdout, os.Stderr })
	if code := run(ctx, []string{"agent", "serve"}); code != 0 {
		t.Fatalf("erp agent serve: exit %d\n%s", code, buf.String())
	}
	got := buf.String()
	for _, want := range []string{"run lost of agent risk failed: agents.runner_lost Lost.", "runs of agent credit-score are not this token's agent's",
		"run r1 of agent risk claimed", "Session " + agentSession + ": recommendations made 1", "run r1 settled by its session " + agentSession, "stopped"} {
		if !strings.Contains(got, want) {
			t.Errorf("the runner's output: got\n%s\nwant it to say %q", got, want)
		}
	}
	writes := s.asked("POST /v1/agent-runs/")
	if len(writes) != 4 {
		t.Fatalf("the runner's writes: got %q, want two lost runs failed, then two claims", writes)
	}
	if !strings.HasPrefix(writes[0], `POST /v1/agent-runs/lost:fail "2" {"reason":"Its runner was lost`) {
		t.Errorf("the lost run's failure: got %q, want it at its version, saying why", writes[0])
	}
	if !strings.HasPrefix(writes[1], "POST /v1/agent-runs/theirs:fail") {
		t.Errorf("the second write: got %q, want the other type's lost run tried, and the run still held left", writes[1])
	}
	if n := len(s.asked(queuedPath)); n != 1 {
		t.Errorf("polls after the signal: got %d lists of queued runs, want 1", n)
	}
}

// TestAgentServeRunsTheOneInvoice: a run of the invoices agent looks into
// the invoice the person named and no other, in the run's one session,
// never listing the held invoices, as erp agent invoices alone does; one
// no longer on hold starts no session, and the run fails saying so.
func TestAgentServeRunsTheOneInvoice(t *testing.T) {
	t.Chdir(t.TempDir())
	paced(t, 2)
	const invoice, released = "01a1aa00-0000-7000-8000-000000000b01", "01a1aa00-0000-7000-8000-000000000b02"
	s := runnerAPI(t, sessionRoutes(routes{
		queuedPath:                              {ok(`{"items": [{"id": "i1", "version": 1, "agent": "invoices"}]}`), ok(`{"items": [{"id": "i2", "version": 1, "agent": "invoices"}]}`), noItems},
		"POST /v1/agent-runs/i1:claim":          {ok(aRun("i1", "invoices", "claimed", `, "parameters": {"invoice": "`+invoice+`"}`))},
		"POST /v1/agent-runs/i2:claim":          {ok(aRun("i2", "invoices", "claimed", `, "parameters": {"invoice": "`+released+`"}`))},
		"POST /v1/agent-runs/i2:fail":           {ok(`{"id": "i2", "status": "failed", "reason": "Not on hold."}`)},
		"GET /v1/supplier-invoices/" + invoice:  {ok(`{"id": "` + invoice + `", "document_number": "5100", "status": "on_hold", "hold_reason": "price"}`)},
		"GET /v1/supplier-invoices/" + released: {ok(`{"id": "` + released + `", "document_number": "5101", "status": "parked"}`)},
		"GET /v1/recommendations":               {noItems},
		"POST /v1/recommendations":              {reply{201, `{"id": "rec1", "object_type": "supplier_invoice", "object_id": "` + invoice + `", "kind": "other", "content": "Look."}`}}}))
	model(t, llmtest.ToolFn("createRecommendation", func(string) any {
		return map[string]any{"body": map[string]any{"session_id": agentSession, "object_type": "supplier_invoice", "object_id": invoice, "kind": "other", "content": "Look."}}
	}), llmtest.Final("A person decides."))
	code, got := cli(t, "agent", "serve")
	if code != 0 {
		t.Fatalf("erp agent serve: exit %d\n%s", code, got)
	}
	for _, want := range []string{"Agent reviewed 1 held invoices and made 1 recommendations.", "run i1 settled by its session " + agentSession} {
		if !strings.Contains(got, want) {
			t.Errorf("the runner's output: got\n%s\nwant it to say %q", got, want)
		}
	}
	if fails := s.asked("POST /v1/agent-runs/i2:fail"); len(fails) != 1 || !strings.Contains(fails[0], "invoice 5101 is parked, not on hold") {
		t.Errorf("the invoice no longer on hold: got %q, want its run failed with why", fails)
	}
	if lists := s.asked("GET /v1/supplier-invoices "); len(lists) != 0 {
		t.Errorf("lists of the held invoices: got %q, want none", lists)
	}
}

// TestAgentServeFailsARunItCannotRun: a run whose agent started no
// session is failed with what the agent said, or with why it could not
// start; a failure the API refuses is logged and the runner waits longer
// before its next poll.
func TestAgentServeFailsARunItCannotRun(t *testing.T) {
	t.Chdir(t.TempDir())
	waits := paced(t, 2)
	s := runnerAPI(t, routes{
		queuedPath: {ok(`{"items": [{"id": "m1", "version": 1, "agent": "control-monitor", "parameters": {"process": "Treasury"}}]}`),
			ok(`{"items": [{"id": "r2", "version": 1, "agent": "risk"}]}`), noItems},
		"POST /v1/agent-runs/m1:claim": {ok(aRun("m1", "control-monitor", "claimed", `, "parameters": {"process": "Treasury"}`))},
		"GET /v1/control-matrix":       {noItems},
		"POST /v1/agent-runs/m1:fail":  {ok(`{"id": "m1", "status": "failed", "reason": "The agent started no session."}`)},
		"POST /v1/agent-runs/r2:claim": {ok(aRun("r2", "risk", "claimed", ""))},
		"POST /v1/agent-runs/r2:fail":  {reply{503, `{"code": "platform.unavailable", "detail": "Try again."}`}},
	})
	model(t)
	code, got := cli(t, "agent", "serve", "-every", "2s")
	if code != 0 {
		t.Fatalf("erp agent serve: exit %d\n%s", code, got)
	}
	if fails := s.asked("POST /v1/agent-runs/m1:fail"); len(fails) != 1 ||
		!strings.Contains(fails[0], `* {"reason":"The agent started no session: No control to monitor: the control matrix has none of the active controls of the process \"Treasury\"."}`) {
		t.Errorf("the run whose agent had nothing to do: got %q, want it failed with what the agent said", fails)
	}
	if fails := s.asked("POST /v1/agent-runs/r2:fail"); len(fails) != 1 || !strings.Contains(fails[0], `{"reason":"The agent could not start: `) {
		t.Errorf("the run whose agent could not start: got %q, want it failed with why", fails)
	}
	if !strings.Contains(got, "fail run r2 (The agent could not start: ") {
		t.Errorf("the failure refused: got\n%s\nwant it logged", got)
	}
	// After the run it failed it looks again at once; after the round whose
	// failure the API refused it waits a poll's length, longer after each
	// further failed round (TestAgentServeWaits).
	if want := []time.Duration{2 * time.Second, 2 * time.Second, 2 * time.Second}; !slices.Equal(*waits, want) {
		t.Errorf("the waits: got %v, want %v", *waits, want)
	}
}

// TestAgentServeWaits: a run refused at the claim, or taken by another
// runner meanwhile, is left; a failed poll is logged and retried after a
// growing wait; while the tenant's AI is off the runner says so once and
// once more when it is on again.
func TestAgentServeWaits(t *testing.T) {
	waits := paced(t, 6)
	runnerAPI(t, routes{
		claimedPath: {noItems, reply{500, `{"code": "platform.internal", "detail": "x"}`}, reply{500, `{"code": "platform.internal", "detail": "x"}`},
			reply{403, `{"code": "agents.ai_disabled", "detail": "Off."}`}, reply{403, `{"code": "agents.ai_disabled", "detail": "Off."}`}, noItems},
		queuedPath:                     {ok(`{"items": [{"id": "r1", "version": 1, "agent": "risk"}, {"id": "r2", "version": 1, "agent": "risk"}]}`), noItems},
		"POST /v1/agent-runs/r1:claim": {ok(`{"id": "r1", "agent": "risk", "status": "refused", "reason_code": "identity.principal_blocked", "reason": "Blocked."}`)},
		"POST /v1/agent-runs/r2:claim": {reply{412, `{"code": "request.version_mismatch"}`}},
	})
	code, got := cli(t, "agent", "serve", "-every", "1s")
	if code != 0 {
		t.Fatalf("erp agent serve: exit %d\n%s", code, got)
	}
	for want, n := range map[string]int{"run r1 of agent risk refused at the claim: identity.principal_blocked Blocked.": 1,
		"claimed runs: API 500 platform.internal": 2, "the tenant's AI is off: Off.: runs wait queued": 1, "the tenant's AI is on again": 1} {
		if got := strings.Count(got, want); got != n {
			t.Errorf("%q said: got %d times, want %d", want, got, n)
		}
	}
	if want := []time.Duration{time.Second, time.Second, 2 * time.Second, time.Second, time.Second, time.Second, time.Second}; !slices.Equal(*waits, want) {
		t.Errorf("the waits: got %v, want %v", *waits, want)
	}
}

// TestAgentServeRefusals: the runner refuses flags it does not take, a
// poll that is not positive, no token and a token that is not an agent's;
// it stops with a clear message when the API no longer accepts its token,
// and a lost run it cannot fail is a failed round; a signal before it
// polls stops it.
func TestAgentServeRefusals(t *testing.T) {
	paced(t, 0)
	runnerAPI(t, routes{})
	fails(t, "flag provided", "agent", "serve", "-x")
	fails(t, "-every must be positive", "agent", "serve", "-every", "0s")
	runnerAPI(t, routes{"GET /v1/me": {ok(`{"id": "p1", "kind": "human"}`)}})
	fails(t, "ERP_AGENT_TOKEN is a human's", "agent", "serve")
	runnerAPI(t, routes{"GET /v1/me": {reply{401, `{"code": "authn.invalid_token", "detail": "The bearer token is invalid or expired."}`}}})
	fails(t, "who the token is: the API no longer accepts ERP_AGENT_TOKEN", "agent", "serve")
	runnerAPI(t, routes{runningPath: {reply{401, `{"code": "authn.invalid_token", "detail": "The bearer token is invalid or expired."}`}}})
	fails(t, "start erp agent serve again with a new token", "agent", "serve")
	runnerAPI(t, routes{claimedPath: {ok(`{"items": [` + aRun("lost", "risk", "claimed", "") + `]}`)},
		"POST /v1/agent-runs/lost:fail": {reply{409, `{"code": "agents.run_not_claimed"}`}, reply{500, `{"code": "platform.internal"}`}}})
	if _, got := cli(t, "agent", "serve"); strings.Contains(got, "fail the lost run") {
		t.Errorf("a lost run renewed meanwhile: got\n%s\nwant it left", got)
	}
	if _, got := cli(t, "agent", "serve"); !strings.Contains(got, "fail the lost run lost: API 500") {
		t.Errorf("a lost run the API would not fail: got\n%s\nwant it logged", got)
	}
	runnerAPI(t, routes{claimedPath: {ok(`{"items": [` + strings.Replace(aRun("theirs", "risk", "claimed", ""), runnerAgent, otherAgent, 1) + `]}`)},
		"POST /v1/agent-runs/theirs:fail": {reply{403, `{"code": "agents.not_your_run", "detail": "Its lease holds."}`}}})
	if _, got := cli(t, "agent", "serve"); strings.Contains(got, "fail the lost run") {
		t.Errorf("another agent's run whose lease the server finds held: got\n%s\nwant it left", got)
	}
	runnerAPI(t, routes{"GET /v1/agent-runs/x": {noItems}})
	getenv = func(string) string { return "" }
	fails(t, "ERP_AGENT_TOKEN is not set", "agent", "serve")
	runnerAPI(t, routes{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var buf bytes.Buffer
	out, errOut = &buf, &buf
	t.Cleanup(func() { out, errOut = os.Stdout, os.Stderr })
	if code := run(ctx, []string{"agent", "serve"}); code != 0 {
		t.Errorf("a signal before the runner started: exit %d, want 0\n%s", code, buf.String())
	}
	if !strings.Contains(buf.String(), "erp agent serve: stopped") {
		t.Errorf("a signal before the runner started: got\n%s\nwant it stopped", buf.String())
	}
}

// TestHeartbeat: the runner renews the lease of the run in hand a third
// of the lease's length after each renewal, at least a second apart, logs
// a renewal the API refuses and stops once the run holds no lease or its
// work is done.
func TestHeartbeat(t *testing.T) {
	s := runnerAPI(t, routes{"POST /v1/agent-runs/r1:renew": {ok(`{}`), reply{503, `{"code": "platform.unavailable"}`}, reply{409, `{"code": "agents.run_not_claimed"}`}}})
	var waits []time.Duration
	beatWait = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}
	t.Cleanup(func() { beatWait = defaultWait })
	var buf bytes.Buffer
	errOut = &buf
	t.Cleanup(func() { errOut = os.Stderr })
	c, _ := client("ERP_AGENT_TOKEN")
	r := &runner{c: c}
	held := queuedRun{ID: "r1", UpdatedAt: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)}
	until := held.UpdatedAt.Add(5 * time.Minute)
	held.LeaseUntil = &until
	r.heartbeat(context.Background(), held)
	if want := []time.Duration{100 * time.Second, 100 * time.Second, 100 * time.Second}; !slices.Equal(waits, want) {
		t.Errorf("the renewals' waits: got %v, want %v", waits, want)
	}
	if n := len(s.asked("POST /v1/agent-runs/r1:renew *")); n != 3 {
		t.Errorf("renewals: got %d, want 3 at any version", n)
	}
	if !strings.Contains(buf.String(), "run r1: its lease was not renewed: API 503") {
		t.Errorf("the refused renewal: got %q, want it logged", buf.String())
	}
	waits = nil
	ctx, cancel := context.WithCancel(context.Background())
	beatWait = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		cancel() // the run's work ends as the renewal is sent
		return nil
	}
	r.heartbeat(ctx, queuedRun{ID: "r1"})
	if !slices.Equal(waits, []time.Duration{time.Second}) {
		t.Errorf("a run read without its lease: got %v, want one renewal after a second", waits)
	}
}

// TestRunsGivenTheirFlags: a run's parameters are its agent's flags, in
// the order of their names, a name's underscore a hyphen; the agent's
// output is kept, and the command line's output is given back.
func TestRunsGivenTheirFlags(t *testing.T) {
	var buf bytes.Buffer
	out = &buf
	t.Cleanup(func() { out = os.Stdout })
	r := &runner{}
	agents["test-flags"] = func(_ context.Context, args []string) error {
		return printf("test", "%s\n", strings.Join(args, " "))
	}
	t.Cleanup(func() { delete(agents, "test-flags") })
	said, err := r.exec(context.Background(), queuedRun{Agent: "test-flags", Parameters: map[string]string{"key_date": "2026-12-01", "company": "3000"}})
	if err != nil {
		t.Fatalf("the agent: got %v, want it run", err)
	}
	if said != "-company 3000 -key-date 2026-12-01" {
		t.Errorf("the agent's flags: got %q, want them sorted and hyphenated", said)
	}
	if buf.String() != said+"\n" {
		t.Errorf("the agent's output: got %q, want it shown as well as kept", buf.String())
	}
	if out != &buf {
		t.Error("the command line's output: got another, want it given back")
	}
	got := clip(strings.Repeat("é", 1001))
	if n := len([]rune(got)); n != 1000 {
		t.Errorf("a reason of 1,001 characters: got %d characters, want 1,000", n)
	}
	if !strings.HasSuffix(got, "…") {
		t.Error("a reason clipped: got no ellipsis, want one at its end")
	}
	for name, want := range map[string]bool{"risk": true, "invoices": true, "nope": false} {
		if got := runnable(name); got != want {
			t.Errorf("runnable(%q): got %v, want %v", name, got, want)
		}
	}
}

// TestAgentServeLogsFailedRounds: a list or a claim the API fails is
// logged and retried; a run whose agent fails after starting its session
// is settled by that session's end, and the runner says why.
func TestAgentServeLogsFailedRounds(t *testing.T) {
	t.Chdir(t.TempDir())
	paced(t, 3)
	runnerAPI(t, sessionRoutes(routes{
		queuedPath: {reply{500, `{"code": "platform.internal", "detail": "x"}`}, ok(`{"items": [{"id": "r1", "version": 1, "agent": "risk"}]}`),
			ok(`{"items": [{"id": "r3", "version": 1, "agent": "risk"}]}`), noItems},
		"POST /v1/agent-runs/r1:claim": {reply{500, `{"code": "platform.internal", "detail": "x"}`}},
		"POST /v1/agent-runs/r3:claim": {ok(aRun("r3", "risk", "claimed", ""))},
		"GET /v1/risks":                {ok(`{"items": [{"id": "` + risky + `", "title": "Duplicate payments", "likelihood": 2, "impact": 4, "controls": []}]}`)},
		"GET /v1/controls":             {noItems}, "GET /v1/recommendations": {noItems}}))
	model(t)
	code, got := cli(t, "agent", "serve")
	if code != 0 {
		t.Fatalf("erp agent serve: exit %d\n%s", code, got)
	}
	for _, want := range []string{"queued runs: API 500 platform.internal", "claim run r1: API 500 platform.internal",
		"run r3: the agent stopped with an error", "settled by its session " + agentSession + "'s end, or as lost once its lease passes"} {
		if !strings.Contains(got, want) {
			t.Errorf("the runner's output: got\n%s\nwant it to say %q", got, want)
		}
	}
}

// TestAgentServeWaitsToStart: a runner started while the tenant's AI is
// off, or while the API fails, waits and reads who its token is again,
// saying so once, rather than exiting; it then serves.
func TestAgentServeWaitsToStart(t *testing.T) {
	waits := paced(t, 3)
	s := runnerAPI(t, routes{"GET /v1/me": {reply{403, `{"code": "agents.ai_disabled", "detail": "Off."}`}, reply{403, `{"code": "agents.ai_disabled", "detail": "Off."}`},
		aborted, ok(runnerMe)}})
	code, got := cli(t, "agent", "serve", "-every", "1s")
	if code != 0 {
		t.Fatalf("erp agent serve: exit %d, want 0\n%s", code, got)
	}
	for want, n := range map[string]int{"the tenant's AI is off: Off.: runs wait queued": 1, "the tenant's AI is on again": 1, "who the token is: ": 1,
		"serving the runs of agent " + runnerAgent: 1} {
		if c := strings.Count(got, want); c != n {
			t.Errorf("%q said: got %d times, want %d\n%s", want, c, n, got)
		}
	}
	if n := len(s.asked("GET /v1/me")); n != 4 {
		t.Errorf("reads of who the token is: got %d, want 4", n)
	}
	if want := []time.Duration{time.Second, time.Second, time.Second, time.Second}; !slices.Equal(*waits, want) {
		t.Errorf("the waits: got %v, want %v", *waits, want)
	}
}

// TestAgentServeSignalBeforeClaim: a signal while a claim is answered
// (another runner took that run) stops the runner before it claims the
// next; the claim itself is not cut short by it.
func TestAgentServeSignalBeforeClaim(t *testing.T) {
	paced(t, 3)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := runnerAPI(t, routes{queuedPath: {ok(`{"items": [{"id": "r0", "version": 1, "agent": "risk"}, {"id": "r1", "version": 1, "agent": "risk"}]}`)},
		"POST /v1/agent-runs/r0:claim": {reply{409, `{"code": "agents.run_not_queued"}`}}})
	s.then["POST /v1/agent-runs/r0:claim"] = cancel
	var buf bytes.Buffer
	out, errOut = &buf, &buf
	t.Cleanup(func() { out, errOut = os.Stdout, os.Stderr })
	if code := run(ctx, []string{"agent", "serve"}); code != 0 {
		t.Fatalf("erp agent serve: exit %d, want 0\n%s", code, buf.String())
	}
	if claims := s.asked("POST /v1/agent-runs/r1:claim"); len(claims) != 0 {
		t.Errorf("claims after the signal: got %q, want none", claims)
	}
}

// TestLostReason: a lost run's reason says when its lease ended, and a run
// reported passed without its lease's end is failed without the time
// rather than stopping the runner (review:batch131).
func TestLostReason(t *testing.T) {
	until := time.Date(2026, 12, 17, 10, 5, 0, 0, time.FixedZone("EST", -5*3600))
	for name, c := range map[string]struct {
		run  queuedRun
		want string
	}{
		"its lease's end":      {queuedRun{LeaseUntil: &until, LeasePassed: true}, "Its runner was lost: the lease it held ended at 2026-12-17T15:05:00Z without being renewed."},
		"no end in the answer": {queuedRun{LeasePassed: true}, "Its runner was lost: the lease it held ended without being renewed."},
	} {
		t.Run(name, func(t *testing.T) {
			if got := lostReason(c.run); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
