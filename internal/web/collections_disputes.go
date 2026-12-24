package web

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The dispute cases: their list, a case's page, and its resolution by
// credit memo or write-off or its closing without posting. A case's page
// reads the case alone (with getCurrentPrincipal two calls): the API
// names its company, customer, assignee and documents on it. A case is
// opened from a customer invoice, not here (createDisputeCase is the
// customer invoices' lane's to offer).

// The longest reasons the API takes: a run's cancellation's, and a case's
// resolution's or closing's.
const (
	maxCancelReason = 200
	maxCaseReason   = 500
)

// collectionReason is what is wrong with a reason the API requires, ""
// for nothing: empty, white space alone, or longer than it takes.
func collectionReason(text string, longest int) i18n.Key {
	if err := reasonError(text, true); err != "" {
		return err
	}
	if utf8.RuneCountInString(text) > longest {
		return i18n.CollectionReasonTooLong
	}
	return ""
}

// disputePath is a case's page.
func disputePath(id uuid.UUID) string { return ui.DisputePath(id.String()) }

// disputeCases is the dispute cases' list.
func (s *Server) disputeCases(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.DisputeList{Tabs: collectionTabs(q, disputeTabs, disputeStatuses, ui.DisputesFor), Status: q.Get(ui.FieldStatus),
		Companies: companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))}
	if m.may(permWriteDisputes) {
		l.New = ui.CollNewPath(ui.CollDisputes, url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})
	}
	title, status := i18n.CollectionDisputesTitle, http.StatusOK
	params := gen.ListDisputeCasesParams{PageSize: gen.NewOptInt32(collectionPageSize)}
	var valid bool
	if params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany)); !valid {
		l.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.Disputes(s.page(title, ui.DisputesPath, p, m), l))
		return
	}
	setString(&params.Status, l.Status)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.ListDisputeCases(r.Context(), params)
	page, ok := res.(*gen.DisputeCasePage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listDisputeCases", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.CollectionProblems, i18n.CollectionDisputesRefusedTitle, prob, m), int(prob.Status)
	} else {
		for _, c := range page.Items {
			l.Rows = append(l.Rows, ui.DisputeRow{Path: disputePath(c.ID), Customer: c.CustomerNumber, CustomerName: c.CustomerName,
				Document: c.DocumentNumber, Reference: c.Reference.Or(""), Disputed: moneyOf(c.DisputedAmount), Reason: c.Reason,
				Assignee: c.AssigneeName.Or(""), Status: labelOf(disputeStatuses, c.Status), Opened: c.CreatedAt})
		}
		l.More = nextList(ui.DisputesFor, q, page.NextPageToken)
	}
	s.render(w, r, status, ui.Disputes(s.page(title, ui.DisputesPath, p, m), l))
}

// disputeCase is a case's own page.
func (s *Server) disputeCase(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showDispute(w, r, p, m, id, http.StatusOK, nil, disputeTyped{})
}

// disputeTyped is what the person sent in one of the case's forms, and
// what is wrong with it: the form is drawn again with it.
type disputeTyped struct {
	resolve *ui.DisputeResolveForm
	close   *ui.DisputeCloseForm
	update  *ui.DisputeUpdateForm
}

// showDispute reads the case and renders its page with status: the
// decisions' forms fresh (the case's current ETag, new idempotency keys)
// unless one came back with what was typed, and the API's refusal.
func (s *Server) showDispute(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal,
	typed disputeTyped) {
	res, err := s.API.GetDisputeCase(r.Context(), gen.GetDisputeCaseParams{ID: id})
	got, ok := res.(*gen.GetDisputeCaseOKHeaders)
	if !ok {
		s.noCollectionDocument(w, r, p, m, "getDisputeCase", res, err, i18n.CollectionCaseTitle, ui.DisputesPath)
		return
	}
	c, tag := got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	done := r.URL.Query().Get("done")
	dp := ui.DisputePage{Case: disputeView(c, m), Done: cmp.Or(collectionDone[done], collDone[done]), Refusal: refused}
	if c.Status == "open" {
		dp.Resolve, dp.Close, dp.Why = disputeForms(c, m, p, tag, typed)
		dp.Update = s.disputeUpdateForm(r.Context(), c, m, p, tag, typed.update)
	}
	s.render(w, r, status, ui.Dispute(s.page(i18n.CollectionCaseTitle, ui.DisputesPath, p, m), dp))
}

