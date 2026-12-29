package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A new request for quotation's form (createRfq, ADR-0069 §1-§2; batch
// 118): the company, the currency quotations are given in, the date they
// are due, the suppliers invited by their numbers and the items asked
// for, each with its key, description, quantity, unit and account by
// number, as people know them; the API takes ids, so the suppliers and
// the accounts are looked up before the write (entry_lookup.go's
// lookups, at most maxCodeLookups one by one). A request created from a
// requisition (the form's address names it) sends neither currency nor
// items: the API takes both from the requisition. Every rule is the
// API's; refused, the form says why by the problem's code and keeps what
// was typed. A person who may not manage requests gets no form, and
// nothing is read for them.

const (
	rfqStartLines = 3  // the lines a fresh form offers
	maxRfqLines   = 50 // the most lines the form takes; the API takes more
)

// rfqCurrency is a currency's code as the API takes it.
var rfqCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

// rfqLine is an item as typed: its number in the form, its fields, what
// is wrong with each by its field's name and, checked, what is sent.
type rfqLine struct {
	no                                                  int
	key, description, quantity, unit, account, delivery string
	errs                                                map[string]i18n.Key
	sent                                                gen.RfqItemInput
}

// blank reports whether the line holds nothing: it is no item.
func (l *rfqLine) blank() bool {
	return l.key+l.description+l.quantity+l.unit+l.account+l.delivery == ""
}

// fail records what is wrong with the line's field.
func (l *rfqLine) fail(field string, k i18n.Key) {
	if l.errs == nil {
		l.errs = map[string]i18n.Key{}
	}
	l.errs[field] = k
}

// check checks the line's shapes in the person's locale: every field but
// the delivery date required, the texts within the API's lengths, the
// quantity a decimal, the unit a unit's code, the date a date.
func (l *rfqLine) check(loc i18n.Locale) {
	l.unit = strings.ToUpper(l.unit)
	for _, f := range []struct {
		field, value string
		max          int
	}{{ui.FieldRfqItemKey, l.key, 40}, {ui.FieldItemDescription, l.description, 200}, {ui.FieldItemQuantity, l.quantity, 0},
		{ui.FieldItemUnit, l.unit, 0}, {ui.FieldItemAccount, l.account, 0}} {
		switch {
		case f.value == "":
			l.fail(f.field, i18n.RfqNeeded)
		case f.max > 0 && utf8.RuneCountInString(f.value) > f.max:
			l.fail(f.field, i18n.RfqTooLong)
		}
	}
	quantity, ok := loc.Quantity(l.quantity)
	if l.quantity != "" && !ok {
		l.fail(ui.FieldItemQuantity, i18n.EntryQuantityInvalid)
	}
	if l.unit != "" && !unitCode.MatchString(l.unit) {
		l.fail(ui.FieldItemUnit, i18n.EntryUnitInvalid)
	}
	delivery, wrong := dateParam(l.delivery)
	if wrong != "" {
		l.fail(ui.FieldRfqItemDelivery, i18n.ActionDateInvalid)
	}
	l.sent = gen.RfqItemInput{MaterialKey: gen.NewOptString(l.key), Description: gen.NewOptString(l.description),
		Quantity: gen.Quantity{Value: quantity, Unit: l.unit}, DeliveryDate: delivery}
}

// rfqSent is what the form sent: its header, its lines, what is wrong
// with each of the header's fields by its name, and the supplier's number
// an error names.
type rfqSent struct {
	company, requisition, currency, due, suppliers string
	lines                                          []rfqLine
	errs                                           map[string]i18n.Key
	wrong                                          string
}

// blankRfqLines are n empty lines, numbered after the first lines.
func blankRfqLines(first, n int) []rfqLine {
	out := make([]rfqLine, n)
	for i := range out {
		out[i].no = first + i + 1
	}
	return out
}

// readRfqForm reads the form as sent: a line for each key's field, at
// most maxRfqLines.
func readRfqForm(f url.Values) rfqSent {
	t := rfqSent{company: f.Get(ui.FieldCompany), requisition: f.Get(ui.FieldRequisition), currency: strings.ToUpper(strings.TrimSpace(f.Get(ui.FieldCurrency))),
		due: strings.TrimSpace(f.Get(ui.FieldDueDate)), suppliers: f.Get(ui.FieldSuppliers), errs: map[string]i18n.Key{}}
	at := func(name string, i int) string {
		if v := f[name]; i < len(v) {
			return strings.TrimSpace(v[i])
		}
		return ""
	}
	for i := range min(len(f[ui.FieldRfqItemKey]), maxRfqLines) {
		t.lines = append(t.lines, rfqLine{no: i + 1, key: at(ui.FieldRfqItemKey, i), description: at(ui.FieldItemDescription, i),
			quantity: at(ui.FieldItemQuantity, i), unit: at(ui.FieldItemUnit, i), account: at(ui.FieldItemAccount, i), delivery: at(ui.FieldRfqItemDelivery, i)})
	}
	return t
}

