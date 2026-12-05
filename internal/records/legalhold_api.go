package records

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	partnerctx "github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// holdRefs is what holds name by id, read once each: their partners,
// companies and the people who placed and released them.
type holdRefs struct {
	partners  map[uuid.UUID]partnerctx.Named
	companies map[uuid.UUID]tenancy.Entity
	people    map[uuid.UUID]string
}

// holdRefs reads what the holds name.
func (e *Endpoints) holdRefs(ctx context.Context, holds []Hold) (holdRefs, error) {
	r := holdRefs{companies: map[uuid.UUID]tenancy.Entity{}}
	var err error
	if r.partners, err = e.Partners.Names(ctx, idref.Of(holds, func(h Hold) *uuid.UUID { return h.PartnerID })); err != nil {
		return r, fmt.Errorf("records: partners of legal holds: %w", err)
	}
	for _, le := range idref.Of(holds, func(h Hold) *uuid.UUID { return h.LegalEntityID }) {
		entity, _, err := e.LegalEntities.Entity(ctx, le)
		if err != nil {
			return r, fmt.Errorf("records: company %s of a legal hold: %w", le, err)
		}
		r.companies[le] = entity
	}
	people := idref.Of(holds, func(h Hold) *uuid.UUID { return h.ReleasedBy })
	for _, h := range holds {
		people = append(people, h.CreatedBy)
	}
	if r.people, err = e.People.PersonNames(ctx, people); err != nil {
		return r, fmt.Errorf("records: people of legal holds: %w", err)
	}
	return r, nil
}

// holdToAPI is a hold as the API gives it: its partner by number and
// name, or its company by code and name, and its people by name.
func holdToAPI(h Hold, r holdRefs) gen.LegalHold {
	out := gen.LegalHold{ID: h.ID, Version: h.Version, CreatedAt: h.CreatedAt, CreatedBy: h.CreatedBy, UpdatedAt: h.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(h.UpdatedBy), Scope: h.Scope, PartnerID: apitypes.OptUUID(h.PartnerID), PartnerNumber: apitypes.OptString(h.PartnerNumber),
		LegalEntityID: apitypes.OptUUID(h.LegalEntityID), Reason: h.Reason, Status: h.Status(), CreatedByName: r.people[h.CreatedBy],
		ReleasedAt: apitypes.OptDateTime(h.ReleasedAt), ReleasedBy: apitypes.OptUUID(h.ReleasedBy), ReleaseReason: apitypes.OptString(h.ReleaseReason)}
	if h.PartnerID != nil {
		out.PartnerName.SetTo(r.partners[*h.PartnerID].Name)
	}
	if h.LegalEntityID != nil {
		le := r.companies[*h.LegalEntityID]
		out.CompanyCode.SetTo(le.Code)
		out.CompanyName.SetTo(le.Name)
		out.FiscalYear.SetTo(int32(*h.FiscalYear))
	}
	if h.ReleasedBy != nil {
		out.ReleasedByName.SetTo(r.people[*h.ReleasedBy])
	}
	return out
}

// shownHold is a hold as the API gives it, with what it names.
func (e *Endpoints) shownHold(ctx context.Context, h Hold) (gen.LegalHold, error) {
	r, err := e.holdRefs(ctx, []Hold{h})
	if err != nil {
		return gen.LegalHold{}, err
	}
	return holdToAPI(h, r), nil
}

