package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Materials: the list, a material with its plants, units, stock, valuation,
// planning and changes, and the material changes waiting or decided (batch 120,
// lane materials; ADR-0052 §2, ADR-0082, ADR-0085). This file is the lane's:
// its routes, its inventory and the list; a material's page is in
// materials_page.go, the material changes' list and page with the
// confirmation that a new material is no duplicate in materials_changes.go.
// routes.go and operations.go already call both and need no further change.
// The material's form is the lane materialform's: the pages only link to it.
// Every figure is the API's: the pages add, convert and round nothing.

// The permissions the lane's pages hide by (advisory, ADR-0052 §7), each
// the x-permission of the operation it stands for, or (the approver's)
// the one the API names for confirming a duplicate. materials.material.read
// is permReadMaterials (orderform.go), inventory.stock.read permReadStock
// (operations.go), inventory.valuation.read and .write permValuationRead
// and permValuationWrite (valuation.go), mrp.plan.read permMrpPlanRead
// (mrp.go). permMaterialWrite is the material form's too (createMaterial,
// updateMaterial).
const (
	permMaterialWrite   = "materials.material.write"
	permMaterialApprove = "materials.change.approve"
	// materialPageSize is a page of the list and of a material's part.
	materialPageSize = 25
)

// The lane's reads, each hidden by its operation's x-permission.
var (
	opMaterials       = Operation{ID: "listMaterials", HiddenBy: permReadMaterials}
	opMaterial        = Operation{ID: "getMaterial", HiddenBy: permReadMaterials}
	opMaterialChanges = Operation{ID: "listMaterialChanges", HiddenBy: permReadMaterials}
	opMaterialChange  = Operation{ID: "getMaterialChange", HiddenBy: permReadMaterials}
	opMaterialPage    = []Operation{opMe, opMaterial, {ID: "listStock", HiddenBy: permReadStock},
		{ID: "listMaterialValuations", HiddenBy: permValuationRead}, {ID: "listMaterialPlans", HiddenBy: permMrpPlanRead}, opMaterialChanges}
	opMaterialChangePage = []Operation{opMe, opMaterialChange, opNames}
)

// materialRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// The changes' literal segment wins over a material's id.
func (s *Server) materialRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.MaterialsPath, s.signedIn(s.materialMasters))
	route("GET "+ui.MaterialsPath+"/{id}", s.signedIn(s.materialMaster))
	route("GET "+ui.MaterialChangesPath, s.signedIn(s.materialChanges))
	route("GET "+ui.MaterialChangesPath+"/{id}", s.signedIn(s.materialChange))
	route("POST "+ui.MaterialChangesPath+"/{id}/"+ui.MaterialConfirmPart, s.signedIn(s.csrf(s.materialChangeConfirm)))
}

// materialScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A material's
// page reads one of its parts at a time: six reads at most.
var materialScreens = map[string][]Operation{
	"GET /materials":             {opMe, opMaterials, {ID: "listOrgUnits", HiddenBy: permReadCompanies}, opPickList},
	"GET /materials/{id}":        opMaterialPage,
	"GET /material-changes":      {opMe, opMaterialChanges, opNames},
	"GET /material-changes/{id}": opMaterialChangePage,
	"POST /material-changes/{id}/confirm-not-duplicate": append([]Operation{{ID: "confirmMaterialChangeNotDuplicate", HiddenBy: permReadMaterials,
		HumanOnly: true}}, opMaterialChangePage...),
}

// The values of the lane's open enumerations the catalog names, and the
// list's tabs (every status first).
var (
	materialStatuses = map[string]i18n.Key{"pending": i18n.MaterialStatusPending, "active": i18n.MaterialStatusActive,
		"blocked": i18n.MaterialStatusBlocked}
	materialTabs  = []string{"", "pending", "active", "blocked"}
	materialTypes = map[string]i18n.Key{"raw_material": i18n.MaterialTypeRaw, "semi_finished": i18n.MaterialTypeSemi,
		"finished_good": i18n.MaterialTypeFinished, "trading_good": i18n.MaterialTypeTrading, "non_stock": i18n.MaterialTypeNonStock,
		"service": i18n.MaterialTypeService}
)

// The filters' forms as the contract bounds them: a number of at most 40
// characters, a group of at most nine capitals, digits, - or _, and a
// GTIN of 8, 12, 13 or 14 digits.
var (
	materialGroupForm = regexp.MustCompile(`^[A-Z0-9_-]{1,9}$`)
	materialGtinForm  = regexp.MustCompile(`^([0-9]{8}|[0-9]{12,14})$`)
)

