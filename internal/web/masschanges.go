package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A mass change of materials (V342; SAP MM17's mass maintenance governed
// as a change request; ADR-0082 As built V342; lane scr147, PO 2026-12-22:
// a screen for every operation): the mass changes by status, each leading
// to its approval request (whose page already summarises one), and the
// form that requests one: the materials typed by number (each looked up,
// at most ui.MassChangeMaxNumbers), a material group, a status at one
// plant (removed when no code is typed), or both.

// The lane's reads.
var (
	opMassChanges   = []Operation{opMe, {ID: "listMaterialMassChanges", HiddenBy: permReadMaterials}, opNames}
	opMassChangeNew = []Operation{opMe, {ID: "listOrgUnits", HiddenBy: permReadCompanies}, opPickList}
)

// massChangeScreens are the operations each route calls, by its pattern;
// operations.go's Screens takes them in.
var massChangeScreens = map[string][]Operation{
	"GET /material-mass-changes":     opMassChanges,
	"GET /material-mass-changes/new": opMassChangeNew,
	"POST /material-mass-changes/new": append([]Operation{{ID: "createMaterialMassChange", HiddenBy: permMaterialWrite, HumanOnly: true},
		{ID: "listMaterials", HiddenBy: permReadMaterials, Lookup: true}}, opMassChangeNew...),
}

// massChangeRoutes routes the screens; routes.go's laterScreenRoutes
// calls it.
func (s *Server) massChangeRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.MassChangesPath, s.signedIn(s.massChanges))
	route("GET "+ui.NewMassChangePath, s.signedIn(s.newMassChange))
	route("POST "+ui.NewMassChangePath, s.signedIn(s.csrf(s.requestMassChange)))
}

// The statuses the catalog names, the list's tabs in order (every one
// first).
var (
	massChangeStatuses = map[string]i18n.Key{"pending": i18n.MassChangeStatusPending, "applied": i18n.MassChangeStatusApplied,
		"rejected": i18n.MassChangeStatusRejected, "cancelled": i18n.MassChangeStatusCancelled}
	massChangeTabs = []string{"", "pending", "applied", "rejected", "cancelled"}
)

// massChangesFor is the list with the query, "" values left out.
func massChangesFor(q url.Values) string {
	for k, v := range q {
		if len(v) == 0 || v[0] == "" {
			delete(q, k)
		}
	}
	if len(q) == 0 {
		return ui.MassChangesPath
	}
	return ui.MassChangesPath + "?" + q.Encode()
}

// massChanges is the mass changes' list, by status, newest first.
func (s *Server) massChanges(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.MassChangeList{Tabs: statusTabsOf(massChangesFor, without(q, "done"), massChangeTabs, massChangeStatuses, i18n.MassChangeAll),
		New: m.may(permMaterialWrite), Done: q.Get("done") == "requested"}
	params := gen.ListMaterialMassChangesParams{PageSize: gen.NewOptInt32(materialPageSize), PageToken: optText(q.Get(ui.FieldPage))}
	setString(&params.Status, q.Get(ui.FieldStatus))
	status := http.StatusOK
	if len(params.Status.Value) > 20 {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListMaterialMassChanges(r.Context(), params)
		page, ok := res.(*gen.MaterialMassChangePage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listMaterialMassChanges", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.MaterialFormProblems, i18n.MassChangeRefused, prob, m), int(prob.Status)
		} else {
			l.Rows = massChangeRows(page.Items, s.names(r.Context(), p, requesters(page.Items)))
			l.More = nextList(massChangesFor, without(q, "done"), page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.MassChanges(s.page(i18n.MassChangeTitle, ui.MaterialsPath, p, m), l))
}

// requesters are who requested the mass changes.
func requesters(items []gen.MaterialMassChange) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(items))
	for _, c := range items {
		out = append(out, c.RequestedBy)
	}
	return out
}

