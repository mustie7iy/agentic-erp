package agents_test

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/agents"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/operations"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

const runs = "/v1/agent-runs"

// askable is the allow-list as the server has it.
func askable(tb testing.TB) agents.Catalog {
	tb.Helper()
	c, err := app.Askable()
	if err != nil {
		tb.Fatal(err)
	}
	return c
}

// base are the permissions of every asker beside the agent's reads.
var base = []string{"agents.run.request", "agents.session.read", "platform.operation.read", "platform.operation.cancel"}

// asker is a person who may ask for the agent's runs (agents.run.request
// and every permission its reads need), read runs and their operations,
// and cancel operations, with extra permissions, and act in every company,
// company 3000 among them; the tenant's agent.
func asker(t *testing.T, agent string, extra ...string) (apitest.Client, apitest.Client) {
	t.Helper()
	perms := slices.Concat(base, askable(t)[agent].Requires(), extra)
	slices.Sort(perms)
	ten := pgtest.NewTenant(t, slices.Compact(perms)...)
	company(t, ten, "3000")
	ten.AllCompanies(t, ten.Human)
	person := apitest.Client{T: t, API: apitest.New(t), Tenant: ten, As: ten.Human}
	machine := person
	machine.As = ten.Agent
	return person, machine
}

// company adds a legal entity with the code to the tenant.
func company(tb testing.TB, ten pgtest.Tenant, code string) uuid.UUID {
	tb.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(tb, `INSERT INTO tenancy.legal_entity (tenant_id, id, code, name, country_code, local_currency, fiscal_calendar_id, status, created_by, updated_by)
		VALUES ($1, $2, $3, 'Company ' || $3, 'DE', 'EUR', gen_random_uuid(), 'active', $4, $4)`, ten.ID, id, code, ten.Human.ID)
	return id
}

