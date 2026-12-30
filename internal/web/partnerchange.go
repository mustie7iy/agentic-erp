package web

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A partner's master data changes that wait for approval (ADR-0040,
// T73k; lane scrsales): the request of a new bank account
// (requestBankAccountChange), an account's page (getBankAccount) with the
// request of its end (requestBankAccountEnd, at the account's ETag), and
// the request of a change of the partner's names, language or tax numbers
// (createPartnerChange, kind update, with what changed only). Each opens
// a pending partner change, which the supplier's page lists with its
// approval request. An account number typed is sent to the API and
// nowhere else.

// permChangeBank is the x-permission of the bank account requests.
const permChangeBank = "partner.bank.change"

// The forms' fields as the API takes them, checked the way the new
// supplier's are (suppliers_form.go).
var (
	bankChangeFields = []supplierField{
		{name: ui.FieldSupplierBankScheme, api: "account_scheme", required: true, max: 40},
		{name: ui.FieldSupplierBankNumber, api: "account_number", required: true, max: 34, shape: regexp.MustCompile(`^.{4,}$`), fold: unspaced},
		{name: ui.FieldSupplierBankBIC, api: "bic", max: 11, shape: bicCode, fold: strings.ToUpper},
		{name: ui.FieldSupplierBankInst, api: "institution_number", max: 3, shape: institutionNo},
		{name: ui.FieldSupplierBankTransit, api: "transit_number", max: 5, shape: transitNo},
		{name: ui.FieldSupplierBankCountry, api: "bank_country_code", required: true, max: 2, shape: countryCode, fold: strings.ToUpper},
		{name: ui.FieldSupplierBankHolder, api: "holder_name", required: true, max: 140},
		{name: ui.FieldSupplierBankFrom, api: "valid_from", required: true, date: true},
		{name: ui.FieldBankPurpose, api: "purpose", max: 40},
		{name: ui.FieldSupplierReason, api: "reason", required: true, max: 2000},
	}
	masterChangeFields = []supplierField{
		{name: ui.FieldSupplierFullName, api: "payload.name", required: true, max: 200},
		{name: ui.FieldSupplierLegalName, api: "payload.legal_name", max: 200},
		{name: ui.FieldSupplierLanguage, api: "payload.language", max: 2, shape: languageCode, fold: strings.ToLower},
		{name: ui.FieldSupplierReason, api: "reason", required: true, max: 2000},
	}
)

// The pages' reads, and the operations of each route.
var (
	opBankAccount  = Operation{ID: "getBankAccount", HiddenBy: permReadSuppliers}
	partnerReads   = []Operation{opMe, opGetPartner}
	bankAcctReads  = []Operation{opMe, opGetPartner, opBankAccount}
	partnerChanges = map[string][]Operation{
		"GET /suppliers/{id}/bank-accounts/new":       partnerReads,
		"POST /suppliers/{id}/bank-accounts/new":      append([]Operation{{ID: "requestBankAccountChange", HiddenBy: permChangeBank}}, partnerReads...),
		"GET /suppliers/{id}/bank-accounts/{account}": bankAcctReads,
		"POST /suppliers/{id}/bank-accounts/{account}/end": append([]Operation{{ID: "requestBankAccountEnd", HiddenBy: permChangeBank}},
			bankAcctReads...),
		"GET /suppliers/{id}/change":  {opMe, opGetPartner, opPickList},
		"POST /suppliers/{id}/change": {opMe, opGetPartner, opPickList, {ID: "createPartnerChange", HiddenBy: permChangeSuppliers}},
	}
)

// partnerChangeRoutes routes the pages; routes.go's screenRoutes calls it.
func (s *Server) partnerChangeRoutes(route func(string, http.HandlerFunc)) {
	accounts := ui.SuppliersPath + "/{id}/" + ui.BankAccountsSub
	route("GET "+accounts+"/new", s.signedIn(s.newBankAccount))
	route("POST "+accounts+"/new", s.signedIn(s.csrf(s.requestBankAccount)))
	route("GET "+accounts+"/{account}", s.signedIn(s.bankAccount))
	route("POST "+accounts+"/{account}/"+ui.BankAccountEnd, s.signedIn(s.csrf(s.endBankAccount)))
	route("GET "+ui.SuppliersPath+"/{id}/"+ui.PartnerChange, s.signedIn(s.masterChange))
	route("POST "+ui.SuppliersPath+"/{id}/"+ui.PartnerChange, s.signedIn(s.csrf(s.requestMasterChange)))
}

