package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Valuation: the materials' valuations, one with its revaluations and
// documents, its price change and change, and the form of a new one (batch 120,
// lane valuation; ADR-0052 §2, ADR-0082, ADR-0085). This file is the lane's:
// its routes, its inventory and the list; a valuation's page and its two
// actions are in valuation_document.go, the form of a new one in
// valuation_form.go. routes.go and operations.go already call both and need
// no further change.
//
// A valuation is a material's in a plant (SAP MBEW): its price control,
// its price per price unit, and its stock's quantity and value, which
// the API keeps. Every figure is the API's decimal string, shown as it
// wrote it; the workspace adds, rounds and compares no amount, and never
// sums across currencies.

// The permissions the lane's screens hide by, each the x-permission of
// the operation it stands for. inventory.stock.read (a material's
// documents) is permReadStock, materials.material.read permReadMaterials.
const (
	permValuationRead  = "inventory.valuation.read"
	permValuationWrite = "inventory.valuation.write"
)

// valuationPageSize is how many valuations a page of the list shows.
const valuationPageSize = 25

// The lane's operations: the valuation's read, its two actions by verb
// (both people's alone), and the reads of its page and of the form.
var (
	opValuation        = Operation{ID: "getMaterialValuation", HiddenBy: permValuationRead}
	opValuationPlants  = Operation{ID: "listOrgUnits", HiddenBy: permReadCompanies}
	opValuationLookup  = Operation{ID: "listMaterials", Lookup: true}
	opValuationActions = map[string]Operation{
		ui.ValuationPrice: {ID: "changeMaterialPrice", HiddenBy: permValuationWrite, HumanOnly: true},
		ui.ValuationClass: {ID: "updateMaterialValuation", HiddenBy: permValuationWrite, HumanOnly: true},
	}
	opValuationDocument = []Operation{opMe, opValuation, {ID: "listMaterialRevaluations", HiddenBy: permValuationRead},
		{ID: "listMaterialDocuments", HiddenBy: permReadStock}, opNames, opPickList}
	opValuationForm = []Operation{opMe, opValuationPlants, opCompanies, opPickList}
)

// valuationRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) valuationRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ValuationsPath, s.signedIn(s.valuationList))
	route("GET "+ui.NewValuationPath, s.signedIn(s.valuationNew))
	route("POST "+ui.NewValuationPath, s.signedIn(s.csrf(s.valuationCreate)))
	route("GET "+ui.ValuationsPath+"/{id}", s.signedIn(s.valuationDocument))
	for verb := range opValuationActions {
		route("POST "+ui.ValuationsPath+"/{id}/"+verb, s.signedIn(s.csrf(s.valuationAct(verb))))
	}
}

// valuationScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. The list
// finds a material typed by its number (listMaterials), the form a
// material sent by its number likewise.
var valuationScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /valuations":     {opMe, {ID: "listMaterialValuations", HiddenBy: permValuationRead}, opValuationPlants, opValuationLookup, opPickList},
		"GET /valuations/new": opValuationForm,
		"POST /valuations/new": slices.Concat([]Operation{{ID: "createMaterialValuation", HiddenBy: permValuationWrite, HumanOnly: true}},
			opValuationForm, []Operation{opValuationLookup}),
		"GET /valuations/{id}": opValuationDocument,
	}
	for verb, op := range opValuationActions {
		screens["POST /valuations/{id}/"+verb] = slices.Concat([]Operation{op}, opValuationDocument)
	}
	return screens
}()

// valuationControls are the words for a price control.
var valuationControls = map[string]i18n.Key{"standard": i18n.ValuationStandard, "moving_average": i18n.ValuationMoving}

// valuationList is the valuations' list: a material's (typed by its
// number) or a plant's or every one the person may read, by when each was
// created. A material no number names is said so, and nothing listed.
func (s *Server) valuationList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.ValuationList{Material: strings.TrimSpace(q.Get(ui.FieldMaterial)), Plants: s.plantOptions(ctx, m, q.Get(ui.FieldPlant)),
		Materials: s.lookupOf(m, ui.LookupMaterial)}
	if m.may(permValuationWrite) {
		l.New = ui.NewValuationFor(l.Material, q.Get(ui.FieldPlant))
	}
	params := gen.ListMaterialValuationsParams{PageSize: gen.NewOptInt32(valuationPageSize), OrderBy: gen.NewOptString("created_at")}
	plant, valid := idParam(q.Get(ui.FieldPlant))
	params.PlantID = plant
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	status := http.StatusOK
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case l.Material != "":
		id, found, why := s.pickedMaterial(ctx, m, l.Material, true)
		l.MaterialError, l.Unknown = why, why == "" && !found
		params.MaterialID = gen.NewOptUUID(id)
	}
	if !l.Invalid && !l.Unknown && l.MaterialError == "" {
		res, err := s.API.ListMaterialValuations(ctx, params)
		if page, ok := res.(*gen.MaterialValuationPage); ok {
			l.Rows, l.More = valuationRows(page.Items), nextList(ui.ValuationsFor, q, page.NextPageToken)
		} else {
			prob, show := s.refusal(w, r, p, "listMaterialValuations", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.ValuationProblems, i18n.ValuationRefused, prob, m), int(prob.Status)
		}
	}
	s.render(w, r, status, ui.Valuations(s.page(i18n.ValuationTitle, ui.ValuationsPath, p, m), l))
}

// valuationRows are a page of valuations as the list shows them.
func valuationRows(items []gen.MaterialValuation) []ui.ValuationRow {
	out := make([]ui.ValuationRow, 0, len(items))
	for _, v := range items {
		out = append(out, ui.ValuationRow{Path: ui.ValuationPath(v.ID.String()), Material: v.MaterialNumber, Description: v.MaterialDescription,
			Plant: codeName(v.PlantCode, v.PlantName), Company: v.CompanyCode, Class: v.ValuationClass, Control: labelOf(valuationControls, v.PriceControl),
			Price: moneyOf(v.Price), PriceUnit: v.PriceUnit, Quantity: v.Quantity.Value, Unit: v.Quantity.Unit, Value: moneyOf(v.Value)})
	}
	return out
}

// valuationPath is a valuation's page with the notice of what was just
// done.
func valuationPath(id uuid.UUID, done string) string {
	return ui.ValuationPath(id.String()) + "?" + url.Values{"done": {done}}.Encode()
}