// colleague is another person of the tenant holding the same role.
func colleague(t *testing.T, c apitest.Client) apitest.Client {
	t.Helper()
	a := pgtest.Actor{ID: uuid.Must(uuid.NewV7()), Kind: "human"}
	a.Subject = "human|" + a.ID.String()
	pgtest.Exec(t, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, status, created_by, updated_by)
		VALUES ($1, $2, 'human', $3, $4, 'Colleague', 'active', $2, $2)`, c.Tenant.ID, a.ID, pgtest.Issuer(t), a.Subject)
	pgtest.Exec(t, `INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by)
		SELECT $1, gen_random_uuid(), $2, id, current_date - 1, $2 FROM identity.role WHERE tenant_id = $1 AND code = 'all'`, c.Tenant.ID, a.ID)
	other := c
	other.As = a
	return other
}

// requested asks for a run and returns the run's path and its Operation.
func requested(t *testing.T, c apitest.Client, body string) (string, map[string]any) {
	t.Helper()
	op, _ := c.Must(202, "POST", runs, body, "")
	if op["kind"] != agents.RunKind || op["status"] != "queued" {
		t.Errorf("operation: got %v %v, want %s queued", op["kind"], op["status"], agents.RunKind)
	}
	path, _ := op["resource"].(string)
	if !strings.HasPrefix(path, runs+"/") {
		t.Fatalf("operation resource: got %v, want a run", op["resource"])
	}
	return path, op
}

// TestAgentRuns: a person asks for a run of an agent, which is queued
// with its Operation and read back, listed and filtered; a second run of
// the agent is refused while it is queued; only the person who asked
// cancels it, at its version, with its Operation, which cancelOperation
// cannot cancel alone; then the agent may be asked for again. Each
// request and cancellation is audited, naming the parameters alone.
func TestAgentRuns(t *testing.T) {
	person, _ := asker(t, "credit-score")
	customer := uuid.NewString()
	path, op := requested(t, person, `{"agent": "credit-score", "parameters": {"company": "3000", "customer": "`+customer+`"}}`)
	run, tag := person.Must(200, "GET", path, "", "")
	if tag != `"1"` {
		t.Errorf("ETag: got %s, want \"1\"", tag)
	}
	for field, want := range map[string]any{"agent": "credit-score", "status": "queued", "operation_id": op["id"], "requested_by": person.As.ID.String(),
		"requested_by_name": "human",
		"parameters":        map[string]any{"company": "3000", "customer": customer}} {
		if fmt.Sprint(run[field]) != fmt.Sprint(want) {
			t.Errorf("%s: got %v, want %v", field, run[field], want)
		}
	}
	if run["cancelled_at"] != nil || run["cancelled_by"] != nil || run["cancelled_by_name"] != nil {
		t.Errorf("cancellation of a queued run: got %v by %v, want none", run["cancelled_at"], run["cancelled_by"])
	}
	for query, want := range map[string]int{"": 1, "?agent=credit-score": 1, "?agent=risk": 0, "?status=queued": 1, "?status=cancelled": 0,
		"?requested_by=" + person.As.ID.String(): 1, "?requested_by=" + uuid.NewString(): 0} {
		page, _ := person.Must(200, "GET", runs+query, "", "")
		if items := apitest.List(t, page, "items"); len(items) != want {
			t.Errorf("list %q: got %d runs, want %d", query, len(items), want)
		}
	}
	p := person.Problem(409, "agents.run_in_progress", "POST", runs, `{"agent": "credit-score", "parameters": {"company": "3000", "customer": "`+customer+`"}}`, "")
	if detail, _ := p["detail"].(string); !strings.Contains(detail, path) {
		t.Errorf("detail: got %q, want it to name %s", detail, path)
	}
	person.Problem(409, "platform.operation_not_cancellable", "POST", "/v1/operations/"+op["id"].(string)+":cancel", "", `"1"`)
	colleague(t, person).Problem(403, "agents.not_your_run", "POST", path+":cancel", "", `"1"`)
	person.Problem(412, "request.version_mismatch", "POST", path+":cancel", "", `"2"`)

	cancelled, tag := person.Must(200, "POST", path+":cancel", "", `"1"`)
	if cancelled["cancelled_by_name"] != "human" {
		t.Errorf("cancelled_by_name: got %v, want the person's name", cancelled["cancelled_by_name"])
	}
	if cancelled["status"] != agents.Cancelled || cancelled["cancelled_by"] != person.As.ID.String() || cancelled["cancelled_at"] == nil || tag != `"2"` {
		t.Errorf("cancelled: got %v by %v at %v, ETag %s; want cancelled by %s, ETag \"2\"", cancelled["status"], cancelled["cancelled_by"],
			cancelled["cancelled_at"], tag, person.As.ID)
	}
	if o, _ := person.Must(200, "GET", "/v1/operations/"+op["id"].(string), "", ""); o["status"] != "cancelled" {
		t.Errorf("operation: got %v, want cancelled with its run", o["status"])
	}
	if ev := apitest.Published(t, person.Tenant, outbox.Event{Context: "platform", Name: "operation_completed"}); len(ev) != 1 {
		t.Errorf("operation completions: got %d, want 1", len(ev))
	}
	person.Problem(409, "agents.run_not_cancellable", "POST", path+":cancel", "", `"2"`)
	requested(t, person, `{"agent": "credit-score", "parameters": {"company": "3000", "customer": "`+customer+`"}}`)

	if n := count(t, person.Tenant, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'agents.run.request'
		AND detail->'parameters' = '["company", "customer"]' AND detail->>'agent' = 'credit-score'`); n != 2 {
		t.Errorf("request audit entries naming the parameters alone: got %d, want 2", n)
	}
	if n := count(t, person.Tenant, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'agents.run.cancel'`); n != 1 {
		t.Errorf("cancel audit entries: got %d, want 1", n)
	}
	twoPages(t, person, runs)
}

// TestAgentRunRefusals: no agent or service asks for a run or cancels one;
// an agent off the allow-list, parameters the agent does not take, a
// person lacking (or barred by a segregation-of-duties rule from) a
// permission the agent's reads need, and a tenant whose AI is off are
// refused, naming what is wrong, and queue nothing.
func TestAgentRunRefusals(t *testing.T) {
	person, machine := asker(t, "credit-score")
	machine.Problem(403, "identity.agent_not_allowed", "POST", runs, `{"agent": "risk"}`, "")
	service := person
	service.As = person.Tenant.Service
	service.Problem(403, "identity.agent_not_allowed", "POST", runs, `{"agent": "risk"}`, "")

	p := person.Problem(422, "agents.agent_not_askable", "POST", runs, `{"agent": "regulatory-draft"}`, "")
	if detail, _ := p["detail"].(string); !strings.Contains(detail, "credit-score") || strings.Contains(detail, "regulatory-draft,") {
		t.Errorf("detail: got %q, want the agents that may be asked for", detail)
	}
	p = person.Problem(422, "agents.invalid_parameters", "POST", runs, `{"agent": "credit-score", "parameters": {"company": "30 00", "other": "x"}}`, "")
	if got := fieldsOf(p); got != "parameters.company:invalid parameters.other:unknown parameters.customer:required" {
		t.Errorf("field errors: got %s", got)
	}
	// The risk agent reads what the credit agent's asker may not.
	p = person.Problem(403, "identity.permission_missing", "POST", runs, `{"agent": "risk"}`, "")
	held := slices.Concat(base, askable(t)["credit-score"].Requires())
	missing := slices.DeleteFunc(askable(t)["risk"].Requires(), func(perm string) bool { return slices.Contains(held, perm) })
	if detail, _ := p["detail"].(string); len(missing) == 0 || !strings.Contains(detail, strings.Join(missing, ", ")) {
		t.Errorf("detail: got %q, want every permission missing (%v)", detail, missing)
	}
	// A permission the person holds but a rule in force bars is missing too.
	barred := askable(t)["credit-score"].Requires()[0]
	pgtest.Exec(t, `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'platform.operation.cancel', 'test', current_date - 1, $3)`, person.Tenant.ID, barred, person.As.ID)
	p = person.Problem(403, "identity.permission_missing", "POST", runs, `{"agent": "credit-score", "parameters": {"company": "3000", "customer": "`+uuid.NewString()+`"}}`, "")
	if detail, _ := p["detail"].(string); !strings.Contains(detail, barred) {
		t.Errorf("detail: got %q, want the barred %s", detail, barred)
	}
	for name, set := range map[string]string{
		"switched off by the tenant": "enabled = false",
		"suspended by the operators": "suspended = true, suspended_reason = 'billing dispute'",
	} {
		t.Run(name, func(t *testing.T) {
			person, _ := asker(t, "risk")
			pgtest.Exec(t, `INSERT INTO agents.ai_policy (tenant_id) VALUES ($1)`, person.Tenant.ID)
			pgtest.Exec(t, `UPDATE agents.ai_policy SET `+set+`, version = version + 1 WHERE tenant_id = $1`, person.Tenant.ID)
			person.In(t).Problem(403, "agents.ai_disabled", "POST", runs, `{"agent": "risk"}`, "")
		})
	}
	if n := count(t, person.Tenant, `SELECT count(*) FROM agents.run WHERE tenant_id = $1`); n != 0 {
		t.Errorf("runs queued by refused requests: got %d, want 0", n)
	}
}

// fieldsOf is a problem's field errors as field:code, in their order.
func fieldsOf(p map[string]any) string {
	errs, _ := p["errors"].([]any)
	var out []string
	for _, e := range errs {
		m, _ := e.(map[string]any)
		out = append(out, fmt.Sprintf("%v:%v", m["field"], m["code"]))
	}
	return strings.Join(out, " ")
}

// TestAgentRunCancelWhileAIOff: a person cancels a run while the tenant's
// AI is off, which only stops what was asked for.
func TestAgentRunCancelWhileAIOff(t *testing.T) {
	person, _ := asker(t, "risk")
	path, _ := requested(t, person, `{"agent": "risk"}`)
	pgtest.Exec(t, `INSERT INTO agents.ai_policy (tenant_id, enabled) VALUES ($1, false)`, person.Tenant.ID)
	person.Must(200, "POST", path+":cancel", "", `"1"`)
}

// TestAgentRunsPerDay: a person asks for at most the cell's daily number
// of runs on a UTC day, cancelled ones included; runs of the day before
// and other people's do not count.
func TestAgentRunsPerDay(t *testing.T) {
	person, _ := asker(t, "risk")
	insert := `INSERT INTO agents.run (tenant_id, id, agent, status, operation_id, requested_by, requested_at, cancelled_by, cancelled_at, updated_by)
		SELECT $1, gen_random_uuid(), 'risk', 'cancelled', gen_random_uuid(), $2, $3::timestamptz, $2, $3::timestamptz, $2 FROM generate_series(1, $4)`
	pgtest.Exec(t, insert, person.Tenant.ID, person.As.ID, "yesterday", 5)
	pgtest.Exec(t, insert, person.Tenant.ID, uuid.New(), "now", 5)
	pgtest.Exec(t, insert, person.Tenant.ID, person.As.ID, "now", 19)
	path, _ := requested(t, person, `{"agent": "risk"}`)
	person.Must(200, "POST", path+":cancel", "", `"1"`)
	r := person.API.Do(apitest.Req{Method: "POST", Path: runs, Body: `{"agent": "risk"}`, Tenant: person.Tenant.ID, As: person.As, Key: apitest.NewKey()})
	p := apitest.JSON(t, r)
	if r.Code != 429 || p["code"] != "agents.run_limit_reached" {
		t.Fatalf("the 21st run: got %d %v, want 429 agents.run_limit_reached", r.Code, p)
	}
	if detail, _ := p["detail"].(string); !strings.Contains(detail, "20") {
		t.Errorf("detail: got %q, want the daily number", detail)
	}
	// Retry-After: the seconds left of the UTC day, from 1 to a day's.
	if after, err := strconv.Atoi(r.Header().Get("Retry-After")); err != nil || after < 1 || after > 86400 {
		t.Errorf("Retry-After: got %q, want the seconds to the next UTC day", r.Header().Get("Retry-After"))
	}
	t.Run("none", func(t *testing.T) {
		api := apitest.NewWith(t, func(c *app.Config) { c.AgentRunsPerDay = 0 })
		person, _ := asker(t, "risk")
		person.API = api
		person.In(t).Problem(429, "agents.run_limit_reached", "POST", runs, `{"agent": "risk"}`, "")
	})
}

// TestAgentRunsAtOnce: two people asking for a run of the agent at once
// queue one; the other is refused, whether it found the first queued or
// met it at the insert (agent_run_one_at_a_time, mapped to the same
// problem).
func TestAgentRunsAtOnce(t *testing.T) {
	person, _ := asker(t, "risk")
	other := colleague(t, person)
	var wg sync.WaitGroup
	got := make([]int, 2)
	for i, c := range []apitest.Client{person, other} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], _, _ = c.Do("POST", runs, `{"agent": "risk"}`, "")
		}()
	}
	wg.Wait()
	slices.Sort(got)
	if fmt.Sprint(got) != "[202 409]" {
		t.Errorf("statuses: got %v, want one 202 and one 409", got)
	}
}

// TestAgentRunConstraintMapped: the insert meeting a queued run of the
// agent (agent_run_one_at_a_time), which only two requests at once reach,
// is the same problem as finding it queued; checked here without a race.
func TestAgentRunConstraintMapped(t *testing.T) {
	if p := problem.From(&pgconn.PgError{Code: "23505", ConstraintName: "agent_run_one_at_a_time"}); p.Status != 409 || p.Code != "agents.run_in_progress" {
		t.Errorf("the constraint: got %d %s, want 409 agents.run_in_progress", p.Status, p.Code)
	}
}

// runOperations is the composition root's port, for handlers built here.
type runOperations struct{}

func (runOperations) Start(ctx context.Context, resource string, request any) (gen.Operation, error) {
	o, err := operations.StartFor(ctx, agents.RunKind, request, resource)
	return operations.ToAPI(o), err
}

func (runOperations) Cancel(ctx context.Context, id uuid.UUID) error {
	_, err := operations.Cancel(ctx, id)
	return err
}

func (runOperations) Begin(ctx context.Context, id uuid.UUID) error { return operations.Begin(ctx, id) }

func (runOperations) Succeed(ctx context.Context, id uuid.UUID, resource string, result any) error {
	_, err := operations.Succeed(ctx, id, resource, result)
	return err
}

func (runOperations) Fail(ctx context.Context, id uuid.UUID, p *problem.Problem) error {
	_, err := operations.Fail(ctx, id, p)
	return err
}

// TestAgentRunDatabaseFailures: every statement of asking for, cancelling,
// reading and listing runs failing in turn fails the request.
func TestAgentRunDatabaseFailures(t *testing.T) {
	person, _ := asker(t, "credit-score")
	pages, _ := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	h := &agents.Endpoints{Pages: pages, Askable: askable(t), RunsPerDay: 1000, Runs: runOperations{}, People: app.LedgerPeople{}}
	path, _ := requested(t, person, `{"agent": "credit-score", "parameters": {"company": "3000", "customer": "`+uuid.NewString()+`"}}`)
	id := uuid.MustParse(strings.TrimPrefix(path, runs+"/"))
	for _, perm := range askable(t)["risk"].Requires() {
		person.Tenant.Grant(t, perm, person.As)
	}
	for name, call := range map[string]func(ctx context.Context) error{
		"request": func(ctx context.Context) error {
			_, err := h.RequestAgentRun(ctx, &gen.AgentRunRequest{Agent: "risk"}, gen.RequestAgentRunParams{})
			return err
		},
		"cancel": func(ctx context.Context) error {
			_, err := h.CancelAgentRun(ctx, gen.CancelAgentRunParams{ID: id, IfMatch: "*"})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetAgentRun(ctx, gen.GetAgentRunParams{ID: id})
			return err
		},
		"list": func(ctx context.Context) error {
			_, err := h.ListAgentRuns(ctx, gen.ListAgentRunsParams{})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if call(context.Background()) == nil {
				t.Errorf("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, person.Tenant, person.As, name, call)
		})
	}
	for name, call := range map[string]func(ctx context.Context) error{
		"list order": func(ctx context.Context) error {
			_, err := h.ListAgentRuns(ctx, gen.ListAgentRunsParams{OrderBy: gen.NewOptString("x")})
			return err
		},
		"get unknown": func(ctx context.Context) error {
			_, err := h.GetAgentRun(ctx, gen.GetAgentRunParams{ID: uuid.New()})
			return err
		},
		"cancel unknown": func(ctx context.Context) error {
			_, err := h.CancelAgentRun(ctx, gen.CancelAgentRunParams{ID: uuid.New(), IfMatch: "*"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := apitest.InRequest(t, person.Tenant, person.As, call); err == nil {
				t.Error("got no error, want one")
			}
		})
	}
}
