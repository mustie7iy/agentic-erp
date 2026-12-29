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

// The forms of the org units (createOrgUnit, updateOrgUnit; batch 123,
// lane orgunits; ADR-0003; SAP OX10/OX09/OX01-light): a new unit of a
// company, of a kind, with its code, name, parent and a plant's region;
// and a unit's change of its name, parent and region, sent as a merge
// patch of what changed at the version it was opened at (If-Match). The
// parent is chosen among the units the API lists to the person (a
// company's, for a change); every rule is the API's (tenancy.invalid_parent,
// tenancy.invalid_region, tenancy.org_unit_code_taken,
// tenancy.unknown_org_unit_kind), said by its code with what was typed
// kept. A unit is created inactive; its page activates it.

// orgUnitNewFields are the new unit's fields as the form posts them.
var orgUnitNewFields = []string{ui.FieldCompany, ui.FieldOrgUnitKind, ui.FieldOrgUnitCode, ui.FieldOrgUnitName, ui.FieldOrgUnitParent,
	ui.FieldOrgUnitRegion}

// orgUnitBarred answers a person who may not manage org units with the
// form's page that says so (403), reading nothing more; false when they
// may. unit is the unit's page for its change, "" for a new unit.
func (s *Server) orgUnitBarred(w http.ResponseWriter, r *http.Request, p *person, m me, unit string) bool {
	if m.may(permManageOrg) {
		return false
	}
	f := ui.OrgUnitForm{Unit: unit, Barred: true}
	if unit == "" {
		s.render(w, r, http.StatusForbidden, ui.NewOrgUnit(s.page(i18n.OrgUnitNew, ui.OrgUnitsPath, p, m), f))
	} else {
		s.render(w, r, http.StatusForbidden, ui.ChangeOrgUnit(s.page(i18n.OrgUnitEditTitle, ui.OrgUnitsPath, p, m), f))
	}
	return true
}

// orgUnitParents are the units a unit may name as its parent, chosen by
// id, the chosen one marked: each by its code and name, after its
// company's name when the units are of several companies; never the unit
// itself (skip). None when they could not be read.
func orgUnitParents(units []gen.OrgUnit, companies map[uuid.UUID]string, skip uuid.UUID, chosen string, several bool) []ui.Option {
	out := make([]ui.Option, 0, len(units))
	for _, u := range units {
		if u.ID == skip {
			continue
		}
		text := codeName(u.Code, u.Name)
		if several {
			text = codeName(companies[u.LegalEntityID], "· "+text)
		}
		out = append(out, ui.Option{Value: u.ID.String(), Text: text, Selected: u.ID.String() == chosen})
	}
	return out
}

// orgUnitNewChoices are the new unit's form's companies and parents: the
// units of every company the person sees, by code (one page of
// maxOrgUnits), each after its company's name.
func (s *Server) orgUnitNewChoices(ctx context.Context, m me, f *ui.OrgUnitForm) {
	companies := s.companies(ctx, m)
	f.Companies = companyOptions(companies, f.Values[ui.FieldCompany])
	units, _ := s.orgUnitsBy(ctx, m, "", "") // why not is logged; the form then offers no parent
	f.Parents = orgUnitParents(units, companies, uuid.Nil, f.Values[ui.FieldOrgUnitParent], true)
}

// orgUnitNew is the form, its company the one the address names, else
// the only one the person sees.
func (s *Server) orgUnitNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.orgUnitBarred(w, r, p, m, "") {
		return
	}
	f := ui.OrgUnitForm{CSRF: p.CSRF, Key: uuid.NewString(), Values: map[string]string{ui.FieldCompany: r.URL.Query().Get(ui.FieldCompany)}}
	s.orgUnitNewChoices(r.Context(), m, &f)
	if f.Values[ui.FieldCompany] == "" && len(f.Companies) == 1 {
		f.Values[ui.FieldCompany], f.Companies[0].Selected = f.Companies[0].Value, true
	}
	f.Regions = s.orgUnitRegions(r.Context(), m, f.Values[ui.FieldCompany])
	s.render(w, r, http.StatusOK, ui.NewOrgUnit(s.page(i18n.OrgUnitNew, ui.OrgUnitsPath, p, m), f))
}