// numbers are the suppliers' numbers as typed: one a line, or apart by
// spaces, commas or semicolons.
func (t *rfqSent) numbers() []string {
	return strings.FieldsFunc(t.suppliers, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' || r == '\t' })
}

// check checks what was sent before anything is looked up, so it stays on
// the form: a company, a due date, at least one supplier and no more
// than are looked up at once; without a requisition a currency and at
// least one item, each checked. It returns the company, the due date and
// whether everything holds.
func (t *rfqSent) check(loc i18n.Locale) (gen.RfqCreate, bool) {
	var body gen.RfqCreate
	var err error
	if body.LegalEntityID, err = uuid.Parse(t.company); err != nil {
		t.errs[ui.FieldCompany] = i18n.RfqCompanyNeeded
	}
	var wrong i18n.Key
	if body.DueDate, wrong = requiredDate(t.due); wrong != "" {
		t.errs[ui.FieldDueDate] = wrong
	}
	switch n := len(t.numbers()); {
	case n == 0:
		t.errs[ui.FieldSuppliers] = i18n.RfqSuppliersNeeded
	case n > maxCodeLookups:
		t.errs[ui.FieldSuppliers] = i18n.RfqSuppliersTooMany
	}
	ok := true
	if t.requisition == "" {
		if !rfqCurrency.MatchString(t.currency) {
			t.errs[ui.FieldCurrency] = i18n.ProposeCurrencyInvalid
		}
		body.Currency = gen.NewOptString(t.currency)
		items := 0
		for i := range t.lines {
			if l := &t.lines[i]; !l.blank() {
				l.check(loc)
				items, ok = items+1, ok && len(l.errs) == 0
			}
		}
		if items == 0 {
			t.errs[ui.FieldRfqItemKey] = i18n.RfqItemsNeeded
		}
	}
	return body, ok && len(t.errs) == 0
}

// newRfq is the form, fresh: for the company and from the requisition
// its address names.
func (s *Server) newRfq(w http.ResponseWriter, r *http.Request, p *person) {
	q := r.URL.Query()
	t := rfqSent{company: q.Get(ui.FieldCompany), requisition: q.Get(ui.FieldRequisition), lines: blankRfqLines(0, rfqStartLines)}
	if t.requisition != "" && uuid.Validate(t.requisition) != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRfqForm(w, r, p, m, http.StatusOK, t, nil)
}

// showRfqForm renders the form with status: a fresh idempotency key, the
// companies to choose from and the chosen one's accounts to suggest, what
// was typed and what is wrong with it, and the API's refusal. A person
// who may not manage requests gets no form, and the page says so.
func (s *Server) showRfqForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t rfqSent, refused *ui.Refusal) {
	shell := s.page(i18n.RfqNewTitle, ui.RfqsPath, p, m)
	if !m.may(permManageRfqs) {
		s.render(w, r, http.StatusForbidden, ui.NewRfq(shell, ui.RfqForm{Barred: true}))
		return
	}
	ctx := r.Context()
	f := ui.RfqForm{CSRF: p.CSRF, Key: uuid.NewString(), Companies: companyOptions(s.companies(ctx, m), t.company), Requisition: t.requisition,
		Currency: t.currency, Due: t.due, Suppliers: t.suppliers, Wrong: t.wrong, CanAdd: len(t.lines) < maxRfqLines, Errors: t.errs, Refusal: refused}
	defaultCompany(t.company, recentCompany(r), f.Companies)
	if t.requisition == "" {
		// The pick lists of a request with its own items (ADR-0087): the
		// currencies and the units read, the accounts asked for as the
		// person types.
		f.Picks = ui.RfqPicks{Currency: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil), Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil),
			Accounts: s.lookupOf(m, ui.LookupAccount), Keys: s.lookupOf(m, ui.LookupItemKey)}
		for _, l := range t.lines {
			f.Lines = append(f.Lines, ui.RfqLine{No: l.no, Key: l.key, Description: l.description, Quantity: l.quantity, Unit: l.unit, Account: l.account,
				Delivery: l.delivery, Errors: l.errs})
		}
	}
	s.render(w, r, status, ui.NewRfq(shell, f))
}

