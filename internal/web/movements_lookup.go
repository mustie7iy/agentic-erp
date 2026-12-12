package web

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// What the movement's form looks up. Its plants and storage locations are
// one page of every active org unit the person may see, read once for the
// suggestions and the send alike: listOrgUnits filters by neither a
// parent nor a code, so a storage location is found by its plant's id
// and its code among them, and a plant by its code (the API's plant codes
// are a company's: a code two companies use is said to be so, and its
// id, typed, is taken). The materials are found by their numbers and the
// cost center by its code in the plants' company, each with the order
// form's lookups (orderform_lookup.go, entry_lookup.go). A code not known
// is said on its field, a lookup that fails too, logged by its
// operation, status and code alone.

// movementOrgs are the active org units a page of listOrgUnits holds,
// and why they could not be read.
type movementOrgs struct {
	units []gen.OrgUnit
	err   i18n.Key
}

// movementOrgUnits reads the active org units the person may see.
func (s *Server) movementOrgUnits(ctx context.Context, m me) movementOrgs {
	if !m.may(permReadCompanies) {
		return movementOrgs{err: i18n.EntryLookupRefused}
	}
	res, err := s.API.ListOrgUnits(ctx, gen.ListOrgUnitsParams{Status: gen.NewOptString("active"), PageSize: gen.NewOptInt32(maxOrgUnits),
		OrderBy: gen.NewOptString("code")})
	page, ok := res.(*gen.OrgUnitPage)
	if !ok {
		return movementOrgs{err: s.lookupUnread(ctx, "listOrgUnits", res, err)}
	}
	return movementOrgs{units: page.Items}
}

// plant is the plant of the code (or the id typed), or why there is none:
// the units could not be read, none has the code, or two companies'
// plants have it.
func (o movementOrgs) plant(code string) (gen.OrgUnit, i18n.Key) {
	var found []gen.OrgUnit
	for _, u := range o.units {
		if u.Kind == "plant" && (strings.EqualFold(u.Code, code) || u.ID.String() == code) {
			found = append(found, u)
		}
	}
	switch {
	case len(found) == 1:
		return found[0], ""
	case len(found) > 1:
		return gen.OrgUnit{}, i18n.MovementPlantAmbiguous
	case o.err != "":
		return gen.OrgUnit{}, o.err
	}
	return gen.OrgUnit{}, i18n.MovementPlantUnknown
}

// location is the id of the plant's storage location of the code (or
// the id typed), or why there is none.
func (o movementOrgs) location(plant uuid.UUID, code string) (uuid.UUID, i18n.Key) {
	for _, u := range o.units {
		if u.Kind == "storage_location" && u.ParentID.Or(uuid.Nil) == plant && (strings.EqualFold(u.Code, code) || u.ID.String() == code) {
			return u.ID, ""
		}
	}
	if o.err != "" {
		return uuid.Nil, o.err
	}
	return uuid.Nil, i18n.MovementLocationUnknown
}

// resolveMovement looks up what the form names: each line's material,
// plant and storage location, then the header's cost center in the
// company of the lines' first plant and where a transfer is received,
// and completes the items, or says on each field what is not known.
func (s *Server) resolveMovement(ctx context.Context, t *movementTyped, orgs movementOrgs) {
	lk := &lookups{left: maxCodeLookups}
	seen := map[uuid.UUID]gen.Material{}
	numbers := make([]string, len(t.lines))
	for i, l := range t.lines {
		numbers[i] = l.v[ui.FieldMovementMaterial]
	}
	materials := lk.lookUp(numbers, book{more: true}, i18n.MovementMaterialUnknown, s.materialFinder(ctx, seen))
	var company uuid.UUID
	for i := range t.lines {
		l := &t.lines[i]
		l.material(materials[l.v[ui.FieldMovementMaterial]], seen)
		if plant := l.place(orgs); company == uuid.Nil {
			company = plant.LegalEntityID
		}
	}
	if t.errs[ui.FieldMovementCenter] == "" && t.v[ui.FieldMovementCenter] != "" && company != uuid.Nil {
		known, find := s.costCenters(ctx, company)
		code := t.v[ui.FieldMovementCenter]
		if f := lk.lookUp([]string{code}, known, i18n.MovementCenterUnknown, find)[code]; f.err != "" {
			t.fail(ui.FieldMovementCenter, f.err)
		} else {
			t.each(func(it *gen.MaterialDocumentItemInput) { it.CostCenterID = gen.NewOptUUID(f.id) })
		}
	}
	t.received(orgs)
	if reason := t.v[ui.FieldMovementReason]; reason != "" {
		t.each(func(it *gen.MaterialDocumentItemInput) { it.ReasonCode = gen.NewOptString(reason) })
	}
}

