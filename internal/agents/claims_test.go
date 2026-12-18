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

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/agents"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// runner is what an agent's runner needs beside the reads: claiming,
// sessions and recommendations; deciding is the person's.
var runner = []string{"agents.session.record", "agents.recommendation.decide"}

// typed gives the tenant's agent the type of the agent of the allow-list
// it is to claim runs of.
func typed(t *testing.T, c apitest.Client, agentType string) {
	t.Helper()
	pgtest.Exec(t, `UPDATE identity.agent_profile SET agent_type = $2, version = version + 1 WHERE tenant_id = $1 AND principal_id = $3`,
		c.Tenant.ID, agentType, c.Tenant.Agent.ID)
}

// claimer is a person asking for the agent's runs and the tenant's agent,
// of the agent's type, its runner.
func claimer(t *testing.T, agent, agentType string) (apitest.Client, apitest.Client) {
	t.Helper()
	person, machine := asker(t, agent, runner...)
	typed(t, machine, agentType)
	return person, machine
}

// status reads a run's or an Operation's status, failing the test when it
// is not want.
func status(t *testing.T, c apitest.Client, path, want string) map[string]any {
	t.Helper()
	got, _ := c.Must(200, "GET", path, "", "")
	if got["status"] != want {
		t.Errorf("%s: got %v, want %s", path, got["status"], want)
	}
	return got
}

func completions(t *testing.T, c apitest.Client) int {
	t.Helper()
	return len(apitest.Published(t, c.Tenant, outbox.Event{Context: "platform", Name: "operation_completed"}))
}

// TestAgentRunClaimedAndCompleted: the agent's runner claims the queued
// run, its Operation running; claiming it again is refused; the
// session started for it makes it running and is named by it, naming its
// Operation; the session's end completes the run and its Operation, once,
// naming the session and the recommendations made; a lost completion
// retried changes nothing and publishes nothing more. The person who
// decides the recommendation is audited beside the person who asked.
func TestAgentRunClaimedAndCompleted(t *testing.T) {
	person, machine := claimer(t, "risk", "risk")
	path, op := requested(t, person, `{"agent": "risk"}`)
	opPath := "/v1/operations/" + op["id"].(string)
	run, tag := machine.Must(200, "POST", path+":claim", "", `"1"`)
	if run["status"] != agents.Claimed || run["claimed_by"] != machine.As.ID.String() || run["claimed_at"] == nil || tag != `"2"` {
		t.Errorf("claimed: got %v by %v at %v, ETag %s; want claimed by the agent, ETag \"2\"", run["status"], run["claimed_by"], run["claimed_at"], tag)
	}
	if run["claimed_by_name"] == nil || run["claimed_by_name"] == "" {
		t.Errorf("claimed_by_name: got %v, want the agent's name", run["claimed_by_name"])
	}
	status(t, person, opPath, "running")
	machine.Problem(412, "request.version_mismatch", "POST", path+":claim", "", `"1"`)
	machine.Problem(409, "agents.run_not_queued", "POST", path+":claim", "", `"2"`)
	person.Problem(409, "agents.run_not_cancellable", "POST", path+":cancel", "", `"2"`)
	person.Problem(409, "agents.run_in_progress", "POST", runs, `{"agent": "risk"}`, "")

	session, _ := machine.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "Review the register", "model": "erp-default", "run_id": "`+run["id"].(string)+`"}`, "")
	if session["operation_id"] != op["id"] {
		t.Errorf("the session's operation: got %v, want the run's %v", session["operation_id"], op["id"])
	}
	sid := session["id"].(string)
	if got := status(t, person, path, agents.Running); got["session_id"] != sid {
		t.Errorf("the run's session: got %v, want %s", got["session_id"], sid)
	}
	machine.Problem(422, "request.reference_not_found", "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m", "run_id": "`+run["id"].(string)+`"}`, "")
	rec, _ := machine.Must(201, "POST", "/v1/recommendations", `{"session_id": "`+sid+`", "object_type": "tenant", "object_id": "`+person.Tenant.ID.String()+
		`", "kind": "new_risk", "content": "New risk"}`, "")

	machine.Must(200, "POST", "/v1/agent-sessions/"+sid+":end", `{"status": "completed", "input_tokens": 0, "output_tokens": 0}`, `"1"`)
	ended := status(t, person, path, agents.Completed)
	if ended["ended_at"] == nil || ended["reason_code"] != nil {
		t.Errorf("completed: got ended %v, reason %v; want ended, no reason", ended["ended_at"], ended["reason_code"])
	}
	o := status(t, person, opPath, "succeeded")
	if got := fmt.Sprint(o["result"]); got != fmt.Sprintf("map[recommendations:1 session_id:%s]", sid) {
		t.Errorf("the operation's result: got %s, want the session and one recommendation", got)
	}
	// The session ends once: its end retried is refused, and the run, its
	// Operation and their events stay as they are.
	machine.Problem(409, "agents.session_ended", "POST", "/v1/agent-sessions/"+sid+":end", `{"status": "completed", "input_tokens": 0, "output_tokens": 0}`, `"2"`)
	if again := status(t, person, path, agents.Completed); again["version"] != ended["version"] {
		t.Errorf("the run's version after the end retried: got %v, want %v", again["version"], ended["version"])
	}
	if n := completions(t, person); n != 1 {
		t.Errorf("operation completions: got %d, want 1", n)
	}
	person.Must(200, "POST", "/v1/recommendations/"+rec["id"].(string)+":decide", `{"outcome": "accepted"}`, `"1"`)
	if n := count(t, person.Tenant, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'agents.recommendation.decide'
		AND detail->>'requested_by' = $2 AND detail->>'run_id' = $3 AND actor_id::text = $2`, person.As.ID.String(), run["id"]); n != 1 {
		t.Errorf("the decision's audit naming who asked for the run: got %d, want 1", n)
	}
	for _, action := range []string{"agents.run.claim", "agents.run.start", "agents.run.end"} {
		if n := count(t, person.Tenant, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = $2`, action); n != 1 {
			t.Errorf("%s audit entries: got %d, want 1", action, n)
		}
	}
	requested(t, person, `{"agent": "risk"}`)
}