// resolveRfq looks up the suppliers the form names by number and, for a
// request with its own items, their accounts in the company's chart
// (through the accounts' pick list for a person who reads it,
// pickedFinder), and sets the request's suppliers and items, or says on
// the form what is not known; an item's unit, picked from the column's
// list, is held to the picker's rule (pickedOnce), and its key, searched
// among the item keys in use, too (keysPicked). It reports whether
// the request can be sent.
func (s *Server) resolveRfq(ctx context.Context, m me, t *rfqSent, body *gen.RfqCreate) bool {
	lk := &lookups{left: maxCodeLookups}
	numbers := t.numbers()
	suppliers := lk.lookUp(numbers, book{more: true}, i18n.RfqSupplierUnknown, s.partnerFinder(ctx))
	for _, n := range numbers {
		f := suppliers[n]
		if f.err != "" {
			if t.errs[ui.FieldSuppliers] = f.err; f.err == i18n.RfqSupplierUnknown {
				t.wrong = n
			}
			return false
		}
		body.SupplierIds = append(body.SupplierIds, f.id)
	}
	if t.requisition != "" {
		return true
	}
	var codes []string
	for _, l := range t.lines {
		codes = append(codes, l.account)
	}
	ch, ok := s.chartOf(ctx, m, body.LegalEntityID), true
	known, find := s.pickedAccounts(ctx, m, body.LegalEntityID, book{ids: ch.byNumber, more: ch.more})
	accounts := lk.lookUp(codes, known, i18n.EntryAccountUnknown, find)
	unit := s.pickedOnce(ctx, m, ui.LookupUnit, uuid.Nil, &lk.left)
	key := s.keysPicked(ctx, m, body.LegalEntityID, &lk.left)
	for i := range t.lines {
		l := &t.lines[i]
		if l.blank() {
			continue
		}
		spelled, why := key(l.key)
		if why != "" {
			l.fail(ui.FieldRfqItemKey, why)
			ok = false
		}
		l.sent.MaterialKey = gen.NewOptString(spelled)
		if why := unit(l.unit); why != "" {
			l.fail(ui.FieldItemUnit, why)
			ok = false
		}
		if f := accounts[l.account]; f.err != "" {
			l.fail(ui.FieldItemAccount, f.err)
			ok = false
		} else if len(l.errs) == 0 {
			l.sent.AccountID = f.id
			body.Items = append(body.Items, l.sent)
		}
	}
	return ok
}

// createRfq creates the request the form describes (createRfq), a draft:
// done, the person goes to its page, which says so and offers its
// publication; asked for another line, the form has one more; not valid
// or refused, the form says why with everything typed kept.
func (s *Server) createRfq(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewRfqPath, i18n.RfqBack)
	if !ok {
		return
	}
	t := readRfqForm(r.PostForm)
	if t.requisition != "" && uuid.Validate(t.requisition) != nil {
		// A requisition the form does not name: not the page's form.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, ui.NewRfqPath, i18n.RfqBack))
		return
	}
	m, ok := s.whoami(w, r, p)
	switch {
	case !ok:
		return
	case !m.may(permManageRfqs):
		s.showRfqForm(w, r, p, m, http.StatusForbidden, rfqSent{}, nil)
		return
	case r.PostForm.Get(ui.FieldOp) == ui.OpAdd:
		if len(t.lines) < maxRfqLines {
			t.lines = append(t.lines, blankRfqLines(len(t.lines), 1)...)
		}
		s.showRfqForm(w, r, p, m, http.StatusOK, t, nil)
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	body, ok := t.check(loc)
	if ok {
		ok = s.resolveRfq(r.Context(), m, &t, &body)
	}
	if !ok {
		s.showRfqForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	if t.requisition != "" {
		body.RequisitionID = gen.NewOptUUID(uuid.MustParse(t.requisition))
	}
	res, err := s.API.CreateRfq(r.Context(), &body, gen.CreateRfqParams{IdempotencyKey: key})
	if got, ok := res.(*gen.RfqHeaders); ok {
		http.Redirect(w, r, rfqPath(got.Response.ID)+"?done=created", http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	}
	if prob, show := s.refusal(w, r, p, "createRfq", res, err); show {
		s.showRfqForm(w, r, p, m, int(prob.Status), t, explainIn(i18n.RfqProblems, i18n.RfqCreateRefusedTitle, prob, m))
	}
}
