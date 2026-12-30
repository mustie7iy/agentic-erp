package web

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The quotation's form (createQuotation): its company, customer by
// number, currency and validity, and its items as a table of inputs, as
// the journal entry's form takes its lines (ui.EditLines). An item names
// what is sold by a description and an optional key of the company's
// own, with its quantity and unit, an optional unit price (without one
// the API prices it from the price records by its key), the revenue
// account by number, and an optional output tax code and jurisdiction.
// The customer and the accounts typed are looked up before the write
// (Lookup); every other rule is the API's, which values the items. The
// form adds no amounts. A line is added by a submit of its own, so the
// form works without script; a line left empty is left out.

// The new items' shapes, as SalesItemCreate's lengths say: a key, a
// description and a tax code.
const (
	maxItemKey        = 40
	maxSalesItemText  = 200
	maxItemTaxCode    = 20
	maxRevisionReason = 500
	quotationValidity = 30 // days a new quotation is valid by default
)

// itemFields are the API's names of a new item's fields, the label each
// is refused under on its line.
var itemFields = map[string]i18n.Key{"item_key": i18n.QuotationItemKey, "description": i18n.QuotationItemDescription, "quantity": i18n.LineQuantity,
	quantityUnit: i18n.QuotationItemUnit, "unit_price": i18n.QuotationItemPrice, "price_unit": i18n.QuotationItemPrice,
	"account_id": i18n.QuotationItemAccount, "tax_code": i18n.LineTaxCode, "tax_jurisdiction": i18n.QuotationItemArea}

// quotationLine is a new item as typed, what is wrong with it by its
// field, what the API refused of it, and, checked, what is sent.
type quotationLine struct {
	key, description, quantity, unit, price, account, taxCode, area string
	errs                                                            map[string]i18n.Key
	refused                                                         []ui.FieldRefusal
	sent                                                            gen.SalesItemCreate
}

// blank reports whether the line holds nothing: it is left out.
func (l quotationLine) blank() bool {
	return strings.TrimSpace(l.key+l.description+l.quantity+l.unit+l.price+l.account+l.taxCode+l.area) == ""
}

// fail records what is wrong with the line's field.
func (l *quotationLine) fail(field string, k i18n.Key) {
	if l.errs == nil {
		l.errs = map[string]i18n.Key{}
	}
	l.errs[field] = k
}

// check checks the line's shapes in the person's locale and the
// currency, before the API is called so what was typed stays on the
// page: its description, quantity, unit and account required, a key,
// description and tax code no longer than the API takes, the quantity a
// decimal more than zero, the unit price a decimal, the codes in
// capitals as the API keeps them.
func (l *quotationLine) check(loc i18n.Locale, currency string) {
	l.key, l.account = strings.TrimSpace(l.key), strings.TrimSpace(l.account)
	l.unit, l.taxCode, l.area = strings.ToUpper(strings.TrimSpace(l.unit)), strings.ToUpper(strings.TrimSpace(l.taxCode)), strings.ToUpper(strings.TrimSpace(l.area))
	l.sent = gen.SalesItemCreate{ItemKey: optional(l.key), TaxCode: optional(l.taxCode), TaxJurisdiction: optional(l.area)}
	if strings.TrimSpace(l.description) == "" {
		l.fail(ui.FieldItemDescription, i18n.QuotationDescriptionNeeded)
	}
	l.sent.Description = optional(l.description)
	for field, e := range map[string]i18n.Key{ui.FieldItemKey: textError(l.key, maxItemKey), ui.FieldItemDescription: textError(l.description, maxSalesItemText),
		ui.FieldItemTaxCode: textError(l.taxCode, maxItemTaxCode)} {
		if e != "" {
			l.fail(field, e)
		}
	}
	value, ok := loc.Quantity(l.quantity)
	switch {
	case strings.TrimSpace(l.quantity) == "":
		l.fail(ui.FieldItemQuantity, i18n.QuotationQuantityNeeded)
	case !ok || strings.HasPrefix(value, "-"):
		l.fail(ui.FieldItemQuantity, i18n.EntryQuantityInvalid)
	}
	if !unitCode.MatchString(l.unit) {
		l.fail(ui.FieldItemUnit, i18n.EntryUnitInvalid)
	}
	l.sent.Quantity = gen.Quantity{Value: value, Unit: l.unit}
	if strings.TrimSpace(l.price) != "" {
		price, ok := loc.Amount(l.price)
		if !ok || strings.HasPrefix(price, "-") {
			l.fail(ui.FieldQuotationPrice, i18n.QuotationPriceInvalid)
		}
		l.sent.UnitPrice = gen.NewOptMoney(gen.Money{Amount: price, Currency: currency})
	}
	if l.account == "" {
		l.fail(ui.FieldItemAccount, i18n.EntryAccountNeeded)
	}
	if l.area != "" && !jurisdiction.MatchString(l.area) {
		l.fail(ui.FieldItemArea, i18n.EntryTaxAreaInvalid)
	}
}

