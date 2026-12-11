package web

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form of a new customer invoice, credit memo or debit memo
// (createCustomerInvoice, ADR-0063 §2, §7), entered without a sales order
// and created a draft, which its page posts. The person names the
// customer, the invoice a credit memo credits and each line's account by
// their numbers, as in SAP; the API takes ids, so each is looked up before
// the call (Lookup operations, not the page's reads). An amount is typed
// in the person's locale and sent as the API's decimal; the API
// calculates the tax and the totals. Refused, the form says why with what
// was typed kept, a line's own refusal under it.

const (
	arFirstLines     = 3   // the lines a new form offers
	maxArLines       = 50  // the most lines the form takes (the API takes 999)
	maxArDescription = 500 // CustomerInvoiceItemCreate.description
	maxArTerm        = 20  // CustomerInvoiceCreate.payment_term_code
	arCustomerRole   = "customer"
)

// arCurrency is a currency's code as the API takes it.
var arCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

// arSent is the form as typed, what is wrong with each of its fields by
// its name, and what is sent.
type arSent struct {
	company, kind, customer, reference string
	date, posting, currency, term      string
	lines                              []arLine
	errs                               map[string]i18n.Key
	linesErr                           i18n.Key
}

// arLine is a line as typed, its errors by its field's name, what the API
// refused of it, and, checked and looked up, what is sent.
type arLine struct {
	description, account, amount, taxCode, region string
	errs                                          map[string]i18n.Key
	refused                                       []string
	sent                                          gen.CustomerInvoiceItemCreate
}

// blank reports whether the line holds nothing: it is left out.
func (l arLine) blank() bool {
	return strings.TrimSpace(l.description+l.account+l.amount+l.taxCode+l.region) == ""
}

// arFail records what is wrong with a field of the form or of a line.
func arFail(errs *map[string]i18n.Key, field string, k i18n.Key) {
	if *errs == nil {
		*errs = map[string]i18n.Key{}
	}
	(*errs)[field] = k
}

// newArInvoice is the form, filled with what its address names (a credit
// memo of an invoice: its company, customer, currency and number).
func (s *Server) newArInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	t := arSent{company: q.Get(ui.FieldCompany), kind: q.Get(ui.FieldArInvoiceKind), customer: q.Get(ui.FieldArInvoiceCustomerNumber),
		reference: q.Get(ui.FieldArInvoiceReferenceNumber), currency: q.Get(ui.FieldCurrency), lines: make([]arLine, arFirstLines)}
	s.showArInvoiceForm(w, r, p, m, http.StatusOK, t, nil, true)
}

// showArInvoiceForm renders the form with status, a fresh idempotency
// key, the chosen company's accounts suggested and the API's refusal of
// what was sent; fresh, its currency and date are the company's. A person
// who may not enter a document gets no form and nothing read, and the
// page says so.
func (s *Server) showArInvoiceForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t arSent, refused *ui.Refusal, fresh bool) {
	shell := s.page(i18n.ArInvoiceNew, ui.ArInvoicesPath, p, m)
	if !m.may(permWriteArInvoices) {
		s.render(w, r, http.StatusForbidden, ui.NewArInvoice(shell, ui.ArInvoiceForm{Barred: true}))
		return
	}
	ctx := r.Context()
	entities := s.entities(ctx, m)
	names := make(map[uuid.UUID]string, len(entities))
	for id, e := range entities {
		names[id] = e.Name
	}
	f := ui.ArInvoiceForm{Action: ui.NewArInvoicePath, CSRF: p.CSRF, Key: uuid.NewString(), Companies: companyOptions(names, t.company),
		Kinds: arInvoiceKindList, Kind: t.kind, Customer: t.customer, Reference: t.reference, Date: t.date, Posting: t.posting, Currency: t.currency,
		Term: t.term, Errors: t.errs, LinesError: t.linesErr, CanAdd: len(t.lines) < maxArLines, Refusal: refused}
	if company, err := uuid.Parse(askedOrFirst(t.company, f.Companies)); err == nil {
		if fresh && f.Currency == "" {
			f.Currency = entities[company].LocalCurrency
		}
		if fresh {
			f.Date = s.today(ctx, m, company.String())
		}
		f.Accounts = s.chartOf(ctx, m, company).options()
	}
	for i, l := range t.lines {
		f.Lines = append(f.Lines, ui.ArInvoiceLine{No: i + 1, Description: l.description, Account: l.account, Amount: l.amount, TaxCode: l.taxCode,
			Jurisdiction: l.region, Errors: l.errs, Refused: l.refused})
	}
	s.render(w, r, status, ui.NewArInvoice(shell, f))
}

