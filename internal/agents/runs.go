package agents

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Run statuses (ADR-0086): queued until the runner takes it (a later
// slice) or the person who asked cancels it.
const (
	Queued    = "queued"
	Cancelled = "cancelled"
)

// RunKind is the kind of a run's Operation.
const RunKind = "agents.run"

// Runs keeps a run's Operation, whose resource is the run: the
// operations context's, wired by the composition root.
type Runs interface {
	Start(ctx context.Context, resource string, request any) (gen.Operation, error)
	// Cancel cancels the operation with the run, under its row lock.
	Cancel(ctx context.Context, id uuid.UUID) error
}

func init() {
	// Two runs of an agent asked for at once: the second's insert meets
	// the first's queued row.
	problem.RegisterConstraint("agent_run_one_at_a_time", func() *problem.Problem {
		return problem.Conflict("agents.run_in_progress", "Another run of the agent was asked for at the same time and is queued "+
			"(GET /v1/agent-runs?status=queued); one run of an agent is queued at a time.")
	})
}

// Run is a row of agents.run.
type Run struct {
	ID          uuid.UUID
	Agent       string
	Parameters  map[string]string
	Status      string
	OperationID uuid.UUID
	RequestedBy uuid.UUID
	RequestedAt time.Time
	CancelledBy *uuid.UUID
	CancelledAt *time.Time
	Version     int32
	UpdatedAt   time.Time
}

const runSelect = `SELECT id, agent, parameters, status, operation_id, requested_by, requested_at, cancelled_by, cancelled_at, version, updated_at
	FROM agents.run`

func scanRun(row pgx.Row) (Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.Agent, &r.Parameters, &r.Status, &r.OperationID, &r.RequestedBy, &r.RequestedAt, &r.CancelledBy, &r.CancelledAt,
		&r.Version, &r.UpdatedAt)
	return r, errs.Wrapf(err, "scan agent run")
}

