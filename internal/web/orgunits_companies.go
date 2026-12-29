package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The companies' writes (createLegalEntity, updateLegalEntity, activate-,
// block-, unblockLegalEntity; batch 123, lane orgunits; ADR-0003; SAP
// OX02-light) on Finance's built list and page (accounts_companies.go):
// a new company with its code, legal name, country, local currency and
// fiscal calendar (immutable once created but its name); its name's
// change at the version read (If-Match); and the decision its status
// allows on its page. No operation lists the fiscal calendars: the form
// offers those the companies the person sees keep (as the walkthrough
// takes an existing company's), by the codes of the companies that keep
// each. A company is created inactive; its page activates it, and only
// then may documents and postings name it.

// companyFormDone is the notice of what was just done on a company, by
// the address's word.
var companyFormDone = map[string]i18n.Key{"created": i18n.OrgUnitCompanyDoneCreated, "changed": i18n.OrgUnitCompanyDoneChanged,
	ui.OrgUnitActivate: i18n.OrgUnitCompanyDoneActivated, ui.OrgUnitBlock: i18n.OrgUnitCompanyDoneBlocked,
	ui.OrgUnitUnblock: i18n.OrgUnitCompanyDoneUnblocked}

// companyFormFields are the new company's fields as the form posts them.
var companyFormFields = []string{ui.FieldOrgUnitCode, ui.FieldOrgUnitName, ui.FieldCompanyFormCountry, ui.FieldCompanyFormCurrency,
	ui.FieldCompanyFormCalendar}

// companyFormManage is what the company's page offers a person who may
// manage companies, at the ETag read: its change form, its org units and
// the decision its status allows; only what was done and its org units
// to one who may not.
func companyFormManage(e gen.LegalEntity, m me, p *person, tag string, q url.Values, t orgUnitTyped) ui.CompanyFormManage {
	id := e.ID.String()
	ma := ui.CompanyFormManage{Done: companyFormDone[q.Get("done")], Units: ui.OrgUnitsFor(url.Values{ui.FieldCompany: {id}})}
	if m.may(permManageOrg) {
		ma.Edit = ui.CompanyEditPath(id)
		ma.Actions = orgUnitActions(e.Status, func(verb string) string { return ui.CompanyFormPart(id, verb) }, p, tag, t, true)
	}
	return ma
}

// companyFormTag is the ETag of a company read.
func companyFormTag(got *gen.GetLegalEntityOKHeaders) string {
	return got.ETag.Or(etag.Format(got.Response.Version))
}

// companyFormBarred answers a person who may not manage companies with
// the form's page that says so (403), reading nothing more; false when
// they may. company is the company's page for its change, "" for a new
// one.
func (s *Server) companyFormBarred(w http.ResponseWriter, r *http.Request, p *person, m me, company string) bool {
	if m.may(permManageOrg) {
		return false
	}
	if company == "" {
		s.render(w, r, http.StatusForbidden, ui.CompanyFormNewScreen(s.page(i18n.OrgUnitCompanyNew, ui.CompaniesPath, p, m),
			ui.CompanyFormNew{Barred: true}))
	} else {
		s.render(w, r, http.StatusForbidden, ui.CompanyFormEditScreen(s.page(i18n.OrgUnitCompanyEdit, ui.CompaniesPath, p, m),
			ui.CompanyFormEdit{Company: company, Barred: true}))
	}
	return true
}

// companyFormCalendars are the fiscal calendars the companies keep, each
// named by the codes of its companies, the chosen one marked; the only
// one chosen when nothing is.
func companyFormCalendars(entities map[uuid.UUID]gen.LegalEntity, chosen string) []ui.Option {
	codes := map[uuid.UUID][]string{}
	for _, e := range entities {
		codes[e.FiscalCalendarID] = append(codes[e.FiscalCalendarID], e.Code)
	}
	if chosen == "" && len(codes) == 1 {
		for id := range codes {
			chosen = id.String()
		}
	}
	out := make([]ui.Option, 0, len(codes))
	for id, of := range codes {
		slices.Sort(of)
		out = append(out, ui.Option{Value: id.String(), Text: strings.Join(of, ", "), Selected: id.String() == chosen})
	}
	// A company's code is the tenant's alone: no two calendars are named
	// alike.
	slices.SortFunc(out, func(a, b ui.Option) int { return strings.Compare(a.Text, b.Text) })
	return out
}

// companyFormLists are the lists the new company's country and local
// currency are chosen from: the countries the workspace ships and the
// currencies the API posts in (ADR-0087), which the API judges either
// way.
func (s *Server) companyFormLists(ctx context.Context, m me, f *ui.CompanyFormNew) {
	f.Countries, f.Currencies = s.lookupList(ctx, m, ui.LookupCountry, uuid.Nil), s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil)
}