// readArSent is the form as sent.
func readArSent(r *http.Request) arSent {
	f := r.PostForm
	t := arSent{company: f.Get(ui.FieldCompany), kind: f.Get(ui.FieldArInvoiceKind), customer: strings.TrimSpace(f.Get(ui.FieldArInvoiceCustomerNumber)),
		reference: strings.TrimSpace(f.Get(ui.FieldArInvoiceReferenceNumber)), date: strings.TrimSpace(f.Get(ui.FieldInvoiceDate)),
		posting: strings.TrimSpace(f.Get(ui.FieldPostingDate)), currency: strings.ToUpper(strings.TrimSpace(f.Get(ui.FieldCurrency))),
		term: strings.TrimSpace(f.Get(ui.FieldArInvoiceTerm))}
	n := min(max(len(f[ui.FieldLineAccount]), len(f[ui.FieldLineAmount]), len(f[ui.FieldLineText]), len(f[ui.FieldLineTaxCode]),
		len(f[ui.FieldLineTaxArea])), maxArLines)
	at := func(name string, i int) string {
		if vs := f[name]; i < len(vs) {
			return strings.TrimSpace(vs[i])
		}
		return ""
	}
	for i := range n {
		t.lines = append(t.lines, arLine{description: at(ui.FieldLineText, i), account: at(ui.FieldLineAccount, i), amount: at(ui.FieldLineAmount, i),
			taxCode: strings.ToUpper(at(ui.FieldLineTaxCode, i)), region: strings.ToUpper(at(ui.FieldLineTaxArea, i))})
	}
	return t
}

// createArInvoice enters the document (createCustomerInvoice), or adds a
// line to the form: done, the person goes to the draft's page, which
// says so and posts it; refused, the form says why with what was typed.
func (s *Server) createArInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewArInvoicePath, i18n.ArInvoiceBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := readArSent(r)
	// A person who may not enter a document is refused by the form itself
	// (showArInvoiceForm), before anything is looked up or sent.
	if r.PostForm.Get(ui.FieldOp) == ui.OpArInvoiceAdd || !m.may(permWriteArInvoices) {
		if len(t.lines) < maxArLines {
			t.lines = append(t.lines, arLine{})
		}
		s.showArInvoiceForm(w, r, p, m, http.StatusOK, t, nil, false)
		return
	}
	body, sent := s.checkArSent(r, m, &t)
	if body == nil {
		s.showArInvoiceForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil, false)
		return
	}
	res, err := s.API.CreateCustomerInvoice(r.Context(), body, gen.CreateCustomerInvoiceParams{IdempotencyKey: key})
	if got, ok := res.(*gen.CustomerInvoiceHeaders); ok {
		http.Redirect(w, r, arInvoicePath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createCustomerInvoice", res, err); show {
		arRefusedLines(&t, sent, prob)
		s.showArInvoiceForm(w, r, p, m, int(prob.Status), t, explainIn(i18n.ArInvoiceProblems, i18n.ArInvoiceCreateRefused, prob, m), false)
	}
}

// arRefusedLines puts the API's refusals of items (items[i].field) under
// the typed lines they were sent from, in the API's words.
func arRefusedLines(t *arSent, sent []int, prob gen.Problem) {
	for _, fe := range prob.Errors {
		rest, isItem := strings.CutPrefix(fe.Field, "items[")
		end := strings.IndexByte(rest, ']')
		if !isItem || end < 0 {
			continue
		}
		if i, err := strconv.Atoi(rest[:end]); err == nil && i >= 0 && i < len(sent) {
			t.lines[sent[i]].refused = append(t.lines[sent[i]].refused, fe.Message)
		}
	}
}