func getRun(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (Run, error) {
	q := runSelect + ` WHERE id = $1`
	if lock {
		q += ` FOR UPDATE`
	}
	r, err := scanRun(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return r, problem.NotFoundOf("agent run")
	}
	if err != nil {
		return r, fmt.Errorf("agents: read run %s: %w", id, err)
	}
	return r, nil
}

func runPath(id uuid.UUID) string { return "/v1/agent-runs/" + id.String() }

// RequestRun queues a run of the named agent of the allow-list for the
// person asking, with its Operation (ADR-0086): refused while the
// tenant's AI is off, for an agent or parameters the allow-list does not
// take, to a person who lacks a permission the agent's reads need, past
// the person's daily number and while a run of the agent is queued.
// Audited.
func (e *Endpoints) RequestRun(ctx context.Context, name string, params map[string]string) (gen.Operation, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return gen.Operation{}, err
	}
	if err := Admit(ctx, tx); err != nil {
		return gen.Operation{}, err
	}
	a, err := e.Askable.agent(name)
	if err != nil {
		return gen.Operation{}, err
	}
	if err := a.check(params); err != nil {
		return gen.Operation{}, err
	}
	if err := permitted(ctx, a); err != nil {
		return gen.Operation{}, err
	}
	if err := e.withinDay(ctx, tx, p.ID); err != nil {
		return gen.Operation{}, err
	}
	if err := noneQueued(ctx, tx, name); err != nil {
		return gen.Operation{}, err
	}
	id := uuid.Must(uuid.NewV7())
	op, err := e.Runs.Start(ctx, runPath(id), map[string]any{"agent": name, "parameters": params})
	if err != nil {
		return gen.Operation{}, fmt.Errorf("agents: operation of run %s: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO agents.run (tenant_id, id, agent, parameters, operation_id, requested_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $6)`, p.TenantID, id, name, params, op.ID, p.ID); err != nil {
		return gen.Operation{}, fmt.Errorf("agents: queue run of %s: %w", name, err)
	}
	// The parameters' names alone: the audit trail is kept for years and
	// a value may name a customer.
	return op, audit.Add(ctx, audit.Entry{Action: "agents.run.request", ObjectType: "agents.run", ObjectID: id, Outcome: "succeeded",
		Detail: map[string]any{"agent": name, "parameters": slices.Sorted(maps.Keys(params)), "operation_id": op.ID}})
}

// permitted refuses a person who lacks, or may not use under a
// segregation-of-duties rule in force, a permission the agent's reads
// need, naming every one and nothing of the data behind them (403
// identity.permission_missing, as a refused read is).
func permitted(ctx context.Context, a Askable) error {
	usable, _, err := authz.Effective(ctx)
	if err != nil {
		return err
	}
	var missing []string
	for _, perm := range a.requires {
		if _, held := slices.BinarySearch(usable, perm); !held {
			missing = append(missing, perm)
		}
	}
	if len(missing) > 0 {
		return problem.Forbidden("identity.permission_missing", "Asking for agent "+a.Name+" requires the permissions its tools read with; "+
			"you lack, or may not use, "+strings.Join(missing, ", ")+".")
	}
	return nil
}

// withinDay refuses a person who has asked for the cell's daily number of
// runs on the UTC day, cancelled ones included, so cancelling and asking
// again does not get round it (429 agents.run_limit_reached). The
// person's requests are taken one at a time under a lock of their own, so
// two at once cannot both pass the count.
func (e *Endpoints) withinDay(ctx context.Context, tx pgx.Tx, person uuid.UUID) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('agents.run.requester:' || platform.require_tenant()::text || ':' || $1::text, 0))`,
		person); err != nil {
		return fmt.Errorf("agents: lock the runs of %s: %w", person, err)
	}
	// The seconds left of the UTC day are the refusal's Retry-After, by
	// the database's clock, which also dates the runs counted.
	var n, left int
	if err := tx.QueryRow(ctx, `SELECT count(*), ceil(extract(epoch FROM date_trunc('day', now(), 'UTC') + interval '1 day' - now()))::int
		FROM agents.run WHERE requested_by = $1 AND requested_at >= date_trunc('day', now(), 'UTC')`, person).Scan(&n, &left); err != nil {
		return fmt.Errorf("agents: count the runs of %s today: %w", person, err)
	}
	if n >= e.RunsPerDay {
		p := problem.New(http.StatusTooManyRequests, "agents.run_limit_reached", "Run limit reached",
			fmt.Sprintf("You have asked for %d agent runs today (UTC); a person asks for at most %d a day. Ask again tomorrow.", n, e.RunsPerDay))
		p.RetryAfter = max(left, 1)
		return p
	}
	return nil
}

// noneQueued refuses a run of an agent while another is queued, naming
// it (409 agents.run_in_progress); one asked for at the same time meets
// agent_run_one_at_a_time.
func noneQueued(ctx context.Context, tx pgx.Tx, name string) error {
	var other uuid.UUID
	switch err := tx.QueryRow(ctx, `SELECT id FROM agents.run WHERE agent = $1 AND status = 'queued'`, name).Scan(&other); {
	case err == nil:
		return problem.Conflict("agents.run_in_progress", fmt.Sprintf("Run %s of agent %s is queued; one run of an agent is queued at a time.",
			runPath(other), name))
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("agents: queued runs of %s: %w", name, err)
	}
	return nil
}

// CancelRun cancels a queued run and its Operation together, at the
// version read; only the person who asked for it does. Audited.
func (e *Endpoints) CancelRun(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (Run, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Run{}, err
	}
	r, err := getRun(ctx, tx, id, true)
	if err != nil {
		return Run{}, err
	}
	if r.RequestedBy != p.ID {
		return Run{}, problem.Forbidden("agents.not_your_run", "Only the person who asked for a run cancels it.")
	}
	if err := ifMatch(r.Version); err != nil {
		return Run{}, err
	}
	if r.Status != Queued {
		return Run{}, problem.Conflict("agents.run_not_cancellable", "The run is "+r.Status+"; only a queued run is cancelled.")
	}
	// The run's row is held first, then its Operation's: the runner's
	// claim takes them in the same order (ADR-0086).
	if err := e.Runs.Cancel(ctx, r.OperationID); err != nil {
		return Run{}, fmt.Errorf("agents: cancel the operation of run %s: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE agents.run SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), version = version + 1, updated_by = $2
		WHERE id = $1`, id, p.ID); err != nil {
		return Run{}, fmt.Errorf("agents: cancel run %s: %w", id, err)
	}
	cancelled, err := getRun(ctx, tx, id, false)
	if err != nil {
		return Run{}, err
	}
	return cancelled, audit.Add(ctx, audit.Entry{Action: "agents.run.cancel", ObjectType: "agents.run", ObjectID: id, Outcome: "succeeded",
		Detail: map[string]any{"agent": r.Agent, "operation_id": r.OperationID}})
}