// partnerOf is the partner the address names, read for the person; ok
// is false when the answer is already written.
func (s *Server) partnerOf(w http.ResponseWriter, r *http.Request, p *person) (me, gen.BusinessPartner, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return me{}, gen.BusinessPartner{}, false
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return me{}, gen.BusinessPartner{}, false
	}
	bp, _, ok := s.readPartner(w, r, p, m, id, supplierReading)
	return m, bp, ok
}

// partnerChangeForm is a request's form for the partner: barred for a person
// without perm, else holding the draft and the pick lists of its bank's
// country and its language (shippedLists), and for the master data its tax
// numbers, with more empty lines when the person asked for them.
func (s *Server) partnerChangeForm(ctx context.Context, bp gen.BusinessPartner, p *person, m me, perm string, d supplierDraft, more bool) ui.PartnerChangeForm {
	f := ui.PartnerChangeForm{Number: bp.Number, Partner: bp.ID.String()}
	if !m.may(perm) {
		f.Barred = true
		return f
	}
	f.SupplierForm = ui.SupplierForm{PartnerLists: s.shippedLists(ctx, m), CSRF: p.CSRF, Key: uuid.NewString(), Values: d.values, Errors: d.errs, Refusal: d.refusal}
	if perm == permChangeSuppliers {
		f.TaxNumbers = s.taxNumbers(ctx, m, d, bp.CountryCode, more)
		f.TaxNumbers.Held = supplierPage(bp, nil).TaxIDs
	}
	return f
}

// newBankAccount is the new account's form, its scheme IBAN and its
// holder the partner's name until the person types others.
func (s *Server) newBankAccount(w http.ResponseWriter, r *http.Request, p *person) {
	m, bp, ok := s.partnerOf(w, r, p)
	if !ok {
		return
	}
	d := supplierDraft{values: map[string]string{ui.FieldSupplierBankScheme: "iban", ui.FieldSupplierBankHolder: bp.Name}}
	f := s.partnerChangeForm(r.Context(), bp, p, m, permChangeBank, d, false)
	s.render(w, r, barredOr(f.Barred), ui.NewBankAccount(s.page(i18n.BankChangeTitle, ui.SuppliersPath, p, m), f))
}

// barredOr is a form page's status: 403 for a person barred from it.
func barredOr(barred bool) int {
	if barred {
		return http.StatusForbidden
	}
	return http.StatusOK
}

// requestBankAccount requests the new account: done, the supplier's page
// says so; refused, the form says why, the account number asked again.
func (s *Server) requestBankAccount(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.SuppliersPath, i18n.SupplierBack)
	if !ok {
		return
	}
	m, bp, ok := s.partnerOf(w, r, p)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, bankChangeFields)
	d.check()
	page := s.page(i18n.BankChangeTitle, ui.SuppliersPath, p, m)
	if !m.may(permChangeBank) || !d.valid() {
		f := s.partnerChangeForm(r.Context(), bp, p, m, permChangeBank, d, false)
		s.render(w, r, barredOrRefused(f.Barred), ui.NewBankAccount(page, f))
		return
	}
	v := d.values
	body := &gen.BankChangeCreate{Purpose: optText(v[ui.FieldBankPurpose]), AccountNumber: v[ui.FieldSupplierBankNumber],
		AccountScheme: v[ui.FieldSupplierBankScheme], InstitutionNumber: optText(v[ui.FieldSupplierBankInst]), TransitNumber: optText(v[ui.FieldSupplierBankTransit]),
		Bic: optText(v[ui.FieldSupplierBankBIC]), BankCountryCode: v[ui.FieldSupplierBankCountry], HolderName: v[ui.FieldSupplierBankHolder],
		ValidFrom: dayOf(v[ui.FieldSupplierBankFrom]).Value, Reason: v[ui.FieldSupplierReason]}
	res, err := s.API.RequestBankAccountChange(r.Context(), body, gen.RequestBankAccountChangeParams{ID: bp.ID, IdempotencyKey: key})
	if _, done := res.(*gen.PartnerChangeHeaders); done {
		http.Redirect(w, r, supplierPath(bp.ID)+"?done=bank_change", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "requestBankAccountChange", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.SupplierProblems, i18n.PartnerChangeRefused, prob, m)
		s.render(w, r, int(prob.Status), ui.NewBankAccount(page, s.partnerChangeForm(r.Context(), bp, p, m, permChangeBank, d, false)))
	}
}

