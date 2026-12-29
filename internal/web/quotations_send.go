package web

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// createQuotation sends the new quotation (createQuotation) with the
// form's idempotency key, or, asked for another line, draws the form
// again with it: made, the person goes to the quotation's page, which
// says so; wrong or refused, the form says why and keeps what was typed.
func (s *Server) createQuotation(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewQuotationPath, i18n.QuotationBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	f := r.PostForm
	t := quotationTyped{company: f.Get(ui.FieldCompany), customer: strings.TrimSpace(f.Get(ui.FieldQuotationCustomer)),
		currency: strings.ToUpper(strings.TrimSpace(f.Get(ui.FieldCurrency))), validUntil: strings.TrimSpace(f.Get(ui.FieldValidUntil)), lines: readLines(r)}
	if f.Get(ui.FieldOp) == ui.OpAdd || !m.may(permWriteQuotations) {
		if len(t.lines) < ui.MaxQuotationLines {
			t.lines = append(t.lines, quotationLine{})
		}
		s.showQuotationForm(w, r, p, m, http.StatusOK, t, false)
		return
	}
	body, ok := s.quotationBody(r.Context(), m, &t)
	if !ok {
		s.showQuotationForm(w, r, p, m, http.StatusUnprocessableEntity, t, false)
		return
	}
	res, err := s.API.CreateQuotation(r.Context(), body, gen.CreateQuotationParams{IdempotencyKey: key})
	if got, ok := res.(*gen.QuotationHeaders); ok {
		http.Redirect(w, r, quotationPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createQuotation", res, err); show {
		t.refusal = explainIn(i18n.QuotationProblems, i18n.QuotationCreateRefusedTitle, prob, m)
		markItems(prob, "items", t.lines)
		s.showQuotationForm(w, r, p, m, int(prob.Status), t, false)
	}
}

// quotationBody checks the header and the lines, holds what was chosen
// to its pick lists (ADR-0087) and looks the customer and the accounts
// up: the quotation to create, or ok false with what is
// wrong on the form. The lines left are those that hold something.
func (s *Server) quotationBody(ctx context.Context, m me, t *quotationTyped) (*gen.QuotationCreate, bool) {
	t.lines = filled(t.lines)
	company, err := uuid.Parse(t.company)
	if err != nil {
		t.fail(ui.FieldCompany, i18n.QuotationCompanyNeeded)
	}
	if t.customer == "" {
		t.fail(ui.FieldQuotationCustomer, i18n.QuotationCustomerNeeded)
	}
	if !currencyCode.MatchString(t.currency) {
		t.fail(ui.FieldCurrency, i18n.ProposeCurrencyInvalid)
	}
	until, err := time.Parse(time.DateOnly, t.validUntil)
	if err != nil {
		t.fail(ui.FieldValidUntil, i18n.QuotationValidUntilNeeded)
	}
	if len(t.lines) == 0 {
		t.linesErr = i18n.QuotationItemsNeeded
		t.lines = []quotationLine{{}}
	}
	if len(t.errs) > 0 || t.linesErr != "" {
		for i := range t.lines {
			t.lines[i].check(localeOf(ctx), t.currency)
		}
		return nil, false
	}
	customer, why := s.salesCustomer(ctx, m, company, t.customer, false)
	if why != "" {
		t.fail(ui.FieldQuotationCustomer, why)
	}
	if listed := s.pickedCode(ctx, m, ui.LookupCurrency, uuid.Nil, t.currency, false); listed != "" {
		t.fail(ui.FieldCurrency, listed)
	}
	lk := &lookups{left: maxCodeLookups}
	if !s.checkLines(ctx, m, company, t.currency, lk, t.lines) || len(t.errs) > 0 {
		return nil, false
	}
	return &gen.QuotationCreate{LegalEntityID: company, CustomerID: customer, ValidUntil: until, Currency: t.currency, Items: sentItems(t.lines)}, true
}

// localeOf is the request's locale: every request has one (localized).
func localeOf(ctx context.Context) i18n.Locale {
	loc, _ := i18n.From(ctx) // set by localized for every request
	return loc
}

// revisionTyped is what a revision's form sent: the reason, the validity,
// each item's quantity by its number and the items removed, the new
// items, what is wrong with them and the API's refusal, and the version
// it was opened at.
type revisionTyped struct {
	reason, validUntil, etag string
	quantities               map[int32]string
	removed                  []string
	lines                    []quotationLine
	errs                     map[string]i18n.Key
	itemErrs                 map[int32]i18n.Key
	refusal                  *ui.Refusal
}

// reviseQuotationForm is the form that revises a quotation, its items'
// quantities and validity as they stand.
func (s *Server) reviseQuotationForm(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || !s.mayWriteQuotations(w, r, p, m, i18n.QuotationReviseTitle) {
		return
	}
	q, tag, ok := s.readQuotation(w, r, p, m, id)
	if !ok {
		return
	}
	s.showRevision(w, r, p, m, q, http.StatusOK, revisionTyped{etag: tag, validUntil: q.ValidUntil.Format(time.DateOnly)})
}

// mayWriteQuotations reports whether the person may write quotations
// (revise, or record the customer's answer); else the page says so with
// 403 and nothing more is read.
func (s *Server) mayWriteQuotations(w http.ResponseWriter, r *http.Request, p *person, m me, title i18n.Key) bool {
	if m.may(permWriteQuotations) {
		return true
	}
	s.render(w, r, http.StatusForbidden, ui.QuotationFormPage(s.page(title, ui.QuotationsPath, p, m),
		ui.QuotationForm{Revise: true, Barred: true, Back: ui.QuotationsPath}))
	return false
}

// showRevision renders the revision's form with status, with a fresh
// idempotency key, the version it was opened at, what was typed and the
// API's refusal; a quotation no longer open has nothing to revise. A new
// item is a line the person adds (it opens with none: most revisions
// change quantities, and a quotation of 50 items with a line and the
// chart's accounts weighed over 80 KB), and the accounts are read and
// suggested only once there is one.
func (s *Server) showRevision(w http.ResponseWriter, r *http.Request, p *person, m me, q gen.Quotation, status int, t revisionTyped) {
	loc := localeOf(r.Context())
	back := quotationPath(q.ID)
	f := ui.QuotationForm{Revise: true, Action: ui.QuotationRevisePath(q.ID.String()), CSRF: p.CSRF, Key: uuid.NewString(), ETag: t.etag, Back: back,
		Number: q.DocumentNumber, Customer: codeName(q.CustomerNumber, q.CustomerName), Closed: q.Status != "open", ValidUntil: t.validUntil,
		Reason: t.reason, Errors: t.errs, Lines: linesView(t.lines), Refusal: t.refusal}
	if !f.Closed && len(t.lines) > 0 {
		f.Picks, f.Company = s.quotationPicks(r.Context(), m, q.LegalEntityID), q.LegalEntityID.String()
		if f.Picks.Accounts.Unread {
			f.Accounts = s.chartOf(r.Context(), m, q.LegalEntityID).options()
		}
	}
	for _, it := range q.Items {
		no := strconv.Itoa(int(it.ItemNo))
		qty, typed := t.quantities[it.ItemNo]
		if !typed {
			qty = loc.AmountInput(it.Quantity.Value)
		}
		f.Items = append(f.Items, ui.QuotationRevised{No: it.ItemNo, Description: it.Description, Unit: it.Quantity.Unit, Quantity: qty,
			Error: t.itemErrs[it.ItemNo], Removed: slices.Contains(t.removed, no)})
	}
	s.render(w, r, status, ui.QuotationFormPage(s.page(i18n.QuotationReviseTitle, ui.QuotationsPath, p, m), f))
}

// reviseQuotation sends the revision (changeQuotation) at the version the
// form was opened at, with its idempotency key, or, asked for another new
// item, draws the form again with it: revised, the person goes to the
// quotation's page, which says so; wrong or refused, the form says why,
// keeps what was typed and the version it was opened at, so a change
// made meanwhile is refused (412) rather than overwritten unseen.
func (s *Server) reviseQuotation(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.QuotationRevisePath(id.String()), i18n.QuotationBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || !s.mayWriteQuotations(w, r, p, m, i18n.QuotationReviseTitle) {
		return
	}
	q, _, ok := s.readQuotation(w, r, p, m, id)
	if !ok {
		return
	}
	f := r.PostForm
	t := revisionTyped{etag: ifMatch, reason: f.Get(ui.FieldComment), validUntil: strings.TrimSpace(f.Get(ui.FieldValidUntil)), removed: f[ui.FieldRevisedRemove],
		quantities: map[int32]string{}, lines: readLines(r)}
	for _, it := range q.Items {
		t.quantities[it.ItemNo] = f.Get(ui.FieldRevisedQuantity + strconv.Itoa(int(it.ItemNo)))
	}
	if f.Get(ui.FieldOp) == ui.OpAdd {
		if len(t.lines) < ui.MaxQuotationLines {
			t.lines = append(t.lines, quotationLine{})
		}
		s.showRevision(w, r, p, m, q, http.StatusOK, t)
		return
	}
	body, ok := s.revisionBody(r.Context(), m, q, &t)
	if !ok {
		s.showRevision(w, r, p, m, q, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.ChangeQuotation(r.Context(), body, gen.ChangeQuotationParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.AcceptQuotationOKHeaders); ok {
		http.Redirect(w, r, quotationPath(id)+"?done=revised", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "changeQuotation", res, err); show {
		t.refusal = explainIn(i18n.QuotationProblems, i18n.QuotationReviseRefusedTitle, prob, m)
		markItems(prob, "new_items", t.lines)
		s.showRevision(w, r, p, m, q, int(prob.Status), t)
	}
}

// revisionBody checks what the revision's form sent and looks the new
// items' accounts up: the change, or ok false with what is wrong on the
// form. It sends what differs from the quotation as it stands: the
// reason given, a validity changed, each item whose quantity was typed
// otherwise, the items removed and the new items that hold something.
func (s *Server) revisionBody(ctx context.Context, m me, q gen.Quotation, t *revisionTyped) (*gen.QuotationChangeRequest, bool) {
	loc := localeOf(ctx)
	body := &gen.QuotationChangeRequest{Reason: optional(strings.TrimSpace(t.reason))}
	t.errs, t.itemErrs = map[string]i18n.Key{}, map[int32]i18n.Key{}
	if utf8.RuneCountInString(t.reason) > maxRevisionReason {
		t.errs[ui.FieldComment] = i18n.QuotationReasonTooLong
	}
	switch until, err := time.Parse(time.DateOnly, t.validUntil); {
	case err != nil:
		t.errs[ui.FieldValidUntil] = i18n.QuotationValidUntilNeeded
	case !until.Equal(q.ValidUntil):
		body.ValidUntil = gen.NewOptDate(until)
	}
	for _, it := range q.Items {
		no := strconv.Itoa(int(it.ItemNo))
		value, ok := loc.Quantity(t.quantities[it.ItemNo])
		switch {
		case slices.Contains(t.removed, no):
			body.RemovedItems = append(body.RemovedItems, it.ItemNo)
		case !ok || strings.HasPrefix(value, "-"):
			t.itemErrs[it.ItemNo] = i18n.EntryQuantityInvalid
		case value != it.Quantity.Value:
			body.Items = append(body.Items, gen.QuotationItemChange{ItemNo: it.ItemNo, Quantity: gen.Quantity{Value: value, Unit: it.Quantity.Unit}})
		}
	}
	t.lines = filled(t.lines)
	lk := &lookups{left: maxCodeLookups}
	linesOK := s.checkLines(ctx, m, q.LegalEntityID, q.Currency, lk, t.lines)
	if len(t.errs) > 0 || len(t.itemErrs) > 0 || !linesOK {
		t.lines = append(t.lines, quotationLine{})
		return nil, false
	}
	if len(t.lines) > 0 {
		body.NewItems = sentItems(t.lines)
	}
	return body, true
}
