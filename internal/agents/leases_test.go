package agents_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/agents"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// instant reads a date-time field of an answer.
func instant(t *testing.T, m map[string]any, field string) time.Time {
	t.Helper()
	s, _ := m[field].(string)
	at, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatalf("%s: got %q, want a date-time", field, s)
	}
	return at
}

// lapse lets the lease of the tenant's claimed or running runs pass, as a
// runner lost for longer than the lease would.
func lapse(t *testing.T, c apitest.Client) {
	t.Helper()
	pgtest.Exec(t, `UPDATE agents.run SET lease_until = now() - interval '1 second', version = version + 1 WHERE tenant_id = $1 AND lease_until IS NOT NULL`,
		c.Tenant.ID)
}

// TestAgentRunLeaseRenewed: the claim holds the run under the cell's
// lease from the claim (ADR-0086 S3); the agent that claimed it renews
// the lease while the run is claimed or running, at its version or any,
// also once it has passed if nobody failed the run; another principal may
// not; a queued or ended run holds none to renew.
func TestAgentRunLeaseRenewed(t *testing.T) {
	person, machine := claimer(t, "risk", "risk")
	path, _ := requested(t, person, `{"agent": "risk"}`)
	machine.Problem(409, "agents.run_not_claimed", "POST", path+":renew", "", `"1"`)
	run, _ := machine.Must(200, "POST", path+":claim", "", `"1"`)
	if held := instant(t, run, "lease_until").Sub(instant(t, run, "claimed_at")); held != 5*time.Minute {
		t.Errorf("the lease from the claim: got %v, want the cell's 5m", held)
	}
	if run["lease_passed"] != false {
		t.Errorf("a lease just taken passed: got %v, want false", run["lease_passed"])
	}
	service := machine
	service.As = person.Tenant.Service
	service.Problem(403, "agents.not_your_run", "POST", path+":renew", "", `"2"`)
	machine.Problem(412, "request.version_mismatch", "POST", path+":renew", "", `"1"`)
	renewed, tag := machine.Must(200, "POST", path+":renew", "", `"2"`)
	// Instants are given to the second: a renewal within the claim's second
	// gives the same one.
	if tag != `"3"` {
		t.Errorf("renewed: got ETag %s, want \"3\"", tag)
	}
	if instant(t, renewed, "lease_until").Before(instant(t, run, "lease_until")) {
		t.Errorf("renewed: got lease %v, want no earlier than %v", renewed["lease_until"], run["lease_until"])
	}
	machine.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m", "run_id": "`+run["id"].(string)+`"}`, "")
	lapse(t, person)
	running, _ := machine.Must(200, "POST", path+":renew", "", "*")
	if running["status"] != agents.Running {
		t.Errorf("a running run's passed lease renewed: got %v, want running", running["status"])
	}
	if !instant(t, running, "lease_until").After(time.Now().Add(4 * time.Minute)) {
		t.Errorf("a running run's passed lease renewed: got until %v, want held 5m more", running["lease_until"])
	}
	if n := count(t, person.Tenant, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'agents.run.renew'`); n != 2 {
		t.Errorf("renewals audited: got %d, want 2", n)
	}
	session := status(t, person, path, agents.Running)["session_id"].(string)
	machine.Must(200, "POST", "/v1/agent-sessions/"+session+":end", `{"status": "completed", "input_tokens": 0, "output_tokens": 0}`, "*")
	if ended := status(t, person, path, agents.Completed); ended["lease_until"] != nil {
		t.Errorf("an ended run's lease: got %v, want none", ended["lease_until"])
	}
	machine.Problem(409, "agents.run_not_claimed", "POST", path+":renew", "", "*")
}

// TestAgentRunLostRunner: a run whose runner's lease passed was lost with
// its runner; the agent that claimed it, started again, fails it with
// agents.runner_lost, claimed or running, and its Operation with it. A
// running run's session ends failed with it, so the lost runner can no
// longer record in it, end it or renew the run, and the agent may run
// again. A running run whose lease holds is not failed. The failure
// retried changes nothing and publishes nothing more.
func TestAgentRunLostRunner(t *testing.T) {
	person, machine := claimer(t, "risk", "risk")
	path, op := requested(t, person, `{"agent": "risk"}`)
	machine.Must(200, "POST", path+":claim", "", `"1"`)
	lapse(t, person)
	if passed := status(t, person, path, agents.Claimed)["lease_passed"]; passed != true {
		t.Errorf("a lapsed lease passed, by the database's clock: got %v, want true", passed)
	}
	lost, _ := machine.Must(200, "POST", path+":fail", `{"reason": "Its runner stopped before it renewed the lease."}`, "*")
	for field, want := range map[string]any{"status": agents.SessionFailed, "reason_code": "agents.runner_lost", "lease_until": nil} {
		if lost[field] != want {
			t.Errorf("a lost claimed run's %s: got %v, want %v", field, lost[field], want)
		}
	}
	o := status(t, person, "/v1/operations/"+op["id"].(string), "failed")
	if e, _ := o["error"].(map[string]any); e["code"] != "agents.runner_lost" {
		t.Errorf("the operation's error: got %v, want agents.runner_lost", o["error"])
	}

	path, op = requested(t, person, `{"agent": "risk"}`)
	run, _ := machine.Must(200, "POST", path+":claim", "", `"1"`)
	session, _ := machine.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m", "run_id": "`+run["id"].(string)+`"}`, "")
	sid := session["id"].(string)
	machine.Problem(409, "agents.run_not_claimed", "POST", path+":fail", `{"reason": "x"}`, "*")
	lapse(t, person)
	before := completions(t, person)
	got, _ := machine.Must(200, "POST", path+":fail", `{"reason": "Lost."}`, "*")
	for field, want := range map[string]any{"reason_code": "agents.runner_lost", "session_id": sid} {
		if got[field] != want {
			t.Errorf("a lost running run's %s: got %v, want %v", field, got[field], want)
		}
	}
	if s := status(t, person, "/v1/agent-sessions/"+sid, agents.SessionFailed); s["ended_at"] == nil {
		t.Error("the lost run's session: got no end, want it ended")
	}
	status(t, person, "/v1/operations/"+op["id"].(string), "failed")
	// The lost runner, come back, is fenced off; the failure retried changes nothing.
	machine.Problem(409, "agents.session_ended", "POST", "/v1/agent-sessions/"+sid+"/tool-calls", `{"tool": "getRisk", "input": {}}`, "")
	machine.Problem(409, "agents.session_ended", "POST", "/v1/agent-sessions/"+sid+":end", `{"status": "completed", "input_tokens": 0, "output_tokens": 0}`, "*")
	machine.Problem(409, "agents.run_not_claimed", "POST", path+":renew", "", "*")
	machine.Problem(409, "agents.run_not_claimed", "POST", path+":fail", `{"reason": "Lost."}`, "*")
	if n := completions(t, person) - before; n != 1 {
		t.Errorf("operation completions of the lost run: got %d, want 1", n)
	}
	for _, action := range []string{"agents.run.fail", "agents.session.end"} {
		if n := count(t, person.Tenant, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = $2 AND detail->>'reason_code' = 'agents.runner_lost'`,
			action); n < 1 {
			t.Errorf("%s audited as lost: got %d, want at least 1", action, n)
		}
	}
	requested(t, person, `{"agent": "risk"}`)
}

// TestAgentRunLostByAnotherAgent: once a run's lease has passed, an agent
// of its type other than the one that claimed it (that principal gone or
// replaced) fails it as lost; before then it may not, nor may an agent of
// another type or a person, so nothing but an agent ends an agent's run.
func TestAgentRunLostByAnotherAgent(t *testing.T) {
	person, machine := claimer(t, "risk", "risk")
	path, _ := requested(t, person, `{"agent": "risk"}`)
	machine.Must(200, "POST", path+":claim", "", `"1"`)
	// The claimant becomes another principal: the agent that claimed it was replaced.
	pgtest.Exec(t, `UPDATE agents.run SET claimed_by = $2, version = version + 1 WHERE tenant_id = $1 AND claimed_by IS NOT NULL`,
		person.Tenant.ID, person.Tenant.Service.ID)
	machine.Problem(403, "agents.not_your_run", "POST", path+":fail", `{"reason": "Lost."}`, "*")
	lapse(t, person)
	person.Problem(403, "agents.not_an_agent", "POST", path+":fail", `{"reason": "Lost."}`, "*")
	typed(t, machine, "credit_scoring")
	machine.Problem(403, "agents.not_the_agent", "POST", path+":fail", `{"reason": "Lost."}`, "*")
	typed(t, machine, "risk")
	// A lost run of an agent the allow-list has since dropped: its claimant alone.
	dropped := uuid.New()
	pgtest.Exec(t, `INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by, status, claimed_by, claimed_at, lease_until)
		VALUES ($1, $2, 'retired', gen_random_uuid(), $3, $3, 'claimed', $4, now(), now() - interval '1 second')`,
		person.Tenant.ID, dropped, person.As.ID, person.Tenant.Service.ID)
	machine.Problem(403, "agents.not_your_run", "POST", "/v1/agent-runs/"+dropped.String()+":fail", `{"reason": "Lost."}`, "*")
	got, _ := machine.Must(200, "POST", path+":fail", `{"reason": "Lost."}`, "*")
	if got["reason_code"] != "agents.runner_lost" {
		t.Errorf("a lost run failed by another agent of its type: got %v, want agents.runner_lost", got["reason_code"])
	}
}

// TestAgentRunLostAtOnce: two runners failing a lost run at once fail it
// once, the other finding it changed; a lost run's failure and its
// session's end by the lost runner at once both take the session's lock
// first, so neither deadlocks and one of them settles the run, once.
func TestAgentRunLostAtOnce(t *testing.T) {
	person, machine := claimer(t, "risk", "risk")
	at := func(calls ...func() int) []int {
		got := make([]int, len(calls))
		var wg sync.WaitGroup
		for i, call := range calls {
			wg.Add(1)
			go func() {
				defer wg.Done()
				got[i] = call()
			}()
		}
		wg.Wait()
		return got
	}
	running := func() (string, string, string) {
		path, _ := requested(t, person, `{"agent": "risk"}`)
		run, _ := machine.Must(200, "POST", path+":claim", "", `"1"`)
		session, _ := machine.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m", "run_id": "`+run["id"].(string)+`"}`, "")
		lapse(t, person)
		got, _ := machine.Must(200, "GET", path, "", "")
		return path, session["id"].(string), fmt.Sprintf(`"%v"`, got["version"])
	}
	path, _, tag := running()
	fail := func() int {
		code, _, _ := machine.Do("POST", path+":fail", `{"reason": "Lost."}`, tag)
		return code
	}
	before := completions(t, person)
	if got := at(fail, fail); fmt.Sprint(slices.Sorted(slices.Values(got))) != "[200 412]" && fmt.Sprint(slices.Sorted(slices.Values(got))) != "[200 409]" {
		t.Errorf("two failures: got %v, want one 200", got)
	}
	path, sid, tag := running()
	end := func() int {
		code, _, _ := machine.Do("POST", "/v1/agent-sessions/"+sid+":end", `{"status": "completed", "input_tokens": 0, "output_tokens": 0}`, "*")
		return code
	}
	got := at(fail, end)
	if !slices.Contains(got, 200) || slices.Equal(got, []int{200, 200}) {
		t.Errorf("a failure and the session's end: got %v, want exactly one 200", got)
	}
	if n := completions(t, person) - before; n != 2 {
		t.Errorf("operation completions of the two runs: got %d, want 2", n)
	}
	if n := count(t, person.Tenant, `SELECT count(*) FROM agents.run WHERE tenant_id = $1 AND status IN ('claimed', 'running')`); n != 0 {
		t.Errorf("runs left held: got %d, want 0", n)
	}
}

