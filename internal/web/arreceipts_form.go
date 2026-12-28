package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The forms that apply incoming payments (ADR-0063 §6, T75c, T75g): a
// receipt waiting on a house bank's incoming payments clearing account
// applied to a customer's open items (createIncomingPayment), and what a
// payment left on the customer's account applied later
// (applyIncomingPaymentOnAccount). The person names the customer by
// number, ticks the items paid on a page of its open items (listOpenItems,
// a page at a time, ADR-0052 §8) and, if wanted, the posting date and
// whether the rest stays on account. Every rule is the API's: that the
// items and the receipt agree within the company's tolerance, that the
// date is not before an item's. The forms add and compare no amounts;
// refused, they say why by the problem's code and keep the choice.

// arReceiptSent is what a form's address or the form sent: the company,
// the receipt and its day, the customer's number, the page of its items,
// the posting date, the items chosen, whether the rest stays on account,
// and what is wrong with it.
type arReceiptSent struct {
	company, receipt, day, customer, page, date string
	chosen                                      []string
	onAccount                                   bool
	dateErr, chooseErr                          i18n.Key
}

// arReceiptSentFrom is what the values name.
func arReceiptSentFrom(v url.Values) arReceiptSent {
	return arReceiptSent{company: v.Get(ui.FieldCompany), receipt: v.Get(ui.FieldArReceipt), day: v.Get(ui.FieldArReceiptDay),
		customer: strings.TrimSpace(v.Get(ui.FieldArReceiptCustomer)), page: v.Get(ui.FieldPage), date: strings.TrimSpace(v.Get(ui.FieldDate)),
		chosen: v[ui.FieldClearingItem], onAccount: v.Get(ui.FieldArReceiptOnAccount) != ""}
}

// source is the receipt the form applies: its company, its entry and its
// day; valid is false when one is not what the receipts' list links.
func (t arReceiptSent) source() (company, receipt uuid.UUID, day gen.OptDate, valid bool) {
	company, cerr := uuid.Parse(t.company)
	receipt, rerr := uuid.Parse(t.receipt)
	day, derr := dateParam(t.day)
	return company, receipt, day, cerr == nil && rerr == nil && derr == "" && day.Set
}

// refs are the items chosen as the API's references and the posting date
// (unset: the company's today), checked before the API is called so they
// stay on the form: a date is year-month-day, and at least one item is
// chosen unless the receipt is left on account. ok is false, with
// neither error set, when an item is not one the form offers.
func (t *arReceiptSent) refs() (items []gen.IncomingPaymentItemRef, date gen.OptDate, ok bool) {
	for _, c := range t.chosen {
		ref, valid := downPaymentRef(c)
		if !valid {
			return nil, date, false
		}
		items = append(items, gen.IncomingPaymentItemRef{FiscalYear: ref.FiscalYear, JournalEntryID: ref.JournalEntryID, LineNo: ref.LineNo})
	}
	if len(items) == 0 && !t.onAccount {
		t.chooseErr = i18n.ArReceiptChooseNeeded
	}
	if date, t.dateErr = dateParam(t.date); t.dateErr != "" {
		t.dateErr = i18n.ArReceiptDateInvalid
	}
	return items, date, t.dateErr == "" && t.chooseErr == ""
}

// newArReceipt is the form applying the receipt its address names, the
// open items of the customer it names listed.
func (s *Server) newArReceipt(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showArReceiptForm(w, r, p, m, http.StatusOK, arReceiptSentFrom(r.URL.Query()), nil)
}

