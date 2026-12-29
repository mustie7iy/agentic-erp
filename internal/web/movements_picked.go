package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The movement's form as a form of pick lists (lookup roll-out, wave 2,
// lane lst: product owner 2026-12-27 and 2026-12-28, ADR-0087). A person
// who reads the pick lists and has a company to read them for names the
// company first, and chooses the plants and storage locations (the
// company's, a storage location under its plant's code, P100/FG01), the
// units and the reason from drop-downs, and searches the materials and
// the company's cost centers. What a search picker and a drop-down of
// the company sends is held to the picker's rule (pickedEntry) and
// found under the lookup's permissions: the form never needs the read of
// the org units, the cost centers or the materials behind its lists.
// Anyone else types the codes as before (movements_lookup.go).

// movementPicking is whether the form picks, and the companies it
// offers then, by id.
type movementPicking struct {
	on        bool
	companies map[uuid.UUID]string
}

// movementPicking reads whether the form picks: the person reads the
// pick lists of codes (every list of the form is one) and may act in a
// company at least; the companies are read only then.
func (s *Server) movementPicking(ctx context.Context, m me) movementPicking {
	if !searches(s.lookupOf(m, ui.LookupPlant)) {
		return movementPicking{}
	}
	companies := s.companies(ctx, m)
	return movementPicking{on: len(companies) > 0, companies: companies}
}

// movementPicks are the form's pick lists in the company chosen: the
// company's plants and storage locations, the units and the reasons
// read for their drop-downs, the materials and the cost centers
// searched. A form that does not pick has every field typed, saying so
// to a person who may not read the lists.
func (s *Server) movementPicks(ctx context.Context, m me, pk movementPicking, company uuid.UUID) ui.MovementPicks {
	if !pk.on {
		typed := s.lookupOf(m, ui.LookupPlant) // unread: each field says the list is not the person's to read
		if searches(typed) {
			typed = ui.Lookup{} // read, with no company to read it for: plain fields
		}
		return ui.MovementPicks{Materials: typed, Plants: typed, Locations: typed, Centers: typed, Units: typed, Reasons: typed}
	}
	return ui.MovementPicks{On: true, Materials: s.lookupOf(m, ui.LookupMaterial), Centers: s.lookupOf(m, ui.LookupCostCenter),
		Plants: s.lookupList(ctx, m, ui.LookupPlant, company), Locations: s.lookupList(ctx, m, ui.LookupStorageLocation, company),
		Units:   listedOrTyped(s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil)),
		Reasons: listedOrTyped(s.lookupList(ctx, m, ui.LookupMovementReason, uuid.Nil))}
}

// movementCompany is the company a form that picks shows: the one it
// was sent with, and for a fresh form the one its address names, else
// the one of the page the person came from, else the first.
func movementCompany(r *http.Request, t *movementTyped, options []ui.Option) {
	if r.Method == http.MethodGet {
		t.v[ui.FieldCompany] = defaultCompany(r.URL.Query().Get(ui.FieldCompany), recentCompany(r), options)
	}
}

// pickedFound is the finder of a kind's pick list that reads each
// distinct code once, within the send's bound of lookups; past it the
// code is said to be one too many, as a typed form's are. It answers
// the entry's id; the purchasing forms' pickedOnce answers only why a
// code is refused.
func (s *Server) pickedFound(ctx context.Context, m me, kind string, company uuid.UUID, lk *lookups) func(code string) found {
	find, _ := s.pickedFinder(ctx, m, kind, company) // a form that picks reads its lists (movementPicking)
	got := map[string]found{}
	return func(code string) found {
		if f, done := got[code]; done {
			return f
		}
		if lk.left == 0 {
			return found{err: i18n.EntryTooManyCodes}
		}
		lk.left--
		id, _, why := find(code)
		got[code] = found{id: id, err: why}
		return got[code]
	}
}

// pickedLocation is the storage location picked, which is listed under
// its plant's code (P100/FG01), when it is one of the plant: an entry
// of the company's list (the picker's rule), under that plant; else why
// not.
func pickedLocation(find func(string) found, plant, code string) found {
	f := find(code)
	if i := strings.LastIndex(code, "/"); f.err == "" && (i < 0 || !strings.EqualFold(code[:i], plant)) {
		return found{err: i18n.MovementLocationUnknown}
	}
	return f
}

