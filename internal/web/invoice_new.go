package web

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A supplier invoice entered without its document (createSupplierInvoice,
// payables.invoice.capture; lane scrpay), linked from the invoices'
// queue: its header and its first item, not based on an order, created
// parked; the invoice's page changes it, adds items and posts it.

// maxSupplierRef is the longest supplier reference the API takes.
const maxSupplierRef = 40

// invoiceNewRoutes routes the form.
func (s *Server) invoiceNewRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.NewInvoicePath, s.signedIn(s.newInvoice))
	route("POST "+ui.NewInvoicePath, s.signedIn(s.csrf(s.createInvoice)))
}

// opNewInv are the form's reads: the pick lists of its fields besides
// the person, the companies and the company's today.
var opNewInv = []Operation{opMe, opCompanies, opToday, opPickList}

// invoiceNewScreens are the operations each route calls.
var invoiceNewScreens = map[string][]Operation{
	"GET /invoices/new": opNewInv,
	"POST /invoices/new": append(append([]Operation{{ID: "createSupplierInvoice", HiddenBy: permCaptureInvoices}}, opNewInv...),
		Operation{ID: "listBusinessPartners", Lookup: true}, Operation{ID: "listAccounts", Lookup: true}, Operation{ID: "listCostCenters", Lookup: true}),
}

// newInvFields are the form's fields read as posted.
var newInvFields = []string{ui.FieldCompany, ui.FieldNewInvKind, ui.FieldNewInvSupplier, ui.FieldNewInvReference, ui.FieldNewInvDate,
	ui.FieldNewInvCurrency, ui.FieldNewInvGross, ui.FieldNewInvTax, ui.FieldNewInvText, ui.FieldNewInvQuantity, ui.FieldNewInvUnit,
	ui.FieldNewInvAmount, ui.FieldNewInvTaxCode, ui.FieldNewInvAccount, ui.FieldNewInvCenter}

// newInvoice is the form, fresh: its company the only one or the queue's,
// in its currency, dated its today.
func (s *Server) newInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := dpTyped{values: map[string]string{ui.FieldNewInvKind: "invoice"}}
	if m.may(permCaptureInvoices) {
		ctx := r.Context()
		company := datedCompany(r.URL.Query().Get(ui.FieldCompany), companyOptions(s.companies(ctx, m), ""))
		t.values[ui.FieldCompany], t.values[ui.FieldNewInvDate] = company, s.today(ctx, m, company)
		if e, known := s.entities(ctx, m)[uuidOr(company)]; known {
			t.values[ui.FieldNewInvCurrency] = e.LocalCurrency
		}
	}
	s.showNewInvoice(w, r, p, m, http.StatusOK, t, nil)
}

// showNewInvoice renders the form with status, what was typed and the
// API's refusal; to a person who may not enter invoices it says so (403)
// and reads nothing more.
func (s *Server) showNewInvoice(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t dpTyped, refused *ui.Refusal) {
	shell := s.page(i18n.NewInvTitle, ui.InvoicesPath, p, m)
	if !m.may(permCaptureInvoices) {
		s.render(w, r, http.StatusForbidden, ui.NewInvoice(shell, ui.NewInvoiceForm{Barred: true}))
		return
	}
	ctx := r.Context()
	s.render(w, r, status, ui.NewInvoice(shell, ui.NewInvoiceForm{NewInvoiceLists: s.newInvLists(ctx, m, uuidOr(t.values[ui.FieldCompany])),
		CSRF: p.CSRF, Key: keptOrNew(t.key), Companies: companyOptions(s.companies(ctx, m), t.values[ui.FieldCompany]), Values: t.values,
		Errors: t.errs, Refusal: refused}))
}

// newInvLists are the form's pick lists (ADR-0087): the suppliers, the
// company's accounts and its cost centers asked for as the person types,
// the currencies, the units and the company's input tax codes read for
// their drop-downs.
func (s *Server) newInvLists(ctx context.Context, m me, company uuid.UUID) ui.NewInvoiceLists {
	return ui.NewInvoiceLists{Supplier: s.lookupOf(m, ui.LookupSupplier), Accounts: s.lookupOf(m, ui.LookupAccount),
		Centers: s.lookupOf(m, ui.LookupCostCenter), Currency: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil),
		Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil), TaxCodes: s.lookupList(ctx, m, ui.LookupInputTaxCode, company)}
}