// readLines are the new items the form sent, in its order, those whose
// box to leave out is ticked left out.
func readLines(r *http.Request) []quotationLine {
	f := r.PostForm
	n := 0
	for _, name := range []string{ui.FieldItemKey, ui.FieldItemDescription, ui.FieldItemQuantity, ui.FieldItemUnit, ui.FieldQuotationPrice, ui.FieldItemAccount,
		ui.FieldItemTaxCode, ui.FieldItemArea} {
		n = max(n, len(f[name]))
	}
	n = min(n, ui.MaxQuotationLines)
	at := func(name string, i int) string {
		if v := f[name]; i < len(v) {
			return v[i]
		}
		return ""
	}
	var out []quotationLine
	for i := range n {
		if slices.Contains(f[ui.FieldItemRemove], strconv.Itoa(i+1)) {
			continue
		}
		out = append(out, quotationLine{key: at(ui.FieldItemKey, i), description: at(ui.FieldItemDescription, i), quantity: at(ui.FieldItemQuantity, i),
			unit: at(ui.FieldItemUnit, i), price: at(ui.FieldQuotationPrice, i), account: at(ui.FieldItemAccount, i), taxCode: at(ui.FieldItemTaxCode, i),
			area: at(ui.FieldItemArea, i)})
	}
	return out
}

// filled are the lines that hold something.
func filled(lines []quotationLine) []quotationLine {
	return slices.DeleteFunc(slices.Clone(lines), quotationLine.blank)
}

// checkLines checks the lines and looks their accounts up: picked from
// the accounts' list, through the API's lookup under its permissions
// (pickedOf, ADR-0087); typed by a person who may not read that list, in
// the company's chart (the page read, then one call a number the page
// does not hold), within the lookups left. It sets each line's account
// id, holds the units, tax codes and jurisdictions chosen to their lists
// (quotationCodesListed) and the item keys to the keys in use, sent as
// the list spells them (keysPicked), and reports whether every line can
// be sent.
func (s *Server) checkLines(ctx context.Context, m me, company uuid.UUID, currency string, lk *lookups, lines []quotationLine) bool {
	for i := range lines {
		lines[i].check(localeOf(ctx), currency)
	}
	var numbers []string
	for _, l := range lines {
		numbers = append(numbers, l.account)
	}
	ch := s.chartOf(ctx, m, company)
	known, find := s.pickedOf(ctx, m, ui.LookupAccount, company, book{ids: ch.byNumber, more: ch.more}, s.accountFinder(ctx, company))
	got := lk.lookUp(numbers, known, i18n.EntryAccountUnknown, find)
	for i := range lines {
		if f := got[lines[i].account]; f.err != "" && lines[i].account != "" {
			lines[i].fail(ui.FieldItemAccount, f.err)
		} else {
			lines[i].sent.AccountID = f.id
		}
	}
	s.quotationCodesListed(ctx, m, company, lk, lines)
	key := s.keysPicked(ctx, m, company, &lk.left)
	for i := range lines {
		if lines[i].errs[ui.FieldItemKey] != "" {
			continue
		}
		spelled, why := key(lines[i].key)
		if why != "" {
			lines[i].fail(ui.FieldItemKey, why)
		}
		lines[i].sent.ItemKey = optional(spelled)
	}
	ok := true
	for i := range lines {
		ok = ok && len(lines[i].errs) == 0
	}
	return ok
}