// massChangeRows are a page of mass changes as the list shows them.
func massChangeRows(items []gen.MaterialMassChange, names map[uuid.UUID]ui.Name) []ui.MassChangeRow {
	out := make([]ui.MassChangeRow, 0, len(items))
	for _, c := range items {
		row := ui.MassChangeRow{Number: c.Number, Status: labelOf(massChangeStatuses, c.Status), Group: c.MaterialGroup.Or(""), Changed: c.MaterialsChanged,
			Unchanged: int32(min(len(c.Unchanged), 500)), RequestedBy: names[c.RequestedBy], At: c.CreatedAt} //nolint:gosec // G115: bounded by min to the API's 500
		if ps, ok := c.PlantStatus.Get(); ok {
			var from *time.Time
			if day, ok := ps.StatusValidFrom.Get(); ok {
				from = &day
			}
			row.Plant = ui.MassChangePlant(ps.PlantCode, ps.Status.Or(""), from)
		}
		if request, ok := c.WorkflowRequestID.Get(); ok {
			row.Approval = ui.ApprovalsPath + "/" + request.String()
		}
		out = append(out, row)
	}
	return out
}

// newMassChange is the empty form, for a person who may change
// materials.
func (s *Server) newMassChange(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showMassChange(w, r, p, m, http.StatusOK, ui.MassChangeForm{})
}

// showMassChange renders the form with what was typed, the plants to
// choose from, and a key kept or new; 403 with no form for a person who
// may not change materials.
func (s *Server) showMassChange(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.MassChangeForm) {
	if !m.may(permMaterialWrite) {
		s.render(w, r, http.StatusForbidden, ui.NewMassChange(s.page(i18n.MassChangeNew, ui.MaterialsPath, p, m), ui.MassChangeForm{Barred: true}))
		return
	}
	plant := r.PostFormValue(ui.FieldPlant)
	f.CSRF, f.Key, f.Plants = p.CSRF, keptOrNew(f.Key), s.plantOptions(r.Context(), m, plant)
	f.Groups = listedOrTyped(s.lookupList(r.Context(), m, ui.LookupMaterialGroup, uuid.Nil))
	f.Statuses = listedOrTyped(s.lookupList(r.Context(), m, ui.LookupPlantStatus, uuid.Nil))
	s.render(w, r, status, ui.NewMassChange(s.page(i18n.MassChangeNew, ui.MaterialsPath, p, m), f))
}

