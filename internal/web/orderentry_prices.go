package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The sales prices (batch 119): their list (listSalesPrices) and the form
// of a new price (createSalesPrice). A price record is never changed: a
// new price is a new record valid from a later day, which an order's line
// sent without a price takes on the order's date. The form records a
// price of an item key, general or a customer's; discounts, price groups,
// condition types and scales are recorded through the API, and a
// company's records are changed or uploaded at once in a batch
// (prices_batch.go), whose records the list shows by the batch.

// salesPricePageSize is how many records a page of the list shows.
const salesPricePageSize = 25

// salesPriceKinds are the words for a record's kind.
var salesPriceKinds = map[string]i18n.Key{"price": i18n.OrderEntryKindPrice, "discount_percent": i18n.OrderEntryKindDiscount,
	"discount_amount": i18n.OrderEntryKindDiscountAmount, "surcharge_amount": i18n.OrderEntryKindSurcharge}

// salesPriceDone are the list's notices of a batch just recorded.
var salesPriceDone = map[string]bool{ui.PriceBatchChanged: true, ui.PriceBatchUploaded: true}

// salesPriceList is the prices' list: a company's or every company's, of
// an item key and valid on a day when the address names them, by item
// key. The way to a new price is offered to a person who may record one.
func (s *Server) salesPriceList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.SalesPriceList{Companies: companyOptions(companies, q.Get(ui.FieldCompany)), ItemKey: q.Get(ui.FieldOrderEntryKey),
		Keys: s.lookupOf(m, ui.LookupItemKey), ValidOn: q.Get(ui.FieldOrderEntryValidOn), Created: q.Get(ui.FieldOrderEntryDone) == ui.OrderEntrySaved, Batch: q.Get(ui.FieldPriceBatch) != ""}
	if salesPriceDone[q.Get(ui.FieldOrderEntryDone)] {
		l.Batched = q.Get(ui.FieldOrderEntryDone)
	}
	if m.may(permOrderEntryRecord) {
		l.New, l.Change, l.Upload = ui.NewSalesPricePath, ui.SalesPriceChangePath, ui.SalesPriceUploadPath
	}
	params, valid := salesPriceParams(q)
	status := http.StatusOK
	if !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListSalesPrices(ctx, params)
		if page, ok := res.(*gen.SalesPricePage); ok {
			l.Rows, l.More = salesPriceRows(page.Items), nextList(ui.SalesPricesFor, q, page.NextPageToken)
		} else {
			prob, show := s.refusal(w, r, p, "listSalesPrices", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.OrderEntryProblems, i18n.OrderEntryPricesRefused, prob, m), int(prob.Status)
		}
	}
	s.render(w, r, status, ui.SalesPrices(s.page(i18n.OrderEntryPricesTitle, ui.SalesPricesPath, p, m), l))
}

// salesPriceParams are the list's filters as its address names them;
// valid is false when one is not of its shape.
func salesPriceParams(q url.Values) (gen.ListSalesPricesParams, bool) {
	params := gen.ListSalesPricesParams{PageSize: gen.NewOptInt32(salesPricePageSize), OrderBy: gen.NewOptString("item_key")}
	company, valid := idParam(q.Get(ui.FieldCompany))
	params.LegalEntityID = company
	if key := q.Get(ui.FieldOrderEntryKey); key != "" {
		params.ItemKey = gen.NewOptString(key)
		valid = valid && utf8.RuneCountInString(key) <= orderEntryMaxKey
	}
	if batch := q.Get(ui.FieldPriceBatch); batch != "" {
		id, err := uuid.Parse(batch)
		params.BatchID, valid = gen.NewOptUUID(id), valid && err == nil
	}
	day, wrong := dateParam(q.Get(ui.FieldOrderEntryValidOn))
	params.ValidOn = day
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, valid && wrong == ""
}

