package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The new supplier's form (batch 117, lane suppliers): it requests a
// business partner with the role supplier (createBusinessPartner), which
// the API creates pending together with the change whose approval makes
// it active. The form takes the supplier itself and, each or none, its
// data in one company, its legal address, one tax identifier and one
// bank account. Its shapes are the contract's, checked before the API is
// called so a typed value stays on the page; everything else is the
// API's to refuse. The reconciliation account is typed by its number and
// looked up in the company's chart before the write (a lookup, not one
// of the page's reads).
//
// A tax identifier's value and a bank account's number go to the API and
// nowhere else: the form rendered again does not hold them (the view
// leaves them out), and nothing here logs a posted value.

// The form's optional groups: each is sent when one of its fields is
// filled, and then needs the fields it requires.
const (
	groupCompanyData = "company"
	groupAddress     = "address"
	groupTax         = "tax"
	groupBank        = "bank"
)

// The shapes createBusinessPartner's fields take (BusinessPartnerCreate
// and what it holds).
var (
	countryCode   = regexp.MustCompile(`^[A-Z]{2}$`)
	languageCode  = regexp.MustCompile(`^[a-z]{2}$`)
	paymentTerm   = regexp.MustCompile(`^[A-Z0-9_/]{1,10}$`)
	taxScheme     = regexp.MustCompile(`^[A-Z]{2}_[A-Z0-9_]+$`)
	bicCode       = regexp.MustCompile(`^[A-Z]{6}[A-Z0-9]{2}([A-Z0-9]{3})?$`)
	institutionNo = regexp.MustCompile(`^[0-9]{3}$`)
	transitNo     = regexp.MustCompile(`^[0-9]{5}$`)
	uuidText      = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
)

// supplierField is one field of the form as the API takes it: the API's
// own name for it, as a field error names it; its group ("" the supplier
// itself); whether its group needs it; its length in characters and its
// shape; how it is folded before it is checked (codes in capitals, a
// language in small letters); whether it is a date; and whether it is
// quiet: a select with a default, which does not send its group by
// itself.
type supplierField struct {
	name, api, group string
	required         bool
	max              int
	shape            *regexp.Regexp
	fold             func(string) string
	date, quiet      bool
}

// supplierFields are the form's fields.
var supplierFields = []supplierField{
	{name: ui.FieldSupplierKind, api: "kind", required: true, max: 40},
	{name: ui.FieldSupplierFullName, api: "name", required: true, max: 200},
	{name: ui.FieldSupplierLegalName, api: "legal_name", max: 200},
	{name: ui.FieldSupplierCountry, api: "country_code", required: true, max: 2, shape: countryCode, fold: strings.ToUpper},
	{name: ui.FieldSupplierLanguage, api: "language", max: 2, shape: languageCode, fold: strings.ToLower},
	{name: ui.FieldSupplierReason, api: "reason", required: true, max: 2000},
	{name: ui.FieldCompany, api: "supplier_companies[0].legal_entity_id", group: groupCompanyData, required: true, max: 36, shape: uuidText},
	{name: ui.FieldSupplierAccount, api: "supplier_companies[0].reconciliation_account_id", group: groupCompanyData, required: true, max: 20},
	{name: ui.FieldSupplierTerm, api: "supplier_companies[0].payment_term_code", group: groupCompanyData, required: true, max: 10, shape: paymentTerm,
		fold: strings.ToUpper},
	{name: ui.FieldSupplierLine1, api: "addresses[0].line1", group: groupAddress, required: true, max: 200},
	{name: ui.FieldSupplierLine2, api: "addresses[0].line2", group: groupAddress, max: 200},
	{name: ui.FieldSupplierCity, api: "addresses[0].city", group: groupAddress, required: true, max: 100},
	{name: ui.FieldSupplierPostalCode, api: "addresses[0].postal_code", group: groupAddress, max: 20},
	{name: ui.FieldSupplierRegion, api: "addresses[0].region", group: groupAddress, max: 100},
	{name: ui.FieldSupplierAddressFrom, api: "addresses[0].valid_from", group: groupAddress, required: true, date: true},
	{name: ui.FieldSupplierTaxScheme, api: "tax_identifiers[0].scheme", group: groupTax, required: true, max: 50, shape: taxScheme, fold: strings.ToUpper},
	{name: ui.FieldSupplierTaxValue, api: "tax_identifiers[0].value", group: groupTax, required: true, max: 50},
	{name: ui.FieldSupplierBankScheme, api: "bank_accounts[0].account_scheme", group: groupBank, required: true, max: 40, quiet: true},
	{name: ui.FieldSupplierBankNumber, api: "bank_accounts[0].account_number", group: groupBank, required: true, max: 34,
		shape: regexp.MustCompile(`^.{4,}$`), fold: unspaced},
	{name: ui.FieldSupplierBankBIC, api: "bank_accounts[0].bic", group: groupBank, max: 11, shape: bicCode, fold: strings.ToUpper},
	{name: ui.FieldSupplierBankInst, api: "bank_accounts[0].institution_number", group: groupBank, max: 3, shape: institutionNo},
	{name: ui.FieldSupplierBankTransit, api: "bank_accounts[0].transit_number", group: groupBank, max: 5, shape: transitNo},
	{name: ui.FieldSupplierBankCountry, api: "bank_accounts[0].bank_country_code", group: groupBank, required: true, max: 2, shape: countryCode,
		fold: strings.ToUpper},
	{name: ui.FieldSupplierBankHolder, api: "bank_accounts[0].holder_name", group: groupBank, required: true, max: 140},
	{name: ui.FieldSupplierBankFrom, api: "bank_accounts[0].valid_from", group: groupBank, required: true, date: true},
}