// TestAgentRunSessionEndsBadly: a session that ends failed or refused
// ends its run so, with why, and fails its Operation with the problem.
func TestAgentRunSessionEndsBadly(t *testing.T) {
	for _, end := range []string{agents.SessionFailed, agents.Refused} {
		t.Run(end, func(t *testing.T) {
			person, machine := claimer(t, "risk", "risk")
			path, op := requested(t, person, `{"agent": "risk"}`)
			run, _ := machine.Must(200, "POST", path+":claim", "", `"1"`)
			session, _ := machine.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m", "run_id": "`+run["id"].(string)+`"}`, "")
			machine.Must(200, "POST", "/v1/agent-sessions/"+session["id"].(string)+":end", `{"status": "`+end+`", "input_tokens": 0, "output_tokens": 0}`, `"1"`)
			got := status(t, person, path, end)
			if got["reason_code"] != "agents.session_"+end || got["reason"] == nil || got["session_id"] != session["id"] {
				t.Errorf("ended %s: got %v (%v) on session %v, want agents.session_%s", end, got["reason_code"], got["reason"], got["session_id"], end)
			}
			o := status(t, person, "/v1/operations/"+op["id"].(string), "failed")
			if e, _ := o["error"].(map[string]any); e["code"] != "agents.session_"+end {
				t.Errorf("the operation's error: got %v, want agents.session_%s", o["error"], end)
			}
		})
	}
}