// quotationCodesListed says on each line's unit, tax code and
// jurisdiction, where nothing else is wrong with the field, that the
// code is no entry of its list (codesListed).
func (s *Server) quotationCodesListed(ctx context.Context, m me, company uuid.UUID, lk *lookups, lines []quotationLine) {
	for _, c := range []struct {
		field, kind string
		of          uuid.UUID
		code        func(quotationLine) string
	}{
		{ui.FieldItemUnit, ui.LookupUnit, uuid.Nil, func(l quotationLine) string { return l.unit }},
		{ui.FieldItemTaxCode, ui.LookupOutputTaxCode, company, func(l quotationLine) string { return l.taxCode }},
		{ui.FieldItemArea, ui.LookupTaxJurisdiction, company, func(l quotationLine) string { return l.area }},
	} {
		var codes []string
		for _, l := range lines {
			if l.errs[c.field] == "" {
				codes = append(codes, c.code(l))
			}
		}
		why := s.codesListed(ctx, m, c.kind, c.of, lk, codes)
		for i := range lines {
			if k := why[c.code(lines[i])]; k != "" && lines[i].errs[c.field] == "" {
				lines[i].fail(c.field, k)
			}
		}
	}
}

// markItems records on the lines sent the fields the API's problem names
// (list[i] or list[i].field), each by its label, and why.
func markItems(prob gen.Problem, list string, lines []quotationLine) {
	for i, rfs := range refusedFields(prob, list, len(lines)) {
		for _, rf := range rfs {
			label, ok := itemFields[rf.api]
			if !ok {
				label = i18n.QuotationItemWhole
			}
			lines[i].refused = append(lines[i].refused, ui.FieldRefusal{Field: label, Reason: rf.reason})
		}
	}
}

// linesView are the lines as the form shows them, numbered from 1.
func linesView(lines []quotationLine) []ui.QuotationLine {
	out := make([]ui.QuotationLine, 0, len(lines))
	for i, l := range lines {
		out = append(out, ui.QuotationLine{No: i + 1, Key: l.key, Description: l.description, Quantity: l.quantity, Unit: l.unit, Price: l.price,
			Account: l.account, TaxCode: l.taxCode, Jurisdiction: l.area, Errors: l.errs, Refused: l.refused})
	}
	return out
}

// sentItems are what the lines send.
func sentItems(lines []quotationLine) []gen.SalesItemCreate {
	out := make([]gen.SalesItemCreate, 0, len(lines))
	for _, l := range lines {
		out = append(out, l.sent)
	}
	return out
}

// quotationTyped is what the form of a new quotation sent: its header,
// its lines, what is wrong with the header by its field, the lines' error
// and the API's refusal.
type quotationTyped struct {
	company, customer, currency, validUntil string
	lines                                   []quotationLine
	errs                                    map[string]i18n.Key
	linesErr                                i18n.Key
	refusal                                 *ui.Refusal
}

// fail records what is wrong with the header's field.
func (t *quotationTyped) fail(field string, k i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]i18n.Key{}
	}
	t.errs[field] = k
}