// salesPriceRows are a page of records as the list shows them.
func salesPriceRows(items []gen.SalesPrice) []ui.SalesPriceRow {
	out := make([]ui.SalesPriceRow, 0, len(items))
	for _, sp := range items {
		r := ui.SalesPriceRow{ItemKey: sp.ItemKey, Company: sp.CompanyCode + " " + sp.CompanyName, Kind: labelOf(salesPriceKinds, sp.Kind),
			Condition: sp.ConditionType.Or(""), Unit: sp.Unit.Or(""), Percent: sp.Percent.Or(""), PriceUnit: sp.PriceUnit.Or(1),
			From: sp.ValidFrom.Format(time.DateOnly), Scaled: len(sp.Scale) > 0}
		if number, ok := sp.CustomerNumber.Get(); ok {
			r.Customer = ui.PartyName{Number: number, Name: sp.CustomerName.Or("")}
		}
		if group, ok := sp.PriceGroup.Get(); ok {
			r.Group = strings.TrimSpace(group + " " + sp.PriceGroupName.Or(""))
		}
		r.Price, r.Fixed = salesPriceRate(sp.UnitPrice, sp.Amount), sp.Amount.Set
		if to, ok := sp.ValidTo.Get(); ok {
			r.To = to.Format(time.DateOnly)
		}
		out = append(out, r)
	}
	return out
}

// salesPriceMay reads the signed-in person; ok is false when the answer
// is written: the API's own, or, for a person who may not record prices,
// the page that says so with 403 and no form.
func (s *Server) salesPriceMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permOrderEntryRecord) {
		s.render(w, r, http.StatusForbidden, ui.SalesPriceFormPage(s.page(i18n.OrderEntryNewPriceTitle, ui.SalesPricesPath, p, m),
			ui.SalesPriceForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// salesPriceNew is the form of a new price, of the company the address
// names (else the default, defaultCompany).
func (s *Server) salesPriceNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.salesPriceMay(w, r, p)
	if !ok {
		return
	}
	s.showSalesPrice(w, r, p, m, http.StatusOK, salesPriceTyped{v: map[string]string{ui.FieldCompany: r.URL.Query().Get(ui.FieldCompany)}})
}

// salesPriceTyped is what the person typed in the price form: its fields
// by name, what its button asks, the company its currency and first day
// were filled in for, what is wrong with each field and the API's
// refusal.
type salesPriceTyped struct {
	v             map[string]string
	op, filledFor string
	errs          map[string]ui.FormSaid
	refusal       *ui.Refusal
	changed       bool
	from          time.Time
	to            gen.OptDate
	customer      gen.OptUUID
	price         gen.Money
	priceUnit     gen.OptInt32
}

// salesPriceFields are the form's fields with the API's name of each (a
// FieldError names it so; a price's amount and currency are fields of
// unit_price).
var salesPriceFields = map[string]string{"legal_entity_id": ui.FieldCompany, "item_key": ui.FieldOrderEntryKey, "customer_id": ui.FieldOrderEntryCustomer,
	"unit": ui.FieldOrderEntryUnit, "unit_price": ui.FieldOrderEntryPrice, "unit_price.amount": ui.FieldOrderEntryPrice,
	"unit_price.currency": ui.FieldCurrency, "price_unit": ui.FieldOrderEntryPriceUnit, "valid_from": ui.FieldOrderEntryFrom,
	"valid_to": ui.FieldOrderEntryTo}

// fail records what is wrong with a field.
func (t *salesPriceTyped) fail(field string, said ui.FormSaid) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = said
}

// showSalesPrice renders the price form with status, its currency and
// first day filled in for its company (the company's currency, its day
// today); with htmx, after its company was chosen, the form alone.
func (s *Server) showSalesPrice(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t salesPriceTyped) {
	ctx := r.Context()
	entities := s.entities(ctx, m)
	options := orderEntryCompanies(entities, t.v[ui.FieldCompany])
	t.v[ui.FieldCompany] = defaultCompany(t.v[ui.FieldCompany], recentCompany(r), options)
	if filled := orderEntryFill(t.v, t.filledFor, entities); filled != t.filledFor {
		t.filledFor = filled
		if t.v[ui.FieldOrderEntryFrom] == "" {
			t.v[ui.FieldOrderEntryFrom] = s.today(ctx, m, filled)
		}
	}
	f := ui.SalesPriceForm{CSRF: p.CSRF, Key: uuid.NewString(), Companies: options, FilledFor: t.filledFor, Values: t.v, Errors: t.errs,
		Refusal: t.refusal, Changed: t.changed, Customers: s.lookupOf(m, ui.LookupCustomer),
		Currencies: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil), Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil)}
	if t.filledFor != "" {
		f.Suggest = ui.OrderEntrySuggestionsFor(t.filledFor)
	}
	w.Header().Add("Vary", "HX-Request")
	if r.Header.Get("HX-Request") == "true" && t.op == ui.OpCompany {
		s.render(w, r, status, ui.SalesPriceFormView(f))
		return
	}
	s.render(w, r, status, ui.SalesPriceFormPage(s.page(i18n.OrderEntryNewPriceTitle, ui.SalesPricesPath, p, m), f))
}