// CreateLegalHold implements POST /v1/legal-holds.
func (e *Endpoints) CreateLegalHold(ctx context.Context, req *gen.LegalHoldCreate, _ gen.CreateLegalHoldParams) (gen.CreateLegalHoldRes, error) {
	in := HoldInput{Scope: req.Scope, PartnerID: apitypes.Ptr[uuid.UUID](req.PartnerID), LegalEntityID: apitypes.Ptr[uuid.UUID](req.LegalEntityID),
		Reason: req.Reason}
	if req.FiscalYear.Set {
		year := int16(req.FiscalYear.Value) // #nosec G115 -- the contract bounds the year to 1900-9999
		in.FiscalYear = &year
	}
	h, err := e.PlaceHold(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := e.shownHold(ctx, h)
	if err != nil {
		return nil, err
	}
	return &gen.LegalHoldHeaders{ETag: gen.NewOptString(etag.Format(h.Version)), Location: gen.NewOptString("/v1/legal-holds/" + h.ID.String()),
		Response: out}, nil
}

// GetLegalHold implements GET /v1/legal-holds/{id}.
func (e *Endpoints) GetLegalHold(ctx context.Context, params gen.GetLegalHoldParams) (gen.GetLegalHoldRes, error) {
	h, err := e.GetHold(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, err := e.shownHold(ctx, h)
	if err != nil {
		return nil, err
	}
	return &gen.GetLegalHoldOKHeaders{ETag: gen.NewOptString(etag.Format(h.Version)), Response: out}, nil
}

// ReleaseLegalHold implements POST /v1/legal-holds/{id}:release.
func (e *Endpoints) ReleaseLegalHold(ctx context.Context, req *gen.ReasonInput, params gen.ReleaseLegalHoldParams) (gen.ReleaseLegalHoldRes, error) {
	h, err := e.ReleaseHold(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	out, err := e.shownHold(ctx, h)
	if err != nil {
		return nil, err
	}
	return &gen.ReleaseLegalHoldOKHeaders{ETag: gen.NewOptString(etag.Format(h.Version)), Response: out}, nil
}

var holdSort = pagination.Sort{Default: "created_at", DefaultDesc: true, Fields: []pagination.Field{
	{Name: "created_at", Column: "created_at", Type: "timestamptz"},
}}

// ListLegalHolds implements GET /v1/legal-holds: the holds the caller may
// see (a partner's to a caller with access to all companies, a fiscal
// year's to one who may act in its company), the latest first.
func (e *Endpoints) ListLegalHolds(ctx context.Context, params gen.ListLegalHoldsParams) (gen.ListLegalHoldsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	partner, le := apitypes.Ptr[uuid.UUID](params.PartnerID), apitypes.Ptr[uuid.UUID](params.LegalEntityID)
	year := apitypes.Ptr[int32](params.FiscalYear)
	scope := fmt.Sprintf("listLegalHolds|%s|%s|%s|%s|%v", params.Scope.Value, params.Status.Value, partner, le, params.FiscalYear.Value)
	ks, err := e.Pages.Keyset(holdSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("records: page of legal holds: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("records: company access for legal holds: %w", err)
	}
	q, args := ks.SQL(`SELECT * FROM (`+holdSelect+`) h WHERE ($1 OR (scope = 'fiscal_year' AND legal_entity_id = ANY($2)))
		AND ($3 = '' OR scope = $3) AND ($4 = '' OR ($4 = 'active' AND released_at IS NULL) OR ($4 = 'released' AND released_at IS NOT NULL))
		AND ($5::uuid IS NULL OR partner_id = $5) AND ($6::uuid IS NULL OR legal_entity_id = $6) AND ($7::integer IS NULL OR fiscal_year = $7)`,
		[]any{access.All, access.IDs, params.Scope.Value, params.Status.Value, partner, le, year})
	rows, _ := tx.Query(ctx, q, args...)
	holds, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Hold, error) { return scanHold(r) })
	if err != nil {
		return nil, fmt.Errorf("records: list legal holds: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, holds, func(h Hold) (string, uuid.UUID) { return pagination.Instant(h.CreatedAt), h.ID },
		func(page []Hold) (holdRefs, error) { return e.holdRefs(ctx, page) }, holdToAPI)
	if err != nil {
		return nil, err
	}
	return &gen.LegalHoldPage{Items: items, NextPageToken: next}, nil
}
