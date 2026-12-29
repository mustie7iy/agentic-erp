package web

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A supplier's quotation recorded against a published request
// (createSupplierQuotation, ADR-0069 §7; batch 118): the supplier, one of
// those the request invites, its own reference, the last day the
// quotation is valid, the currency it quoted in (the request's unless
// another) and a price for each item it prices, per a price unit. The
// form reads the request for its items and suppliers (getRfq) and sends
// each price with its item's number; a line left empty is an item the
// quotation leaves out, which the API then calls incomplete. Amounts stay
// the decimal strings typed: nothing is multiplied or added here, the
// quotation's total is the API's.

// maxRfqReference is the most characters of a supplier's reference
// (SupplierQuotationCreate.supplier_reference).
const maxRfqReference = 40

// rfqQuote is a quotation as typed: its header, each item's number, price
// and price unit in the form's order, what is wrong with a header's field
// by its name and with a line's by the line's place, and whether the form
// is fresh (its currency then the request's).
type rfqQuote struct {
	supplier, reference, until, currency string
	nos, prices, units                   []string
	errs                                 map[string]i18n.Key
	lineErrs                             map[int]map[string]i18n.Key
	fresh                                bool
}

// failLine records what is wrong with the i-th line's field.
func (t *rfqQuote) failLine(i int, field string, k i18n.Key) {
	if t.lineErrs[i] == nil {
		t.lineErrs[i] = map[string]i18n.Key{}
	}
	t.lineErrs[i][field] = k
}

// check checks the quotation's shapes in the person's locale before the
// API is called, so what was typed stays on the form: a supplier, a
// reference, a last day, a currency and at least one price, each an
// amount, its price unit a whole number from 1. The body is what is
// sent; own is false when the lines are not the form's (their fields do
// not pair up, or an item's number is none).
func (t *rfqQuote) check(loc i18n.Locale) (body gen.SupplierQuotationCreate, own bool) {
	if len(t.nos) != len(t.prices) || len(t.nos) != len(t.units) {
		return body, false
	}
	t.errs, t.lineErrs = map[string]i18n.Key{}, map[int]map[string]i18n.Key{}
	body = gen.SupplierQuotationCreate{SupplierReference: t.reference, Currency: gen.NewOptString(t.currency)}
	var err error
	if body.SupplierID, err = uuid.Parse(t.supplier); err != nil {
		t.errs[ui.FieldRfqSupplier] = i18n.RfqQuoteSupplierNeeded
	}
	switch {
	case t.reference == "":
		t.errs[ui.FieldSupplierReference] = i18n.RfqNeeded
	case utf8.RuneCountInString(t.reference) > maxRfqReference:
		t.errs[ui.FieldSupplierReference] = i18n.RfqTooLong
	}
	var wrong i18n.Key
	if body.ValidUntil, wrong = requiredDate(t.until); wrong != "" {
		t.errs[ui.FieldRfqValidUntil] = wrong
	}
	if !rfqCurrency.MatchString(t.currency) {
		t.errs[ui.FieldCurrency] = i18n.ProposeCurrencyInvalid
	}
	for i := range t.nos {
		t.prices[i], t.units[i] = strings.TrimSpace(t.prices[i]), strings.TrimSpace(t.units[i])
		if t.prices[i] == "" && t.units[i] == "" {
			continue
		}
		no, err := strconv.ParseInt(t.nos[i], 10, 32)
		if err != nil {
			return body, false
		}
		body.Items = append(body.Items, t.price(loc, i, int32(no)))
	}
	if len(body.Items) == 0 {
		t.errs[ui.FieldRfqPrice] = i18n.RfqQuotePricesNeeded
	}
	return body, true
}

// price is the i-th line's price of the item, as sent, with what is wrong
// with it recorded: its amount in the person's locale, and its price
// unit when one is typed.
func (t *rfqQuote) price(loc i18n.Locale, i int, item int32) gen.SupplierQuotationItemInput {
	out := gen.SupplierQuotationItemInput{RfqItemNo: item}
	amount, ok := loc.Amount(t.prices[i])
	if !ok {
		t.failLine(i, ui.FieldRfqPrice, i18n.RfqQuotePriceInvalid)
	}
	out.UnitPrice = gen.Money{Amount: amount, Currency: t.currency}
	if t.units[i] != "" {
		unit, err := strconv.ParseInt(t.units[i], 10, 32)
		if err != nil || unit < 1 {
			t.failLine(i, ui.FieldRfqPriceUnit, i18n.RfqQuotePriceUnitInvalid)
		}
		out.PriceUnit = gen.NewOptInt32(int32(unit))
	}
	return out
}