// beforeRunLock runs meanwhile (another request's work) once, just before
// the transaction first reads a run under its lock: the interleaving a
// concurrent request gets by luck, made certain.
type beforeRunLock struct {
	pgx.Tx
	meanwhile func()
	ran       *int
}

func (b beforeRunLock) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if *b.ran == 0 && strings.Contains(sql, "FROM agents.run WHERE id = $1 FOR UPDATE") {
		*b.ran++
		b.meanwhile()
	}
	return b.Tx.QueryRow(ctx, sql, args...)
}

// TestAgentRunChangedWhileFailed: a run that changes between the failure's
// first read and its lock is refused as a version mismatch (412), even
// at any version (*), and left as the other request left it: a claimed
// run whose session starts meanwhile, and a lost running run (its
// session's lock already held) whose slow runner renews the lease
// meanwhile.
func TestAgentRunChangedWhileFailed(t *testing.T) {
	pages, _ := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	h := &agents.Endpoints{Pages: pages, Askable: askable(t), RunsPerDay: 1000, Runs: runOperations{}, People: app.LedgerPeople{},
		AgentKind: identity.AgentKind, Requesters: identity.Actors{}, Companies: tenancy.Directory{}, RunLease: time.Minute}
	start := func(machine apitest.Client, id string) {
		machine.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m", "run_id": "`+id+`"}`, "")
	}
	renew := func(machine apitest.Client, id string) { machine.Must(200, "POST", runs+"/"+id+":renew", "", "*") }
	for _, tc := range []struct {
		name      string
		running   bool
		meanwhile func(machine apitest.Client, id string)
	}{
		{name: "claimed, its session started", meanwhile: start},
		{name: "lost while running, its lease renewed", running: true, meanwhile: renew},
	} {
		t.Run(tc.name, func(t *testing.T) {
			person, machine := claimer(t, "risk", "risk")
			path, _ := requested(t, person, `{"agent": "risk"}`)
			id := strings.TrimPrefix(path, runs+"/")
			machine.Must(200, "POST", path+":claim", "", `"1"`)
			if tc.running {
				start(machine, id)
				lapse(t, person)
			}
			ran := 0
			err := apitest.InRequest(t, person.Tenant, machine.As, func(ctx context.Context) error {
				tx, _ := reqctx.TxFrom(ctx) // InRequest always sets it
				ctx = reqctx.WithTx(ctx, beforeRunLock{Tx: tx, meanwhile: func() { tc.meanwhile(machine, id) }, ran: &ran})
				_, err := h.FailAgentRun(ctx, &gen.AgentRunFail{Reason: "Lost."}, gen.FailAgentRunParams{ID: uuid.MustParse(id), IfMatch: "*"})
				return err
			})
			if ran != 1 {
				t.Fatalf("the other request's work before the lock: ran %d times, want 1", ran)
			}
			if p := problem.From(err); p.Status != 412 || p.Code != "request.version_mismatch" {
				t.Errorf("the failure: got %d %s (%v), want 412 request.version_mismatch", p.Status, p.Code, err)
			}
			got := status(t, person, path, agents.Running)
			if got["reason_code"] != nil {
				t.Errorf("the run's reason: got %v, want none", got["reason_code"])
			}
			if got["lease_passed"] != false {
				t.Errorf("the run's lease passed: got %v, want false (held, as the other request left it)", got["lease_passed"])
			}
		})
	}
}