// disputeView is the case as its page shows it: its customer and the
// credit memos its resolution posted linked to their pages for a person
// who may read them.
func disputeView(c gen.DisputeCase, m me) ui.DisputeCaseView {
	v := ui.DisputeCaseView{ID: c.ID.String(), Company: c.CompanyCode, CompanyName: c.CompanyName, Customer: c.CustomerNumber,
		CustomerName: c.CustomerName, Document: c.DocumentNumber, Reference: c.Reference.Or(""),
		Disputed: moneyOf(c.DisputedAmount), LocalDisputed: moneyOf(c.LocalDisputedAmount), Reason: c.Reason, Assignee: c.AssigneeName.Or(""),
		Note: c.Note.Or(""), Status: labelOf(disputeStatuses, c.Status), Opened: c.CreatedAt, CloseReason: c.CloseReason.Or(""),
		ClosedBy: c.ClosedByName.Or(""), ClosedAt: instantOf(c.ClosedAt), Accepted: optionalAmount(c.AcceptedAmount),
		LocalAccepted: optionalAmount(c.LocalAcceptedAmount), PostingDate: optionalDay(c.PostingDate), WriteOff: c.WriteOffJournalEntryNumber.Or("")}
	if res, ok := c.Resolution.Get(); ok {
		v.Resolution = labelOf(resolutions, res)
	}
	if m.may(permReadSuppliers) {
		v.CustomerPath = ui.CustomerPath(c.CustomerID.String())
	}
	if payment, ok := c.IncomingPaymentID.Get(); ok {
		v.Payment = c.IncomingPaymentNumber.Or("")
		if m.may(permReadReceivables) {
			v.PaymentPath = arReceiptPath(payment)
		}
	}
	for _, it := range c.Items {
		item := ui.DisputeItem{No: it.ItemNo, Document: it.DocumentNumber, Reference: it.Reference.Or(""), Disputed: moneyOf(it.DisputedAmount),
			LocalDisputed: moneyOf(it.LocalDisputedAmount), Accepted: optionalAmount(it.AcceptedAmount), MemoNumber: it.CreditMemoNumber.Or("")}
		if memo, ok := it.CreditMemoID.Get(); ok && m.may(permReadReceivables) {
			item.Memo = ui.ArInvoicePath(memo.String())
		}
		v.Items = append(v.Items, item)
	}
	return v
}

// disputeForms are the person's decisions on the open case (advisory,
// ADR-0052 §7: the API decides each call), each by its own permission,
// fresh or holding what was typed; without either, why.
func disputeForms(c gen.DisputeCase, m me, p *person, tag string, typed disputeTyped) (*ui.DisputeResolveForm, *ui.DisputeCloseForm, i18n.Key) {
	var resolve *ui.DisputeResolveForm
	var closing *ui.DisputeCloseForm
	if m.may(permResolveDisputes) {
		resolve = &ui.DisputeResolveForm{}
		if typed.resolve != nil {
			resolve = typed.resolve
		}
		resolve.Action, resolve.CSRF, resolve.ETag, resolve.Key = disputePath(c.ID)+"/"+ui.DisputeResolve, p.CSRF, tag, uuid.NewString()
		resolve.Currency, resolve.Items = c.DisputedAmount.Currency, acceptedItems(c, resolve.Items)
	}
	if m.may(permWriteDisputes) {
		closing = &ui.DisputeCloseForm{}
		if typed.close != nil {
			closing = typed.close
		}
		closing.Action, closing.CSRF, closing.ETag, closing.Key = disputePath(c.ID)+"/"+ui.DisputeClose, p.CSRF, tag, uuid.NewString()
	}
	if resolve == nil && closing == nil {
		return nil, nil, i18n.CollectionCaseNotYours
	}
	return resolve, closing, ""
}

// acceptedItems are the resolution's amount fields, one per item of the
// case in the case's currency, holding what was typed of each.
func acceptedItems(c gen.DisputeCase, typed []ui.DisputeAccepted) []ui.DisputeAccepted {
	out := make([]ui.DisputeAccepted, 0, len(c.Items))
	for _, it := range c.Items {
		a := ui.DisputeAccepted{No: it.ItemNo, Document: it.DocumentNumber, Currency: it.DisputedAmount.Currency}
		if i := slices.IndexFunc(typed, func(t ui.DisputeAccepted) bool { return t.No == it.ItemNo }); i >= 0 {
			a.Value, a.Error = typed[i].Value, typed[i].Error
		}
		out = append(out, a)
	}
	return out
}

