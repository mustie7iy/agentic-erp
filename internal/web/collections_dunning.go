package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The dunning runs: their list with the start of a run, a run's page
// with a page of its notices, and its confirmation and cancellation. A
// run's page reads the run and a page of its notices: with
// getCurrentPrincipal three calls (ADR-0052 §10: six). The customers, the
// debit memos and the dispute cases are named by the API on the notices
// and the run.

// dunningStart is what the person sent in the new run's form, and what
// is wrong with it; the form is rendered again with it.
type dunningStart struct {
	company, keyDate    string
	fresh               bool // not sent yet: its key date is its company's today
	companyErr, dateErr i18n.Key
	refusal             *ui.Refusal
}

// dunningRunPath is a run's page.
func dunningRunPath(id uuid.UUID) string { return ui.DunningRunPath(id.String()) }

// dunningRuns is the dunning runs' list.
func (s *Server) dunningRuns(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showDunningRuns(w, r, p, m, http.StatusOK, dunningStart{fresh: true})
}

// showDunningRuns renders the list as the query asks, with the new run's
// form holding what was sent, and its refusal.
func (s *Server) showDunningRuns(w http.ResponseWriter, r *http.Request, p *person, m me, status int, st dunningStart) {
	q := r.URL.Query()
	companies := s.companies(r.Context(), m)
	l := ui.DunningList{Tabs: collectionTabs(q, dunningTabs, dunningStatuses, ui.DunningFor), Status: q.Get(ui.FieldStatus),
		Companies: companyOptions(companies, q.Get(ui.FieldCompany)), StartRefusal: st.refusal}
	if m.may(permRunDunning) && len(companies) > 0 {
		if st.fresh {
			st.company = chosenCompany(q.Get(ui.FieldCompany), companies)
			if st.company != "" {
				st.keyDate = s.today(r.Context(), m, st.company)
			}
		}
		l.Start = &ui.DunningStartForm{CSRF: p.CSRF, Key: uuid.NewString(), Companies: companyOptions(companies, st.company), KeyDate: st.keyDate,
			CompanyError: st.companyErr, KeyDateError: st.dateErr}
	}
	params := gen.ListDunningRunsParams{PageSize: gen.NewOptInt32(collectionPageSize)}
	var valid bool
	if params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany)); !valid {
		l.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.DunningRuns(s.page(i18n.CollectionDunningTitle, ui.DunningPath, p, m), l))
		return
	}
	setString(&params.Status, l.Status)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.ListDunningRuns(r.Context(), params)
	page, ok := res.(*gen.DunningRunPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listDunningRuns", res, err)
		if !show {
			return
		}
		l.Refusal = explainIn(i18n.CollectionProblems, i18n.CollectionDunningRefusedTitle, prob, m)
		if status == http.StatusOK {
			status = int(prob.Status)
		}
	} else {
		for _, run := range page.Items {
			l.Rows = append(l.Rows, ui.DunningRunRow{Path: dunningRunPath(run.ID), Company: run.CompanyCode, CompanyName: run.CompanyName,
				KeyDate: run.KeyDate, Status: labelOf(dunningStatuses, run.Status), Notices: run.NoticeCount, Overdue: moneyOf(run.OverdueAmount),
				Total: moneyOf(run.TotalAmount), Started: run.CreatedAt})
		}
		l.More = nextList(ui.DunningFor, q, page.NextPageToken)
	}
	s.render(w, r, status, ui.DunningRuns(s.page(i18n.CollectionDunningTitle, ui.DunningPath, p, m), l))
}

// check is what is wrong with the new run, checked before the API is
// called so it stays on the page, and the body to send.
func (st *dunningStart) check() gen.DunningRunCreate {
	var body gen.DunningRunCreate
	id, err := uuid.Parse(st.company)
	if err != nil {
		st.companyErr = i18n.CollectionCompanyNeeded
	}
	body.LegalEntityID = id
	body.KeyDate, st.dateErr = requiredDate(st.keyDate)
	return body
}

// startDunningRun starts a run (createDunningRun) and answers its
// proposal: done, the person goes to the run's page; refused, the list
// says why and keeps what was sent. A person who may not start runs is
// told so without a form, and nothing is read for them.
func (s *Server) startDunningRun(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.DunningPath, i18n.CollectionBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permRunDunning) {
		s.render(w, r, http.StatusForbidden, ui.Problem(s.chrome(r, i18n.CollectionStartTitle), i18n.CollectionStartTitle, i18n.CollectionStartBarred,
			ui.DunningPath, i18n.CollectionBack))
		return
	}
	st := dunningStart{company: r.PostForm.Get(ui.FieldCompany), keyDate: strings.TrimSpace(r.PostForm.Get(ui.FieldKeyDate))}
	body := st.check()
	if st.companyErr != "" || st.dateErr != "" {
		s.showDunningRuns(w, r, p, m, http.StatusUnprocessableEntity, st)
		return
	}
	res, err := s.API.CreateDunningRun(r.Context(), &body, gen.CreateDunningRunParams{IdempotencyKey: key})
	if run, ok := res.(*gen.DunningRunHeaders); ok {
		http.Redirect(w, r, dunningRunPath(run.Response.ID)+"?done=started", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createDunningRun", res, err); show {
		st.refusal = explainIn(i18n.CollectionProblems, i18n.CollectionStartRefusedTitle, prob, m)
		st.refusal.ID = "start-refusal"
		s.showDunningRuns(w, r, p, m, int(prob.Status), st)
	}
}

