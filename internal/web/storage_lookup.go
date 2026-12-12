package web

import (
	"context"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The plants and storage locations the Stock and supply screens offer
// and look up (batch 120 integration, ADR-0085 As built): listOrgUnits
// filters by kind and status but by neither a parent nor a company's
// plant, so one page of the units (maxOrgUnits, by code) is read and a
// plant's storage locations are kept by their parent here. A company's
// units with their codes are orgUnits' (orderform_lookup.go).

// orgUnitsBy reads one page of the org units of a kind and a status
// (either may be empty: every one), by code, for a person who may read
// them. Else why not: refused, or the lookup's failure (logged by its
// operation, status and code alone).
func (s *Server) orgUnitsBy(ctx context.Context, m me, kind, status string) ([]gen.OrgUnit, i18n.Key) {
	if !m.may(permReadCompanies) {
		return nil, i18n.EntryLookupRefused
	}
	params := gen.ListOrgUnitsParams{PageSize: gen.NewOptInt32(maxOrgUnits), OrderBy: gen.NewOptString("code")}
	if kind != "" {
		params.Kind = gen.NewOptString(kind)
	}
	if status != "" {
		params.Status = gen.NewOptString(status)
	}
	res, err := s.API.ListOrgUnits(ctx, params)
	page, ok := res.(*gen.OrgUnitPage)
	if !ok {
		return nil, s.lookupUnread(ctx, "listOrgUnits", res, err)
	}
	return page.Items, ""
}

// unitsOfKind are the org units of a kind, of every status; nil when
// they could not be read (a filter or a form then offers none).
func (s *Server) unitsOfKind(ctx context.Context, m me, kind string) []gen.OrgUnit {
	units, _ := s.orgUnitsBy(ctx, m, kind, "") // why not is logged; the caller offers nothing
	return units
}

// plantsOf are the plants the person may see.
func (s *Server) plantsOf(ctx context.Context, m me) []gen.OrgUnit {
	return s.unitsOfKind(ctx, m, "plant")
}

// storageLocationsOf are the storage locations the person may see.
func (s *Server) storageLocationsOf(ctx context.Context, m me) []gen.OrgUnit {
	return s.unitsOfKind(ctx, m, "storage_location")
}

// unitsUnder are the units whose parent is the plant, in their order.
func unitsUnder(units []gen.OrgUnit, plant uuid.UUID) []gen.OrgUnit {
	var out []gen.OrgUnit
	for _, u := range units {
		if parent, ok := u.ParentID.Get(); ok && parent == plant {
			out = append(out, u)
		}
	}
	return out
}

// unitOptions are units to choose by code and name, the chosen one
// (by id) marked.
func unitOptions(units []gen.OrgUnit, chosen string) []ui.Option {
	out := make([]ui.Option, 0, len(units))
	for _, u := range units {
		out = append(out, ui.Option{Value: u.ID.String(), Text: codeName(u.Code, u.Name), Selected: u.ID.String() == chosen})
	}
	return out
}