// showArReceiptForm renders the form with status: the receipt as the
// company's unapplied receipts list it, the customer's open items with
// those chosen ticked, a fresh idempotency key, and the API's refusal of
// what was sent. A person who may not apply receipts gets no form and
// nothing read, and the page says so.
func (s *Server) showArReceiptForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t arReceiptSent, refused *ui.Refusal) {
	shell := s.page(i18n.ArReceiptNewTitle, ui.ArReceiptsPath, p, m)
	if !m.may(permApplyArReceipts) {
		s.render(w, r, http.StatusForbidden, ui.NewArReceipt(shell, ui.ArReceiptForm{Barred: true}))
		return
	}
	f := ui.ArReceiptForm{Action: ui.NewArReceiptPath, Company: t.company, ReceiptID: t.receipt, ReceiptDay: t.day, Customer: t.customer, CSRF: p.CSRF,
		Customers: s.lookupOf(m, ui.LookupCustomer), Key: uuid.NewString(), Page: t.page, Date: t.date, DateError: t.dateErr, ChooseError: t.chooseErr, OnAccount: t.onAccount, Refusal: refused}
	listed, ok := s.arReceiptFormBody(w, r, p, m, t, &f)
	if !ok {
		return
	}
	s.linkOpenProposal(r.Context(), m, t, f.Receipt)
	s.render(w, r, max(status, listed), ui.NewArReceipt(shell, f))
}

// arReceiptFormBody reads what the form shows into it: the receipt, the
// customer and its open items; the status is what was not found or not
// valid, 0 when all is. ok is false when the answer is already written.
func (s *Server) arReceiptFormBody(w http.ResponseWriter, r *http.Request, p *person, m me, t arReceiptSent, f *ui.ArReceiptForm) (int, bool) {
	company, receipt, day, valid := t.source()
	if !valid {
		f.Invalid = true
		return http.StatusBadRequest, true
	}
	status, ok := s.waitingReceipt(w, r, p, m, company, receipt, day, f)
	if !ok || f.Receipt == nil || t.customer == "" {
		return status, ok
	}
	var customer uuid.UUID
	customer, f.CustomerName, f.CustomerError = s.arReceiptCustomer(r.Context(), m, t.customer)
	if f.CustomerError != "" {
		return http.StatusUnprocessableEntity, true
	}
	more := func(next string) string {
		return ui.NewArReceiptFor(url.Values{ui.FieldCompany: {t.company}, ui.FieldArReceipt: {t.receipt}, ui.FieldArReceiptDay: {t.day},
			ui.FieldArReceiptCustomer: {t.customer}, ui.FieldPage: {next}})
	}
	return s.arReceiptChoices(w, r, p, m, itemQuery{company: company, supplier: customer}, f.CustomerName, t, f, more)
}

// arReceiptsPerDay is how many of a company's unapplied receipts of one
// day the form reads to find its own: the API's largest page.
const arReceiptsPerDay = 500

// waitingReceipt finds the receipt among the company's receipts of its
// day not yet applied (listUnappliedReceipts has no read of one receipt):
// found, it is the form's; not found, it was applied or reversed since,
// and the form says so (404); refused, the refusal is the page's.
func (s *Server) waitingReceipt(w http.ResponseWriter, r *http.Request, p *person, m me, company, receipt uuid.UUID, day gen.OptDate,
	f *ui.ArReceiptForm) (int, bool) {
	res, err := s.API.ListUnappliedReceipts(r.Context(), gen.ListUnappliedReceiptsParams{LegalEntityID: company, PostingDateFrom: day,
		PostingDateTo: day, PageSize: gen.NewOptInt32(arReceiptsPerDay)})
	page, ok := res.(*gen.UnappliedReceiptPage)
	if !ok {
		refused, shown := s.inPlace(w, r, p, m, arReceiptProblems, "listUnappliedReceipts", res, err, i18n.ArReceiptUnappliedRefused, "arreceipt-receipt-refusal")
		f.Refusal = refused
		return refusalStatus(res), shown
	}
	for _, u := range page.Items {
		if u.JournalEntryID == receipt {
			row := unappliedRow(u, m, false)
			f.Receipt = &row
			return 0, true
		}
	}
	f.Gone = true
	return http.StatusNotFound, true
}

