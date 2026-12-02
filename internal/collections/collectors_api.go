package collections

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// assignmentRefs is what a page of assignments is shown with: their
// companies, customers and the people who removed them (caseRefs), and
// their collectors by company, as each company judges them.
type assignmentRefs struct {
	caseRefs
	collectors map[uuid.UUID]map[uuid.UUID]collectorRef
}

// assignmentRefs reads what the assignments name by id, once each.
func (e *Endpoints) assignmentRefs(ctx context.Context, assignments []Assignment) (assignmentRefs, error) {
	les, customers := make([]uuid.UUID, len(assignments)), make([]uuid.UUID, len(assignments))
	byCompany := map[uuid.UUID][]uuid.UUID{}
	for i, a := range assignments {
		les[i], customers[i] = a.LegalEntityID, a.CustomerID
		byCompany[a.LegalEntityID] = append(byCompany[a.LegalEntityID], a.CollectorID)
	}
	named, err := e.named(ctx, "collector assignments", les, customers, idref.Of(assignments, func(a Assignment) *uuid.UUID { return a.RemovedBy }))
	if err != nil {
		return assignmentRefs{}, err
	}
	out := assignmentRefs{caseRefs: named, collectors: make(map[uuid.UUID]map[uuid.UUID]collectorRef, len(byCompany))}
	for _, le := range slices.SortedFunc(maps.Keys(byCompany), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) {
		if out.collectors[le], err = e.collectorsOf(ctx, le, byCompany[le]); err != nil {
			return assignmentRefs{}, err
		}
	}
	return out, nil
}

// assignmentToAPI is an assignment as the API gives it: its company by
// code and name, its customer by number and name, its collector by name
// and whether the collector may still work the worklist, who removed it
// by name.
func assignmentToAPI(a Assignment, r assignmentRefs) gen.CollectorAssignment {
	le, collector := r.companies[a.LegalEntityID], r.collectors[a.LegalEntityID][a.CollectorID]
	out := gen.CollectorAssignment{ID: a.ID, Version: a.Version, CreatedAt: a.CreatedAt, CreatedBy: a.CreatedBy, UpdatedAt: a.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(a.UpdatedBy), LegalEntityID: a.LegalEntityID, CompanyCode: le.Code, CompanyName: le.Name, CustomerID: a.CustomerID,
		CustomerNumber: a.CustomerNumber, CustomerName: r.customers[a.CustomerID].Name, CollectorID: a.CollectorID, CollectorName: collector.Name,
		CollectorActive: collector.Active, Status: a.Status(), RemovedAt: apitypes.OptDateTime(a.RemovedAt), RemovedBy: apitypes.OptUUID(a.RemovedBy)}
	if a.RemovedBy != nil {
		out.RemovedByName.SetTo(r.people[*a.RemovedBy])
	}
	return out
}

// shownAssignment is an assignment as the API gives it, with what it
// names.
func (e *Endpoints) shownAssignment(ctx context.Context, a Assignment) (gen.CollectorAssignment, error) {
	r, err := e.assignmentRefs(ctx, []Assignment{a})
	if err != nil {
		return gen.CollectorAssignment{}, err
	}
	return assignmentToAPI(a, r), nil
}

// CreateCollectorAssignment implements POST /v1/collector-assignments.
func (e *Endpoints) CreateCollectorAssignment(ctx context.Context, req *gen.CollectorAssignmentCreate,
	_ gen.CreateCollectorAssignmentParams) (gen.CreateCollectorAssignmentRes, error) {
	a, err := e.Assign(ctx, AssignmentInput{LegalEntityID: req.LegalEntityID, CustomerID: req.CustomerID, CollectorID: req.CollectorID})
	if err != nil {
		return nil, err
	}
	out, err := e.shownAssignment(ctx, a)
	if err != nil {
		return nil, err
	}
	return &gen.CollectorAssignmentHeaders{ETag: gen.NewOptString(etag.Format(a.Version)),
		Location: gen.NewOptString("/v1/collector-assignments/" + a.ID.String()), Response: out}, nil
}

// GetCollectorAssignment implements GET /v1/collector-assignments/{id}.
func (e *Endpoints) GetCollectorAssignment(ctx context.Context, params gen.GetCollectorAssignmentParams) (gen.GetCollectorAssignmentRes, error) {
	a, err := GetAssignment(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, err := e.shownAssignment(ctx, a)
	if err != nil {
		return nil, err
	}
	return &gen.GetCollectorAssignmentOKHeaders{ETag: gen.NewOptString(etag.Format(a.Version)), Response: out}, nil
}

// RemoveCollectorAssignment implements POST
// /v1/collector-assignments/{id}:remove.
func (e *Endpoints) RemoveCollectorAssignment(ctx context.Context, params gen.RemoveCollectorAssignmentParams) (gen.RemoveCollectorAssignmentRes, error) {
	a, err := e.RemoveAssignment(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	out, err := e.shownAssignment(ctx, a)
	if err != nil {
		return nil, err
	}
	return &gen.RemoveCollectorAssignmentOKHeaders{ETag: gen.NewOptString(etag.Format(a.Version)), Response: out}, nil
}

var assignmentSort = pagination.Sort{Default: "created_at", DefaultDesc: true, Fields: []pagination.Field{
	{Name: "created_at", Column: "a.created_at", Type: "timestamptz"},
}}

// ListCollectorAssignments implements GET /v1/collector-assignments: the
// assignments of the companies the caller may act in, the latest first.
func (e *Endpoints) ListCollectorAssignments(ctx context.Context, params gen.ListCollectorAssignmentsParams) (gen.ListCollectorAssignmentsRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, customer := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.CustomerID)
	collector := apitypes.MeOrID(params.Collector, p.ID)
	scope := fmt.Sprintf("listCollectorAssignments|%s|%s|%s|%s", le, customer, collector, params.Status.Value)
	ks, err := e.Pages.Keyset(assignmentSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("collections: page of collector assignments: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("collections: company access for collector assignments: %w", err)
	}
	q, args := ks.SQL(assignmentSelect+` WHERE ($1 OR a.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR a.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR a.customer_id = $4) AND ($5::uuid IS NULL OR a.collector_id = $5)
		AND ($6 = '' OR ($6 = 'active' AND a.removed_at IS NULL) OR ($6 = 'removed' AND a.removed_at IS NOT NULL))`,
		[]any{access.All, access.IDs, le, customer, collector, params.Status.Value})
	rows, _ := tx.Query(ctx, q, args...)
	assignments, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Assignment, error) { return scanAssignment(r) })
	if err != nil {
		return nil, fmt.Errorf("collections: list collector assignments: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, assignments, func(a Assignment) (string, uuid.UUID) { return pagination.Instant(a.CreatedAt), a.ID },
		func(page []Assignment) (assignmentRefs, error) { return e.assignmentRefs(ctx, page) }, assignmentToAPI)
	if err != nil {
		return nil, err
	}
	return &gen.CollectorAssignmentPage{Items: items, NextPageToken: next}, nil
}
