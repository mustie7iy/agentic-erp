// Package operations is the platform's long-running operations resource
// (ADR-0012, 04-api-design §4.8): work that outlives a request is tracked as
// an operation that clients poll, list and cancel. Contexts start operations
// with Start; workers report progress and completion.
//
// It is the first context built on the T1 skeleton: handlers implement the
// generated API interface and use the request transaction, audit and outbox
// from the unit of work, never their own.
//
// platform.operation is in the platform schema, like the outbox and the
// idempotency keys: the contexts whose work runs as an operation join it to
// their own rows to find and claim that work, locking both in one statement
// (06 §6.7 names this exception).
package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Statuses.
const (
	Queued    = "queued"
	Running   = "running"
	Succeeded = "succeeded"
	Failed    = "failed"
	Cancelled = "cancelled"
)

// Operation is one row of platform.operation.
type Operation struct {
	ID            uuid.UUID
	Kind          string
	Status        string
	ProgressDone  int64
	ProgressTotal *int64
	Resource      *string
	Result        []byte // JSON or nil
	Error         []byte // problem JSON or nil
	Version       int32
	CreatedAt     time.Time
	CreatedBy     uuid.UUID
	UpdatedAt     time.Time
	UpdatedBy     uuid.UUID
	WorkflowID    *string // the workflow running the work, once dispatched (ADR-0012)
}

// Cancellable is true while the work has not finished.
func (o Operation) Cancellable() bool { return o.Status == Queued || o.Status == Running }

const columns = `id, kind, status, progress_done, progress_total, resource, result, error, version, created_at, created_by, updated_at, updated_by, workflow_id`

func scan(row pgx.Row) (Operation, error) {
	var o Operation
	err := row.Scan(&o.ID, &o.Kind, &o.Status, &o.ProgressDone, &o.ProgressTotal, &o.Resource, &o.Result, &o.Error,
		&o.Version, &o.CreatedAt, &o.CreatedBy, &o.UpdatedAt, &o.UpdatedBy, &o.WorkflowID)
	return o, errs.Wrapf(err, "scan operation")
}

func request(ctx context.Context) (pgx.Tx, reqctx.Principal, error) {
	tx, ok := reqctx.TxFrom(ctx)
	p, ok2 := reqctx.PrincipalFrom(ctx)
	if !ok || !ok2 {
		return nil, reqctx.Principal{}, errors.New("operations: outside a unit of work")
	}
	return tx, p, nil
}

// Start records a new queued operation in the request's transaction.
func Start(ctx context.Context, kind string, req any) (Operation, error) {
	return start(ctx, kind, req, nil)
}

// StartFor records a new queued operation for a resource the request
// created in an in-progress status (a path such as /v1/payment-runs/{id}),
// so clients can follow it from the start (04-api-design §4.8).
func StartFor(ctx context.Context, kind string, req any, resource string) (Operation, error) {
	return start(ctx, kind, req, &resource)
}

func start(ctx context.Context, kind string, req any, resource *string) (Operation, error) {
	tx, p, err := request(ctx)
	if err != nil {
		return Operation{}, err
	}
	body, err := json.Marshal(req)
	if err != nil {
		return Operation{}, fmt.Errorf("operations: request: %w", err)
	}
	o, err := scan(tx.QueryRow(ctx, `INSERT INTO platform.operation (tenant_id, id, kind, status, request, resource, created_by, updated_by)
		VALUES ($1, $2, $3, 'queued', $4, $5, $6, $6) RETURNING `+columns, p.TenantID, uuid.Must(uuid.NewV7()), kind, body, resource, p.ID))
	if err != nil {
		return o, fmt.Errorf("operations: start %s: %w", kind, err)
	}
	return o, nil
}