// materialPath is a material's page.
func materialPath(id uuid.UUID) string { return ui.MaterialPath(id.String()) }

// materialMasters is the materials' list (listMaterials), by number.
func (s *Server) materialMasters(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.MaterialList{Tabs: materialStatusTabs(q), New: m.may(permMaterialWrite), Filters: ui.MaterialFilters{Status: q.Get(ui.FieldStatus),
		Number: q.Get(ui.FieldMaterial), Group: q.Get(ui.FieldMaterialGroup), Gtin: q.Get(ui.FieldMaterialGtin),
		Plants: s.plantOptions(ctx, m, q.Get(ui.FieldPlant)), Types: choices(materialTypes, q.Get(ui.FieldMaterialType)),
		Materials: s.lookupOf(m, ui.LookupMaterial), Groups: s.lookupList(ctx, m, ui.LookupMaterialGroup, uuid.Nil)}}
	status := http.StatusOK
	if params, valid := materialParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else if l.Filters.NumberError = s.materialPicked(ctx, m, params.Number.Or("")); l.Filters.NumberError != "" {
		status = http.StatusUnprocessableEntity
	} else {
		res, err := s.API.ListMaterials(r.Context(), params)
		page, ok := res.(*gen.MaterialPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listMaterials", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.MaterialProblems, i18n.MaterialRefused, prob, m), int(prob.Status)
		} else {
			l.Rows = materialRows(page.Items)
			l.More = nextList(ui.MaterialsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.Materials(s.page(i18n.MaterialTitle, ui.MaterialsPath, p, m), l))
}

// materialPicked is what the number's filter says of a number picked
// from the materials' list that is no entry of it (pickedEntry: a
// picker is no free text, and nothing is listed for it); nothing for no
// number, and for a person who may not read the list, whose number the
// API judges as before.
func (s *Server) materialPicked(ctx context.Context, m me, number string) i18n.Key {
	if number == "" {
		return ""
	}
	return s.pickedCode(ctx, m, ui.LookupMaterial, uuid.Nil, number, true)
}

// materialStatusTabs are the material statuses, each keeping the other
// filters.
func materialStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(materialTabs))
	for _, st := range materialTabs {
		k := materialStatuses[st]
		if st == "" {
			k = i18n.MaterialStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.MaterialsFor(with(without(q, ui.FieldPage), ui.FieldStatus, st)),
			Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// materialParams are the API's filters the query asks for, by number, and
// whether each is of the form the contract takes.
func materialParams(q url.Values) (gen.ListMaterialsParams, bool) {
	params := gen.ListMaterialsParams{PageSize: gen.NewOptInt32(materialPageSize), OrderBy: gen.NewOptString("number")}
	var plantOK bool
	params.PlantID, plantOK = idParam(q.Get(ui.FieldPlant))
	number, group, gtin := strings.TrimSpace(q.Get(ui.FieldMaterial)), strings.TrimSpace(q.Get(ui.FieldMaterialGroup)), strings.TrimSpace(q.Get(ui.FieldMaterialGtin))
	setString(&params.Number, number)
	setString(&params.MaterialGroup, group)
	setString(&params.Gtin, gtin)
	setString(&params.Status, q.Get(ui.FieldStatus))
	setString(&params.MaterialType, q.Get(ui.FieldMaterialType))
	setString(&params.PageToken, q.Get(ui.FieldPage))
	valid := plantOK && len(number) <= 40 && (group == "" || materialGroupForm.MatchString(group)) && (gtin == "" || materialGtinForm.MatchString(gtin)) &&
		len(q.Get(ui.FieldStatus)) <= 20 && len(q.Get(ui.FieldMaterialType)) <= 20
	return params, valid
}

// materialRows are a page of materials as the list shows them, each
// with its plants by code.
func materialRows(items []gen.Material) []ui.MaterialRow {
	out := make([]ui.MaterialRow, 0, len(items))
	for _, it := range items {
		plants := make([]string, 0, len(it.Plants))
		for _, pl := range it.Plants {
			plants = append(plants, pl.PlantCode)
		}
		out = append(out, ui.MaterialRow{Path: materialPath(it.ID), Number: it.Number, Description: it.Description, Group: it.MaterialGroup,
			Unit: it.BaseUnit, Plants: strings.Join(plants, ", "), Type: labelOf(materialTypes, it.MaterialType), Status: labelOf(materialStatuses, it.Status),
			Pending: it.PendingChangeID.Set})
	}
	return out
}
