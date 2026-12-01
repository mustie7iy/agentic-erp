package collections

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// CollectorPermission is what a collector works a company's worklist with:
// recording promises to pay and contacts (T76f, T76g). A customer is
// assigned only to a person who may use it in the company (T76j).
const CollectorPermission = "collections.worklist.write"

// The statuses of a collector assignment (T76j): AssignmentActive, the
// collector works the customer; AssignmentRemoved, removed, kept as a
// record.
const (
	AssignmentActive  = "active"
	AssignmentRemoved = "removed"
)

func init() {
	// A second assignment in force of a customer in a company, whether it
	// comes after the first or races it (migration 000527).
	problem.RegisterConstraint("collector_assignment_one_in_force", errCustomerAssigned)
}

func errCustomerAssigned() *problem.Problem {
	return problem.Conflict("collections.customer_assigned", "The customer is assigned to a collector in the company already: a customer has one "+
		"collector at a time, so the assignment in force (listCollectorAssignments?customer_id=&status=active) is removed first.")
}

// Assignment is a row of collections.collector_assignment (ADR-0065 As
// built, T76j): a company's customer is worked by the collector, a
// person named by id alone, until the assignment is removed (RemovedAt,
// RemovedBy). CustomerNumber is the customer's when it was assigned.
type Assignment struct {
	ID             uuid.UUID
	LegalEntityID  uuid.UUID
	CustomerID     uuid.UUID
	CustomerNumber string
	CollectorID    uuid.UUID
	RemovedAt      *time.Time
	RemovedBy      *uuid.UUID
	Version        int32
	CreatedAt      time.Time
	CreatedBy      uuid.UUID
	UpdatedAt      time.Time
	UpdatedBy      uuid.UUID
}

// Status is AssignmentRemoved for a removed assignment, AssignmentActive
// otherwise.
func (a Assignment) Status() string {
	if a.RemovedAt != nil {
		return AssignmentRemoved
	}
	return AssignmentActive
}

const assignmentSelect = `SELECT a.id, a.legal_entity_id, a.customer_id, a.customer_number, a.collector_id, a.removed_at, a.removed_by, a.version,
		a.created_at, a.created_by, a.updated_at, a.updated_by
	FROM collections.collector_assignment a`

func scanAssignment(row pgx.Row) (Assignment, error) {
	var a Assignment
	err := row.Scan(&a.ID, &a.LegalEntityID, &a.CustomerID, &a.CustomerNumber, &a.CollectorID, &a.RemovedAt, &a.RemovedBy, &a.Version,
		&a.CreatedAt, &a.CreatedBy, &a.UpdatedAt, &a.UpdatedBy)
	return a, errs.Wrapf(err, "scan collector assignment")
}

// readAssignment reads an assignment of a legal entity the caller may act
// in, under its row lock when forUpdate (ADR-0008); another company's is
// not found, so ids cannot be probed (04 §4.9).
func readAssignment(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (Assignment, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return Assignment{}, fmt.Errorf("collections: company access for collector assignment %s: %w", id, err)
	}
	q := assignmentSelect + ` WHERE a.id = $1`
	if forUpdate {
		q += ` FOR UPDATE OF a`
	}
	a, err := scanAssignment(tx.QueryRow(ctx, q, id))
	if err := authz.Visible(err, access, a.LegalEntityID, problem.NotFoundOf("collector assignment"), "collections: read collector assignment %s",
		id); err != nil {
		return Assignment{}, err
	}
	return a, nil
}

// GetAssignment returns a collector assignment of a legal entity the
// caller may act in.
func GetAssignment(ctx context.Context, id uuid.UUID) (Assignment, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Assignment{}, err
	}
	return readAssignment(ctx, tx, id, false)
}

// AssignmentInput is a collector assignment as a client makes it.
type AssignmentInput struct {
	LegalEntityID uuid.UUID
	CustomerID    uuid.UUID
	CollectorID   uuid.UUID
}

