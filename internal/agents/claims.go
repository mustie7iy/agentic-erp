package agents

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The run's lock is always taken before its Operation's, and a session's
// end takes the session's before the run's (ADR-0086 S2): the claim, the
// runner's failure and the cancellation lock the run, then the
// Operation; the start of a run's session locks the run and inserts the
// session; the session's end locks the session, then the run, then the
// Operation. No path locks a run and then a session that already exists.

// ClaimRun claims a queued run for the calling agent, which must be an
// agent of the type of the run's agent, at the version read, under the
// run's lock then its Operation's (ADR-0086 S2): the run is claimed, held
// under the runner's lease (S3), and its Operation running. What asking checked is checked again for the
// person who asked (refusal); a check that no longer passes refuses the
// run, which ends refused with why, its Operation failed, and is the
// answer. Two claims at once claim it once: the other finds it at another
// version (412) or no longer queued (409 agents.run_not_queued). Audited.
func (e *Endpoints) ClaimRun(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (Run, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Run{}, err
	}
	r, err := getRun(ctx, tx, id, true)
	if err != nil {
		return Run{}, err
	}
	a, err := e.Askable.agent(r.Agent)
	if err != nil {
		return Run{}, err
	}
	if err := e.theAgent(ctx, tx, p, a); err != nil {
		return Run{}, err
	}
	if err := ifMatch(r.Version); err != nil {
		return Run{}, err
	}
	if r.Status != Queued {
		return Run{}, problem.Conflict("agents.run_not_queued", "The run is "+r.Status+"; only a queued run is claimed.")
	}
	var why *problem.Problem
	if err := e.refusal(ctx, tx, p, r, a); errors.As(err, &why) {
		return e.refuse(ctx, tx, p, r, why)
	} else if err != nil {
		return Run{}, err
	}
	if err := e.Runs.Begin(ctx, r.OperationID); err != nil {
		return Run{}, fmt.Errorf("agents: begin the operation of run %s: %w", r.ID, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE agents.run SET status = 'claimed', claimed_by = $2, claimed_at = now(), lease_until = now() + $3 * interval '1 millisecond',
		version = version + 1, updated_by = $2 WHERE id = $1 AND status = 'queued'`, r.ID, p.ID, e.RunLease.Milliseconds()); err != nil {
		return Run{}, fmt.Errorf("agents: claim run %s: %w", r.ID, err)
	}
	return e.audited(ctx, tx, r, "agents.run.claim", map[string]any{"agent": r.Agent, "operation_id": r.OperationID})
}

// theAgent refuses a claimant other than an agent of the type of the
// agent the run asks for: a person or a service (403 agents.not_an_agent)
// or an agent of another type (403 agents.not_the_agent).
func (e *Endpoints) theAgent(ctx context.Context, tx pgx.Tx, p reqctx.Principal, a Askable) error {
	if p.Kind != reqctx.KindAgent {
		return problem.Forbidden("agents.not_an_agent", "Only the agent's runner, with the agent's own token, claims a run of agent "+a.Name+".")
	}
	kind, err := e.AgentKind(ctx, tx, p.ID)
	if err != nil {
		return err
	}
	if kind != a.Type {
		return problem.Forbidden("agents.not_the_agent", "Runs of agent "+a.Name+" are claimed by an agent of type "+a.Type+"; you are of type "+kind+".")
	}
	return nil
}

// refusal checks again, for the person who asked, what asking checked:
// the person still active (PO 2026-11-03), the parameters those the agent
// takes, every permission asking needs still theirs to use, each company
// still one they may act in, and a supplier invoice still on hold with no
// open recommendation. A
// problem says why the run is refused; other errors leave it queued. The
// tenant's AI is not checked here: while it is off the unit of work
// refuses the claim itself, as every request of an agent (ADR-0036), and
// the run waits queued.
func (e *Endpoints) refusal(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r Run, a Askable) error {
	if err := e.Requesters.MayAct(ctx, tx, r.RequestedBy); err != nil {
		return err
	}
	// A run queued before its agent's parameters changed does not run with
	// others than the agent takes now.
	if err := a.check(r.Parameters); err != nil {
		return err
	}
	// The requester's permissions as their own requests read them.
	asker := reqctx.WithPrincipal(ctx, reqctx.Principal{ID: r.RequestedBy, TenantID: p.TenantID, Kind: reqctx.KindHuman})
	need := append([]string{"agents.run.request"}, a.requires...)
	if err := permitted(asker, a, need, "the person who asked no longer holds, or may not use, "); err != nil {
		return err
	}
	access, err := authz.CompaniesOf(ctx, r.RequestedBy)
	if err != nil {
		return err
	}
	const whom = "the person who asked may still act in"
	if err := e.companies(ctx, a, r.Parameters, access, whom); err != nil {
		return err
	}
	return e.heldInvoices(ctx, tx, a, r.Parameters, access, whom)
}

// refuse ends a run the claim refuses, refused with why, and its
// Operation failed with the problem. Audited.
func (e *Endpoints) refuse(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r Run, why *problem.Problem) (Run, error) {
	if err := e.Runs.Fail(ctx, r.OperationID, why); err != nil {
		return Run{}, fmt.Errorf("agents: fail the operation of run %s: %w", r.ID, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE agents.run SET status = 'refused', claimed_by = $2, claimed_at = now(), ended_at = now(), reason_code = $3,
		reason = $4, version = version + 1, updated_by = $2 WHERE id = $1 AND status = 'queued'`, r.ID, p.ID, why.Code, clip(why.Detail)); err != nil {
		return Run{}, fmt.Errorf("agents: refuse run %s: %w", r.ID, err)
	}
	return e.audited(ctx, tx, r, "agents.run.refuse", map[string]any{"agent": r.Agent, "operation_id": r.OperationID, "reason_code": why.Code})
}

// clip keeps a reason within the 1,000 characters a run holds.
func clip(s string) string {
	if r := []rune(s); len(r) > 1000 {
		return string(r[:999]) + "…"
	}
	return s
}

// audited reads the run again after a change and audits it.
func (e *Endpoints) audited(ctx context.Context, tx pgx.Tx, r Run, action string, detail map[string]any) (Run, error) {
	changed, err := getRun(ctx, tx, r.ID, false)
	if err != nil {
		return Run{}, err
	}
	return changed, audit.Add(ctx, audit.Entry{Action: action, ObjectType: "agents.run", ObjectID: r.ID, Outcome: "succeeded", Detail: detail})
}

// FailRun ends a claimed run the runner could not start, failed with why,
// at the version read, and its Operation with it (agents.runner_failed);
// only the agent that claimed it does (mayFail). A run whose runner's lease has
// passed was lost with its runner: the agent that claimed it, started
// again, or another agent of its type (mayFail), fails it claimed or running, with agents.runner_lost, a running
// run's session ended failed with it so that the lost runner can no
// longer record in it or end it (ADR-0086 S3). A running run whose lease
// holds is settled by its session's end. Audited.
func (e *Endpoints) FailRun(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (Run, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Run{}, err
	}
	if err := problem.RequireText("reason", reason); err != nil {
		return Run{}, err
	}
	r, err := heldToFail(ctx, tx, id)
	if err != nil {
		return Run{}, err
	}
	if err := e.mayFail(ctx, tx, p, r); err != nil {
		return Run{}, err
	}
	if err := ifMatch(r.Version); err != nil {
		return Run{}, err
	}
	why, err := failure(r, reason)
	if err != nil {
		return Run{}, err
	}
	if r.Status == Running {
		if err := endSession(ctx, tx, *r.SessionID, SessionFailed, map[string]any{"status": SessionFailed, "reason_code": why.Code}); err != nil {
			return Run{}, err
		}
	}
	if err := e.Runs.Fail(ctx, r.OperationID, why); err != nil {
		return Run{}, fmt.Errorf("agents: fail the operation of run %s: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE agents.run SET status = 'failed', ended_at = now(), reason_code = $2, reason = $3, lease_until = NULL,
		version = version + 1, updated_by = $4 WHERE id = $1 AND status = $5`, id, why.Code, reason, p.ID, r.Status); err != nil {
		return Run{}, fmt.Errorf("agents: fail run %s: %w", id, err)
	}
	return e.audited(ctx, tx, r, "agents.run.fail", map[string]any{"agent": r.Agent, "operation_id": r.OperationID, "reason_code": why.Code})
}

// mayFail refuses a caller other than the agent that claimed the run
// (403 agents.not_your_run), except, once the run's lease has passed, an
// agent of the type that may claim the run's agent (ClaimRun's check): the
// claimant's principal may be gone (deactivated, replaced), and nothing
// else would free the agent's one run at a time. A person never fails a
// run this way (ADR-0086 As built S3).
func (e *Endpoints) mayFail(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r Run) error {
	if r.ClaimedBy == nil || *r.ClaimedBy == p.ID {
		return nil
	}
	notYours := problem.Forbidden("agents.not_your_run", "Only the agent that claimed a run fails it, or, once its lease has passed, an agent of its type.")
	if !r.Lost {
		return notYours
	}
	a, err := e.Askable.agent(r.Agent)
	if err != nil {
		return notYours // an agent no longer askable: its claimant alone
	}
	return e.theAgent(ctx, tx, p, a)
}

// heldToFail is the run under its lock, and a running run's session under
// its own before it: a session's end takes the session's lock before the
// run's, so failing a running run takes them in that order too. A run
// that changed between the first read and the lock (its session started
// or ended meanwhile) is refused as a version mismatch: read it again.
func heldToFail(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Run, error) {
	read, err := getRun(ctx, tx, id, false)
	if err != nil {
		return Run{}, err
	}
	if read.Status == Running {
		if _, err := getSession(ctx, tx, *read.SessionID, true); err != nil {
			return Run{}, err
		}
	}
	r, err := getRun(ctx, tx, id, true)
	if err != nil {
		return Run{}, err
	}
	if r.Version != read.Version {
		return Run{}, problem.PreconditionFailed("The run changed while it was read; read it again and retry.")
	}
	return r, nil
}

// failure is why a run is failed: its runner lost (agents.runner_lost)
// once its lease has passed, else, while it is claimed, its runner unable
// to start it (agents.runner_failed); a running run whose lease holds, or
// a run in any other state, is not failed this way (409
// agents.run_not_claimed).
func failure(r Run, reason string) (*problem.Problem, error) {
	switch {
	case (r.Status == Claimed || r.Status == Running) && r.Lost:
		return problem.Unprocessable("agents.runner_lost", reason), nil
	case r.Status == Claimed:
		return problem.Unprocessable("agents.runner_failed", reason), nil
	}
	return nil, problem.Conflict("agents.run_not_claimed", "The run is "+r.Status+"; only a claimed run whose session has not started, or a run whose "+
		"runner's lease has passed, is failed this way: a running run is settled by ending its session (endAgentSession).")
}

// RenewRun renews the lease of a run the calling agent claimed, claimed or
// running, to the cell's lease length from now (ADR-0086 S3), at the
// version read or any (*). A run whose lease has passed but which nobody
// failed is renewed: its runner was slow, not lost. Audited.
func (e *Endpoints) RenewRun(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (Run, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Run{}, err
	}
	r, err := getRun(ctx, tx, id, true)
	if err != nil {
		return Run{}, err
	}
	if r.ClaimedBy != nil && *r.ClaimedBy != p.ID {
		return Run{}, problem.Forbidden("agents.not_your_run", "Only the agent that claimed a run renews its lease.")
	}
	if err := ifMatch(r.Version); err != nil {
		return Run{}, err
	}
	if r.Status != Claimed && r.Status != Running {
		return Run{}, problem.Conflict("agents.run_not_claimed", "The run is "+r.Status+"; only a claimed or running run holds a lease to renew.")
	}
	if _, err := tx.Exec(ctx, `UPDATE agents.run SET lease_until = now() + $2 * interval '1 millisecond', version = version + 1, updated_by = $3
		WHERE id = $1 AND status IN ('claimed', 'running')`, id, e.RunLease.Milliseconds(), p.ID); err != nil {
		return Run{}, fmt.Errorf("agents: renew the lease of run %s: %w", id, err)
	}
	return e.audited(ctx, tx, r, "agents.run.renew", map[string]any{"agent": r.Agent, "operation_id": r.OperationID})
}

// startedFor is the run a session is started for: one the calling agent
// claimed and has not started, under its lock; any other is 422
// request.reference_not_found naming run_id, so other runs are not told
// apart.
func startedFor(ctx context.Context, tx pgx.Tx, p reqctx.Principal, id uuid.UUID) (Run, error) {
	r, err := getRun(ctx, tx, id, true)
	if problem.From(err).Status == http.StatusNotFound || (err == nil && (r.Status != Claimed || *r.ClaimedBy != p.ID)) {
		return r, problem.ReferenceNotFound("run_id", "agent run", "a run you claimed and have not started")
	}
	return r, err
}

// startRun moves the run to running, naming the session started for it.
func startRun(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r Run, session uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE agents.run SET status = 'running', session_id = $2, version = version + 1, updated_by = $3
		WHERE id = $1 AND status = 'claimed'`, r.ID, session, p.ID); err != nil {
		return fmt.Errorf("agents: start run %s: %w", r.ID, err)
	}
	return audit.Add(ctx, audit.Entry{Action: "agents.run.start", ObjectType: "agents.run", ObjectID: r.ID, Outcome: "succeeded",
		Detail: map[string]any{"agent": r.Agent, "session_id": session}})
}

// settleRun ends the run a session was started for as the session ended,
// under the run's lock (taken after the session's), and its Operation:
// completed, it succeeds naming the session and the number of
// recommendations made; failed or refused, it fails with why. A session
// ends once, so a run is settled once; a session no run started settles
// nothing.
func settleRun(ctx context.Context, tx pgx.Tx, p reqctx.Principal, s Session, runs Runs) error {
	r, err := scanRun(tx.QueryRow(ctx, runSelect+` WHERE session_id = $1 AND status = 'running' FOR UPDATE`, s.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("agents: run of session %s: %w", s.ID, err)
	}
	var code, reason *string
	if s.Status == Completed {
		var made int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM agents.recommendation WHERE session_id = $1`, s.ID).Scan(&made); err != nil {
			return fmt.Errorf("agents: recommendations of session %s: %w", s.ID, err)
		}
		err = runs.Succeed(ctx, r.OperationID, runPath(r.ID), map[string]any{"session_id": s.ID, "recommendations": made})
	} else {
		why := problem.Unprocessable("agents.session_failed", "The agent's session for the run ended failed.")
		if s.Status == Refused {
			why = problem.Unprocessable("agents.session_refused", "The agent's session for the run ended refused.")
		}
		c, d := why.Code, why.Detail
		code, reason = &c, &d
		err = runs.Fail(ctx, r.OperationID, why)
	}
	if err != nil {
		return fmt.Errorf("agents: end the operation of run %s: %w", r.ID, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE agents.run SET status = $2, ended_at = now(), reason_code = $3, reason = $4, lease_until = NULL, version = version + 1,
		updated_by = $5 WHERE id = $1`, r.ID, s.Status, code, reason, p.ID); err != nil {
		return fmt.Errorf("agents: settle run %s: %w", r.ID, err)
	}
	return audit.Add(ctx, audit.Entry{Action: "agents.run.end", ObjectType: "agents.run", ObjectID: r.ID, Outcome: "succeeded",
		Detail: map[string]any{"agent": r.Agent, "status": s.Status, "session_id": s.ID, "operation_id": r.OperationID}})
}

// askedBy is who asked for the run a session was started for, for the
// audit of a decision on its recommendation (ADR-0086 S2): the person
// who asked and the person who decides are both on the record. Nil for a
// session no run started.
func askedBy(ctx context.Context, tx pgx.Tx, session uuid.UUID) (map[string]any, error) {
	var run, by uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id, requested_by FROM agents.run WHERE session_id = $1`, session).Scan(&run, &by)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agents: run of session %s: %w", session, err)
	}
	return map[string]any{"run_id": run, "requested_by": by}, nil
}

// ClaimAgentRun implements POST /v1/agent-runs/{id}:claim.
func (e *Endpoints) ClaimAgentRun(ctx context.Context, params gen.ClaimAgentRunParams) (gen.ClaimAgentRunRes, error) {
	r, err := e.ClaimRun(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	return e.answer(ctx, r)
}

// FailAgentRun implements POST /v1/agent-runs/{id}:fail.
func (e *Endpoints) FailAgentRun(ctx context.Context, req *gen.AgentRunFail, params gen.FailAgentRunParams) (gen.FailAgentRunRes, error) {
	r, err := e.FailRun(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	return e.answer(ctx, r)
}

// RenewAgentRun implements POST /v1/agent-runs/{id}:renew.
func (e *Endpoints) RenewAgentRun(ctx context.Context, params gen.RenewAgentRunParams) (gen.RenewAgentRunRes, error) {
	r, err := e.RenewRun(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	return e.answer(ctx, r)
}

// answer is a run changed, as the API gives it with its version.
func (e *Endpoints) answer(ctx context.Context, r Run) (*gen.CancelAgentRunOKHeaders, error) {
	shown, err := e.shown(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CancelAgentRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: shown[0]}, nil
}
