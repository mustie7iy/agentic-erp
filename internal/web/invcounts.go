package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Physical inventory: the count documents, the counts due, a new count, and a
// count document with its counts, recounts and the posting of its differences
// (batch 120, lane invcounts; ADR-0052 §2, ADR-0082, ADR-0085). This file is
// the lane's: its routes, its inventory, the plants' and storage
// locations' lookup and the documents' list. The counts due are in
// invcounts_due.go, the new document's form in invcounts_form.go, a
// document's page in invcounts_doc.go and its actions in
// invcounts_act.go. routes.go and operations.go already call both and
// need no further change.

// invCountRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) invCountRoutes(route func(string, http.HandlerFunc)) {
	doc := ui.CountsPath + "/{id}/"
	route("GET "+ui.CountsPath, s.signedIn(s.invCountList))
	route("GET "+ui.CountsDuePath, s.signedIn(s.invCountDue))
	route("GET "+ui.NewCountPath, s.signedIn(s.invCountNew))
	route("POST "+ui.NewCountPath, s.signedIn(s.csrf(s.invCountCreate)))
	route("GET "+ui.CountsPath+"/{id}", s.signedIn(s.invCountDoc))
	route("POST "+doc+ui.InvCountEnter, s.signedIn(s.csrf(s.invCountEnter)))
	route("POST "+doc+ui.InvCountRecount, s.signedIn(s.csrf(s.invCountRecount)))
	route("POST "+doc+ui.InvCountPost, s.signedIn(s.csrf(s.invCountPost)))
}

// The x-permissions of the count documents' writes: creating one,
// entering its counts and sending items for a recount; posting its
// differences. The forms are refused and the actions hidden without them
// (advisory, ADR-0052 §7; the API decides).
const (
	permInvCountWrite = "inventory.count.write"
	permInvCountPost  = "inventory.count.post"
)

// invCountScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. The lists
// and the form read the plants and the storage locations (two pages of
// listOrgUnits); the documents' list finds a material by its number, the
// form each material it names; a document's page reads the document
// alone, which names its plant, storage location, materials and
// counters itself. Every write is a person's alone (x-agent: false).
var invCountScreens = func() map[string][]Operation {
	units := Operation{ID: "listOrgUnits", HiddenBy: permReadCompanies}
	read := Operation{ID: "getPhysicalInventoryDocument", HiddenBy: permReadStock}
	write := func(id, perm string) Operation { return Operation{ID: id, HiddenBy: perm, HumanOnly: true} }
	doc := ui.CountsPath + "/{id}/"
	return map[string][]Operation{
		"GET " + ui.CountsPath: {opMe, {ID: "listPhysicalInventoryDocuments", HiddenBy: permReadStock}, units, units,
			{ID: "listMaterials", HiddenBy: permReadMaterials}},
		"GET " + ui.CountsDuePath: {opMe, {ID: "listCycleCountsDue", HiddenBy: permReadStock}, units, units},
		"GET " + ui.NewCountPath:  {opMe, units, units},
		"POST " + ui.NewCountPath: {write("createPhysicalInventoryDocument", permInvCountWrite), opMe, units, units,
			{ID: "listMaterials", Lookup: true}},
		"GET " + ui.CountsPath + "/{id}": {opMe, read},
		"POST " + doc + ui.InvCountEnter: {write("enterPhysicalInventoryCount", permInvCountWrite), opMe, read},
		"POST " + doc + ui.InvCountRecount: {write("recountPhysicalInventoryItems", permInvCountWrite), opMe, read,
			{ID: "createPhysicalInventoryRecountDocument", HiddenBy: permInvCountWrite, HumanOnly: true, Write: true}},
		"POST " + doc + ui.InvCountPost: {write("postPhysicalInventoryDifferences", permInvCountPost), opMe, read},
	}
}()

// invCountPageSize is how many documents or counts due a list page
// shows; invCountUnitsSize how many plants and storage locations a
// filter or the form offers (the API's largest page).
const (
	invCountPageSize  = 25
	invCountUnitsSize = 500
)