// massTyped reads the form as sent: what was typed, the change it asks
// for but its materials, and the numbers; ok is false when something is
// to be typed again, said beside it.
func massTyped(form url.Values, f *ui.MassChangeForm) (gen.MaterialMassChangeCreate, []string, bool) {
	f.Materials, f.Group = form.Get(ui.FieldMassMaterials), strings.TrimSpace(form.Get(ui.FieldMaterialGroup))
	f.Status, f.From, f.Reason = strings.TrimSpace(form.Get(ui.FieldMassStatus)), strings.TrimSpace(form.Get(ui.FieldMassValidFrom)), form.Get(ui.FieldMassReason)
	numbers := strings.FieldsFunc(f.Materials, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' || r == '\t' })
	change := gen.MaterialMassChangeCreate{}
	setString(&change.MaterialGroup, f.Group)
	setString(&change.Reason, strings.TrimSpace(f.Reason))
	switch {
	case len(numbers) == 0:
		f.MaterialsError = i18n.MassChangeMaterialsNeeded
	case len(numbers) > ui.MassChangeMaxNumbers:
		f.MaterialsError = i18n.MassChangeMaterialsTooMany
	}
	for i, n := range numbers {
		if f.MaterialsError == "" && slices.Contains(numbers[:i], n) {
			f.MaterialsError, f.MaterialsArg = i18n.MassChangeMaterialsTwice, n
		}
	}
	plantStatus(form.Get(ui.FieldPlant), f, &change)
	return change, numbers, f.MaterialsError == "" && f.PlantError == "" && f.FromError == ""
}

// plantStatus is the status the change sets at the plant chosen, the
// mass change asking for a group or a plant: a code from a day (at once
// when none), or none typed removing the status.
func plantStatus(plant string, f *ui.MassChangeForm, change *gen.MaterialMassChangeCreate) {
	id, err := uuid.Parse(plant)
	switch {
	case plant == "" && f.Group == "":
		f.PlantError = i18n.MassChangeNothing
		return
	case plant == "" && (f.Status != "" || f.From != ""):
		f.PlantError = i18n.MassChangePlantNeeded
		return
	case plant == "":
		return
	case err != nil:
		f.PlantError = i18n.MassChangePlantNeeded
		return
	}
	ps := gen.MaterialMassPlantStatus{PlantID: id}
	if f.Status != "" {
		ps.Status = gen.NewNilString(f.Status)
	} else {
		ps.Status.SetToNull()
	}
	if f.From != "" {
		day, err := time.Parse(time.DateOnly, f.From)
		switch {
		case err != nil:
			f.FromError = i18n.MassChangeDateInvalid
		case f.Status == "":
			f.FromError = i18n.MassChangeValidFromAlone
		default:
			ps.StatusValidFrom = gen.NewOptDate(day)
		}
	}
	change.PlantStatus = gen.NewOptMaterialMassPlantStatus(ps)
}

// requestMassChange requests the mass change typed: its materials looked
// up by number, then sent; done, the list says so; refused, the form says
// why with what was typed.
func (s *Server) requestMassChange(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.MassChangesPath, i18n.MassChangeBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	f := ui.MassChangeForm{Key: key}
	change, numbers, ok := massTyped(r.PostForm, &f)
	if !ok || !m.may(permMaterialWrite) {
		s.showMassChange(w, r, p, m, http.StatusUnprocessableEntity, f)
		return
	}
	if change.MaterialIds, ok = s.massMaterials(w, r, p, m, numbers, &f); !ok {
		return
	}
	if f.MaterialsError != "" {
		s.showMassChange(w, r, p, m, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.CreateMaterialMassChange(r.Context(), &change, gen.CreateMaterialMassChangeParams{IdempotencyKey: key})
	if _, ok := res.(*gen.MaterialMassChangeHeaders); ok {
		http.Redirect(w, r, ui.MassChangesPath+"?done=requested", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "createMaterialMassChange", res, err)
	if !show {
		return
	}
	f.Key = "" // the API keeps its refusal under the key: a resend is another request
	f.Refusal = explainIn(i18n.MaterialFormProblems, i18n.MassChangeSendRefused, prob, m)
	s.showMassChange(w, r, p, m, int(prob.Status), f)
}

// massMaterials are the materials of the numbers, looked up one by one;
// a number that names none is said beside the field (MaterialsError).
// ok is false when the answer is already written: a lookup refused or
// unavailable.
func (s *Server) massMaterials(w http.ResponseWriter, r *http.Request, p *person, m me, numbers []string, f *ui.MassChangeForm) ([]uuid.UUID, bool) {
	ids := make([]uuid.UUID, 0, len(numbers))
	for _, n := range numbers {
		id, found, refused := s.materialByNumber(r.Context(), n)
		if refused != nil {
			prob, show := s.refusal(w, r, p, "listMaterials", refused.res, refused.err)
			if show {
				f.Key = ""
				f.Refusal = explainIn(i18n.MaterialProblems, i18n.MassChangeLookupRefused, prob, m)
				s.showMassChange(w, r, p, m, int(prob.Status), *f)
			}
			return nil, false
		}
		if !found {
			f.MaterialsError, f.MaterialsArg = i18n.MassChangeMaterialsUnknown, n
			return nil, true
		}
		ids = append(ids, id)
	}
	return ids, true
}

// unansweredCall is a call the API did not answer as asked.
type unansweredCall struct {
	res any
	err error
}

// materialByNumber is the material of the number: found false when none
// has it; the call when the API did not answer it.
func (s *Server) materialByNumber(ctx context.Context, number string) (uuid.UUID, bool, *unansweredCall) {
	res, err := s.API.ListMaterials(ctx, gen.ListMaterialsParams{Number: gen.NewOptString(number), PageSize: gen.NewOptInt32(1)})
	page, ok := res.(*gen.MaterialPage)
	if !ok {
		return uuid.UUID{}, false, &unansweredCall{res: res, err: err}
	}
	if len(page.Items) == 0 {
		return uuid.UUID{}, false, nil
	}
	return page.Items[0].ID, true, nil
}