// arReceiptChoices reads the page of the customer's open items into the
// form, those chosen ticked, the next page's path in More (more); a
// refusal is shown in their place, its status returned. ok is false when
// the answer is already written.
func (s *Server) arReceiptChoices(w http.ResponseWriter, r *http.Request, p *person, m me, iq itemQuery, customer string, t arReceiptSent,
	f *ui.ArReceiptForm, more func(string) string) (int, bool) {
	res, err := s.API.ListOpenItems(r.Context(), iq.params(maxClearingItems, t.page, false))
	page, ok := res.(*gen.OpenItemPage)
	if !ok {
		refused, shown := s.inPlace(w, r, p, m, arReceiptProblems, "listOpenItems", res, err, i18n.ArReceiptItemsRefused, "arreceipt-items-refusal")
		f.ItemsRefusal = refused
		return refusalStatus(res), shown
	}
	rows := itemRows(page.Items, iq, customer, nil)
	for i, it := range page.Items {
		value := downPaymentValue(it)
		f.Items = append(f.Items, ui.ClearingChoice{Value: value, Item: rows[i], Chosen: slices.Contains(t.chosen, value)})
	}
	if next, ok := page.NextPageToken.Get(); ok {
		f.More = more(next)
	}
	return 0, true
}

// barredForm answers a form's write for a person who may not apply
// receipts: no call, and the page says so; ok is false when it did.
func (s *Server) barredForm(w http.ResponseWriter, r *http.Request, p *person, m me, title i18n.Key) bool {
	if m.may(permApplyArReceipts) {
		return true
	}
	s.render(w, r, http.StatusForbidden, ui.NewArReceipt(s.page(title, ui.ArReceiptsPath, p, m), ui.ArReceiptForm{Barred: true}))
	return false
}