// readResolution is the resolution as typed and the body to send: the
// items whose accepted amount was typed, none accepting every item in
// full. ok is false when something typed is wrong, said beside it.
func readResolution(r *http.Request) (*ui.DisputeResolveForm, gen.DisputeCaseResolve, bool) {
	f := r.PostForm
	t := &ui.DisputeResolveForm{Resolution: f.Get(ui.FieldResolution), Reason: f.Get(ui.FieldComment), PostingDate: strings.TrimSpace(f.Get(ui.FieldPostingDate))}
	body := gen.DisputeCaseResolve{Resolution: t.Resolution, Reason: t.Reason}
	if _, known := resolutions[t.Resolution]; !known {
		t.ResolutionError = i18n.CollectionResolutionNeeded
	}
	t.ReasonError = collectionReason(t.Reason, maxCaseReason)
	body.PostingDate, t.DateError = dateParam(t.PostingDate)
	ok := t.ResolutionError == "" && t.ReasonError == "" && t.DateError == ""
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	currency := f.Get(ui.FieldCurrency)
	for name := range f {
		n, err := strconv.ParseInt(strings.TrimPrefix(name, ui.FieldAccepted), 10, 32)
		value := strings.TrimSpace(f.Get(name))
		if !strings.HasPrefix(name, ui.FieldAccepted) || err != nil || value == "" {
			continue
		}
		item := ui.DisputeAccepted{No: int32(n), Value: value}
		amount, valid := loc.Amount(value)
		if !valid {
			item.Error, ok = i18n.CollectionAmountInvalid, false
		}
		t.Items = append(t.Items, item)
		body.Items = append(body.Items, gen.DisputeCaseItemAccepted{ItemNo: item.No, AcceptedAmount: gen.Money{Amount: amount, Currency: currency}})
	}
	slices.SortFunc(body.Items, func(a, b gen.DisputeCaseItemAccepted) int { return int(a.ItemNo - b.ItemNo) })
	return t, body, ok
}

// resolveDispute resolves the case (resolveDisputeCase) by credit memo or
// write-off at the case's version: done, its page says so; refused, it is
// rendered again with the refusal and what was typed.
func (s *Server) resolveDispute(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, disputePath(id), i18n.CollectionBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	typed, body, valid := readResolution(r)
	if !valid {
		s.showDispute(w, r, p, m, id, http.StatusUnprocessableEntity, nil, disputeTyped{resolve: typed})
		return
	}
	res, err := s.API.ResolveDisputeCase(r.Context(), &body, gen.ResolveDisputeCaseParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateDisputeCaseOKHeaders); ok {
		http.Redirect(w, r, disputePath(id)+"?done=resolved", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "resolveDisputeCase", res, err); show {
		s.showDispute(w, r, p, m, id, int(prob.Status), explainIn(i18n.CollectionProblems, i18n.CollectionCaseRefusedTitle, prob, m),
			disputeTyped{resolve: typed})
	}
}

// closeDispute closes the case (closeDisputeCase) as accepted or rejected
// with a reason, posting nothing: done, its page says so; refused, it is
// rendered again with the refusal and what was typed.
func (s *Server) closeDispute(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, disputePath(id), i18n.CollectionBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	typed := &ui.DisputeCloseForm{Outcome: r.PostForm.Get(ui.FieldOutcome), Reason: r.PostForm.Get(ui.FieldComment)}
	if typed.Outcome != "accepted" && typed.Outcome != "rejected" {
		typed.OutcomeError = i18n.CollectionOutcomeNeeded
	}
	typed.ReasonError = collectionReason(typed.Reason, maxCaseReason)
	if typed.OutcomeError != "" || typed.ReasonError != "" {
		s.showDispute(w, r, p, m, id, http.StatusUnprocessableEntity, nil, disputeTyped{close: typed})
		return
	}
	res, err := s.API.CloseDisputeCase(r.Context(), &gen.DisputeCaseClose{Outcome: typed.Outcome, Reason: typed.Reason},
		gen.CloseDisputeCaseParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateDisputeCaseOKHeaders); ok {
		http.Redirect(w, r, disputePath(id)+"?done=closed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "closeDisputeCase", res, err); show {
		s.showDispute(w, r, p, m, id, int(prob.Status), explainIn(i18n.CollectionProblems, i18n.CollectionCaseRefusedTitle, prob, m),
			disputeTyped{close: typed})
	}
}