// masterChange is the master data change's form, holding the partner's
// names and language as they are.
func (s *Server) masterChange(w http.ResponseWriter, r *http.Request, p *person) {
	m, bp, ok := s.partnerOf(w, r, p)
	if !ok {
		return
	}
	d := supplierDraft{values: map[string]string{ui.FieldSupplierFullName: bp.Name, ui.FieldSupplierLegalName: bp.LegalName.Or(""),
		ui.FieldSupplierLanguage: bp.Language.Or("")}}
	f := s.partnerChangeForm(r.Context(), bp, p, m, permChangeSuppliers, d, false)
	s.render(w, r, barredOr(f.Barred), ui.MasterDataChange(s.page(i18n.PartnerChangeTitle, ui.SuppliersPath, p, m), f))
}

// barredOrRefused is a sent form's status when it is drawn again: 403 for a
// person barred from it, else 422.
func barredOrRefused(barred bool) int {
	if barred {
		return http.StatusForbidden
	}
	return http.StatusUnprocessableEntity
}

// requestMasterChange requests the change of what differs from the
// partner as read: done, the supplier's page says so; refused or nothing
// changed, the form says why with what was typed.
func (s *Server) requestMasterChange(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.SuppliersPath, i18n.SupplierBack)
	if !ok {
		return
	}
	m, bp, ok := s.partnerOf(w, r, p)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, masterChangeFields)
	page := s.page(i18n.PartnerChangeTitle, ui.SuppliersPath, p, m)
	if m.may(permChangeSuppliers) && askedMore(r) {
		s.render(w, r, http.StatusOK, ui.MasterDataChange(page, s.partnerChangeForm(r.Context(), bp, p, m, permChangeSuppliers, d, true)))
		return
	}
	d.check()
	payload, changed := masterPayload(bp, d)
	if !m.may(permChangeSuppliers) || !d.valid() || !changed {
		f := s.partnerChangeForm(r.Context(), bp, p, m, permChangeSuppliers, d, false)
		f.Nothing = d.valid() && !changed
		s.render(w, r, barredOrRefused(f.Barred), ui.MasterDataChange(page, f))
		return
	}
	body := &gen.PartnerChangeCreate{PartnerID: bp.ID, Kind: "update", Payload: payload, Reason: d.values[ui.FieldSupplierReason]}
	res, err := s.API.CreatePartnerChange(r.Context(), body, gen.CreatePartnerChangeParams{IdempotencyKey: key})
	if _, done := res.(*gen.PartnerChangeHeaders); done {
		http.Redirect(w, r, supplierPath(bp.ID)+"?done=change", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createPartnerChange", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.SupplierProblems, i18n.PartnerChangeRefused, prob, m)
		s.render(w, r, int(prob.Status), ui.MasterDataChange(page, s.partnerChangeForm(r.Context(), bp, p, m, permChangeSuppliers, d, false)))
	}
}

