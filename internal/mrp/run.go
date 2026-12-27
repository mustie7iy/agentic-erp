package mrp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Planning runs (ADR-0084 §3): a run of one plant is written queued with
// its Operation by the request, and carried out by the workflows context
// (or its in-process runner) through PlanRun, FailRun and UnfinishedRuns.

// Run is a stored planning run with its lines and the proposals it
// replaced: started to count the approved S&OP plan as demand
// (SopPlanDemand), the version it counts, by id and number, when its
// company had one (plandemand.go).
type Run struct {
	ID, LegalEntityID, PlantID, OperationID uuid.UUID
	Status                                  string
	RunDate                                 *time.Time
	Planned, Created, Replaced              *int32
	Error                                   *RunError
	SopPlanDemand                           bool
	SopPlanID                               *uuid.UUID
	SopPlanNumber                           *int32
	Version                                 int32
	CreatedAt, UpdatedAt                    time.Time
	CreatedBy, UpdatedBy                    uuid.UUID
	Lines                                   []Line
	Replacements                            []Replacement
}

// RunError is the problem that failed a run.
type RunError struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// Line is what a run counted and proposed of a material, in its base
// unit (Unit), as plain decimals: the lot sizing procedure it sized the
// shortage by, what it proposed (zero without a shortage) and in how
// many lots, the items of the requisition proposed; a period procedure's
// lots with the day each is needed by (Schedule, in item order; none for
// the other procedures, whose lots are needed by the run's day) and the
// plan's day they were dated by (PeriodLotDate, nil for the other
// procedures and on a line of a server before); and the
// receipts due after the first day the stock and the receipts due by
// then do not cover the demand, which could be brought forward to it
// (ReceiptsLate, nil when none is, dated.go); and the material's planned
// delivery time at the plant it dated the proposal back by, the day its
// first lot must be ordered by, and what of the proposal cannot arrive in
// time (PlannedDeliveryDays, OrderBy, ProposedLate, delivery.go; nil
// without one); on a run that read an S&OP plan, what the plan gave the
// material and what of it the run counted as demand (PlanQuantity,
// PlanDemand, plandemand.go; nil on the other runs); and the rescheduling
// it proposes for the material's dated receipts, by the plan's tolerance
// for pushing one out (Rescheduling, PushOutToleranceDays, reschedule.go;
// none and nil on a line of a server before).
type Line struct {
	MaterialID                                      uuid.UUID
	Unit                                            string
	ReorderPoint, Demand, Stock, Receipts, Shortage string
	LotSize, Proposed                               string
	Lots                                            *int32
	RequisitionID                                   *uuid.UUID
	RequisitionNumber                               *string
	ReceiptsLate, PeriodLotDate                     *string
	PlannedDeliveryDays                             *int32
	OrderBy                                         *time.Time
	ProposedLate                                    *string
	PlanQuantity, PlanDemand                        *string
	Schedule                                        []LotDue
	PushOutToleranceDays                            *int32
	Rescheduling                                    []Reschedule
}

// LotDue is a lot a run proposed by period: its quantity in the line's
// unit, as a plain decimal, the day it is needed by and, on a line dated
// back by a planned delivery time, the day it must be ordered by.
type LotDue struct {
	Quantity string
	NeededBy time.Time
	OrderBy  *time.Time
}

// Replacement is an earlier run's proposal a run cancelled.
type Replacement struct {
	RequisitionID, MaterialID uuid.UUID
	RequisitionNumber         string
}

// runPath is a run's resource path.
func runPath(id uuid.UUID) string { return "/v1/mrp-runs/" + id.String() }

const runSelect = `SELECT id, legal_entity_id, plant_id, operation_id, status, run_date, materials_planned, proposals_created, proposals_replaced,
		error, sop_plan_demand, sop_plan_id, (SELECT s.number FROM mrp.sop_plan s WHERE s.tenant_id = run.tenant_id AND s.id = run.sop_plan_id),
		version, created_at, updated_at, created_by, updated_by
	FROM mrp.run`

func scanRun(row pgx.Row) (Run, error) {
	var r Run
	var failure []byte
	err := row.Scan(&r.ID, &r.LegalEntityID, &r.PlantID, &r.OperationID, &r.Status, &r.RunDate, &r.Planned, &r.Created, &r.Replaced, &failure,
		&r.SopPlanDemand, &r.SopPlanID, &r.SopPlanNumber, &r.Version, &r.CreatedAt, &r.UpdatedAt, &r.CreatedBy, &r.UpdatedBy)
	if err == nil && failure != nil {
		r.Error = &RunError{}
		// FailRun wrote it from a RunError; a document that does not
		// decode shows as empty rather than failing the read.
		_ = json.Unmarshal(failure, r.Error)
	}
	return r, errs.Wrapf(err, "scan planning run")
}