// Assign assigns a customer of a company the caller may act in to a
// collector (ADR-0065 As built, T76j): the customer is a business partner
// of the tenant, the collector an active person who may act in the
// company and use CollectorPermission (collectorAssignable). A customer
// with an assignment in force is refused by the database, 409
// collections.customer_assigned. The audit record is written in the
// request's transaction; nothing is posted and no event is published:
// the assignment changes nothing outside the context.
func (e *Endpoints) Assign(ctx context.Context, in AssignmentInput) (Assignment, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Assignment{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return Assignment{}, fmt.Errorf("collections: company access: %w", err)
	}
	le, err := tenancy.Accessible(ctx, e.LegalEntities, access, in.LegalEntityID, "legal_entity_id")
	if err != nil {
		return Assignment{}, fmt.Errorf("collections: legal entity of a collector assignment: %w", err)
	}
	number, err := e.namedCustomer(ctx, in.CustomerID)
	if err != nil {
		return Assignment{}, err
	}
	if err := collectorAssignable(ctx, in.CollectorID, le); err != nil {
		return Assignment{}, err
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO collections.collector_assignment (tenant_id, id, legal_entity_id, customer_id, customer_number, collector_id,
			created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7)`, p.TenantID, id, le.ID, in.CustomerID, number, in.CollectorID, p.ID); err != nil {
		return Assignment{}, fmt.Errorf("collections: assign customer %s to a collector: %w", in.CustomerID, err)
	}
	a, err := readAssignment(ctx, tx, id, false)
	if err != nil {
		return Assignment{}, err
	}
	return a, recordAssignment(ctx, "collections.collector_assignment.assign", a)
}

// collectorAssignable refuses a collector who is not an active person of
// the tenant who may act in the company and use CollectorPermission: a
// customer is people's work, and someone who could not record a contact
// or a promise could not work it.
func collectorAssignable(ctx context.Context, collector uuid.UUID, le tenancy.Entity) error {
	a, err := authz.AssignableWith(ctx, collector, le.ID, CollectorPermission)
	if err != nil {
		return fmt.Errorf("collections: collector %s: %w", collector, err)
	}
	var want string
	switch a {
	case authz.Assignable:
		return nil
	case authz.NoCompanyAccess:
		want = "a person with access to company " + le.Code
	case authz.LacksPermission:
		want = "a person who may use " + CollectorPermission
	default:
		want = "an active person of the tenant"
	}
	return problem.Unprocessable("collections.collector_invalid", "A customer is assigned to a collector who is an active person of the tenant, "+
		"may act in the company and may use "+CollectorPermission+", not to an agent, a service, a blocked or an unknown principal, or a person "+
		"without the company's access or the permission.", problem.FieldError{Field: "collector_id", Code: "invalid", Message: want})
}

// RemoveAssignment removes an assignment in force once, with the
// caller's version of it (ADR-0008): the assignment is read under its row
// lock, its version compared, a removed one refused (409
// collections.assignment_removed), and the update is guarded by its being
// in force. The customer then has no collector until it is assigned again.
func (e *Endpoints) RemoveAssignment(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (Assignment, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Assignment{}, err
	}
	a, err := readAssignment(ctx, tx, id, true)
	if err != nil {
		return Assignment{}, err
	}
	if err := ifMatch(a.Version); err != nil {
		return Assignment{}, err
	}
	if a.RemovedAt != nil {
		return Assignment{}, problem.Conflict("collections.assignment_removed", "The collector assignment is removed already; an assignment is removed once.")
	}
	if _, err := tx.Exec(ctx, `UPDATE collections.collector_assignment SET removed_at = now(), removed_by = $2, version = version + 1, updated_by = $2
		WHERE id = $1 AND removed_at IS NULL`, id, p.ID); err != nil {
		return Assignment{}, fmt.Errorf("collections: remove collector assignment %s: %w", id, err)
	}
	if a, err = readAssignment(ctx, tx, id, false); err != nil {
		return Assignment{}, err
	}
	return a, recordAssignment(ctx, "collections.collector_assignment.remove", a)
}

// recordAssignment adds the audit record of an assignment's change, with
// its company, customer, collector (by id alone: no person's name is in
// the record) and status (ADR-0011). An assignment publishes no event:
// it changes nothing outside the context. Without events audit.Record
// fails only outside a unit of work, which reqctx.Request refused before.
func recordAssignment(ctx context.Context, action string, a Assignment) error {
	return audit.Record(ctx, action, "collections.collector_assignment", a.ID, map[string]any{"legal_entity_id": a.LegalEntityID,
		"customer_id": a.CustomerID, "collector_id": a.CollectorID, "status": a.Status()})
}

// collectorRef is a customer's collector as a read shows it: by id, with
// the name the identity context holds now, and whether the collector may
// still work the company's worklist (Active: authz.Holders); an
// assignment stays when its collector is deactivated later, flagged
// rather than moved, as an approval step stays on a role made inactive
// (ADR-0010 As built, the product owner on 2026-11-16).
type collectorRef struct {
	ID     uuid.UUID
	Name   string
	Active bool
}

// collectorsOf names the collectors of assignments of a company, once
// each, and judges whether each may still work its worklist.
func (e *Endpoints) collectorsOf(ctx context.Context, legalEntity uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]collectorRef, error) {
	if len(ids) == 0 {
		return nil, nil // a page whose customers have no collector asks nothing
	}
	names, err := idref.Resolve(ctx, e.People.PersonNames, ids, personRef)
	if err != nil {
		return nil, fmt.Errorf("collections: collectors of company %s: %w", legalEntity, err)
	}
	active, err := authz.Holders(ctx, ids, legalEntity, CollectorPermission)
	if err != nil {
		return nil, fmt.Errorf("collections: collectors of company %s: %w", legalEntity, err)
	}
	out := make(map[uuid.UUID]collectorRef, len(ids))
	for _, id := range ids {
		out[id] = collectorRef{ID: id, Name: names[id], Active: active[id]}
	}
	return out, nil
}

// assignedTo reads which customers of a company have an assignment in
// force, and to whom: of the customers named, or, with a collector, that
// collector's customers (over the indexes collector_assignment_one_in_force
// and collector_assignment_by_collector).
func assignedTo(ctx context.Context, tx pgx.Tx, legalEntity uuid.UUID, customers []uuid.UUID, collector *uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	// ForEachRow below returns the query's error.
	rows, _ := tx.Query(ctx, `SELECT customer_id, collector_id FROM collections.collector_assignment
		WHERE legal_entity_id = $1 AND removed_at IS NULL AND ($2::uuid[] IS NULL OR customer_id = ANY($2)) AND ($3::uuid IS NULL OR collector_id = $3)`,
		legalEntity, customers, collector)
	out := map[uuid.UUID]uuid.UUID{}
	var customer, assignee uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&customer, &assignee}, func() error {
		out[customer] = assignee
		return nil
	}); err != nil {
		return nil, fmt.Errorf("collections: collectors of customers of company %s: %w", legalEntity, err)
	}
	return out, nil
}

// collectorsOfPage is the collector of each of a page's customers that is
// assigned to one in the company.
func (e *Endpoints) collectorsOfPage(ctx context.Context, tx pgx.Tx, legalEntity uuid.UUID, customers []uuid.UUID) (map[uuid.UUID]collectorRef, error) {
	assigned, err := assignedTo(ctx, tx, legalEntity, customers, nil)
	if err != nil {
		return nil, err
	}
	ids := slices.Collect(maps.Values(assigned))
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	refs, err := e.collectorsOf(ctx, legalEntity, slices.Compact(ids))
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]collectorRef, len(assigned))
	for customer, collector := range assigned {
		out[customer] = refs[collector]
	}
	return out, nil
}