// shown are runs as the API gives them, their people named (by the
// identity directory, at the time of reading).
func (e *Endpoints) shown(ctx context.Context, runs ...Run) ([]gen.AgentRun, error) {
	people := idref.Of(runs, func(r Run) *uuid.UUID { return r.CancelledBy })
	for _, r := range runs {
		people = append(people, r.RequestedBy)
	}
	names, err := e.People.PersonNames(ctx, people)
	if err != nil {
		return nil, fmt.Errorf("agents: people of agent runs: %w", err)
	}
	out := make([]gen.AgentRun, len(runs))
	for i, r := range runs {
		out[i] = gen.AgentRun{ID: r.ID, Version: r.Version, Agent: r.Agent, Parameters: gen.AgentRunParameters(r.Parameters), Status: r.Status,
			OperationID: r.OperationID, RequestedBy: r.RequestedBy, RequestedByName: names[r.RequestedBy], RequestedAt: r.RequestedAt, UpdatedAt: r.UpdatedAt}
		if r.CancelledBy != nil {
			out[i].CancelledBy.SetTo(*r.CancelledBy)
			out[i].CancelledByName.SetTo(names[*r.CancelledBy])
			out[i].CancelledAt.SetTo(*r.CancelledAt)
		}
	}
	return out, nil
}

// RequestAgentRun implements POST /v1/agent-runs.
func (e *Endpoints) RequestAgentRun(ctx context.Context, req *gen.AgentRunRequest, _ gen.RequestAgentRunParams) (gen.RequestAgentRunRes, error) {
	params := map[string]string{}
	maps.Copy(params, req.Parameters.Value)
	op, err := e.RequestRun(ctx, req.Agent, params)
	if err != nil {
		return nil, err
	}
	return &gen.OperationHeaders{Location: gen.NewOptString("/v1/operations/" + op.ID.String()), Response: op}, nil
}

// GetAgentRun implements GET /v1/agent-runs/{id}.
func (e *Endpoints) GetAgentRun(ctx context.Context, params gen.GetAgentRunParams) (gen.GetAgentRunRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	r, err := getRun(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	shown, err := e.shown(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.AgentRunHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: shown[0]}, nil
}

var runSort = pagination.Sort{Default: "requested_at", DefaultDesc: true, Fields: []pagination.Field{{Name: "requested_at", Column: "r.requested_at", Type: "timestamptz"}}}

// ListAgentRuns implements GET /v1/agent-runs.
func (e *Endpoints) ListAgentRuns(ctx context.Context, params gen.ListAgentRunsParams) (gen.ListAgentRunsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	by := apitypes.Ptr[uuid.UUID](params.RequestedBy)
	scope := fmt.Sprintf("listAgentRuns|%s|%s|%s", params.Agent.Value, params.Status.Value, by)
	ks, err := e.Pages.Keyset(runSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(`SELECT * FROM (`+runSelect+` WHERE ($1 = '' OR agent = $1) AND ($2 = '' OR status = $2)
		AND ($3::uuid IS NULL OR requested_by = $3)) r WHERE true`, []any{params.Agent.Value, params.Status.Value, by})
	rows, _ := tx.Query(ctx, q, args...)
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Run, error) { return scanRun(r) })
	if err != nil {
		return nil, fmt.Errorf("agents: list runs: %w", err)
	}
	runs, next := apitypes.PageOf(ks, runs, func(r Run) (string, uuid.UUID) { return pagination.Instant(r.RequestedAt), r.ID }, func(r Run) Run { return r })
	items, err := e.shown(ctx, runs...)
	if err != nil {
		return nil, err
	}
	return &gen.AgentRunPage{Items: items, NextPageToken: next}, nil
}

// CancelAgentRun implements POST /v1/agent-runs/{id}:cancel.
func (e *Endpoints) CancelAgentRun(ctx context.Context, params gen.CancelAgentRunParams) (gen.CancelAgentRunRes, error) {
	r, err := e.CancelRun(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	shown, err := e.shown(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CancelAgentRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: shown[0]}, nil
}
