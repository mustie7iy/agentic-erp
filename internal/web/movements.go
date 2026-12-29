package web

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Stock movements: the material documents, one with its reversal, and the
// form that posts a movement without a purchase order (batch 120, lane
// movements; ADR-0052 §2, ADR-0082, ADR-0085). This file is the lane's: its
// routes, its inventory and the list. A document's page and its reversal
// are in movements_doc.go, the form in movements_form.go and what it
// looks up in movements_lookup.go. routes.go and operations.go already
// call both and need no further change.

// movementRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) movementRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.MovementsPath, s.signedIn(s.movementList))
	route("GET "+ui.NewMovementPath, s.signedIn(s.movementFormNew))
	route("POST "+ui.NewMovementPath, s.signedIn(s.csrf(s.movementFormPost)))
	route("GET "+ui.MovementsPath+"/{id}", s.signedIn(s.movementDoc))
	route("POST "+ui.MovementsPath+"/{id}/"+ui.MovementReverse, s.signedIn(s.csrf(s.movementReverse)))
}

// permMovementPost is createMaterialDocument's and
// reverseMaterialDocument's x-permission: the form is refused and the
// reversal hidden without it (advisory, ADR-0052 §7; the API decides).
const permMovementPost = "inventory.movement.post"

// The lane's reads, a page's at most six (ADR-0052 §10): the list reads
// the documents, the plants to filter by and, when a material is typed,
// the material by its number; a document's page names who posted it; the
// form suggests materials, plants with their storage locations, units and
// cost centers, and sending it looks up the materials and cost centers
// typed besides.
var (
	opMovementOrgs = Operation{ID: "listOrgUnits", HiddenBy: permReadCompanies}
	opMovements    = []Operation{opMe, {ID: "listMaterialDocuments", HiddenBy: permReadStock}, opMovementOrgs,
		{ID: "listMaterials", HiddenBy: permReadMaterials}, opPickList}
	opMovement     = []Operation{opMe, {ID: "getMaterialDocument", HiddenBy: permReadStock}, opNames, opPickList}
	opMovementForm = []Operation{opMe, opMovementOrgs, {ID: "listMaterials", HiddenBy: permReadMaterials},
		{ID: "listUnitsOfMeasure", HiddenBy: permReadMaterials}, {ID: "listCostCenters", HiddenBy: permReadCenters}}
	opMovementSends = []Operation{{ID: "listMaterials", Lookup: true}, {ID: "listCostCenters", Lookup: true}}
	// A form that picks (movements_picked.go) reads its companies and its
	// pick lists in place of the suggestions' four reads.
	opMovementPicks = []Operation{opCompanies, opPickList}
)

// movementScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var movementScreens = map[string][]Operation{
	"GET " + ui.MovementsPath:   opMovements,
	"GET " + ui.NewMovementPath: append(slices.Clone(opMovementForm), opMovementPicks...),
	"POST " + ui.NewMovementPath: slices.Concat([]Operation{{ID: "createMaterialDocument", HiddenBy: permMovementPost, HumanOnly: true}},
		opMovementForm, opMovementSends, opMovementPicks),
	"GET " + ui.MovementsPath + "/{id}": opMovement,
	"POST " + ui.MovementsPath + "/{id}/" + ui.MovementReverse: append([]Operation{{ID: "reverseMaterialDocument", HiddenBy: permMovementPost,
		HumanOnly: true}}, opMovement...),
}

// movementPageSize is how many documents a list page shows.
const movementPageSize = 25

// The longest movement type and reason the API takes in a filter
// (listMaterialDocuments' movement_type and reason_code).
const (
	maxMovementType   = 3
	maxMovementReason = 10
)

// movementKinds are the movement types of a material document the goods
// receipts' screens do not name (theirs are movementTypes), in the
// pages' words.
var movementKinds = map[string]i18n.Key{
	"351": i18n.MovementKind351, "501": i18n.MovementKind501, "502": i18n.MovementKind502, "561": i18n.MovementKind561,
	"562": i18n.MovementKind562, "201": i18n.MovementKind201, "202": i18n.MovementKind202, "551": i18n.MovementKind551, "553": i18n.MovementKind553,
	"555": i18n.MovementKind555, "552": i18n.MovementKind552, "311": i18n.MovementKind311, "312": i18n.MovementKind312, "301": i18n.MovementKind301,
	"302": i18n.MovementKind302, "601": i18n.MovementKind601, "602": i18n.MovementKind602, "643": i18n.MovementKind643,
	"701": i18n.MovementKind701, "702": i18n.MovementKind702, "653": i18n.MovementKind653, "321": i18n.MovementKind321,
	"322": i18n.MovementKind322, "343": i18n.MovementKind343, "344": i18n.MovementKind344, "349": i18n.MovementKind349,
	"350": i18n.MovementKind350,
}

// movementNames are every movement type a material document names, in
// the pages' words: the goods receipts' and the lane's.
var movementNames = func() map[string]i18n.Key {
	out := maps.Clone(movementTypes)
	maps.Copy(out, movementKinds)
	return out
}()