// dunningRun is a run's own page.
func (s *Server) dunningRun(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showDunningRun(w, r, p, m, id, http.StatusOK, nil, nil, nil)
}

// showDunningRun reads the run and a page of its notices and renders its
// page with status: the decisions' forms fresh (the run's current ETag,
// new idempotency keys) unless one came back with what was typed, the
// API's refusal of what the person asked, and what sending it just queued
// (lane scrdun), with the ways to its e-mails and its company's
// addresses.
func (s *Server) showDunningRun(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal,
	typed *ui.DunningAction, sent *ui.DunningSent) {
	res, err := s.API.GetDunningRun(r.Context(), gen.GetDunningRunParams{ID: id})
	got, ok := res.(*gen.GetDunningRunOKHeaders)
	if !ok {
		s.noCollectionDocument(w, r, p, m, "getDunningRun", res, err, i18n.CollectionRunTitle, ui.DunningPath)
		return
	}
	run, tag := got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	q := r.URL.Query()
	rp := ui.DunningRunPage{Header: dunningHeader(run), Done: collectionDone[q.Get("done")], Refusal: refused, Sent: sent,
		Emails: ui.DunningEmailsPath(id.String()), Recipients: dunningRecipientsOf(run.LegalEntityID)}
	rp.Actions, rp.Why = dunningActions(run, m, p, tag, typed)
	for _, d := range run.DisputedItems {
		rp.DisputedItems = append(rp.DisputedItems, ui.DunningItemRow{Customer: d.CustomerNumber, Document: d.DocumentNumber, Reference: d.Reference.Or(""),
			Due: d.NetDueDate, DaysOverdue: d.DaysOverdue, Amount: moneyOf(d.Amount), Local: moneyOf(d.LocalAmount),
			Case: disputeIf(m, d.DisputeCaseID)})
	}
	params := gen.ListDunningNoticesParams{ID: id, PageSize: gen.NewOptInt32(collectionNoticesSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	nres, err := s.API.ListDunningNotices(r.Context(), params)
	page, ok := nres.(*gen.DunningNoticePage)
	if !ok {
		if rp.NoticesError, ok = s.inPlace(w, r, p, m, i18n.CollectionProblems, "listDunningNotices", nres, err, i18n.CollectionNoticesRefusedTitle,
			"notices-refusal"); !ok {
			return
		}
	} else {
		rp.Notices = dunningNotices(page.Items, m)
		rp.More = nextList(func(v url.Values) string { return dunningRunPath(id) + "?" + v.Encode() }, without(q, "done"), page.NextPageToken)
	}
	s.render(w, r, status, ui.DunningRun(s.page(i18n.CollectionRunTitle, ui.DunningPath, p, m), rp))
}

// noCollectionDocument answers for a run or a case the API did not give:
// not found, or its refusal on a page of its own.
func (s *Server) noCollectionDocument(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error, title i18n.Key,
	back string) {
	prob, show := s.refusal(w, r, p, op, res, err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(title, back, p, m), i18n.CollectionRefusedTitle, back, i18n.CollectionBack,
		*explainIn(i18n.CollectionProblems, i18n.CollectionRefusedTitle, prob, m)))
}

// dunningHeader is the run as its page's header shows it.
func dunningHeader(run gen.DunningRun) ui.DunningRunHeader {
	return ui.DunningRunHeader{ID: run.ID.String(), Company: run.CompanyCode, CompanyName: run.CompanyName, KeyDate: run.KeyDate,
		Status: labelOf(dunningStatuses, run.Status), Currency: run.Currency, Notices: run.NoticeCount, Items: run.ItemCount,
		Overdue: moneyOf(run.OverdueAmount), Charges: moneyOf(run.ChargeAmount), Interest: moneyOf(run.InterestAmount), Total: moneyOf(run.TotalAmount),
		GraceDays: run.GraceDays, Minimum: moneyOf(run.MinimumAmount), InterestRate: run.InterestRatePercent.Or(""),
		BelowMinimum: run.BelowMinimumNoticeCount, BelowAmount: moneyOf(run.BelowMinimumAmount), Disputed: run.DisputedItemCount,
		DisputedAmount: moneyOf(run.DisputedAmount), Blocked: run.BlockedItemCount, BlockedAmount: moneyOf(run.BlockedAmount),
		Promised: run.PromisedItemCount, PromisedAmount: moneyOf(run.PromisedAmount), ChargeDocuments: run.ChargeDocumentCount,
		Cancellation: run.CancellationReason.Or(""), Started: run.CreatedAt}
}

// dunningNotices are a page of notices with their items, each amount as
// the run computed it.
func dunningNotices(items []gen.DunningNotice, m me) []ui.DunningNoticeRow {
	out := make([]ui.DunningNoticeRow, 0, len(items))
	for _, n := range items {
		row := ui.DunningNoticeRow{Customer: n.CustomerNumber, CustomerName: n.CustomerName, Level: n.Level, Items: n.ItemCount,
			Overdue: moneyOf(n.OverdueAmount), Charge: moneyOf(n.ChargeAmount), Interest: moneyOf(n.InterestAmount), Total: moneyOf(n.TotalAmount),
			Letter: ui.DunningLetterPath(n.DunningRunID.String(), n.ID.String())}
		if doc, ok := n.ChargeDocument.Get(); ok {
			row.Memo = &ui.DunningMemo{Number: doc.CustomerInvoiceNumber, Status: labelOf(memoStatuses, doc.Status)}
			if m.may(permReadReceivables) {
				row.Memo.Path = ui.ArInvoicePath(doc.CustomerInvoiceID.String())
			}
		}
		for _, it := range n.Items {
			line := ui.DunningItemRow{Customer: n.CustomerNumber, Document: it.DocumentNumber, Reference: it.Reference.Or(""), Due: it.NetDueDate,
				DaysOverdue: it.DaysOverdue, Amount: moneyOf(it.Amount), Local: moneyOf(it.LocalAmount), Previous: it.PreviousLevel, Level: it.Level,
				Interest: new(moneyOf(it.InterestAmount))}
			row.Lines = append(row.Lines, line)
		}
		out = append(out, row)
	}
	return out
}

// dunningActions are the person's decisions on the run in its status
// (advisory, ADR-0052 §7: the API decides each call): a proposed run is
// confirmed, a confirmed one's notices e-mailed (lane scrdun) or the run
// cancelled; without the permission, why. A decision that came back
// refused keeps what was typed.
func dunningActions(run gen.DunningRun, m me, p *person, tag string, typed *ui.DunningAction) ([]ui.DunningAction, i18n.Key) {
	var verbs []string
	switch run.Status {
	case "proposed":
		verbs = []string{ui.DunningConfirm}
	case "confirmed":
		verbs = []string{ui.DunningSend, ui.DunningCancel}
	default:
		return nil, ""
	}
	if !m.may(permRunDunning) {
		return nil, i18n.CollectionRunNotYours
	}
	out := make([]ui.DunningAction, 0, len(verbs))
	for _, verb := range verbs {
		a := ui.DunningAction{Verb: verb, Action: dunningRunPath(run.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		if typed != nil && typed.Verb == verb {
			a.Text, a.TextError = typed.Text, typed.TextError
		}
		out = append(out, a)
	}
	return out, ""
}

// dunningRunDecision takes the decision verb on the run: its
// confirmation, or its cancellation with a reason, each with the run's
// ETag as If-Match and the form's idempotency key. Done, the run's page
// says so; refused, it is rendered again, fresh from the API, with the
// refusal and the reason typed.
func (s *Server) dunningRunDecision(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, dunningRunPath(id), i18n.CollectionBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		typed := &ui.DunningAction{Verb: verb, Text: r.PostForm.Get(ui.FieldComment)}
		var res any
		done, op := "confirmed", "confirmDunningRun"
		if verb == ui.DunningConfirm {
			res, err = s.API.ConfirmDunningRun(r.Context(), gen.ConfirmDunningRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		} else { // ui.DunningCancel: the routes are these two verbs
			done, op = "cancelled", "cancelDunningRun"
			if typed.TextError = collectionReason(typed.Text, maxCancelReason); typed.TextError != "" {
				s.showDunningRun(w, r, p, m, id, http.StatusUnprocessableEntity, nil, typed, nil)
				return
			}
			res, err = s.API.CancelDunningRun(r.Context(), &gen.DunningRunCancel{Reason: typed.Text},
				gen.CancelDunningRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if _, ok := res.(*gen.CancelDunningRunOKHeaders); ok {
			http.Redirect(w, r, dunningRunPath(id)+"?done="+done, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, op, res, err); show {
			s.showDunningRun(w, r, p, m, id, int(prob.Status), explainIn(i18n.CollectionProblems, i18n.CollectionRunRefusedTitle, prob, m), typed, nil)
		}
	}
}

// disputeIf is a dispute case's page for a person who may read cases, ""
// for another.
func disputeIf(m me, id uuid.UUID) string {
	if !m.may(permReadDisputes) {
		return ""
	}
	return disputePath(id)
}