// newRfqQuotation is the form, fresh.
func (s *Server) newRfqQuotation(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRfqQuote(w, r, p, m, id, http.StatusOK, rfqQuote{fresh: true}, nil)
}

// showRfqQuote reads the request and renders the form with status: the
// request's items and suppliers, a fresh idempotency key, what was typed
// and what is wrong with it, and the API's refusal. A person who may not
// manage requests gets no form and nothing is read for them; a request
// that is not published takes no quotation, and the page says so.
func (s *Server) showRfqQuote(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t rfqQuote, refused *ui.Refusal) {
	shell := s.page(i18n.RfqQuoteTitle, ui.RfqsPath, p, m)
	if !m.may(permManageRfqs) {
		s.render(w, r, http.StatusForbidden, ui.NewRfqQuotation(shell, ui.RfqQuoteForm{Barred: true}))
		return
	}
	rfq, _, ok := s.readRfq(w, r, p, m, id)
	if !ok {
		return
	}
	f := ui.RfqQuoteForm{Closed: rfq.Status != "published", Number: rfq.DocumentNumber, Back: rfqPath(id), Action: ui.NewRfqQuotationPath(id.String()),
		CSRF: p.CSRF, Key: uuid.NewString(), Reference: t.reference, Until: t.until, Currency: t.currency, Items: rfqItems(rfq.Items), Errors: t.errs,
		Refusal: refused}
	if t.fresh {
		f.Currency = rfq.Currency
	}
	f.Currencies = s.lookupList(r.Context(), m, ui.LookupCurrency, uuid.Nil)
	for _, sup := range rfq.Suppliers {
		f.Suppliers = append(f.Suppliers, ui.Option{Value: sup.SupplierID.String(), Text: sup.SupplierNumber + " " + sup.SupplierName,
			Selected: sup.SupplierID.String() == t.supplier})
	}
	for i, it := range rfq.Items {
		line := ui.RfqPriceLine{No: it.ItemNo.Or(0), Key: it.MaterialKey, Errors: t.lineErrs[i]}
		if i < len(t.prices) {
			line.Price, line.PriceUnit = t.prices[i], t.units[i]
		}
		f.Lines = append(f.Lines, line)
	}
	s.render(w, r, status, ui.NewRfqQuotation(shell, f))
}

// createRfqQuotation records the quotation the form describes
// (createSupplierQuotation): done, the person goes to the request's
// page, which says so and lists it; not valid or refused (a second
// quotation of the supplier, a request no longer published, a currency
// the API does not know), the form says why with everything typed kept.
func (s *Server) createRfqQuotation(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, rfqPath(id), i18n.RfqBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permManageRfqs) {
		s.showRfqQuote(w, r, p, m, id, http.StatusForbidden, rfqQuote{}, nil)
		return
	}
	f := r.PostForm
	t := rfqQuote{supplier: f.Get(ui.FieldRfqSupplier), reference: strings.TrimSpace(f.Get(ui.FieldSupplierReference)),
		until: strings.TrimSpace(f.Get(ui.FieldRfqValidUntil)), currency: strings.ToUpper(strings.TrimSpace(f.Get(ui.FieldCurrency))),
		nos: f[ui.FieldRfqItemNo], prices: f[ui.FieldRfqPrice], units: f[ui.FieldRfqPriceUnit]}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	body, own := t.check(loc)
	switch {
	case !own:
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, rfqPath(id), i18n.RfqBack))
		return
	case len(t.errs) > 0 || len(t.lineErrs) > 0:
		s.showRfqQuote(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateSupplierQuotation(r.Context(), &body, gen.CreateSupplierQuotationParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.SupplierQuotationHeaders); ok {
		http.Redirect(w, r, rfqPath(id)+"?done=quoted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createSupplierQuotation", res, err); show {
		s.showRfqQuote(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.RfqProblems, i18n.RfqQuoteRefusedTitle, prob, m))
	}
}