// TestAgentRunClaimants: only an agent of the agent's type claims its
// runs: a person, a service, an untyped agent and an agent of another type
// are refused, a run of an agent off the allow-list is not claimed, and an
// unknown run is not found; the run stays queued.
func TestAgentRunClaimants(t *testing.T) {
	person, machine := asker(t, "risk", runner...)
	path, _ := requested(t, person, `{"agent": "risk"}`)
	service := machine
	service.As = person.Tenant.Service
	for name, c := range map[string]apitest.Client{"a person": person, "a service": service} {
		t.Run(name, func(t *testing.T) {
			c.In(t).Problem(403, "agents.not_an_agent", "POST", path+":claim", "", `"1"`)
		})
	}
	p := machine.Problem(403, "agents.not_the_agent", "POST", path+":claim", "", `"1"`)
	if detail, _ := p["detail"].(string); !strings.Contains(detail, "untyped") {
		t.Errorf("an untyped agent: got %q, want its kind named", detail)
	}
	typed(t, machine, "credit_scoring")
	machine.Problem(403, "agents.not_the_agent", "POST", path+":claim", "", `"1"`)
	// A run of an agent the allow-list has since dropped.
	dropped := uuid.New()
	pgtest.Exec(t, `INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'retired', gen_random_uuid(), $3, $3)`,
		person.Tenant.ID, dropped, person.As.ID)
	machine.Problem(422, "agents.agent_not_askable", "POST", runs+"/"+dropped.String()+":claim", "", `"1"`)
	machine.Problem(404, "request.not_found", "POST", runs+"/"+uuid.NewString()+":claim", "", `"1"`)
	status(t, person, path, agents.Queued)
	typed(t, machine, "risk")
	machine.Must(200, "POST", path+":claim", "", `"1"`)
}

// TestAgentRunWaitsWhileAIOff: while the tenant's AI is off the unit of
// work refuses the runner's claim, as every request of an agent (ADR-0036),
// so the run waits queued, as running work waits while the tenant is
// suspended (product owner, 2026-11-09), until the AI is on again or the
// person who asked cancels it.
func TestAgentRunWaitsWhileAIOff(t *testing.T) {
	person, machine := claimer(t, "risk", "risk")
	path, _ := requested(t, person, `{"agent": "risk"}`)
	pgtest.Exec(t, `INSERT INTO agents.ai_policy (tenant_id, enabled) VALUES ($1, false)`, person.Tenant.ID)
	machine.Problem(403, "agents.ai_disabled", "POST", path+":claim", "", `"1"`)
	status(t, person, path, agents.Queued)
	pgtest.Exec(t, `UPDATE agents.ai_policy SET enabled = true, version = version + 1 WHERE tenant_id = $1`, person.Tenant.ID)
	machine.Must(200, "POST", path+":claim", "", `"1"`)
}