// movementLabel is a movement type in the pages' words, or with the
// API's own name of it (in English) for a type the workspace does not
// know.
func movementLabel(movementType, name string) ui.Label {
	l := labelOf(movementNames, movementType)
	if l.Key == "" && name != "" {
		l.Raw = movementType + " " + name
	}
	return l
}

// movementPath is a material document's page.
func movementPath(id uuid.UUID) string { return ui.MovementPath(id.String()) }

// movementParams are the API's filters the address asks for, but the
// material, which is looked up by its number; valid is false when the
// plant is no id or the type or the reason is longer than the API takes.
func movementParams(q url.Values, f ui.MovementFilters) (params gen.ListMaterialDocumentsParams, valid bool) {
	params = gen.ListMaterialDocumentsParams{PageSize: gen.NewOptInt32(movementPageSize)}
	params.PlantID, valid = idParam(f.Plant)
	if f.Type != "" {
		params.MovementType = gen.NewOptString(f.Type)
	}
	if f.Reason != "" {
		params.ReasonCode = gen.NewOptString(f.Reason)
	}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, valid && len(f.Type) <= maxMovementType && len(f.Reason) <= maxMovementReason
}

// movementList is the material documents' list: every goods movement
// the person may see, the latest first, filtered as the address asks.
func (s *Server) movementList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.MovementList{Filters: ui.MovementFilters{Material: strings.TrimSpace(q.Get(ui.FieldMaterial)), Plant: q.Get(ui.FieldPlant),
		Type: q.Get(ui.MovementType), Reason: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldMovementReason)))}}
	f := &l.Filters
	f.Plants, f.Types = s.plantOptions(ctx, m, f.Plant), choices(movementNames, f.Type)
	f.Materials, f.Reasons = s.lookupOf(m, ui.LookupMaterial), s.lookupList(ctx, m, ui.LookupMovementReason, uuid.Nil)
	if m.may(permMovementPost) {
		l.New = ui.NewMovementPath
	}
	status := http.StatusBadRequest
	params, valid := movementParams(q, *f)
	if !valid {
		l.Invalid = true
	} else if status = s.movementMaterial(r, m, f, &params); f.MaterialError == "" {
		status = s.movementRows(w, r, p, m, params, &l)
	}
	if status == 0 {
		return
	}
	s.render(w, r, status, ui.Movements(s.page(i18n.MovementNav, ui.MovementsPath, p, m), l))
}

// movementMaterial looks the material typed up by its number and sets
// it as the list's filter, or says on the filter why there is none (the
// page's status then); none typed, nothing is read.
func (s *Server) movementMaterial(r *http.Request, m me, f *ui.MovementFilters, params *gen.ListMaterialDocumentsParams) int {
	if f.Material == "" {
		return http.StatusOK
	}
	id, known, why := s.pickedMaterial(r.Context(), m, f.Material, true)
	switch {
	case why != "":
		f.MaterialError = why
	case !known:
		f.MaterialError = i18n.MovementMaterialUnknown
	default:
		params.MaterialID = gen.NewOptUUID(id)
		return http.StatusOK
	}
	return http.StatusUnprocessableEntity
}

// movementRows reads a page of documents into the list and gives the
// page's status: 0 when an answer was written instead (the API failed).
func (s *Server) movementRows(w http.ResponseWriter, r *http.Request, p *person, m me, params gen.ListMaterialDocumentsParams,
	l *ui.MovementList) int {
	res, err := s.API.ListMaterialDocuments(r.Context(), params)
	page, ok := res.(*gen.MaterialDocumentPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listMaterialDocuments", res, err)
		if !show {
			return 0
		}
		l.Refusal = explainIn(i18n.MovementProblems, i18n.MovementRefusedTitle, prob, m)
		return int(prob.Status)
	}
	for _, d := range page.Items {
		l.Rows = append(l.Rows, movementRow(d))
	}
	l.More = nextList(ui.MovementsWith, r.URL.Query(), page.NextPageToken)
	return http.StatusOK
}

// movementRow is a document as the list shows it: its material when it
// moves one (else how many), where its first line moved, and the
// quantity entered when it has one item (a transfer's item is two lines,
// the issue and the receipt).
func movementRow(d gen.MaterialDocument) ui.MovementRow {
	row := ui.MovementRow{Path: movementPath(d.ID), Number: d.Number, Movement: movementLabel(d.MovementType, d.MovementTypeName),
		Reversal: d.ReversalOfID.Set, Reversed: d.ReversedByID.Set, Posting: d.PostingDate, Company: d.CompanyCode, Text: d.HeaderText.Or("")}
	if len(d.Lines) == 0 {
		return row
	}
	first := d.Lines[0]
	materials, items := map[uuid.UUID]bool{}, map[int32]bool{}
	for _, l := range d.Lines {
		materials[l.MaterialID], items[l.ItemNo] = true, true
	}
	row.Material, row.Materials = first.MaterialNumber, len(materials)
	row.Where = first.PlantCode + " " + first.StorageLocationCode
	if len(items) == 1 {
		row.Quantity = &ui.MovementQuantity{Value: first.EntryQuantity.Value, Unit: first.EntryQuantity.Unit}
	}
	return row
}
