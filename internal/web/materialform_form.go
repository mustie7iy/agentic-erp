package web

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The material form's pages (batch 120): a new material's
// (createMaterial) and a change of one (updateMaterial at the ETag the
// form was opened with), each with a fresh idempotency key. A person who
// may not write materials gets neither form, on GET or POST, and nothing
// more is read for them. Saved, the person goes to the material, whose
// page says what waits for approval.

// materialFormDefaultType is a new material's type until another is
// chosen: a good bought and sold from stock, as the pilot's are.
const materialFormDefaultType = "trading_good"

// materialFormMay reads the signed-in person; ok is false when the answer
// is written: the API's own, or, for a person who may not write
// materials, the page that says so with 403 and no form.
func (s *Server) materialFormMay(w http.ResponseWriter, r *http.Request, p *person, edit bool) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permMaterialWrite) {
		s.render(w, r, http.StatusForbidden, ui.MaterialFormPage(s.materialFormShell(p, m, edit), ui.MaterialForm{Barred: true, Edit: edit}))
		return m, false
	}
	return m, ok
}

// materialFormShell is the form's page in the shell: under the
// materials' row of the navigation.
func (s *Server) materialFormShell(p *person, m me, edit bool) ui.Shell {
	title := i18n.MaterialFormNew
	if edit {
		title = i18n.MaterialFormEdit
	}
	return s.page(title, ui.MaterialsPath, p, m)
}

// materialFormNew is the form of a new material, of the company the
// address names (else the default, defaultCompany).
func (s *Server) materialFormNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.materialFormMay(w, r, p, false)
	if !ok {
		return
	}
	t := newMaterialTyped()
	t.v[ui.FieldCompany], t.v[ui.FieldMaterialFormType] = r.URL.Query().Get(ui.FieldCompany), materialFormDefaultType
	t.pad()
	s.showMaterialNew(w, r, p, m, http.StatusOK, t)
}

// showMaterialNew renders a new material's form with status, the plants
// of its company; with htmx, after its company was chosen, the form
// alone.
func (s *Server) showMaterialNew(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t materialTyped) {
	ctx := r.Context()
	options := companyOptions(s.companies(ctx, m), t.v[ui.FieldCompany])
	t.v[ui.FieldCompany] = defaultCompany(t.v[ui.FieldCompany], recentCompany(r), options)
	company, _ := uuid.Parse(t.v[ui.FieldCompany]) // uuid.Nil when there is none: no plants are read
	f := t.view(ui.NewMaterialPath, p, s.materialFormLists(ctx, m, company))
	f.Companies, f.Back = options, ui.MaterialsPath
	w.Header().Add("Vary", "HX-Request")
	if r.Header.Get("HX-Request") == "true" && t.op == ui.OpCompany {
		s.render(w, r, status, ui.MaterialFormView(f))
		return
	}
	s.render(w, r, status, ui.MaterialFormPage(s.materialFormShell(p, m, false), f))
}