// TestAgentRunLeaseDatabaseFailures: every statement of renewing a lease
// and of failing a lost running run failing in turn fails the request.
func TestAgentRunLeaseDatabaseFailures(t *testing.T) {
	person, machine := claimer(t, "risk", "risk")
	pages, _ := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	h := &agents.Endpoints{Pages: pages, Askable: askable(t), RunsPerDay: 1000, Runs: runOperations{}, People: app.LedgerPeople{},
		AgentKind: identity.AgentKind, Requesters: identity.Actors{}, Companies: tenancy.Directory{}, RunLease: time.Minute}
	path, _ := requested(t, person, `{"agent": "risk"}`)
	id := uuid.MustParse(strings.TrimPrefix(path, runs+"/"))
	machine.Must(200, "POST", path+":claim", "", `"1"`)
	renew := func(ctx context.Context) error {
		_, err := h.RenewAgentRun(ctx, gen.RenewAgentRunParams{ID: id, IfMatch: "*"})
		return err
	}
	if renew(context.Background()) == nil {
		t.Error("a renewal outside a unit of work: got no error, want one")
	}
	apitest.EveryFailure(t, person.Tenant, machine.As, "renew", renew)
	machine.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m", "run_id": "`+id.String()+`"}`, "")
	lapse(t, person)
	apitest.EveryFailure(t, person.Tenant, machine.As, "fail lost", func(ctx context.Context) error {
		_, err := h.FailAgentRun(ctx, &gen.AgentRunFail{Reason: "Lost."}, gen.FailAgentRunParams{ID: id, IfMatch: "*"})
		return err
	})
}