// invCountStatuses are a count document's statuses the API names (an
// open enumeration), in the pages' words.
var invCountStatuses = map[string]i18n.Key{"counting": i18n.InvCountStatusCounting, "counted": i18n.InvCountStatusCounted,
	"pending_approval": i18n.InvCountStatusPending, "posted": i18n.InvCountStatusPosted, "rejected": i18n.InvCountStatusRejected,
	"withdrawn": i18n.InvCountStatusWithdrawn}

// invCountTabs are the list's views, in order: every document, then
// those still counting, counted and waiting to be posted, waiting for
// approval, and posted.
var invCountTabs = []struct {
	status string
	label  i18n.Key
}{{"", i18n.InvCountTabAll}, {"counting", i18n.InvCountStatusCounting}, {"counted", i18n.InvCountStatusCounted},
	{"pending_approval", i18n.InvCountStatusPending}, {"posted", i18n.InvCountStatusPosted}}

// invCountPath is a count document's page.
func invCountPath(id uuid.UUID) string { return ui.CountPath(id.String()) }

// invCountUnits are the plants and the storage locations the person may
// choose (listOrgUnits, by code); none when they may not read them or
// they could not be read (logged).
type invCountUnits struct {
	plants    []gen.OrgUnit
	locations []gen.OrgUnit
}

// invCountUnitsOf reads the plants, then the storage locations.
func (s *Server) invCountUnitsOf(ctx context.Context, m me) invCountUnits {
	read := func(kind string) []gen.OrgUnit {
		page, ok := listed[*gen.OrgUnitPage](ctx, s, m, permReadCompanies, "listOrgUnits", func() (any, error) {
			return s.API.ListOrgUnits(ctx, gen.ListOrgUnitsParams{Kind: gen.NewOptString(kind), PageSize: gen.NewOptInt32(invCountUnitsSize),
				OrderBy: gen.NewOptString("code")})
		})
		if !ok {
			return nil
		}
		return page.Items
	}
	return invCountUnits{plants: read("plant"), locations: read("storage_location")}
}

// plantOptions are the plants to choose, by code and name.
func (u invCountUnits) plantOptions(chosen string) []ui.Option {
	out := make([]ui.Option, 0, len(u.plants))
	for _, p := range u.plants {
		out = append(out, ui.Option{Value: p.ID.String(), Text: codeName(p.Code, p.Name), Selected: p.ID.String() == chosen})
	}
	return out
}

// locationOptions are the storage locations to choose, each named after
// its plant's code; only the plant's when one is given.
func (u invCountUnits) locationOptions(plant, chosen string) []ui.Option {
	codes := map[uuid.UUID]string{}
	for _, p := range u.plants {
		codes[p.ID] = p.Code
	}
	var out []ui.Option
	for _, l := range u.locations {
		parent := l.ParentID.Or(uuid.Nil)
		if plant != "" && parent.String() != plant {
			continue
		}
		text := codeName(l.Code, l.Name)
		if code, ok := codes[parent]; ok {
			text = code + " / " + text
		}
		out = append(out, ui.Option{Value: l.ID.String(), Text: text, Selected: l.ID.String() == chosen})
	}
	return out
}

// plantOf is a storage location's plant, by the units read; ok is false
// for a storage location they do not hold or that names no plant.
func (u invCountUnits) plantOf(location uuid.UUID) (uuid.UUID, bool) {
	for _, l := range u.locations {
		if l.ID == location {
			return l.ParentID.Get()
		}
	}
	return uuid.Nil, false
}

// invCountParams are the API's filters the address asks for; valid is
// false when the plant or the storage location is no id.
func invCountParams(q url.Values, f ui.InvCountFilters) (params gen.ListPhysicalInventoryDocumentsParams, valid bool) {
	params = gen.ListPhysicalInventoryDocumentsParams{PageSize: gen.NewOptInt32(invCountPageSize), Status: optional(f.Status),
		ReasonCode: optional(f.Reason), PageToken: optional(q.Get(ui.FieldPage))}
	var plant, location bool
	params.PlantID, plant = idParam(f.Plant)
	params.StorageLocationID, location = idParam(f.Location)
	return params, plant && location
}