// materialFormCreate creates the material (createMaterial), or, when a
// line was asked for or the company chosen instead, renders the form
// again. A form whose company was changed without the form being drawn
// for it is drawn for the company and sent only when sent again.
// Created, the person goes to the material; refused, the form says why
// and keeps what was typed.
func (s *Server) materialFormCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewMaterialPath, i18n.MaterialFormBack)
	if !ok {
		return
	}
	m, ok := s.materialFormMay(w, r, p, false)
	if !ok {
		return
	}
	t := readMaterialForm(r)
	switch {
	case t.op == ui.OpCompany || t.op == ui.OpMaterialFormAddText || t.op == ui.OpMaterialFormAddUnit:
		t.more()
		t.pad()
		s.showMaterialNew(w, r, p, m, http.StatusOK, t)
		return
	case t.switched():
		t.changed = true
		t.pad()
		s.showMaterialNew(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	ctx := r.Context()
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	t.check(loc, false)
	if s.languagesPicked(ctx, m, &t); !t.sound() {
		t.pad()
		s.showMaterialNew(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	company, _ := uuid.Parse(t.v[ui.FieldCompany]) // check refused one that is no id
	res, err := s.API.CreateMaterial(ctx, t.create(company), gen.CreateMaterialParams{IdempotencyKey: key})
	if got, ok := res.(*gen.MaterialHeaders); ok {
		http.Redirect(w, r, materialSaved(got.Response), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createMaterial", res, err); show {
		t.refuse(prob, m)
		t.pad()
		s.showMaterialNew(w, r, p, m, int(prob.Status), t)
	}
}

// materialFormOpen reads the person and the material a change's address
// names (getMaterial) with its ETag. ok is false when the answer is
// written: no such material, the API's refusal, or, for a material whose
// creation or change waits for approval, the page that says so with
// status and holds no form.
func (s *Server) materialFormOpen(w http.ResponseWriter, r *http.Request, p *person, status int) (me, gen.Material, string, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return me{}, gen.Material{}, "", false
	}
	m, ok := s.materialFormMay(w, r, p, true)
	if !ok {
		return m, gen.Material{}, "", false
	}
	res, err := s.API.GetMaterial(r.Context(), gen.GetMaterialParams{ID: id})
	got, ok := res.(*gen.GetMaterialOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getMaterial", res, err)
		switch {
		case !show:
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
		default:
			s.render(w, r, int(prob.Status), ui.RefusalPage(s.materialFormShell(p, m, true), i18n.MaterialFormOpenRefused, ui.MaterialsPath,
				i18n.MaterialFormBack, *explainIn(i18n.MaterialFormProblems, i18n.MaterialFormOpenRefused, prob, m)))
		}
		return m, gen.Material{}, "", false
	}
	mt := got.Response
	if mt.Status == "pending" || mt.PendingChangeID.Set {
		f := materialFacts(mt)
		f.Waiting, f.Change, f.ChangeNumber = true, idText(mt.PendingChangeID), mt.PendingChangeNumber.Or("")
		s.render(w, r, status, ui.MaterialFormPage(s.materialFormShell(p, m, true), f))
		return m, gen.Material{}, "", false
	}
	return m, mt, got.ETag.Or(""), true
}

// materialFacts is a change's form with what of the material does not
// change, under its number.
func materialFacts(mt gen.Material) ui.MaterialForm {
	return ui.MaterialForm{Edit: true, Number: mt.Number, Back: ui.MaterialPath(mt.ID.String()), Type: mt.MaterialType, BaseUnit: mt.BaseUnit,
		Batch: mt.BatchManaged, Serial: mt.SerialManaged}
}

// materialFormEdit is the form of a material's change, as the material
// is.
func (s *Server) materialFormEdit(w http.ResponseWriter, r *http.Request, p *person) {
	m, mt, tag, ok := s.materialFormOpen(w, r, p, http.StatusOK)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	t := materialTypedOf(loc, mt, tag)
	t.pad()
	s.showMaterialEdit(w, r, p, m, mt, http.StatusOK, t)
}

// showMaterialEdit renders a material's change with status: under its
// number, with what does not change as facts, and its company's plants.
func (s *Server) showMaterialEdit(w http.ResponseWriter, r *http.Request, p *person, m me, mt gen.Material, status int, t materialTyped) {
	f := t.view(ui.MaterialEditPath(mt.ID.String()), p, s.materialFormLists(r.Context(), m, mt.LegalEntityID))
	facts := materialFacts(mt)
	f.Edit, f.Number, f.Back, f.Type, f.BaseUnit, f.Batch, f.Serial = true, facts.Number, facts.Back, facts.Type, facts.BaseUnit, facts.Batch, facts.Serial
	s.render(w, r, status, ui.MaterialFormPage(s.materialFormShell(p, m, true), f))
}

// materialFormSave sends a material's change (updateMaterial, at the ETag
// the form was opened with), or, when a line was asked for instead,
// renders the form again at that ETag. A form that could not show the
// plants leaves them as they are. Saved, the person goes to the
// material; refused by the checks or by the API (a change meanwhile, a
// change that changes nothing), the form says why with what was typed
// and the ETag it was opened with, so sending it again never overwrites
// a change it did not show.
func (s *Server) materialFormSave(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.MaterialsPath, i18n.MaterialFormBack)
	if !ok {
		return
	}
	m, mt, _, ok := s.materialFormOpen(w, r, p, http.StatusConflict)
	if !ok {
		return
	}
	ctx := r.Context()
	t := readMaterialForm(r)
	if t.plantsOf == "" {
		t.plantsFrom(mt)
	}
	if t.op == ui.OpMaterialFormAddText || t.op == ui.OpMaterialFormAddUnit {
		t.more()
		t.pad()
		s.showMaterialEdit(w, r, p, m, mt, http.StatusOK, t)
		return
	}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	t.check(loc, true)
	held := make([]string, 0, len(mt.Descriptions))
	for _, d := range mt.Descriptions {
		held = append(held, d.Language)
	}
	if s.languagesPicked(ctx, m, &t, held...); !t.sound() {
		t.pad()
		s.showMaterialEdit(w, r, p, m, mt, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.UpdateMaterial(ctx, t.change(mt), gen.UpdateMaterialParams{ID: mt.ID, IfMatch: t.ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.UpdateMaterialOKHeaders); ok {
		http.Redirect(w, r, materialSaved(got.Response), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateMaterial", res, err); show {
		t.refuse(prob, m)
		t.pad()
		s.showMaterialEdit(w, r, p, m, mt, int(prob.Status), t)
	}
}

// materialSaved is where a save goes: the change it became when that
// waits for approval, else the material, each told it was saved
// (done=saved, which both pages say in a notice).
func materialSaved(mt gen.Material) string {
	if c, ok := mt.PendingChangeID.Get(); ok {
		return ui.MaterialChangePath(c.String()) + "?done=" + materialDoneSaved
	}
	return ui.MaterialPath(mt.ID.String()) + "?done=" + materialDoneSaved
}

// materialLists are what the form offers of a company: its org units
// (its plants and storage locations) and why they could not be read, and
// the units of measure suggested.
type materialLists struct {
	company uuid.UUID
	orgs    []gen.OrgUnit
	err     i18n.Key
	units   []ui.Option
	picks   ui.MaterialFormPicks
}

// materialFormLists reads the company's org units (none for no company)
// and the units of measure not retired, each only for a person who may
// read them.
func (s *Server) materialFormLists(ctx context.Context, m me, company uuid.UUID) materialLists {
	l := materialLists{company: company}
	if company != uuid.Nil {
		b := s.orgUnits(ctx, m, company)
		l.orgs, l.err = b.units, b.err
	}
	l.picks = ui.MaterialFormPicks{Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil),
		Groups: listedOrTyped(s.lookupList(ctx, m, ui.LookupMaterialGroup, uuid.Nil)), Languages: s.lookupOf(m, ui.LookupLanguageTag)}
	if searches(l.picks.Units) {
		return l // the units' fields are drop-downs of the pick list: no suggestions are read besides
	}
	if list, ok := listed[*gen.UnitOfMeasureList](ctx, s, m, permReadMaterials, "listUnitsOfMeasure", func() (any, error) {
		return s.API.ListUnitsOfMeasure(ctx)
	}); ok {
		for _, u := range list.Items {
			if !u.Retired {
				l.units = append(l.units, option(u.Code, u.Name))
			}
		}
	}
	return l
}

// plants are the company's active plants, and any the form ticks, by
// code, each with its active storage locations and any the form ticks.
func (l materialLists) plants(t materialTyped) []ui.MaterialFormPlant {
	under := map[uuid.UUID][]gen.OrgUnit{}
	for _, u := range l.orgs {
		parent, ok := u.ParentID.Get()
		if ok && u.Kind == "storage_location" && (u.Status == "active" || slices.Contains(t.locations[parent.String()], u.ID.String())) {
			under[parent] = append(under[parent], u)
		}
	}
	var out []ui.MaterialFormPlant
	for _, u := range byCode(l.orgs) {
		id := u.ID.String()
		if u.Kind != "plant" || (u.Status != "active" && !t.plants[id]) {
			continue
		}
		p := ui.MaterialFormPlant{ID: id, Text: u.Code + " " + u.Name, Chosen: t.plants[id]}
		for _, loc := range byCode(under[u.ID]) {
			p.Locations = append(p.Locations, ui.Option{Value: loc.ID.String(), Text: loc.Code + " " + loc.Name,
				Selected: slices.Contains(t.locations[id], loc.ID.String())})
		}
		out = append(out, p)
	}
	return out
}

// byCode are the org units by their codes.
func byCode(units []gen.OrgUnit) []gen.OrgUnit {
	return slices.SortedFunc(slices.Values(units), func(a, b gen.OrgUnit) int { return strings.Compare(a.Code, b.Code) })
}

// view is the form as the page shows it, with the company's plants and
// the units suggested; the plants' company is sent back with it, none
// when the plants could not be read.
func (t materialTyped) view(action string, p *person, l materialLists) ui.MaterialForm {
	f := ui.MaterialForm{Action: action, CSRF: p.CSRF, Key: uuid.NewString(), ETag: t.ifMatch, Values: t.v, Errors: t.errs, Changed: t.changed,
		Plants: l.plants(t), PlantsSaid: t.plantsSaid, PlantsUnread: l.err, UnitOptions: l.units, Picks: l.picks, Confirm: t.confirm || t.v[ui.FieldMaterialFormConfirm] == "true",
		Confirmed: t.v[ui.FieldMaterialFormConfirm] == "true", Similar: t.similar, Refusal: t.refusal}
	if l.err == "" && l.company != uuid.Nil {
		f.PlantsOf = l.company.String()
	}
	for _, lines := range []struct {
		from []materialLine
		to   *[]ui.MaterialFormLine
	}{{t.texts, &f.Texts}, {t.units, &f.Units}} {
		for _, ln := range lines.from {
			*lines.to = append(*lines.to, ui.MaterialFormLine{No: ln.no, Values: ln.v, Errors: ln.errs, Refused: ln.refused, Focus: ln.focus})
		}
	}
	return f
}