// RunInput is a run as a request starts it: of the plant, counting the
// approved S&OP plan as demand with SopPlanDemand.
type RunInput struct {
	PlantID       uuid.UUID
	SopPlanDemand bool
}

// StartRun queues a run of the plant planning by its orders alone
// (StartPlanRun).
func (e *Endpoints) StartRun(ctx context.Context, plantID uuid.UUID) (gen.Operation, error) {
	return e.StartPlanRun(ctx, RunInput{PlantID: plantID})
}

// StartPlanRun queues a run of the plant with its Operation: an active
// plant of a company the caller may act in, with no run of it queued (409
// mrp.run_in_progress naming it); with SopPlanDemand it names the version
// of the company's S&OP plan fixed last, if any (approvedPlan; 409
// mrp.sop_plan_not_split for one reviewed before reviews kept their
// splits). Audited.
func (e *Endpoints) StartPlanRun(ctx context.Context, in RunInput) (gen.Operation, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return gen.Operation{}, err
	}
	plant, le, err := e.plant(ctx, in.PlantID, "plant_id")
	if err != nil {
		return gen.Operation{}, err
	}
	var other uuid.UUID
	switch err := tx.QueryRow(ctx, `SELECT id FROM mrp.run WHERE plant_id = $1 AND status = 'queued'`, plant.ID).Scan(&other); {
	case err == nil:
		return gen.Operation{}, problem.Conflict("mrp.run_in_progress", fmt.Sprintf("Planning run %s of plant %s is queued; one run of a plant "+
			"is queued at a time.", runPath(other), plant.Code))
	case !errors.Is(err, pgx.ErrNoRows):
		return gen.Operation{}, fmt.Errorf("mrp: queued runs of plant %s: %w", plant.Code, err)
	}
	var sop *sopRef
	if in.SopPlanDemand {
		if sop, err = approvedPlan(ctx, tx, le); err != nil {
			return gen.Operation{}, err
		}
	}
	id := uuid.Must(uuid.NewV7())
	op, err := e.Runs.Start(ctx, runPath(id), map[string]any{"plant_id": plant.ID, "sop_plan_demand": in.SopPlanDemand})
	if err != nil {
		return gen.Operation{}, fmt.Errorf("mrp: operation of planning run %s: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO mrp.run (tenant_id, id, legal_entity_id, plant_id, operation_id, sop_plan_demand, sop_plan_id, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)`, p.TenantID, id, le.ID, plant.ID, op.ID, in.SopPlanDemand, sop.id(), p.ID); err != nil {
		return gen.Operation{}, fmt.Errorf("mrp: queue planning run of plant %s: %w", plant.Code, err)
	}
	return op, audit.Record(ctx, "mrp.run.start", "mrp.run", id, map[string]any{"plant_id": plant.ID, "plant_code": plant.Code,
		"company_code": le.Code, "operation_id": op.ID, "sop_plan_demand": in.SopPlanDemand, "sop_plan_id": sop.id(), "sop_plan_number": sop.number()})
}

// readRun reads a run of a company the caller may act in with its lines
// and replacements; any other is not found.
func readRun(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Run, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return Run{}, err
	}
	r, err := scanRun(tx.QueryRow(ctx, runSelect+` WHERE id = $1`, id))
	if err = authz.Visible(err, access, r.LegalEntityID, problem.NotFoundOf("planning run"), "mrp: planning run %s", id); err != nil {
		return Run{}, err
	}
	runs := []Run{r}
	if err := withDetails(ctx, tx, runs); err != nil {
		return Run{}, err
	}
	return runs[0], nil
}