// newQuotation is the form of a new quotation, of the company the query
// names (else the default, defaultCompany), its currency the company's and valid for thirty
// days from the company's date today.
func (s *Server) newQuotation(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showQuotationForm(w, r, p, m, http.StatusOK, quotationTyped{company: r.URL.Query().Get(ui.FieldCompany), lines: make([]quotationLine, 2)}, true)
}

// showQuotationForm renders the form of a new quotation with status,
// with a fresh idempotency key, its fields' pick lists (the customers
// and the chart suggested only to a person who may not read their
// lists), what was typed and the API's refusal;
// fresh, its currency and validity the company's defaults. A person who
// may not write quotations gets no form, and nothing is read.
func (s *Server) showQuotationForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t quotationTyped, fresh bool) {
	shell := s.page(i18n.QuotationNewTitle, ui.QuotationsPath, p, m)
	if !m.may(permWriteQuotations) {
		s.render(w, r, http.StatusForbidden, ui.QuotationFormPage(shell, ui.QuotationForm{Barred: true}))
		return
	}
	ctx := r.Context()
	entities := s.entities(ctx, m)
	names := make(map[uuid.UUID]string, len(entities))
	for id, e := range entities {
		names[id] = e.Name
	}
	companies := companyOptions(names, t.company)
	t.company = defaultCompany(t.company, recentCompany(r), companies)
	f := ui.QuotationForm{Action: ui.NewQuotationPath, CSRF: p.CSRF, Key: uuid.NewString(), Back: ui.QuotationsPath, Companies: companies,
		Customer: t.customer, Currency: t.currency, ValidUntil: t.validUntil, Errors: t.errs, Lines: linesView(t.lines), LinesError: t.linesErr,
		Refusal: t.refusal}
	company, err := uuid.Parse(t.company)
	f.Picks = s.quotationPicks(ctx, m, company)
	if f.Picks.Customers.Unread {
		f.Customers = s.customerOptions(ctx, m)
	}
	if err == nil {
		if e, ok := entities[company]; ok && fresh {
			f.Currency = e.LocalCurrency
		}
		if day, err := time.Parse(time.DateOnly, s.today(ctx, m, t.company)); err == nil && fresh {
			f.ValidUntil = day.AddDate(0, 0, quotationValidity).Format(time.DateOnly)
		}
		if f.Picks.Accounts.Unread {
			f.Accounts = s.chartOf(ctx, m, company).options()
		}
	}
	s.render(w, r, status, ui.QuotationFormPage(shell, f))
}

// quotationPicks are the form's pick lists in the company (uuid.Nil:
// none chosen, whose lists are empty): the customers and the accounts
// searched as the person types, the currencies, the units, the company's
// tax codes of sales and the jurisdictions they levy read for the form.
func (s *Server) quotationPicks(ctx context.Context, m me, company uuid.UUID) ui.QuotationPicks {
	return ui.QuotationPicks{Customers: s.lookupOf(m, ui.LookupCustomer), Accounts: s.lookupOf(m, ui.LookupAccount), Keys: s.lookupOf(m, ui.LookupItemKey),
		Currencies: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil), Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil),
		TaxCodes: s.lookupList(ctx, m, ui.LookupOutputTaxCode, company), Regions: s.lookupList(ctx, m, ui.LookupTaxJurisdiction, company)}
}

// customerOptions are a page of the customers, suggested by number on the
// form's customer; none without the permission to list them or when they
// cannot be read (logged: the number typed is looked up all the same).
func (s *Server) customerOptions(ctx context.Context, m me) []ui.Option {
	page, ok := listed[*gen.BusinessPartnerPage](ctx, s, m, permReadSuppliers, "listBusinessPartners", func() (any, error) {
		return s.API.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{Role: gen.NewOptString("customer"), Status: gen.NewOptString("active"),
			PageSize: gen.NewOptInt32(maxPartnerIDs)})
	})
	if !ok {
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, b := range page.Items {
		out = append(out, ui.Option{Value: b.Number, Text: b.Number + " " + b.Name})
	}
	return out
}