// unspaced is an account number without the spaces an IBAN is written
// with on paper, which the API leaves out too and its length does not
// count.
func unspaced(v string) string { return strings.Join(strings.Fields(v), "") }

// supplierDraft is the form as the person sent it: its fields (the
// suppliers' or the customers', customers_form.go), their values,
// trimmed and folded, what is wrong with each, whether they confirmed a
// possible duplicate and whether the page asks them to, and the API's
// refusal.
type supplierDraft struct {
	fields             []supplierField
	values             map[string]string
	errs               map[string]i18n.Key
	confirm, confirmed bool
	refusal            *ui.Refusal
}

// readPartnerDraft reads the posted form of the fields.
func readPartnerDraft(f url.Values, fields []supplierField) supplierDraft {
	d := supplierDraft{fields: fields, values: map[string]string{}, errs: map[string]i18n.Key{}, confirmed: f.Get(ui.FieldSupplierConfirm) != ""}
	d.confirm = d.confirmed
	for _, sf := range fields {
		v := strings.TrimSpace(f.Get(sf.name))
		if sf.fold != nil {
			v = sf.fold(v)
		}
		d.values[sf.name] = v
	}
	return d
}

// sent are the form's groups that are sent: the supplier itself, and
// each optional group one of whose fields, a quiet one aside, is filled.
func (d supplierDraft) sent() map[string]bool {
	out := map[string]bool{"": true}
	for _, sf := range d.fields {
		if !sf.quiet && d.values[sf.name] != "" {
			out[sf.group] = true
		}
	}
	return out
}

// check says what is wrong with each field of the groups that are sent:
// a field its group needs that is empty, a date that is none, a value
// longer than the API takes or not of its shape.
func (d *supplierDraft) check() {
	sent := d.sent()
	for _, sf := range d.fields {
		v := d.values[sf.name]
		switch {
		case !sent[sf.group]:
		case v == "" && sf.required:
			d.errs[sf.name] = i18n.SupplierFieldNeeded
		case v == "":
		case sf.date:
			if _, wrong := requiredDate(v); wrong != "" {
				d.errs[sf.name] = wrong
			}
		case utf8.RuneCountInString(v) > sf.max || (sf.shape != nil && !sf.shape.MatchString(v)):
			d.errs[sf.name] = i18n.SupplierFieldInvalid
		}
	}
}

// valid reports whether the draft has nothing wrong with it.
func (d supplierDraft) valid() bool { return len(d.errs) == 0 }

// refused marks the fields the API's refusal names, and asks for the
// confirmation of a possible duplicate when that is what it refused.
func (d *supplierDraft) refused(prob gen.Problem) {
	for _, fe := range prob.Errors {
		for _, sf := range d.fields {
			if sf.api == fe.Field {
				d.errs[sf.name] = i18n.SupplierFieldRefused
			}
		}
	}
	d.confirm = d.confirm || prob.Code == "partner.duplicate_tax_number"
}