// invCountList is the count documents' list: those of a status, a plant,
// a storage location, a material or a reason, or every one the person
// may see, the latest first.
func (s *Server) invCountList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	f := ui.InvCountFilters{Plant: q.Get(ui.FieldPlant), Location: q.Get(ui.FieldInvCountLocation), Material: strings.TrimSpace(q.Get(ui.FieldMaterial)),
		Reason: strings.TrimSpace(q.Get(ui.FieldInvCountReason)), Status: q.Get(ui.FieldStatus)}
	units := s.invCountUnitsOf(ctx, m)
	l := ui.InvCountList{Plants: units.plantOptions(f.Plant), Locations: units.locationOptions(f.Plant, f.Location), Tabs: invCountTabsOf(q, f.Status)}
	if m.may(permInvCountWrite) {
		l.New = ui.NewCountPath
	}
	params, valid := invCountParams(q, f)
	status := http.StatusOK
	if !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else if s.invCountMaterial(ctx, m, &f, &params) {
		status = s.invCountRows(w, r, p, m, q, params, &l)
	}
	l.Filters = f
	if status != 0 {
		s.render(w, r, status, ui.InvCounts(s.page(i18n.InvCountTitle, ui.CountsPath, p, m), l))
	}
}

// invCountTabsOf are the list's status tabs, each keeping the other
// filters and leaving the page.
func invCountTabsOf(q url.Values, current string) []ui.StatusTab {
	out := make([]ui.StatusTab, 0, len(invCountTabs))
	for _, t := range invCountTabs {
		out = append(out, ui.StatusTab{Label: t.label, Path: ui.InvCountsFor(with(with(q, ui.FieldPage, ""), ui.FieldStatus, t.status)),
			Current: t.status == current})
	}
	return out
}

// invCountMaterial sets the documents' material filter from the number
// typed; false, the filter saying why, when no document can be listed
// for it: the person may not look materials up, they could not be
// looked up, or none has the number.
func (s *Server) invCountMaterial(ctx context.Context, m me, f *ui.InvCountFilters, params *gen.ListPhysicalInventoryDocumentsParams) bool {
	if f.Material == "" {
		return true
	}
	if !m.may(permReadMaterials) {
		f.MaterialError = i18n.InvCountMaterialUnreadable
		return false
	}
	id, found, why := s.materialFinder(ctx, map[uuid.UUID]gen.Material{})(f.Material)
	switch {
	case why != "":
		f.MaterialError = why
	case !found:
		f.MaterialError = i18n.InvCountMaterialUnknown
	default:
		params.MaterialID = gen.NewOptUUID(id)
		return true
	}
	return false
}

// invCountRows reads a page of documents into the list, and is the page's
// status: 0 when the answer was written instead.
func (s *Server) invCountRows(w http.ResponseWriter, r *http.Request, p *person, m me, q url.Values,
	params gen.ListPhysicalInventoryDocumentsParams, l *ui.InvCountList) int {
	res, err := s.API.ListPhysicalInventoryDocuments(r.Context(), params)
	page, ok := res.(*gen.PhysicalInventoryDocumentPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listPhysicalInventoryDocuments", res, err)
		if !show {
			return 0
		}
		l.Refusal = explainIn(i18n.InvCountProblems, i18n.InvCountRefused, prob, m)
		return int(prob.Status)
	}
	for _, d := range page.Items {
		row := ui.InvCountRow{Path: invCountPath(d.ID), Number: d.Number, Date: d.DocumentDate, Plant: codeName(d.PlantCode, d.PlantName),
			Location: codeName(d.StorageLocationCode, d.StorageLocationName), Items: len(d.Items), Status: labelOf(invCountStatuses, d.Status),
			State: d.Status, Value: optionalMoneyOf(d.DifferenceValue)}
		l.Rows = append(l.Rows, row)
	}
	l.More = nextList(ui.InvCountsFor, q, page.NextPageToken)
	return http.StatusOK
}