// orgUnitCreate creates the unit: done, the person goes to its page,
// which says so; not valid, the form says why with what was typed and
// its key kept; refused, the form says why with a new key (the API keeps
// its refusal under the one sent).
func (s *Server) orgUnitCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewOrgUnitPath, i18n.OrgUnitBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.orgUnitBarred(w, r, p, m, "") {
		return
	}
	ctx := r.Context()
	f := ui.OrgUnitForm{CSRF: p.CSRF, Key: key, Values: map[string]string{}, Errors: map[string]ui.FormSaid{}}
	for _, name := range orgUnitNewFields {
		f.Values[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	for _, name := range []string{ui.FieldOrgUnitCode, ui.FieldOrgUnitRegion} {
		f.Values[name] = strings.ToUpper(f.Values[name])
	}
	s.orgUnitNewChoices(ctx, m, &f)
	f.Regions = s.orgUnitRegions(ctx, m, f.Values[ui.FieldCompany])
	shell := s.page(i18n.OrgUnitNew, ui.OrgUnitsPath, p, m)
	body := orgUnitNewBody(&f)
	if body == nil {
		s.render(w, r, http.StatusUnprocessableEntity, ui.NewOrgUnit(shell, f))
		return
	}
	res, err := s.API.CreateOrgUnit(ctx, body, gen.CreateOrgUnitParams{IdempotencyKey: key})
	if got, ok := res.(*gen.OrgUnitHeaders); ok {
		http.Redirect(w, r, orgUnitPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createOrgUnit", res, err); show {
		f.Refusal, f.Key = explainIn(i18n.OrgUnitProblems, i18n.OrgUnitCreateRefused, prob, m), uuid.NewString()
		s.render(w, r, int(prob.Status), ui.NewOrgUnit(shell, f))
	}
}

// orgUnitNewBody checks what was sent: the unit to create, or nil with
// what is wrong said on the form. The code's and region's patterns are
// the API's to judge.
func orgUnitNewBody(f *ui.OrgUnitForm) *gen.OrgUnitCreate {
	v := f.Values
	body := gen.OrgUnitCreate{Kind: v[ui.FieldOrgUnitKind], Code: v[ui.FieldOrgUnitCode], Name: v[ui.FieldOrgUnitName],
		Region: optional(v[ui.FieldOrgUnitRegion])}
	company, err := uuid.Parse(v[ui.FieldCompany])
	if err != nil {
		f.Errors[ui.FieldCompany] = ui.FormSaid{Key: i18n.OrgUnitCompanyNeeded}
	}
	body.LegalEntityID = company
	for name, said := range map[string]i18n.Key{ui.FieldOrgUnitKind: i18n.OrgUnitKindNeeded, ui.FieldOrgUnitCode: i18n.OrgUnitCodeNeeded,
		ui.FieldOrgUnitName: i18n.OrgUnitNameNeeded} {
		if v[name] == "" {
			f.Errors[name] = ui.FormSaid{Key: said}
		}
	}
	body.ParentID = orgUnitParentOf(v[ui.FieldOrgUnitParent], f.Errors)
	if len(f.Errors) > 0 {
		return nil
	}
	return &body
}

// orgUnitParentOf is the parent chosen: none for none; one that is no id
// (not the form's) is said on its field.
func orgUnitParentOf(v string, errs map[string]ui.FormSaid) gen.OptUUID {
	parent, valid := idParam(v)
	if !valid {
		errs[ui.FieldOrgUnitParent] = ui.FormSaid{Key: i18n.OrgUnitParentUnknown}
	}
	return parent
}

// orgUnitEditOpen is the unit's id from the address and who the person
// is, for a person who may change org units; ok is false when the answer
// is already written.
func (s *Server) orgUnitEditOpen(w http.ResponseWriter, r *http.Request, p *person) (uuid.UUID, me, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, me{}, false
	}
	m, ok := s.whoami(w, r, p)
	return id, m, ok && !s.orgUnitBarred(w, r, p, m, orgUnitPath(id))
}

// orgUnitRegions are the regions a new unit's is chosen from: the tax
// jurisdictions of the company chosen, asked for again when it changes.
// A company chosen whose tax codes name none leaves the region typed,
// as the change form does: a drop-down of nothing could name no region.
func (s *Server) orgUnitRegions(ctx context.Context, m me, company string) ui.Lookup {
	l := s.lookupList(ctx, m, ui.LookupTaxJurisdiction, uuidOr(company))
	if uuidOr(company) == uuid.Nil {
		return l
	}
	return listedOrTyped(l)
}

// orgUnitChangeOf is the change form of the unit at the ETag with its
// key (a new one for ""), its parents its company's other units.
func (s *Server) orgUnitChangeOf(ctx context.Context, m me, u gen.OrgUnit, p *person, tag, key string, values map[string]string) ui.OrgUnitForm {
	f := ui.OrgUnitForm{Unit: orgUnitPath(u.ID), Code: u.Code, Action: ui.OrgUnitPart(u.ID.String(), ui.OrgUnitEdit), CSRF: p.CSRF, ETag: tag,
		Key: keptOrNew(key), Values: values, Errors: map[string]ui.FormSaid{}}
	units, _ := s.orgUnitsOf(ctx, u.LegalEntityID) // why not is logged; the form then offers no parent
	f.Parents = orgUnitParents(units, nil, u.ID, values[ui.FieldOrgUnitParent], false)
	// A company whose tax codes name no jurisdiction leaves the region typed.
	f.Regions = listedOrTyped(s.lookupList(ctx, m, ui.LookupTaxJurisdiction, u.LegalEntityID))
	return f
}

// orgUnitAsIs are the change form's values for the unit as it is.
func orgUnitAsIs(u gen.OrgUnit) map[string]string {
	parent := ""
	if id, ok := u.ParentID.Get(); ok {
		parent = id.String()
	}
	return map[string]string{ui.FieldOrgUnitName: u.Name, ui.FieldOrgUnitParent: parent, ui.FieldOrgUnitRegion: u.Region.Or("")}
}

// orgUnitEdit is the change form, holding the unit as it is.
func (s *Server) orgUnitEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, m, ok := s.orgUnitEditOpen(w, r, p)
	if !ok {
		return
	}
	u, tag, ok := s.readOrgUnit(w, r, p, m, id, i18n.OrgUnitEditTitle)
	if !ok {
		return
	}
	f := s.orgUnitChangeOf(r.Context(), m, u, p, tag, "", orgUnitAsIs(u))
	s.render(w, r, http.StatusOK, ui.ChangeOrgUnit(s.page(i18n.OrgUnitEditTitle, ui.OrgUnitsPath, p, m), f))
}