// companyFormNew is the new company's form.
func (s *Server) companyFormNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.companyFormBarred(w, r, p, m, "") {
		return
	}
	f := ui.CompanyFormNew{CSRF: p.CSRF, Key: uuid.NewString(), Values: map[string]string{}, Calendars: companyFormCalendars(s.entities(r.Context(), m), "")}
	s.companyFormLists(r.Context(), m, &f)
	for _, c := range f.Calendars {
		if c.Selected {
			f.Values[ui.FieldCompanyFormCalendar] = c.Value
		}
	}
	s.render(w, r, http.StatusOK, ui.CompanyFormNewScreen(s.page(i18n.OrgUnitCompanyNew, ui.CompaniesPath, p, m), f))
}

// companyFormCreate creates the company: done, the person goes to its
// page, which says so; not valid, the form says why with what was typed
// and its key kept; refused, with a new key.
func (s *Server) companyFormCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewCompanyPath, i18n.OrgUnitCompanyBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.companyFormBarred(w, r, p, m, "") {
		return
	}
	ctx := r.Context()
	f := ui.CompanyFormNew{CSRF: p.CSRF, Key: key, Values: map[string]string{}, Errors: map[string]ui.FormSaid{}}
	for _, name := range companyFormFields {
		f.Values[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	for _, name := range []string{ui.FieldOrgUnitCode, ui.FieldCompanyFormCountry, ui.FieldCompanyFormCurrency} {
		f.Values[name] = strings.ToUpper(f.Values[name])
	}
	f.Calendars = companyFormCalendars(s.entities(ctx, m), f.Values[ui.FieldCompanyFormCalendar])
	s.companyFormLists(ctx, m, &f)
	shell := s.page(i18n.OrgUnitCompanyNew, ui.CompaniesPath, p, m)
	body := companyFormBody(&f)
	if body == nil {
		s.render(w, r, http.StatusUnprocessableEntity, ui.CompanyFormNewScreen(shell, f))
		return
	}
	res, err := s.API.CreateLegalEntity(ctx, body, gen.CreateLegalEntityParams{IdempotencyKey: key})
	if got, ok := res.(*gen.LegalEntityHeaders); ok {
		http.Redirect(w, r, ui.CompanyPath(got.Response.ID.String())+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createLegalEntity", res, err); show {
		f.Refusal, f.Key = explainIn(i18n.OrgUnitProblems, i18n.OrgUnitCompanyCreateRefused, prob, m), uuid.NewString()
		s.render(w, r, int(prob.Status), ui.CompanyFormNewScreen(shell, f))
	}
}

// companyFormBody checks what was sent: the company to create, or nil
// with what is wrong said on the form. The patterns of the code, the
// country and the currency, and whether the country and currency exist,
// are the API's to judge.
func companyFormBody(f *ui.CompanyFormNew) *gen.LegalEntityCreate {
	v := f.Values
	body := gen.LegalEntityCreate{Code: v[ui.FieldOrgUnitCode], Name: v[ui.FieldOrgUnitName], CountryCode: v[ui.FieldCompanyFormCountry],
		LocalCurrency: v[ui.FieldCompanyFormCurrency]}
	for name, said := range map[string]i18n.Key{ui.FieldOrgUnitCode: i18n.OrgUnitCodeNeeded, ui.FieldOrgUnitName: i18n.OrgUnitNameNeeded,
		ui.FieldCompanyFormCountry: i18n.OrgUnitCompanyCountryNeeded, ui.FieldCompanyFormCurrency: i18n.OrgUnitCompanyCurrencyNeeded} {
		if v[name] == "" {
			f.Errors[name] = ui.FormSaid{Key: said}
		}
	}
	calendar, err := uuid.Parse(v[ui.FieldCompanyFormCalendar])
	if err != nil {
		f.Errors[ui.FieldCompanyFormCalendar] = ui.FormSaid{Key: i18n.OrgUnitCompanyCalendarNeeded}
	}
	body.FiscalCalendarID = calendar
	if len(f.Errors) > 0 {
		return nil
	}
	return &body
}

// companyFormEditOpen is the company's id from the address and who the
// person is, for a person who may change companies; ok is false when
// the answer is already written.
func (s *Server) companyFormEditOpen(w http.ResponseWriter, r *http.Request, p *person) (uuid.UUID, me, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, me{}, false
	}
	m, ok := s.whoami(w, r, p)
	return id, m, ok && !s.companyFormBarred(w, r, p, m, ui.CompanyPath(id.String()))
}

// companyFormRead reads the company for its change form, and its ETag;
// ok is false when the answer is already written (not found, or its
// refusal).
func (s *Server) companyFormRead(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.LegalEntity, string, bool) {
	res, err := s.API.GetLegalEntity(r.Context(), gen.GetLegalEntityParams{ID: id})
	d := docRead{op: "getLegalEntity", list: ui.CompaniesPath, title: i18n.OrgUnitCompanyEdit, heading: i18n.MasterCompanyRefused,
		back: i18n.OrgUnitCompanyBack}
	return readTagged(s, w, r, p, m, d, res, err, func(h *gen.GetLegalEntityOKHeaders) (gen.LegalEntity, string) { return h.Response, companyFormTag(h) })
}

// companyFormEditOf is the change form of the company at the ETag with
// its key (a new one for "") and the name the form holds.
func companyFormEditOf(e gen.LegalEntity, p *person, tag, key, name string) ui.CompanyFormEdit {
	id := e.ID.String()
	return ui.CompanyFormEdit{Company: ui.CompanyPath(id), Code: e.Code, Action: ui.CompanyEditPath(id), CSRF: p.CSRF, ETag: tag, Key: keptOrNew(key),
		Values: map[string]string{ui.FieldOrgUnitName: name}, Errors: map[string]ui.FormSaid{}}
}

// companyFormEdit is the change form, holding the company's name.
func (s *Server) companyFormEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, m, ok := s.companyFormEditOpen(w, r, p)
	if !ok {
		return
	}
	if e, tag, ok := s.companyFormRead(w, r, p, m, id); ok {
		f := companyFormEditOf(e, p, tag, "", e.Name)
		s.render(w, r, http.StatusOK, ui.CompanyFormEditScreen(s.page(i18n.OrgUnitCompanyEdit, ui.CompaniesPath, p, m), f))
	}
}