// readSalesPrice reads the posted price form.
func readSalesPrice(r *http.Request) salesPriceTyped {
	f := r.PostForm
	t := salesPriceTyped{v: map[string]string{}, op: f.Get(ui.FieldOp), filledFor: f.Get(ui.FieldFilledFor)}
	for _, name := range salesPriceFields {
		t.v[name] = strings.TrimSpace(f.Get(name))
	}
	return t
}

// check checks the form's shapes before the API is called, in the
// person's locale: an item key, a unit and a currency in capitals, a
// price, a whole price unit when one is typed, a first day and, when
// typed, a last.
func (t *salesPriceTyped) check(loc i18n.Locale) {
	for _, name := range []string{ui.FieldOrderEntryUnit, ui.FieldCurrency} {
		t.v[name] = strings.ToUpper(t.v[name])
	}
	if uuid.Validate(t.v[ui.FieldCompany]) != nil {
		t.fail(ui.FieldCompany, ui.FormSaid{Key: i18n.ProposeCompanyNeeded})
	}
	switch key := t.v[ui.FieldOrderEntryKey]; {
	case key == "":
		t.fail(ui.FieldOrderEntryKey, ui.FormSaid{Key: i18n.OrderEntryItemKeyNeeded})
	case utf8.RuneCountInString(key) > orderEntryMaxKey:
		t.fail(ui.FieldOrderEntryKey, ui.FormSaid{Key: i18n.OrderEntryKeyTooLong})
	}
	if !unitCode.MatchString(t.v[ui.FieldOrderEntryUnit]) {
		t.fail(ui.FieldOrderEntryUnit, ui.FormSaid{Key: i18n.OrderEntryUnitNeeded})
	}
	if !currencyCode.MatchString(t.v[ui.FieldCurrency]) {
		t.fail(ui.FieldCurrency, ui.FormSaid{Key: i18n.ProposeCurrencyInvalid})
	}
	amount, ok := loc.Amount(t.v[ui.FieldOrderEntryPrice])
	if !ok {
		t.fail(ui.FieldOrderEntryPrice, ui.FormSaid{Key: i18n.OrderEntryPriceNeeded})
	}
	t.price = gen.Money{Amount: amount, Currency: t.v[ui.FieldCurrency]}
	if per := t.v[ui.FieldOrderEntryPriceUnit]; per != "" {
		n, err := strconv.ParseInt(per, 10, 32)
		if err != nil || n < 1 {
			t.fail(ui.FieldOrderEntryPriceUnit, ui.FormSaid{Key: i18n.OrderEntryNumberInvalid})
		}
		t.priceUnit = gen.NewOptInt32(int32(n))
	}
	var wrong i18n.Key
	if t.from, wrong = requiredDate(t.v[ui.FieldOrderEntryFrom]); wrong != "" {
		t.fail(ui.FieldOrderEntryFrom, ui.FormSaid{Key: wrong})
	}
	if t.to, wrong = dateParam(t.v[ui.FieldOrderEntryTo]); wrong != "" {
		t.fail(ui.FieldOrderEntryTo, ui.FormSaid{Key: i18n.ActionDateInvalid})
	}
}