// TestAgentRunRefusedAtClaim: the claim checks again, for the person who
// asked, what asking checked; one no longer met ends the run refused with
// why, its Operation failed with the problem, and the agent may be asked
// for again.
func TestAgentRunRefusedAtClaim(t *testing.T) {
	cases := []struct {
		name, agent, agentType, code string
		params                       string
		change                       func(person apitest.Client)
	}{
		{"the requester blocked", "risk", "risk", "identity.principal_blocked", "", func(person apitest.Client) {
			pgtest.Exec(person.T, `UPDATE identity.principal SET status = 'blocked', version = version + 1 WHERE tenant_id = $1 AND id = $2`, person.Tenant.ID, person.As.ID)
		}},
		{"asking no longer allowed", "risk", "risk", "identity.permission_missing", "", func(person apitest.Client) {
			person.Tenant.Revoke(person.T, "agents.run.request", person.As)
		}},
		{"a read barred by a rule", "risk", "risk", "identity.permission_missing", "", func(person apitest.Client) {
			pgtest.Exec(person.T, `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
				VALUES ($1, gen_random_uuid(), $2, 'platform.operation.cancel', 'test', current_date - 1, $3)`,
				person.Tenant.ID, askable(person.T)["risk"].Requires()[0], person.As.ID)
		}},
		{"the company's access ended", "credit-score", "credit_scoring", "agents.invalid_parameters", `"company": "4000", "customer": "` + uuid.NewString() + `"`,
			func(person apitest.Client) {
				pgtest.Exec(person.T, `UPDATE identity.principal SET all_companies = false, version = version + 1 WHERE tenant_id = $1 AND id = $2`,
					person.Tenant.ID, person.As.ID)
				pgtest.Exec(person.T, `INSERT INTO identity.company_access (tenant_id, id, principal_id, legal_entity_id, valid_from, created_by)
					VALUES ($1, gen_random_uuid(), $2, $3, current_date - 1, $2)`, person.Tenant.ID, person.As.ID, company(person.T, person.Tenant, "5000"))
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			person, machine := claimer(t, c.agent, c.agentType)
			company(t, person.Tenant, "4000")
			path, op := requested(t, person.In(t), `{"agent": "`+c.agent+`", "parameters": {`+c.params+`}}`)
			c.change(person.In(t))
			got, _ := machine.In(t).Must(200, "POST", path+":claim", "", `"1"`)
			if got["status"] != agents.Refused || got["reason_code"] != c.code || got["claimed_by"] != machine.As.ID.String() || got["ended_at"] == nil {
				t.Errorf("refused: got %v (%v) by %v; want refused with %s by the agent", got["status"], got["reason_code"], got["claimed_by"], c.code)
			}
			if reason, _ := got["reason"].(string); reason == "" {
				t.Error("the reason: got none, want why")
			}
			o, _ := machine.In(t).Must(200, "GET", "/v1/operations/"+op["id"].(string), "", "")
			if e, _ := o["error"].(map[string]any); o["status"] != "failed" || e["code"] != c.code {
				t.Errorf("the operation: got %v %v, want failed with %s", o["status"], o["error"], c.code)
			}
			if n := count(t, person.Tenant, `SELECT count(*) FROM agents.run WHERE tenant_id = $1 AND id = $2 AND status = 'refused'`,
				strings.TrimPrefix(path, runs+"/")); n != 1 {
				t.Errorf("the refused run: got %d, want 1", n)
			}
			machine.In(t).Problem(409, "agents.run_not_queued", "POST", path+":claim", "", `"2"`)
		})
	}
}

// TestAgentRunCompanyAsked: a company is the code of a legal entity the
// person asking may act in; an unknown code and one they may not act in
// are refused alike, naming the parameter, and queue nothing.
func TestAgentRunCompanyAsked(t *testing.T) {
	person, _ := asker(t, "credit-score")
	pgtest.Exec(t, `UPDATE identity.principal SET all_companies = false, version = version + 1 WHERE tenant_id = $1 AND id = $2`, person.Tenant.ID, person.As.ID)
	company(t, person.Tenant, "4000")
	for _, code := range []string{"4000", "9999"} {
		p := person.Problem(422, "agents.invalid_parameters", "POST", runs, `{"agent": "credit-score", "parameters": {"company": "`+code+
			`", "customer": "`+uuid.NewString()+`"}}`, "")
		if got := fieldsOf(p); got != "parameters.company:unknown" {
			t.Errorf("company %s: got %s, want parameters.company:unknown", code, got)
		}
	}
	if n := count(t, person.Tenant, `SELECT count(*) FROM agents.run WHERE tenant_id = $1`); n != 0 {
		t.Errorf("runs queued: got %d, want 0", n)
	}
}