// optText is an optional text: absent when empty.
func optText(v string) gen.OptString {
	if v == "" {
		return gen.OptString{}
	}
	return gen.NewOptString(v)
}

// dayOf is a checked date's day (check refused any other).
func dayOf(v string) (out gen.OptDate) {
	out, _ = dateParam(v)
	return out
}

// body is the request the checked draft makes: a supplier, with each
// group that is sent; the reconciliation account is the one looked up.
func (d supplierDraft) body(account uuid.UUID) gen.BusinessPartnerCreate {
	v, sent := d.values, d.sent()
	b := d.partner("supplier")
	if sent[groupCompanyData] {
		b.SupplierCompanies = []gen.SupplierCompanyInput{{LegalEntityID: uuid.MustParse(v[ui.FieldCompany]), ReconciliationAccountID: account,
			PaymentTermCode: v[ui.FieldSupplierTerm]}}
	}
	if sent[groupBank] {
		b.BankAccounts = []gen.BankAccountInput{{AccountNumber: v[ui.FieldSupplierBankNumber], AccountScheme: v[ui.FieldSupplierBankScheme],
			InstitutionNumber: optText(v[ui.FieldSupplierBankInst]), TransitNumber: optText(v[ui.FieldSupplierBankTransit]),
			Bic: optText(v[ui.FieldSupplierBankBIC]), BankCountryCode: v[ui.FieldSupplierBankCountry], HolderName: v[ui.FieldSupplierBankHolder],
			ValidFrom: dayOf(v[ui.FieldSupplierBankFrom]).Value}}
	}
	return b
}

// partner is the part of the request every role's form makes alike: the
// partner itself in the role, its legal address in its own country and
// its tax identifier, each when it is sent.
func (d supplierDraft) partner(role string) gen.BusinessPartnerCreate {
	v, sent := d.values, d.sent()
	b := gen.BusinessPartnerCreate{Kind: v[ui.FieldSupplierKind], Name: v[ui.FieldSupplierFullName], LegalName: optText(v[ui.FieldSupplierLegalName]),
		CountryCode: v[ui.FieldSupplierCountry], Language: optText(v[ui.FieldSupplierLanguage]), Roles: []string{role},
		Reason: v[ui.FieldSupplierReason]}
	if d.confirmed {
		b.ConfirmDuplicate = gen.NewOptBool(true)
	}
	if sent[groupAddress] {
		b.Addresses = []gen.Address{{Purpose: "legal", Line1: v[ui.FieldSupplierLine1], Line2: optText(v[ui.FieldSupplierLine2]),
			City: v[ui.FieldSupplierCity], PostalCode: optText(v[ui.FieldSupplierPostalCode]), Region: optText(v[ui.FieldSupplierRegion]),
			CountryCode: v[ui.FieldSupplierCountry], ValidFrom: dayOf(v[ui.FieldSupplierAddressFrom]).Value}}
	}
	if sent[groupTax] {
		b.TaxIdentifiers = []gen.TaxIdentifierInput{{Scheme: v[ui.FieldSupplierTaxScheme], Value: v[ui.FieldSupplierTaxValue]}}
	}
	return b
}

// newSupplier is the new supplier's form, empty.
func (s *Server) newSupplier(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showNewSupplier(w, r, p, m, http.StatusOK, supplierDraft{fields: supplierFields, values: map[string]string{}})
}

// showNewSupplier renders the form with status, fresh (a new idempotency
// key), holding what was sent and what is wrong with it. A person who may
// not request suppliers gets no form, and the page says so with 403:
// nothing is read for it.
func (s *Server) showNewSupplier(w http.ResponseWriter, r *http.Request, p *person, m me, status int, d supplierDraft) {
	if !m.may(permCreateSuppliers) {
		s.render(w, r, http.StatusForbidden, ui.NewSupplier(s.page(i18n.SupplierNewTitle, ui.SuppliersPath, p, m), ui.SupplierForm{Barred: true}))
		return
	}
	f := ui.SupplierForm{PartnerLists: s.partnerLists(r.Context(), m), CSRF: p.CSRF, Key: uuid.NewString(),
		Companies: companyOptions(s.companies(r.Context(), m), d.values[ui.FieldCompany]),
		Values:    d.values, Errors: d.errs, Confirm: d.confirm, Confirmed: d.confirmed, Refusal: d.refusal}
	s.render(w, r, status, ui.NewSupplier(s.page(i18n.SupplierNewTitle, ui.SuppliersPath, p, m), f))
}