// resolveMovementPicked finds what a form that picks names, each in its
// pick list: the lines' materials, plants and storage locations, then
// the header's cost center and where a transfer is received, all in the
// company chosen, and completes the items, or says on each field what
// is no entry of its list. The reason and the units, chosen from
// drop-downs, are the API's to judge.
func (s *Server) resolveMovementPicked(ctx context.Context, m me, t *movementTyped) {
	company, err := uuid.Parse(t.v[ui.FieldCompany])
	if err != nil {
		t.fail(ui.FieldCompany, i18n.ScrCompanyNeeded)
		return
	}
	// The materials and the cost center are bounded as a typed form's
	// are; the places, which a typed form finds among the org units it
	// read once, and the base units have each their own bound, so a form
	// that picks takes as many materials as one that is typed.
	lk, places, units := &lookups{left: maxCodeLookups}, &lookups{left: maxCodeLookups}, &lookups{left: maxCodeLookups}
	material := s.pickedFound(ctx, m, ui.LookupMaterial, uuid.Nil, lk)
	plant, location := s.pickedFound(ctx, m, ui.LookupPlant, company, places), s.pickedFound(ctx, m, ui.LookupStorageLocation, company, places)
	for i := range t.lines {
		l := &t.lines[i]
		if f := material(l.v[ui.FieldMovementMaterial]); f.err != "" {
			l.fail(ui.FieldMovementMaterial, f.err)
		} else {
			l.item.MaterialID = f.id
		}
		l.placePicked(plant, location)
	}
	s.movementBaseUnits(ctx, m, t, units)
	if code := t.v[ui.FieldMovementCenter]; code != "" {
		if f := s.pickedFound(ctx, m, ui.LookupCostCenter, company, lk)(code); f.err != "" {
			t.fail(ui.FieldMovementCenter, f.err)
		} else {
			t.each(func(it *gen.MaterialDocumentItemInput) { it.CostCenterID = gen.NewOptUUID(f.id) })
		}
	}
	t.receivedPicked(plant, location)
	if reason := t.v[ui.FieldMovementReason]; reason != "" {
		t.each(func(it *gen.MaterialDocumentItemInput) { it.ReasonCode = gen.NewOptString(reason) })
	}
}

// placePicked sets the line's plant and its storage location as picked,
// the location one of the plant.
func (l *movementLine) placePicked(plant, location func(string) found) {
	p := plant(l.v[ui.FieldMovementPlant])
	if p.err != "" {
		l.fail(ui.FieldMovementPlant, p.err)
		return
	}
	l.item.PlantID = p.id
	at := pickedLocation(location, l.v[ui.FieldMovementPlant], l.v[ui.FieldMovementLocation])
	if at.err != "" {
		l.fail(ui.FieldMovementLocation, at.err)
	}
	l.item.StorageLocationID = at.id
}

// movementBaseUnits gives a line that chose no unit its material's base
// unit (shown so when the form is drawn again). The pick list names a
// material by number and description alone, so the base unit is read
// from the material itself, by a person who may read materials; one who
// may not chooses the unit.
func (s *Server) movementBaseUnits(ctx context.Context, m me, t *movementTyped, lk *lookups) {
	seen := map[uuid.UUID]gen.Material{}
	find := s.materialFinder(ctx, seen)
	for i := range t.lines {
		l := &t.lines[i]
		if l.v[ui.FieldMovementUnit] != "" || l.errs[ui.FieldMovementMaterial] != "" {
			continue
		}
		if _, read := seen[l.item.MaterialID]; !read && m.may(permReadMaterials) && lk.left > 0 {
			lk.left--
			find(l.v[ui.FieldMovementMaterial]) // the material is kept in seen; one not read leaves the unit to choose
		}
		unit := seen[l.item.MaterialID].BaseUnit
		if unit == "" {
			l.fail(ui.FieldMovementUnit, i18n.EntryUnitNeeded)
			continue
		}
		l.v[ui.FieldMovementUnit], l.item.Quantity.Unit = unit, unit
	}
}

// receivedPicked sets where a transfer is received, as picked: a
// transfer between plants at the plant chosen and its storage location,
// one between storage locations at a storage location of each line's
// own plant; a choice that is no entry of its list, or a storage
// location of another plant, is said on the header's field.
func (t *movementTyped) receivedPicked(plant, location func(string) found) {
	asks := ui.MovementAsks(t.kind)
	if !asks.ToLocation {
		return
	}
	var to gen.OptUUID
	if asks.ToPlant {
		p := plant(t.v[ui.FieldMovementToPlant])
		if p.err != "" {
			t.fail(ui.FieldMovementToPlant, p.err)
			return
		}
		to = gen.NewOptUUID(p.id)
	}
	for i := range t.lines {
		l := &t.lines[i]
		of := l.v[ui.FieldMovementPlant]
		if asks.ToPlant {
			of = t.v[ui.FieldMovementToPlant]
		}
		at := pickedLocation(location, of, t.v[ui.FieldMovementToLocation])
		if at.err != "" {
			t.fail(ui.FieldMovementToLocation, at.err)
			return
		}
		l.item.ToPlantID, l.item.ToStorageLocationID = to, gen.NewOptUUID(at.id)
	}
}