// pickedSupplier is the supplier a form names, or why there is none: the
// one picked from the suppliers' list, by its number, for a person who
// reads that list (pickedFinder); the supplier typed, by number or name,
// for one who does not (typedSupplier, under the suppliers' own read).
func (s *Server) pickedSupplier(ctx context.Context, m me, typed string) (uuid.UUID, i18n.Key) {
	find, picks := s.pickedFinder(ctx, m, ui.LookupSupplier, uuid.Nil)
	if !picks {
		return s.typedSupplier(ctx, typed)
	}
	id, known, why := find(typed)
	if why == "" && !known {
		why = i18n.POFormSupplierUnknown
	}
	return id, why
}

// pickedOr finds what a form's field names by its code: through the
// kind's pick list for a person who reads it (pickedFinder: what was
// offered is found under the permissions it was offered with), else by
// the records' own read (typed).
func (s *Server) pickedOr(ctx context.Context, m me, kind string, company uuid.UUID, typed finder) finder {
	if find, picks := s.pickedFinder(ctx, m, kind, company); picks {
		return find
	}
	return typed
}

// createInvoice enters the invoice as typed: wrong, each field says why
// and nothing is sent; done, the invoice's page says so; refused, the
// form says why with what was typed.
func (s *Server) createInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewInvoicePath, i18n.NewInvBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := dpTyped{values: map[string]string{}, errs: map[string]ui.FormSaid{}, key: key}
	for _, f := range newInvFields {
		t.values[f] = strings.TrimSpace(r.PostForm.Get(f))
	}
	if !m.may(permCaptureInvoices) {
		s.showNewInvoice(w, r, p, m, http.StatusForbidden, t, nil)
		return
	}
	body := s.newInvBody(r.Context(), m, &t)
	if body == nil {
		s.showNewInvoice(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateSupplierInvoice(r.Context(), body, gen.CreateSupplierInvoiceParams{IdempotencyKey: key})
	if got, ok := res.(*gen.SupplierInvoiceHeaders); ok {
		http.Redirect(w, r, invoicePath(got.Response.ID)+"?done=entered", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createSupplierInvoice", res, err); show {
		t.key = "" // sent: a resubmit after the refusal is a new invoice
		s.showNewInvoice(w, r, p, m, int(prob.Status), t, explainIn(i18n.InvoiceProblems, i18n.NewInvRefused, prob, m))
	}
}

// newInvBody is the invoice the form asks for; nil when a field is
// wrong, each saying why in t.
func (s *Server) newInvBody(ctx context.Context, m me, t *dpTyped) *gen.SupplierInvoiceCreate {
	v := t.values
	fail := func(field string, k i18n.Key) { t.errs[field] = ui.FormSaid{Key: k} }
	body := &gen.SupplierInvoiceCreate{Kind: gen.NewOptString(v[ui.FieldNewInvKind]), Source: gen.NewOptString("manual")}
	company, err := uuid.Parse(v[ui.FieldCompany])
	if err != nil {
		fail(ui.FieldCompany, i18n.ScrCompanyNeeded)
	}
	body.LegalEntityID = company
	switch ref := v[ui.FieldNewInvReference]; {
	case ref == "":
		fail(ui.FieldNewInvReference, i18n.NewInvReferenceNeeded)
	case utf8.RuneCountInString(ref) > maxSupplierRef:
		fail(ui.FieldNewInvReference, i18n.ScrTooLong)
	default:
		body.SupplierReference = ref
	}
	var wrong i18n.Key
	if body.InvoiceDate, wrong = requiredDate(v[ui.FieldNewInvDate]); wrong != "" {
		fail(ui.FieldNewInvDate, wrong)
	}
	currency := strings.ToUpper(v[ui.FieldNewInvCurrency])
	if !currencyCode.MatchString(currency) {
		fail(ui.FieldNewInvCurrency, i18n.ScrCurrencyInvalid)
	}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	amount := func(field string) gen.Money {
		a, valid := loc.Amount(v[field])
		if !valid {
			fail(field, i18n.ScrAmountInvalid)
		}
		return gen.Money{Amount: a, Currency: currency}
	}
	body.GrossAmount, body.TaxAmount = amount(ui.FieldNewInvGross), amount(ui.FieldNewInvTax)
	item := gen.SupplierInvoiceItem{Amount: amount(ui.FieldNewInvAmount)}
	newInvItem(loc, t, &item)
	if v[ui.FieldNewInvSupplier] == "" {
		fail(ui.FieldNewInvSupplier, i18n.DPReqSupplierNeeded)
	} else if id, why := s.pickedSupplier(ctx, m, v[ui.FieldNewInvSupplier]); why != "" {
		fail(ui.FieldNewInvSupplier, why)
	} else {
		body.SupplierID = id
	}
	if v[ui.FieldNewInvAccount] == "" {
		fail(ui.FieldNewInvAccount, i18n.NewInvAccountNeeded)
	}
	if company != uuid.Nil {
		s.newInvCodes(ctx, m, company, t, &item)
	}
	body.Items = []gen.SupplierInvoiceItem{item}
	if len(t.errs) > 0 {
		return nil
	}
	return body
}

// newInvItem reads the item's quantity, unit, text and tax code into
// item.
func newInvItem(loc i18n.Locale, t *dpTyped, item *gen.SupplierInvoiceItem) {
	v := t.values
	quantity, valid := loc.Quantity(v[ui.FieldNewInvQuantity])
	if !valid {
		t.errs[ui.FieldNewInvQuantity] = ui.FormSaid{Key: i18n.NewInvQuantityInvalid}
	}
	unit := strings.ToUpper(v[ui.FieldNewInvUnit])
	if unit == "" {
		t.errs[ui.FieldNewInvUnit] = ui.FormSaid{Key: i18n.NewInvUnitNeeded}
	}
	item.Quantity = gen.Quantity{Value: quantity, Unit: unit}
	if text := v[ui.FieldNewInvText]; utf8.RuneCountInString(text) > maxExpText {
		t.errs[ui.FieldNewInvText] = ui.FormSaid{Key: i18n.ScrTooLong}
	} else if text != "" {
		item.Description = gen.NewOptString(text)
	}
	if code := strings.ToUpper(v[ui.FieldNewInvTaxCode]); code != "" {
		item.TaxCode = gen.NewOptString(code)
	}
}

// newInvCodes looks the item's account up by its number and its cost
// center by its code, in the company, each through its pick list for a
// person who reads it (pickedOr); a code none has is said on its field
// (an account not typed is said before, with a company or without).
func (s *Server) newInvCodes(ctx context.Context, m me, company uuid.UUID, t *dpTyped, item *gen.SupplierInvoiceItem) {
	v := t.values
	if v[ui.FieldNewInvAccount] != "" {
		id, known, why := s.pickedOr(ctx, m, ui.LookupAccount, company, s.accountFinder(ctx, company))(v[ui.FieldNewInvAccount])
		switch {
		case why != "":
			t.errs[ui.FieldNewInvAccount] = ui.FormSaid{Key: why}
		case !known:
			t.errs[ui.FieldNewInvAccount] = ui.FormSaid{Key: i18n.EntryAccountUnknown}
		default:
			item.AccountID = gen.NewOptUUID(id)
		}
	}
	if code := v[ui.FieldNewInvCenter]; code != "" {
		id, known, why := s.pickedOr(ctx, m, ui.LookupCostCenter, company, s.centerFinder(ctx, company))(code)
		switch {
		case why != "":
			t.errs[ui.FieldNewInvCenter] = ui.FormSaid{Key: why}
		case !known:
			t.errs[ui.FieldNewInvCenter] = ui.FormSaid{Key: i18n.ExpCenterUnknown}
		default:
			item.CostCenterID = gen.NewOptUUID(id)
		}
	}
}

// centerFinder finds the company's cost center by its code.
func (s *Server) centerFinder(ctx context.Context, company uuid.UUID) finder {
	return finderOf(s, ctx, "cost center", func(code string) (any, error) {
		return s.API.ListCostCenters(ctx, gen.ListCostCentersParams{LegalEntityID: gen.NewOptUUID(company), Code: gen.NewOptString(code)})
	}, costCenterItems, func(c gen.CostCenter) uuid.UUID { return c.ID })
}