// partnerLists are the pick lists of a new partner's form (ADR-0087):
// the countries and the languages the workspace ships, the languages
// those of two letters, which is what a partner's language is; the
// tenant's payment terms; the accounts, asked for as the person types;
// and the tax number schemes the tenant's partners hold, which the
// scheme's typed field suggests (any scheme is still sent).
func (s *Server) partnerLists(ctx context.Context, m me) ui.PartnerLists {
	l := s.shippedLists(ctx, m)
	l.Terms, l.Accounts = s.lookupList(ctx, m, ui.LookupPaymentTerm, uuid.Nil), s.lookupOf(m, ui.LookupAccount)
	l.TaxSchemes = s.lookupList(ctx, m, ui.LookupTaxScheme, uuid.Nil)
	return l
}

// shippedLists are the pick lists a partner's change forms take too: the
// countries and the languages, which the workspace ships and anyone
// reads, with no call of the API.
func (s *Server) shippedLists(ctx context.Context, m me) ui.PartnerLists {
	l := ui.PartnerLists{Country: s.lookupList(ctx, m, ui.LookupCountry, uuid.Nil), Language: s.lookupList(ctx, m, ui.LookupLanguage, uuid.Nil)}
	l.Language.Entries = slices.DeleteFunc(l.Language.Entries, func(e ds.Entry) bool { return !languageCode.MatchString(e.Code) })
	return l
}

// reconciliationAccount is the id of the reconciliation account the draft names
// by its number in its company's chart, found through the accounts' pick
// list for a person who reads it (pickedOr); an account the chart does
// not hold, or a lookup the API refuses or fails, is said on the field.
func (s *Server) reconciliationAccount(ctx context.Context, m me, d *supplierDraft) uuid.UUID {
	company := uuid.MustParse(d.values[ui.FieldCompany])
	id, known, wrong := s.pickedOr(ctx, m, ui.LookupAccount, company, s.accountFinder(ctx, company))(d.values[ui.FieldSupplierAccount])
	switch {
	case wrong != "":
		d.errs[ui.FieldSupplierAccount] = wrong
	case !known:
		d.errs[ui.FieldSupplierAccount] = i18n.EntryAccountUnknown
	}
	return id
}

// createSupplier requests the new supplier (createBusinessPartner): done,
// the person goes to the supplier's page, which shows it pending with its
// change; not valid or refused, the form says why and keeps what was
// sent, but the values it never writes back.
func (s *Server) createSupplier(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewSupplierPath, i18n.SupplierBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, supplierFields)
	if !m.may(permCreateSuppliers) {
		// Nothing is looked up or sent for a person the API would refuse.
		s.showNewSupplier(w, r, p, m, http.StatusForbidden, d)
		return
	}
	d.check()
	var account uuid.UUID
	if d.valid() && d.sent()[groupCompanyData] {
		account = s.reconciliationAccount(r.Context(), m, &d)
	}
	if !d.valid() {
		s.showNewSupplier(w, r, p, m, http.StatusUnprocessableEntity, d)
		return
	}
	body := d.body(account)
	res, err := s.API.CreateBusinessPartner(r.Context(), &body, gen.CreateBusinessPartnerParams{IdempotencyKey: key})
	if created, ok := res.(*gen.BusinessPartnerHeaders); ok {
		// The address is the workspace's own path with the id the API gave
		// the supplier, a UUID: nothing the form sent is in it.
		http.Redirect(w, r, supplierPath(created.Response.ID)+"?done=created", http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	}
	if prob, show := s.refusal(w, r, p, "createBusinessPartner", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.SupplierProblems, i18n.SupplierNewRefusedTitle, prob, m)
		s.showNewSupplier(w, r, p, m, int(prob.Status), d)
	}
}