// masterPayload is what the form changes of the partner: a name, a
// legal name or a language that differs (one emptied is sent as null),
// the tax numbers it adds or replaces, and whether anything does.
func masterPayload(bp gen.BusinessPartner, d supplierDraft) (gen.BusinessPartnerChanges, bool) {
	v, out := d.values, gen.BusinessPartnerChanges{TaxIdentifiers: d.taxInputs()}
	if name := v[ui.FieldSupplierFullName]; name != bp.Name {
		out.Name = gen.NewOptString(name)
	}
	if legal := v[ui.FieldSupplierLegalName]; legal != bp.LegalName.Or("") {
		out.LegalName = gen.NewOptNilString(legal)
		out.LegalName.Null = legal == ""
	}
	if lang := v[ui.FieldSupplierLanguage]; lang != bp.Language.Or("") {
		out.Language = gen.NewOptNilString(lang)
		out.Language.Null = lang == ""
	}
	return out, out.Name.Set || out.LegalName.Set || out.Language.Set || len(out.TaxIdentifiers) > 0
}

// bankAccount is an account's page.
func (s *Server) bankAccount(w http.ResponseWriter, r *http.Request, p *person) {
	s.showBankAccount(w, r, p, http.StatusOK, supplierTyped{}, "", "", nil)
}

// showBankAccount reads the partner and the account and renders the page
// with status, the end's form holding what was typed.
func (s *Server) showBankAccount(w http.ResponseWriter, r *http.Request, p *person, status int, t supplierTyped, date string, dateErr i18n.Key,
	refused *ui.Refusal) {
	account, err := uuid.Parse(r.PathValue("account"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, bp, ok := s.partnerOf(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetBankAccount(r.Context(), gen.GetBankAccountParams{ID: bp.ID, BankAccountID: account})
	got, ok := res.(*gen.BankAccountHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getBankAccount", res, err, supplierPath(bp.ID), i18n.BankAccountTitle, i18n.BankAccountRefused, i18n.SupplierBack)
		return
	}
	a := got.Response
	bp2 := ui.BankAccountPage{Number: bp.Number, Partner: bp.ID.String(), Account: accountViews([]gen.BankAccount{a}, bp.ID)[0], EndDate: date,
		EndDateError: dateErr, Refusal: refused}
	if at, ok := a.EndedAt.Get(); ok {
		bp2.Ended = &at
	}
	switch {
	case bp2.Ended != nil:
		bp2.Why = i18n.BankEndEnded
	case !m.may(permChangeBank):
		bp2.Why = i18n.BankEndNotAllowed
	default:
		bp2.End = &ui.SupplierAction{Verb: ui.BankAccountEnd, Action: ui.BankAccountPath(bp.ID.String(), a.ID.String()) + "/" + ui.BankAccountEnd,
			CSRF: p.CSRF, ETag: got.ETag.Or(etag.Format(1)), Key: uuid.NewString(), Text: t.text, TextError: t.textErr}
	}
	s.render(w, r, status, ui.BankAccount(s.page(i18n.BankAccountTitle, ui.SuppliersPath, p, m), bp2))
}

// endBankAccount requests the account's end on the date typed, with the
// reason: done, the supplier's page says so; refused, the account's page
// says why with what was typed.
func (s *Server) endBankAccount(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	account, aerr := uuid.Parse(r.PathValue("account"))
	if err != nil || aerr != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.BankAccountPath(id.String(), account.String()), i18n.SupplierBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := supplierTyped{verb: ui.BankAccountEnd, text: r.PostForm.Get(ui.FieldComment)}
	date := strings.TrimSpace(r.PostForm.Get(ui.FieldValidTo))
	day, dateErr := requiredDate(date)
	if t.textErr = reasonError(t.text, true); t.textErr != "" || dateErr != "" {
		s.showBankAccount(w, r, p, http.StatusUnprocessableEntity, t, date, dateErr, nil)
		return
	}
	res, err := s.API.RequestBankAccountEnd(r.Context(), &gen.BankAccountEnd{ValidTo: day, Reason: t.text},
		gen.RequestBankAccountEndParams{ID: id, BankAccountID: account, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := res.(*gen.RequestBankAccountEndOKHeaders); done {
		http.Redirect(w, r, supplierPath(id)+"?done=bank_end", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "requestBankAccountEnd", res, err); show {
		s.showBankAccount(w, r, p, int(prob.Status), t, date, "", explainIn(i18n.SupplierProblems, i18n.BankEndRefused, prob, m))
	}
}