// StartTaken records, in the request's transaction, a queued operation a
// workflow already carries out: one a workflow started on a schedule
// records under the id it chose (an e-invoice fetch, ADR-0061 §4), naming
// that workflow at once, so no dispatcher starts another for it (the
// dispatchers take only operations without a workflow). Recording it again
// changes nothing, so the workflow's step may run any number of times.
func StartTaken(ctx context.Context, id uuid.UUID, kind string, req any, resource, workflowID string) error {
	tx, p, err := request(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("operations: request: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO platform.operation (tenant_id, id, kind, status, request, resource, workflow_id, created_by, updated_by)
		VALUES ($1, $2, $3, 'queued', $4, $5, $6, $7, $7) ON CONFLICT DO NOTHING`, p.TenantID, id, kind, body, resource, workflowID, p.ID); err != nil {
		return fmt.Errorf("operations: start %s %s: %w", kind, id, err)
	}
	return nil
}

// Get reads an operation in the request's transaction.
func Get(ctx context.Context, id uuid.UUID) (Operation, error) {
	tx, _, err := request(ctx)
	if err != nil {
		return Operation{}, err
	}
	return get(ctx, tx, id, false)
}

// get loads an operation; lock takes the row lock for a change.
func get(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (Operation, error) {
	q := `SELECT ` + columns + ` FROM platform.operation WHERE id = $1`
	if lock {
		q += ` FOR UPDATE`
	}
	o, err := scan(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return o, problem.NotFoundOf("operation")
	}
	if err != nil {
		return o, fmt.Errorf("operations: read operation %s: %w", id, err)
	}
	return o, nil
}

// filter selects operations for a list.
type filter struct {
	Status, Kind string
	Ascending    bool
	After        uuid.UUID // cursor: the last id of the previous page
	Limit        int
}

// list orders by id: UUIDv7 ids are time-ordered, so this is creation order
// and every page is an index range scan on the primary key.
func list(ctx context.Context, tx pgx.Tx, f filter) ([]Operation, error) {
	cmp, dir := "<", "DESC"
	if f.Ascending {
		cmp, dir = ">", "ASC"
	}
	q := `SELECT ` + columns + ` FROM platform.operation
		WHERE ($1 = '' OR status = $1) AND ($2 = '' OR kind = $2) AND ($3::uuid IS NULL OR id ` + cmp + ` $3)
		ORDER BY id ` + dir + ` LIMIT $4`
	var after *uuid.UUID
	if f.After != uuid.Nil {
		after = &f.After
	}
	rows, _ := tx.Query(ctx, q, pagination.PlanPerCall, f.Status, f.Kind, after, f.Limit)
	ops, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Operation, error) { return scan(r) })
	if err != nil {
		return nil, fmt.Errorf("operations: list operations: %w", err)
	}
	return ops, nil
}

// cancel moves a running or queued operation to cancelled and publishes its
// completion.
func cancel(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o Operation) (Operation, error) {
	if !o.Cancellable() {
		return o, problem.Conflict("platform.operation_not_cancellable", "The operation has already "+o.Status+".")
	}
	updated, err := scan(tx.QueryRow(ctx, `UPDATE platform.operation SET status = 'cancelled', version = version + 1,
		updated_by = $2 WHERE id = $1 RETURNING `+columns, o.ID, p.ID))
	if err != nil {
		return o, fmt.Errorf("operations: cancel operation %s: %w", o.ID, err)
	}
	if _, err := outbox.Add(ctx, completedEvent(updated)); err != nil {
		return o, err
	}
	return updated, nil
}

// Cancel cancels a queued or running operation in the request's
// transaction, under its row lock, and publishes its completion, as
// cancelOperation does: for the context whose resource the operation
// works on, which cancels the two together (an agent run, ADR-0086), so
// the resource is never left waiting on an operation already cancelled.
// One that has finished is 409 platform.operation_not_cancellable.
func Cancel(ctx context.Context, id uuid.UUID) (Operation, error) {
	tx, p, err := request(ctx)
	if err != nil {
		return Operation{}, err
	}
	o, err := get(ctx, tx, id, true)
	if err != nil {
		return Operation{}, err
	}
	return cancel(ctx, tx, p, o)
}

// completedEvent is OperationCompleted (api/asyncapi.yaml).
func completedEvent(o Operation) outbox.Event {
	var errPayload any
	if o.Error != nil {
		var pr struct {
			Code   string `json:"code"`
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(o.Error, &pr) // stored by the platform as a problem document
		errPayload = map[string]string{"code": pr.Code, "message": pr.Detail}
	}
	return outbox.Event{
		Context: "platform", Name: "operation_completed", AggregateType: "platform.operation", AggregateID: o.ID,
		Payload: map[string]any{
			"operation_id": o.ID, "kind": o.Kind, "status": o.Status, "resource": o.Resource,
			"progress": map[string]any{"done": o.ProgressDone, "total": o.ProgressTotal},
			"error":    errPayload,
		},
	}
}

// Succeed completes an operation whose work finished within the request
// that started it: status succeeded, the resource it produced (a path such
// as /v1/supplier-invoices/{id}) and its result.
func Succeed(ctx context.Context, id uuid.UUID, resource string, result any) (Operation, error) {
	body, err := json.Marshal(result)
	if err != nil {
		return Operation{}, fmt.Errorf("operations: result: %w", err)
	}
	return finish(ctx, `status = 'succeeded', resource = $2, result = $3`, id, resource, body)
}

// Fail completes an operation whose work could not be done, with the
// problem that stopped it.
func Fail(ctx context.Context, id uuid.UUID, p *problem.Problem) (Operation, error) {
	body, _ := json.Marshal(p) // a problem is strings, ints, field errors and their figures: it cannot fail
	return finish(ctx, `status = 'failed', error = $2`, id, body)
}

// finish sets a final status and publishes OperationCompleted; args follow
// the operation id from $2. Only a queued or running operation finishes: one
// already succeeded, failed or cancelled is a conflict (409
// platform.operation_finished) that changes nothing, so a worker finishing
// twice never overwrites the outcome or publishes a second completion.
func finish(ctx context.Context, set string, id uuid.UUID, args ...any) (Operation, error) {
	tx, p, err := request(ctx)
	if err != nil {
		return Operation{}, err
	}
	o, err := scan(tx.QueryRow(ctx, `UPDATE platform.operation SET `+set+fmt.Sprintf(`, version = version + 1, updated_by = $%d
		WHERE id = $1 AND status IN ('queued', 'running') RETURNING `, len(args)+2)+columns,
		append(append([]any{id}, args...), p.ID)...))
	if errors.Is(err, pgx.ErrNoRows) {
		return finished(ctx, tx, id)
	}
	if err != nil {
		return Operation{}, fmt.Errorf("operations: finish operation %s: %w", id, err)
	}
	if _, err := outbox.Add(ctx, completedEvent(o)); err != nil {
		return Operation{}, err
	}
	return o, nil
}

// finished answers a finish that matched no queued or running operation:
// the operation does not exist, or it has already finished.
func finished(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Operation, error) {
	o, err := get(ctx, tx, id, false)
	if err != nil {
		return Operation{}, err
	}
	return Operation{}, problem.Conflict("platform.operation_finished", "The operation has already "+o.Status+".")
}

// IsCancelled says whether an operation was cancelled, in the request's
// transaction: under its row lock with lock, as it stands without. Work
// that stops at the boundaries of its steps asks it at the start of each
// step (a depreciation run, ADR-0057 §7). A step that may run long reads it
// without the lock, so a :cancel during the step commits at once rather
// than waiting out the transactions' lock timeout; the cancellation takes
// effect at the next boundary, and the step under way is never cut off
// half done. A step that finishes the operation reads it under the lock,
// so a :cancel cannot slip in between the read and the finish.
func IsCancelled(ctx context.Context, id uuid.UUID, lock bool) (bool, error) {
	tx, _, err := request(ctx)
	if err != nil {
		return false, err
	}
	o, err := get(ctx, tx, id, lock)
	return o.Status == Cancelled, err
}

// Begin moves a queued operation to running in the request's transaction,
// under its row lock: for the context whose resource the operation works
// on as that work is taken (an agent run claimed by its runner, ADR-0086
// S2), which holds its own row first. One no longer queued is 409
// platform.operation_not_queued and changes nothing.
func Begin(ctx context.Context, id uuid.UUID) error {
	tx, p, err := request(ctx)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE platform.operation SET status = 'running', version = version + 1, updated_by = $2
		WHERE id = $1 AND status = 'queued'`, id, p.ID)
	if err != nil {
		return fmt.Errorf("operations: begin operation %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		o, err := get(ctx, tx, id, false)
		if err != nil {
			return err
		}
		return problem.Conflict("platform.operation_not_queued", "The operation is "+o.Status+"; only a queued operation begins.")
	}
	return nil
}

// Report records the progress of a queued or running operation. One that
// has finished is left alone: progress reported late, by a worker still
// busy after a cancellation, never brings it back to running.
func Report(ctx context.Context, id uuid.UUID, done, total int64) error {
	tx, p, err := request(ctx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE platform.operation SET status = 'running', progress_done = $2, progress_total = $3, version = version + 1,
		updated_by = $4 WHERE id = $1 AND status IN ('queued', 'running')`, id, done, total, p.ID); err != nil {
		return fmt.Errorf("operations: report progress of operation %s: %w", id, err)
	}
	return nil
}