// companyFormSave sends the name typed: done, the company's page says
// so; not valid (empty, or as it was), the form says so with its key
// kept; refused, the form is drawn again on the company as it is now
// with what was typed, the refusal and a new key.
func (s *Server) companyFormSave(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.CompanyEditPath(id.String()), i18n.OrgUnitCompanyBackTo)
	if !ok {
		return
	}
	id, m, ok := s.companyFormEditOpen(w, r, p)
	if !ok {
		return
	}
	e, _, ok := s.companyFormRead(w, r, p, m, id)
	if !ok {
		return
	}
	shell := s.page(i18n.OrgUnitCompanyEdit, ui.CompaniesPath, p, m)
	name := strings.TrimSpace(r.PostForm.Get(ui.FieldOrgUnitName))
	f := companyFormEditOf(e, p, ifMatch, key, name)
	switch name {
	case "":
		f.Errors[ui.FieldOrgUnitName] = ui.FormSaid{Key: i18n.OrgUnitNameNeeded}
	case e.Name:
		f.Errors[ui.FieldOrgUnitName] = ui.FormSaid{Key: i18n.OrgUnitNothingChanged}
	}
	if len(f.Errors) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, ui.CompanyFormEditScreen(shell, f))
		return
	}
	res, err := s.API.UpdateLegalEntity(r.Context(), &gen.LegalEntityUpdate{Name: gen.NewOptString(name)},
		gen.UpdateLegalEntityParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := res.(*gen.UpdateLegalEntityOKHeaders); done {
		http.Redirect(w, r, ui.CompanyPath(id.String())+"?done=changed", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "updateLegalEntity", res, err)
	if !show {
		return
	}
	if now, tag, ok := s.companyFormRead(w, r, p, m, id); ok {
		again := companyFormEditOf(now, p, tag, "", name)
		again.Refusal = explainIn(i18n.OrgUnitProblems, i18n.OrgUnitCompanyChangeRefused, prob, m)
		s.render(w, r, int(prob.Status), ui.CompanyFormEditScreen(shell, again))
	}
}

// companyFormDecide takes the decision verb on the company at the
// version its page read with the form's own key: done, its page says
// so; a block without its reason, the page says so with the key kept;
// refused, the page is drawn again fresh with the refusal.
func (s *Server) companyFormDecide(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, ui.CompanyPath(id.String()), i18n.OrgUnitCompanyBackTo)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := orgUnitTyped{verb: verb, text: r.PostForm.Get(ui.FieldComment)}
		if t.textErr = reasonError(t.text, verb == ui.OrgUnitBlock); t.textErr != "" {
			t.key = key
			s.showCompany(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.orgUnitSend(r, true, verb, id, ifMatch, key, t.text)
		if _, done := res.(*gen.UpdateLegalEntityOKHeaders); done {
			http.Redirect(w, r, ui.CompanyPath(id.String())+"?done="+verb, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, companyFormVerbOps[verb], res, err); show {
			s.showCompany(w, r, p, m, id, int(prob.Status), orgUnitTyped{verb: verb, text: t.text},
				explainIn(i18n.OrgUnitProblems, i18n.OrgUnitCompanyDecisionRefused, prob, m))
		}
	}
}
