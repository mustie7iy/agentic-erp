package materials

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// massRefs is what mass changes name by id, as their consumer reads it:
// the plants whose status they set, by code and name, with their
// companies, of the companies the caller may act in.
type massRefs struct {
	companies map[uuid.UUID]tenancy.Entity
	units     map[uuid.UUID]tenancy.Unit
	access    authz.Access
}

// massReferences reads the plants the mass changes set a status at and
// their companies.
func (e *Endpoints) massReferences(ctx context.Context, cs []MassChange) (massRefs, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return massRefs{}, fmt.Errorf("materials: company access for material mass changes: %w", err)
	}
	var plants []uuid.UUID
	for _, c := range cs {
		if c.Requested.Plant != nil {
			plants = append(plants, c.Requested.Plant.PlantID)
		}
	}
	units, err := e.LegalEntities.OrgUnits(ctx, plants)
	if err != nil {
		return massRefs{}, fmt.Errorf("materials: the plants of %d mass changes: %w", len(cs), err)
	}
	var companies []uuid.UUID
	for _, u := range units {
		if access.Allows(u.LegalEntityID) {
			companies = append(companies, u.LegalEntityID)
		}
	}
	les, _, err := e.lookup(ctx, companies, nil)
	if err != nil {
		return massRefs{}, err
	}
	return massRefs{companies: les, units: units, access: access}, nil
}

// massAPI is a mass change as the API gives it; the plant whose status it
// sets is shown when the caller may act in its company.
func massAPI(c MassChange, refs massRefs) gen.MaterialMassChange {
	unchanged := make([]gen.MaterialMassChangeMaterial, len(c.Requested.Unchanged))
	for i, u := range c.Requested.Unchanged {
		unchanged[i] = gen.MaterialMassChangeMaterial{MaterialID: u.MaterialID, MaterialNumber: u.Number}
	}
	out := gen.MaterialMassChange{ID: c.ID, Version: c.Version, CreatedAt: c.CreatedAt, CreatedBy: c.CreatedBy, UpdatedAt: c.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(c.UpdatedBy), Number: c.Number, Status: c.Status, MaterialGroup: apitypes.OptString(c.Requested.Group),
		Reason: c.Reason, MaterialsChanged: c.MaterialsChanged, Unchanged: unchanged, WorkflowRequestID: apitypes.OptUUID(c.WorkflowRequestID),
		RequestedBy: c.RequestedBy}
	if ps := c.Requested.Plant; ps != nil {
		if u, ok := refs.units[ps.PlantID]; ok && refs.access.Allows(u.LegalEntityID) {
			out.PlantStatus = gen.NewOptMaterialMassChangePlant(gen.MaterialMassChangePlant{PlantID: ps.PlantID, PlantCode: u.Code, PlantName: u.Name,
				LegalEntityID: u.LegalEntityID, CompanyCode: refs.companies[u.LegalEntityID].Code, Status: apitypes.OptText(ps.Status),
				StatusValidFrom: optDay(ps.ValidFrom)})
		}
	}
	if c.AppliedAt != nil {
		out.AppliedAt = gen.NewOptDateTime(*c.AppliedAt)
	}
	return out
}

// oneMass is a single mass change as the API gives it, with its ETag.
func (e *Endpoints) oneMass(ctx context.Context, c MassChange) (gen.MaterialMassChange, gen.OptString, error) {
	refs, err := e.massReferences(ctx, []MassChange{c})
	if err != nil {
		return gen.MaterialMassChange{}, gen.OptString{}, err
	}
	return massAPI(c, refs), gen.NewOptString(etag.Format(c.Version)), nil
}

// CreateMaterialMassChange implements POST /v1/material-mass-changes.
func (e *Endpoints) CreateMaterialMassChange(ctx context.Context, req *gen.MaterialMassChangeCreate, _ gen.CreateMaterialMassChangeParams) (
	gen.CreateMaterialMassChangeRes, error) {
	in := MassInput{Materials: req.MaterialIds, Group: apitypes.Ptr[string](req.MaterialGroup), Reason: req.Reason.Value}
	if ps, ok := req.PlantStatus.Get(); ok {
		in.Plant = &MassPlantStatus{PlantID: ps.PlantID, Status: ps.Status.Value, ValidFrom: dayText(ps.StatusValidFrom)}
	}
	c, err := e.RequestMass(ctx, in)
	if err != nil {
		return nil, err
	}
	out, tag, err := e.oneMass(ctx, c)
	if err != nil {
		return nil, err
	}
	return &gen.MaterialMassChangeHeaders{ETag: tag, Location: gen.NewOptString("/v1/material-mass-changes/" + c.ID.String()), Response: out}, nil
}

// GetMaterialMassChange implements GET /v1/material-mass-changes/{id}.
func (e *Endpoints) GetMaterialMassChange(ctx context.Context, params gen.GetMaterialMassChangeParams) (gen.GetMaterialMassChangeRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	c, err := getMass(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	out, tag, err := e.oneMass(ctx, c)
	if err != nil {
		return nil, err
	}
	return &gen.GetMaterialMassChangeOKHeaders{ETag: tag, Response: out}, nil
}

var massSort = pagination.Sort{Default: "created_at", DefaultDesc: true, Fields: []pagination.Field{{Name: "created_at", Column: "created_at", Type: "timestamptz"}}}

// ListMaterialMassChanges implements GET /v1/material-mass-changes: the
// tenant's mass changes, newest first, filtered by status.
func (e *Endpoints) ListMaterialMassChanges(ctx context.Context, params gen.ListMaterialMassChangesParams) (gen.ListMaterialMassChangesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	ks, err := e.Pages.Keyset(massSort, "listMaterialMassChanges|"+params.Status.Value, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("materials: page of material mass changes: %w", err)
	}
	query, args := ks.SQL(`SELECT `+massColumns+` FROM materials.material_mass_change WHERE ($1 = '' OR status = $1)`, []any{params.Status.Value})
	rows, _ := tx.Query(ctx, query, args...)
	cs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (MassChange, error) { return scanMass(r) })
	if err != nil {
		return nil, fmt.Errorf("materials: list material mass changes: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, cs, func(c MassChange) (string, uuid.UUID) { return pagination.Instant(c.CreatedAt), c.ID },
		func(page []MassChange) (massRefs, error) { return e.massReferences(ctx, page) }, massAPI)
	if err != nil {
		return nil, err
	}
	return &gen.MaterialMassChangePage{Items: items, NextPageToken: next}, nil
}