// createArReceipt applies the receipt to the items the person chose
// (createIncomingPayment): done, the person goes to the payment's page,
// which says so; refused (items and receipt that do not agree, a date
// before an item's, a receipt applied meanwhile), the form says why with
// the choice and the date kept.
func (s *Server) createArReceipt(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.UnappliedArReceiptsPath, i18n.ArReceiptBack)
	if !ok {
		return
	}
	t := arReceiptSentFrom(r.PostForm)
	company, receipt, _, valid := t.source()
	items, date, checked := t.refs()
	if !valid || t.customer == "" || (!checked && t.dateErr == "" && t.chooseErr == "") {
		// A receipt, a customer or an item the form does not offer: not the page's form.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody,
			ui.UnappliedArReceiptsPath, i18n.ArReceiptBack))
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || !s.barredForm(w, r, p, m, i18n.ArReceiptNewTitle) {
		return
	}
	customer := uuid.Nil
	if checked && m.may(permReadSuppliers) {
		customer, _, _ = s.supplierOf(r.Context(), t.customer) // a customer not found is the form's to say, read again below
	}
	if customer == uuid.Nil {
		s.showArReceiptForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	body := &gen.IncomingPaymentCreate{LegalEntityID: company, CustomerID: customer, ReceiptJournalEntryID: receipt, PostingDate: date, Items: items}
	if t.onAccount {
		body.OnAccount = gen.NewOptBool(true)
	}
	res, err := s.API.CreateIncomingPayment(r.Context(), body, gen.CreateIncomingPaymentParams{IdempotencyKey: key})
	if got, ok := res.(*gen.IncomingPaymentHeaders); ok {
		http.Redirect(w, r, arReceiptPath(got.Response.ID)+"?done=applied", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createIncomingPayment", res, err); show {
		s.showArReceiptForm(w, r, p, m, int(prob.Status), t, explainIn(arReceiptProblems, i18n.ArReceiptCreateRefused, prob, m))
	}
}

// arReceiptApplyForm is the form applying what the payment left on
// account to the customer's open items.
func (s *Server) arReceiptApplyForm(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || !s.barredForm(w, r, p, m, i18n.ArReceiptApplyTitle) {
		return
	}
	s.showArReceiptApply(w, r, p, m, id, http.StatusOK, arReceiptSent{page: r.URL.Query().Get(ui.FieldPage)}, nil)
}

// showArReceiptApply reads the payment and renders the form with status:
// its credit on account, the customer's open items with those chosen
// ticked, a fresh idempotency key and the API's refusal of what was
// sent. A payment that left nothing on account has no such form.
func (s *Server) showArReceiptApply(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t arReceiptSent,
	refused *ui.Refusal) {
	res, err := s.API.GetIncomingPayment(r.Context(), gen.GetIncomingPaymentParams{ID: id})
	got, ok := res.(*gen.GetIncomingPaymentOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getIncomingPayment", res, err, ui.ArReceiptsPath, i18n.ArReceiptApplyTitle, i18n.ArReceiptDocRefused, i18n.ArReceiptBack)
		return
	}
	ip := got.Response
	oa, has := ip.OnAccount.Get()
	if !has {
		s.notFound(w, r)
		return
	}
	path := arReceiptPath(id)
	f := ui.ArReceiptForm{Action: path + "/" + ui.ArReceiptApply, CSRF: p.CSRF, Key: uuid.NewString(), Page: t.page, Date: t.date, DateError: t.dateErr,
		ChooseError: t.chooseErr, Refusal: refused, Credit: &ui.ArReceiptCredit{Payment: ip.DocumentNumber, Path: path,
			Customer: ip.CustomerNumber + " " + ip.CustomerName, Amount: moneyOf(oa.Amount), Open: moneyOf(oa.OpenAmount)}}
	more := func(next string) string {
		return path + "/" + ui.ArReceiptApply + "?" + url.Values{ui.FieldPage: {next}}.Encode()
	}
	listed, ok := s.arReceiptChoices(w, r, p, m, itemQuery{company: ip.LegalEntityID, supplier: ip.CustomerID}, f.Credit.Customer, t, &f, more)
	if !ok {
		return
	}
	s.render(w, r, max(status, listed), ui.NewArReceipt(s.page(i18n.ArReceiptApplyTitle, ui.ArReceiptsPath, p, m), f))
}

// arReceiptApply applies the payment's credit on account to the items
// the person chose (applyIncomingPaymentOnAccount): done, the payment's
// page says so; refused (no credit left, items more than it within no
// tolerance, a date before an item's), the form says why with the choice
// and the date kept.
func (s *Server) arReceiptApply(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, arReceiptPath(id), i18n.ArReceiptBack)
	if !ok {
		return
	}
	t := arReceiptSentFrom(r.PostForm)
	t.onAccount = false // the credit is on account already: an item is required
	items, date, checked := t.refs()
	if !checked && t.dateErr == "" && t.chooseErr == "" {
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, arReceiptPath(id),
			i18n.ArReceiptBack))
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || !s.barredForm(w, r, p, m, i18n.ArReceiptApplyTitle) {
		return
	}
	if !checked {
		s.showArReceiptApply(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.ApplyIncomingPaymentOnAccount(r.Context(), &gen.IncomingPaymentApplicationCreate{PostingDate: date, Items: items},
		gen.ApplyIncomingPaymentOnAccountParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.IncomingPaymentHeaders); ok {
		http.Redirect(w, r, arReceiptPath(id)+"?done=applied", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "applyIncomingPaymentOnAccount", res, err); show {
		s.showArReceiptApply(w, r, p, m, id, int(prob.Status), t, explainIn(arReceiptProblems, i18n.ArReceiptApplyRefused, prob, m))
	}
}

// arReceiptCustomer is the customer the filter names, with its number
// and name, or why there is none: the one picked from the customers'
// list (pickedCustomerOf) by a person who reads it, else the partner
// with the number typed, by the partners' own read.
func (s *Server) arReceiptCustomer(ctx context.Context, m me, typed string) (uuid.UUID, string, i18n.Key) {
	if b, picks, why := s.pickedCustomerOf(ctx, m, typed, true); picks {
		return b.ID, strings.TrimSpace(b.Number + " " + b.Name), why
	}
	if !m.may(permReadSuppliers) {
		// A customer named by a person who may not look partners up: said,
		// rather than its items left unlisted without a word.
		return uuid.Nil, "", i18n.EntryLookupRefused
	}
	customer, name, failed := s.supplierOf(ctx, typed)
	if in, known := partnerErrors[failed]; known {
		failed = in
	}
	return customer, name, failed
}