// each changes every line's item.
func (t *movementTyped) each(change func(*gen.MaterialDocumentItemInput)) {
	for i := range t.lines {
		change(&t.lines[i].item)
	}
}

// material sets the line's material as it was looked up, and its unit,
// where the line leaves it empty, the material's base unit (shown so when
// the form is rendered again); or says why there is none.
func (l *movementLine) material(f found, seen map[uuid.UUID]gen.Material) {
	if f.err != "" {
		l.fail(ui.FieldMovementMaterial, f.err)
		return
	}
	l.item.MaterialID = f.id
	if l.v[ui.FieldMovementUnit] == "" {
		l.v[ui.FieldMovementUnit] = seen[f.id].BaseUnit
		l.item.Quantity.Unit = seen[f.id].BaseUnit
	}
}

// place sets the line's plant and, under it, its storage location, by
// their codes, and gives the plant (none when it is not known).
func (l *movementLine) place(orgs movementOrgs) gen.OrgUnit {
	plant, why := orgs.plant(l.v[ui.FieldMovementPlant])
	if why != "" {
		l.fail(ui.FieldMovementPlant, why)
		return plant
	}
	l.item.PlantID = plant.ID
	location, why := orgs.location(plant.ID, l.v[ui.FieldMovementLocation])
	if why != "" {
		l.fail(ui.FieldMovementLocation, why)
	}
	l.item.StorageLocationID = location
	return plant
}

// received sets where a transfer is received: a transfer between plants
// at the plant typed and its storage location, one between storage
// locations at the storage location of each line's own plant; a code not
// known there is said on the header's field.
func (t *movementTyped) received(orgs movementOrgs) {
	asks := ui.MovementAsks(t.kind)
	if !asks.ToLocation {
		return
	}
	var to gen.OptUUID
	if asks.ToPlant {
		plant, why := orgs.plant(t.v[ui.FieldMovementToPlant])
		if why != "" {
			t.fail(ui.FieldMovementToPlant, why)
			return
		}
		to = gen.NewOptUUID(plant.ID)
	}
	for i := range t.lines {
		it := &t.lines[i].item
		location, why := orgs.location(to.Or(it.PlantID), t.v[ui.FieldMovementToLocation])
		if why != "" {
			t.fail(ui.FieldMovementToLocation, why)
			return
		}
		it.ToPlantID, it.ToStorageLocationID = to, gen.NewOptUUID(location)
	}
}

// movementLists are the form's suggestions, each list only for a person
// who may read it: a page of materials, the plants and storage
// locations, the units in use and, for a type that asks for one, a page
// of cost centers.
func (s *Server) movementLists(ctx context.Context, m me, kind string, orgs movementOrgs) ui.MovementLists {
	var l ui.MovementLists
	for _, mt := range s.materials(ctx, m) {
		l.Materials = append(l.Materials, option(mt.Number, mt.Description))
	}
	for _, u := range orgs.units {
		switch u.Kind {
		case "plant":
			l.Plants = append(l.Plants, option(u.Code, u.Name))
		case "storage_location":
			l.Locations = append(l.Locations, option(u.Code, u.Name))
		}
	}
	if list, ok := listed[*gen.UnitOfMeasureList](ctx, s, m, permReadMaterials, "listUnitsOfMeasure", func() (any, error) {
		return s.API.ListUnitsOfMeasure(ctx)
	}); ok {
		for _, u := range list.Items {
			if !u.Retired {
				l.Units = append(l.Units, option(u.Code, u.Name))
			}
		}
	}
	if !ui.MovementAsks(kind).Center {
		return l
	}
	if page, ok := listed[*gen.CostCenterPage](ctx, s, m, permReadCenters, "listCostCenters", func() (any, error) {
		return s.API.ListCostCenters(ctx, gen.ListCostCentersParams{Status: gen.NewOptString("active"), PageSize: gen.NewOptInt32(maxSuggestions)})
	}); ok {
		for _, c := range page.Items {
			l.Centers = append(l.Centers, option(c.Code, c.Name))
		}
	}
	return l
}