// TestAgentRunFailedByItsRunner: the agent that claimed a run and could
// not start it fails it with why, at its version, with its Operation;
// another principal may not, a reason of white space is refused, and a
// failed or running run is not failed again: the failure retried changes
// nothing and publishes nothing more.
func TestAgentRunFailedByItsRunner(t *testing.T) {
	person, machine := claimer(t, "risk", "risk")
	path, op := requested(t, person, `{"agent": "risk"}`)
	machine.Problem(409, "agents.run_not_claimed", "POST", path+":fail", `{"reason": "x"}`, `"1"`)
	machine.Must(200, "POST", path+":claim", "", `"1"`)
	service := machine
	service.As = person.Tenant.Service
	service.Problem(403, "agents.not_your_run", "POST", path+":fail", `{"reason": "x"}`, `"2"`)
	machine.Problem(412, "request.version_mismatch", "POST", path+":fail", `{"reason": "x"}`, `"1"`)
	machine.Problem(422, "request.validation_failed", "POST", path+":fail", `{"reason": "  "}`, `"2"`)
	failed, tag := machine.Must(200, "POST", path+":fail", `{"reason": "The model gateway did not answer."}`, `"2"`)
	if failed["status"] != agents.SessionFailed || failed["reason_code"] != "agents.runner_failed" || failed["reason"] != "The model gateway did not answer." ||
		tag != `"3"` {
		t.Errorf("failed: got %v %v %v, ETag %s; want failed by its runner, ETag \"3\"", failed["status"], failed["reason_code"], failed["reason"], tag)
	}
	o := status(t, person, "/v1/operations/"+op["id"].(string), "failed")
	if e, _ := o["error"].(map[string]any); e["code"] != "agents.runner_failed" || e["detail"] != "The model gateway did not answer." {
		t.Errorf("the operation's error: got %v, want agents.runner_failed with the reason", o["error"])
	}
	machine.Problem(409, "agents.run_not_claimed", "POST", path+":fail", `{"reason": "again"}`, `"3"`)
	if n := completions(t, person); n != 1 {
		t.Errorf("operation completions: got %d, want 1", n)
	}
	// A running run is settled by its session's end, not failed.
	path, _ = requested(t, person, `{"agent": "risk"}`)
	run, _ := machine.Must(200, "POST", path+":claim", "", `"1"`)
	machine.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m", "run_id": "`+run["id"].(string)+`"}`, "")
	machine.Problem(409, "agents.run_not_claimed", "POST", path+":fail", `{"reason": "x"}`, `"3"`)
	// A session is started only for a run the agent claimed and has not
	// started: a queued run, an unknown one.
	queued := uuid.New()
	pgtest.Exec(t, `INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'plan', gen_random_uuid(), $3, $3)`,
		person.Tenant.ID, queued, person.As.ID)
	for _, id := range []string{queued.String(), uuid.NewString()} {
		machine.Problem(422, "request.reference_not_found", "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m", "run_id": "`+id+`"}`, "")
	}
}

// TestAgentRunClaimedAtOnce: two runners claiming at once claim the run
// once, the other finding it at another version; a claim and the requester's
// cancellation at once take the run's lock in turn, so one of them wins.
func TestAgentRunClaimedAtOnce(t *testing.T) {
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
	var path string
	claim := func() int {
		code, _, _ := machine.Do("POST", path+":claim", "", `"1"`)
		return code
	}
	path, _ = requested(t, person, `{"agent": "risk"}`)
	if got := at(claim, claim); fmt.Sprint(slices.Sorted(slices.Values(got))) != "[200 412]" {
		t.Errorf("two claims: got %v, want one 200 and one 412", got)
	}
	if n := count(t, person.Tenant, `SELECT count(*) FROM agents.run WHERE tenant_id = $1 AND status = 'claimed'`); n != 1 {
		t.Errorf("claimed runs: got %d, want 1", n)
	}
	pgtest.Exec(t, `UPDATE agents.run SET status = 'failed', ended_at = now(), reason_code = 'agents.x', reason = 'r', lease_until = NULL, version = version + 1
		WHERE tenant_id = $1 AND status = 'claimed'`, person.Tenant.ID)
	path, _ = requested(t, person, `{"agent": "risk"}`)
	got := at(claim, func() int {
		code, _, _ := person.Do("POST", path+":cancel", "", `"1"`)
		return code
	})
	// Whichever takes the run's lock first wins; the other finds it at
	// another version.
	if s := fmt.Sprint(got); s != "[200 412]" && s != "[412 200]" {
		t.Errorf("a claim and a cancellation: got %v, want one of them to win", got)
	}
}

// TestAgentRunClaimDatabaseFailures: every statement of claiming,
// failing, starting a run's session, ending it and deciding its
// recommendation failing in turn fails the request.
func TestAgentRunClaimDatabaseFailures(t *testing.T) {
	person, machine := claimer(t, "credit-score", "credit_scoring")
	pages, _ := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	h := &agents.Endpoints{Pages: pages, Askable: askable(t), RunsPerDay: 1000, Runs: runOperations{}, People: app.LedgerPeople{},
		AgentKind: identity.AgentKind, Requesters: identity.Actors{}, Companies: tenancy.Directory{}, RunLease: time.Minute}
	body := `{"agent": "credit-score", "parameters": {"company": "3000", "customer": "` + uuid.NewString() + `"}}`
	path, _ := requested(t, person, body)
	id := uuid.MustParse(strings.TrimPrefix(path, runs+"/"))
	claim := func(ctx context.Context) error {
		_, err := h.ClaimAgentRun(ctx, gen.ClaimAgentRunParams{ID: id, IfMatch: "*"})
		return err
	}
	if claim(context.Background()) == nil {
		t.Error("a claim outside a unit of work: got no error, want one")
	}
	apitest.EveryFailure(t, person.Tenant, machine.As, "claim", claim)
	// Refused at the claim: the company no longer the requester's.
	pgtest.Exec(t, `UPDATE identity.principal SET all_companies = false, version = version + 1 WHERE tenant_id = $1 AND id = $2`, person.Tenant.ID, person.As.ID)
	apitest.EveryFailure(t, person.Tenant, machine.As, "refuse", claim)
	person.Tenant.AllCompanies(t, person.As)
	machine.Must(200, "POST", path+":claim", "", `"1"`)
	fail := func(ctx context.Context) error {
		_, err := h.FailAgentRun(ctx, &gen.AgentRunFail{Reason: "x"}, gen.FailAgentRunParams{ID: id, IfMatch: "*"})
		return err
	}
	if fail(context.Background()) == nil {
		t.Error("a failure outside a unit of work: got no error, want one")
	}
	apitest.EveryFailure(t, person.Tenant, machine.As, "fail", fail)
	apitest.EveryFailure(t, person.Tenant, machine.As, "start", func(ctx context.Context) error {
		_, err := h.StartAgentSession(ctx, &gen.AgentSessionStart{Purpose: "p", Model: "m", RunID: gen.NewOptUUID(id)}, gen.StartAgentSessionParams{})
		return err
	})
	session, _ := machine.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m", "run_id": "`+id.String()+`"}`, "")
	sid := uuid.MustParse(session["id"].(string))
	rec, _ := machine.Must(201, "POST", "/v1/recommendations", `{"session_id": "`+sid.String()+`", "object_type": "tenant", "object_id": "`+
		person.Tenant.ID.String()+`", "kind": "k", "content": "c"}`, "")
	for _, end := range []string{agents.Completed, agents.SessionFailed} {
		apitest.EveryFailure(t, person.Tenant, machine.As, "end "+end, func(ctx context.Context) error {
			_, err := h.EndAgentSession(ctx, &gen.AgentSessionEnd{Status: end}, gen.EndAgentSessionParams{ID: sid, IfMatch: "*"})
			return err
		})
	}
	apitest.EveryFailure(t, person.Tenant, person.As, "decide", func(ctx context.Context) error {
		_, err := h.DecideRecommendation(ctx, &gen.RecommendationDecide{Outcome: "accepted"},
			gen.DecideRecommendationParams{ID: uuid.MustParse(rec["id"].(string)), IfMatch: "*"})
		return err
	})
}