// checkArSent checks the form before the API is called, so it stays on
// the page, and looks its numbers up: body is nil when anything is wrong.
// sent are the typed lines' indexes in the order they are sent (a blank
// line is left out).
func (s *Server) checkArSent(r *http.Request, m me, t *arSent) (*gen.CustomerInvoiceCreate, []int) {
	ctx := r.Context()
	body := &gen.CustomerInvoiceCreate{Currency: t.currency}
	company, err := uuid.Parse(t.company)
	if err != nil {
		arFail(&t.errs, ui.FieldCompany, i18n.ArInvoiceCompanyNeeded)
	}
	body.LegalEntityID = company
	if _, known := arInvoiceKinds[t.kind]; !known {
		arFail(&t.errs, ui.FieldArInvoiceKind, i18n.ArInvoiceKindNeeded)
	}
	body.Kind = gen.NewOptString(t.kind)
	t.checkHeader(body)
	sent := t.checkLines(ctx)
	if err == nil {
		s.arLookUps(ctx, m, company, t, body)
	}
	if len(t.errs) > 0 || t.linesErr != "" {
		return nil, sent
	}
	for _, i := range sent {
		if len(t.lines[i].errs) > 0 {
			return nil, sent
		}
	}
	return body, sent
}

// checkHeader checks the header's dates, currency and term.
func (t *arSent) checkHeader(body *gen.CustomerInvoiceCreate) {
	switch date, dateErr := dateParam(t.date); {
	case t.date == "":
		arFail(&t.errs, ui.FieldInvoiceDate, i18n.ArInvoiceDateNeeded)
	case dateErr != "":
		arFail(&t.errs, ui.FieldInvoiceDate, dateErr)
	default:
		body.InvoiceDate = date.Value
	}
	posting, postingErr := dateParam(t.posting)
	if postingErr != "" {
		arFail(&t.errs, ui.FieldPostingDate, postingErr)
	}
	body.PostingDate = posting
	if !arCurrency.MatchString(t.currency) {
		arFail(&t.errs, ui.FieldCurrency, i18n.ArInvoiceCurrencyInvalid)
	}
	if utf8.RuneCountInString(t.term) > maxArTerm {
		arFail(&t.errs, ui.FieldArInvoiceTerm, i18n.ArInvoiceTermInvalid)
	}
	if t.term != "" {
		body.PaymentTermCode = gen.NewOptString(t.term)
	}
	if t.customer == "" {
		arFail(&t.errs, ui.FieldArInvoiceCustomerNumber, i18n.ArInvoiceCustomerNeeded)
	}
}

// checkLines checks each line that is not blank, in the person's locale,
// and wants at least one. It returns the lines sent, by their index.
func (t *arSent) checkLines(ctx context.Context) []int {
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	var sent []int
	for i := range t.lines {
		if t.lines[i].blank() {
			continue
		}
		sent = append(sent, i)
		t.lines[i].check(loc, t.currency)
	}
	if len(sent) == 0 {
		t.linesErr = i18n.ArInvoiceLinesNeeded
	}
	return sent
}