// orgUnitSave sends what the person changed: done, the unit's page says
// so; not valid, the form says what is wrong with its key kept (nothing
// was sent under it); refused, the form is drawn again on the unit as it
// is now, with what was typed, the refusal and a new key.
func (s *Server) orgUnitSave(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.OrgUnitPart(id.String(), ui.OrgUnitEdit), i18n.OrgUnitBackTo)
	if !ok {
		return
	}
	if id, m, ok := s.orgUnitEditOpen(w, r, p); ok {
		s.orgUnitSaveSend(w, r, p, m, id, ifMatch, key)
	}
}

// orgUnitSaveSend reads the unit, and sends the changes typed against it.
func (s *Server) orgUnitSaveSend(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, ifMatch, key string) {
	shell := s.page(i18n.OrgUnitEditTitle, ui.OrgUnitsPath, p, m)
	u, _, ok := s.readOrgUnit(w, r, p, m, id, i18n.OrgUnitEditTitle)
	if !ok {
		return
	}
	ctx := r.Context()
	typed := map[string]string{}
	for _, name := range []string{ui.FieldOrgUnitName, ui.FieldOrgUnitParent, ui.FieldOrgUnitRegion} {
		typed[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	typed[ui.FieldOrgUnitRegion] = strings.ToUpper(typed[ui.FieldOrgUnitRegion])
	f := s.orgUnitChangeOf(ctx, m, u, p, ifMatch, key, typed)
	body := orgUnitPatch(u, &f)
	if body == nil {
		s.render(w, r, http.StatusUnprocessableEntity, ui.ChangeOrgUnit(shell, f))
		return
	}
	res, err := s.API.UpdateOrgUnit(ctx, body, gen.UpdateOrgUnitParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := res.(*gen.UpdateOrgUnitOKHeaders); done {
		http.Redirect(w, r, orgUnitPath(id)+"?done=changed", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "updateOrgUnit", res, err)
	if !show {
		return
	}
	now, tag, ok := s.readOrgUnit(w, r, p, m, id, i18n.OrgUnitEditTitle)
	if !ok {
		return
	}
	again := s.orgUnitChangeOf(ctx, m, now, p, tag, "", typed)
	again.Refusal = explainIn(i18n.OrgUnitProblems, i18n.OrgUnitChangeRefused, prob, m)
	s.render(w, r, int(prob.Status), ui.ChangeOrgUnit(shell, again))
}

// orgUnitPatch is the merge patch of what the person changed against the
// unit as it is (a parent or region emptied is cleared: null), or nil
// with what is wrong said on the form (nothing changed is said on the
// name).
func orgUnitPatch(u gen.OrgUnit, f *ui.OrgUnitForm) *gen.OrgUnitUpdate {
	v, was := f.Values, orgUnitAsIs(u)
	var body gen.OrgUnitUpdate
	switch name := v[ui.FieldOrgUnitName]; {
	case name == "":
		f.Errors[ui.FieldOrgUnitName] = ui.FormSaid{Key: i18n.OrgUnitNameNeeded}
	case name != was[ui.FieldOrgUnitName]:
		body.Name = gen.NewOptString(name)
	}
	if parent := v[ui.FieldOrgUnitParent]; parent != was[ui.FieldOrgUnitParent] {
		if id, set := orgUnitParentOf(parent, f.Errors).Get(); set {
			body.ParentID = gen.NewOptNilUUID(id)
		} else {
			body.ParentID.SetToNull()
		}
	}
	if region := v[ui.FieldOrgUnitRegion]; region != was[ui.FieldOrgUnitRegion] {
		body.Region = gen.NewOptNilString(region)
		if region == "" {
			body.Region.SetToNull()
		}
	}
	if len(f.Errors) > 0 {
		return nil
	}
	if !body.Name.Set && !body.ParentID.Set && !body.Region.Set {
		f.Errors[ui.FieldOrgUnitName] = ui.FormSaid{Key: i18n.OrgUnitNothingChanged}
		return nil
	}
	return &body
}