// resolve holds the unit and the currency chosen to the picker's rule
// (pickedCode, ADR-0087), each said on its field when it is no entry of
// its list, and looks the customer up in the company, when one is given.
func (t *salesPriceTyped) resolve(ctx context.Context, s *Server, m me) {
	for field, kind := range map[string]string{ui.FieldOrderEntryUnit: ui.LookupUnit, ui.FieldCurrency: ui.LookupCurrency} {
		if why := s.pickedCode(ctx, m, kind, uuid.Nil, t.v[field], false); why != "" {
			t.fail(field, ui.FormSaid{Key: why})
		}
	}
	typed := t.v[ui.FieldOrderEntryCustomer]
	if typed == "" {
		return
	}
	id, why := s.salesCustomer(ctx, m, uuidOr(t.v[ui.FieldCompany]), typed, false)
	if why != "" {
		t.fail(ui.FieldOrderEntryCustomer, ui.FormSaid{Key: why})
	}
	t.customer = gen.NewOptUUID(id)
}

// create is the price as the API takes it.
func (t salesPriceTyped) create() *gen.SalesPriceCreate {
	company, _ := uuid.Parse(t.v[ui.FieldCompany]) // checked
	return &gen.SalesPriceCreate{LegalEntityID: company, ItemKey: t.v[ui.FieldOrderEntryKey], CustomerID: t.customer,
		Unit: gen.NewOptString(t.v[ui.FieldOrderEntryUnit]), UnitPrice: gen.NewOptMoney(t.price), PriceUnit: t.priceUnit, ValidFrom: t.from, ValidTo: t.to}
}

// refuse records the API's refusal: said above the form by its code, and
// beside each field its FieldErrors name, in the code's words where the
// form has them.
func (t *salesPriceTyped) refuse(prob gen.Problem, m me) {
	t.refusal = explainIn(i18n.OrderEntryProblems, i18n.OrderEntryPriceRefused, prob, m)
	why := ui.FormSaid{Key: i18n.OrderEntryProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		if name, ok := salesPriceFields[fe.Field]; ok {
			t.fail(name, why)
		}
	}
}

// salesPriceCreate records the price (createSalesPrice), or, when the
// company was chosen instead, renders the form again for it. A form whose
// company was changed without the form being rendered for it is rendered
// for the company and sent only when sent again. Recorded, the person
// goes to the list of the item key's prices, which says so; refused, the
// form says why and keeps what was typed.
func (s *Server) salesPriceCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewSalesPricePath, i18n.OrderEntryPricesBack)
	if !ok {
		return
	}
	m, ok := s.salesPriceMay(w, r, p)
	if !ok {
		return
	}
	t := readSalesPrice(r)
	company := t.v[ui.FieldCompany]
	switch {
	case t.op == ui.OpCompany:
		s.showSalesPrice(w, r, p, m, http.StatusOK, t)
		return
	case uuid.Validate(company) == nil && t.filledFor != "" && t.filledFor != company:
		t.changed = true
		s.showSalesPrice(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	ctx := r.Context()
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	if t.check(loc); len(t.errs) == 0 {
		t.resolve(ctx, s, m)
	}
	if len(t.errs) > 0 {
		s.showSalesPrice(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.CreateSalesPrice(ctx, t.create(), gen.CreateSalesPriceParams{IdempotencyKey: key})
	if _, ok := res.(*gen.SalesPriceHeaders); ok {
		http.Redirect(w, r, ui.SalesPricesFor(url.Values{ui.FieldCompany: {company}, ui.FieldOrderEntryKey: {t.v[ui.FieldOrderEntryKey]},
			ui.FieldOrderEntryDone: {ui.OrderEntrySaved}}), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createSalesPrice", res, err); show {
		t.refuse(prob, m)
		s.showSalesPrice(w, r, p, m, int(prob.Status), t)
	}
}