// check checks a line: its account and amount required, the amount a
// decimal in the locale, its tax code and region the API's shapes, its
// description at most 500 characters; what is sent is kept on it.
func (l *arLine) check(loc i18n.Locale, currency string) {
	if l.account == "" {
		arFail(&l.errs, ui.FieldLineAccount, i18n.EntryAccountNeeded)
	}
	amount, ok := loc.Amount(l.amount)
	switch {
	case l.amount == "":
		arFail(&l.errs, ui.FieldLineAmount, i18n.EntryAmountNeeded)
	case !ok:
		arFail(&l.errs, ui.FieldLineAmount, i18n.EntryAmountInvalid)
	}
	l.sent = gen.CustomerInvoiceItemCreate{NetAmount: gen.Money{Amount: amount, Currency: currency}}
	if l.description != "" {
		l.sent.Description = gen.NewOptString(l.description)
	}
	if utf8.RuneCountInString(l.description) > maxArDescription {
		arFail(&l.errs, ui.FieldLineText, i18n.EntryTextTooLong)
	}
	if l.taxCode != "" {
		if utf8.RuneCountInString(l.taxCode) > maxArTerm {
			arFail(&l.errs, ui.FieldLineTaxCode, i18n.EntryTaxCodeInvalid)
		}
		l.sent.TaxCode = gen.NewOptString(l.taxCode)
	}
	if l.region != "" {
		if !jurisdiction.MatchString(l.region) {
			arFail(&l.errs, ui.FieldLineTaxArea, i18n.EntryTaxAreaInvalid)
		}
		l.sent.TaxJurisdiction = gen.NewOptString(l.region)
	}
}

// arLookUps turns the numbers typed into ids: the customer
// (listBusinessPartners by number in the customer role), the invoice a
// memo names (listCustomerInvoices of the company by number) and each
// line's account (the company's chart, then by number); what is not known
// is said on its field.
func (s *Server) arLookUps(ctx context.Context, m me, company uuid.UUID, t *arSent, body *gen.CustomerInvoiceCreate) {
	if t.customer != "" {
		res, err := s.API.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{Number: gen.NewOptString(t.customer), Role: gen.NewOptString(arCustomerRole)})
		page, ok := res.(*gen.BusinessPartnerPage)
		switch {
		case ok && len(page.Items) > 0:
			body.CustomerID = page.Items[0].ID
		case ok:
			arFail(&t.errs, ui.FieldArInvoiceCustomerNumber, i18n.ArInvoiceCustomerUnknown)
		default:
			arFail(&t.errs, ui.FieldArInvoiceCustomerNumber, s.arLookupError(ctx, "listBusinessPartners", res, err))
		}
	}
	if t.reference != "" {
		res, err := s.API.ListCustomerInvoices(ctx, gen.ListCustomerInvoicesParams{LegalEntityID: gen.NewOptUUID(company),
			DocumentNumber: gen.NewOptString(t.reference), Kind: gen.NewOptString("invoice")})
		page, ok := res.(*gen.CustomerInvoicePage)
		switch {
		case ok && len(page.Items) > 0:
			body.ReferenceInvoiceID = gen.NewOptUUID(page.Items[0].ID)
		case ok:
			arFail(&t.errs, ui.FieldArInvoiceReferenceNumber, i18n.ArInvoiceReferenceUnknown)
		default:
			arFail(&t.errs, ui.FieldArInvoiceReferenceNumber, s.arLookupError(ctx, "listCustomerInvoices", res, err))
		}
	}
	var numbers []string
	for _, l := range t.lines {
		numbers = append(numbers, l.account)
	}
	ch := s.chartOf(ctx, m, company)
	lk := &lookups{left: maxCodeLookups}
	found := lk.lookUp(numbers, book{ids: ch.byNumber, more: ch.more}, i18n.EntryAccountUnknown, s.accountFinder(ctx, company))
	for i := range t.lines {
		l := &t.lines[i]
		if l.blank() || l.account == "" {
			continue
		}
		if f := found[l.account]; f.err != "" {
			arFail(&l.errs, ui.FieldLineAccount, f.err)
		} else {
			l.sent.AccountID = f.id
		}
	}
	for i := range t.lines {
		if !t.lines[i].blank() {
			body.Items = append(body.Items, t.lines[i].sent)
		}
	}
}

// arLookupError is what a lookup's answer that is no page says: refused
// (a permission the person lacks), else failed, logged without the
// answer.
func (s *Server) arLookupError(ctx context.Context, op string, res any, err error) i18n.Key {
	if prob, ok := problemOf(res); ok && prob.Status == http.StatusForbidden {
		return i18n.EntryLookupRefused
	}
	s.arUnanswered(ctx, op, res, err)
	return i18n.EntryLookupFailed
}