// withDetails reads the runs' lines, by material, each with its lots and
// rescheduling proposals, and replacements, by requisition number, into
// them. A line's lots and proposals are read
// in the statement that reads the line, so they are always those of
// the lines the read holds: read in a statement of their own at READ
// COMMITTED, a run completed between the two gave lots of lines the read
// did not hold (a 500). getMrpRun and listMrpRuns read
// at REPEATABLE READ besides (x-snapshot), so the run, its lines and its
// replacements are of one database state too.
func withDetails(ctx context.Context, tx pgx.Tx, runs []Run) error {
	ids := make([]uuid.UUID, len(runs))
	at := make(map[uuid.UUID]*Run, len(runs))
	for i := range runs {
		ids[i], at[runs[i].ID] = runs[i].ID, &runs[i]
	}
	rows, _ := tx.Query(ctx, `SELECT l.run_id, l.material_id, l.uom_code, trim_scale(l.reorder_point)::text, trim_scale(l.demand)::text,
			trim_scale(l.stock)::text, trim_scale(l.receipts)::text, trim_scale(l.shortage)::text, l.requisition_id, l.requisition_number, l.lot_size,
			-- a line of a server before lot sizing proposed its shortage in one lot (000486)
			trim_scale(COALESCE(l.proposed, l.shortage))::text, CASE WHEN l.requisition_id IS NOT NULL THEN COALESCE(l.lots, 1) END,
			trim_scale(l.receipts_late)::text, l.period_lot_date, l.planned_delivery_days, l.order_by, trim_scale(l.proposed_late)::text,
			trim_scale(l.plan_quantity)::text, trim_scale(l.plan_demand)::text,
			ARRAY(SELECT trim_scale(x.quantity)::text FROM mrp.run_line_lot x WHERE x.tenant_id = l.tenant_id AND x.run_id = l.run_id
				AND x.material_id = l.material_id ORDER BY x.lot_no),
			ARRAY(SELECT x.needed_by FROM mrp.run_line_lot x WHERE x.tenant_id = l.tenant_id AND x.run_id = l.run_id
				AND x.material_id = l.material_id ORDER BY x.lot_no),
			ARRAY(SELECT x.order_by FROM mrp.run_line_lot x WHERE x.tenant_id = l.tenant_id AND x.run_id = l.run_id
				AND x.material_id = l.material_id ORDER BY x.lot_no),
			l.push_out_tolerance_days, `+reschedulingSQL+`
		FROM mrp.run_line l WHERE l.run_id = ANY($1) ORDER BY l.run_id, l.material_id`, ids)
	var run uuid.UUID
	var l Line
	var quantities []string
	var days []time.Time
	var orderBy []*time.Time
	if _, err := pgx.ForEachRow(rows, []any{&run, &l.MaterialID, &l.Unit, &l.ReorderPoint, &l.Demand, &l.Stock, &l.Receipts, &l.Shortage,
		&l.RequisitionID, &l.RequisitionNumber, &l.LotSize, &l.Proposed, &l.Lots, &l.ReceiptsLate, &l.PeriodLotDate, &l.PlannedDeliveryDays, &l.OrderBy,
		&l.ProposedLate, &l.PlanQuantity, &l.PlanDemand, &quantities, &days, &orderBy, &l.PushOutToleranceDays, &l.Rescheduling}, func() error {
		l.Schedule = nil
		for i, q := range quantities { // the three arrays are of the same lots, in lot order
			l.Schedule = append(l.Schedule, LotDue{Quantity: q, NeededBy: days[i], OrderBy: orderBy[i]})
		}
		at[run].Lines = append(at[run].Lines, l)
		// pgx scans the next row's into the pointers the line just kept holds
		l.RequisitionID, l.RequisitionNumber, l.Lots, l.ReceiptsLate, l.PeriodLotDate = nil, nil, nil, nil, nil
		l.PlannedDeliveryDays, l.OrderBy, l.ProposedLate, l.PlanQuantity, l.PlanDemand = nil, nil, nil, nil, nil
		l.PushOutToleranceDays, l.Rescheduling = nil, nil
		return nil
	}); err != nil {
		return fmt.Errorf("mrp: lines of %d planning runs: %w", len(runs), err)
	}
	rows, _ = tx.Query(ctx, `SELECT replaced_by_run_id, requisition_id, material_id, requisition_number FROM mrp.proposal
		WHERE replaced_by_run_id = ANY($1) ORDER BY replaced_by_run_id, requisition_number`, ids)
	var x Replacement
	_, err := pgx.ForEachRow(rows, []any{&run, &x.RequisitionID, &x.MaterialID, &x.RequisitionNumber}, func() error {
		at[run].Replacements = append(at[run].Replacements, x)
		return nil
	})
	return errs.Wrapf(err, "mrp: proposals replaced by %d planning runs", len(runs))
}
