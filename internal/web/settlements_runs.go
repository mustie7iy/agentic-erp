package web

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The settlement runs (ADR-0064 As built, settlement run, T60l, T60n):
// their list, a run's page with what became of each order, and the
// run's reversal. A run and its reversal are long-running operations
// whose resource is the run; the run's own statuses say all a controller
// waits for, so while either is queued or running its page asks for the
// run's status again (part=status, htmx every two seconds): an answer
// while it still runs is 204, which htmx leaves in place and a screen
// reader does not read out again; once both have ended, the browser
// loads the page again (HX-Redirect), which shows what the run left.
// Without script the page has a link to itself. The Operation is not
// read (no platform.operation.read, one read less a poll).

// settleRunErrors are the problems that fail a run or its reversal in the
// person's words. They are not the API's answers to a call, so they are
// no problem map of the catalog: a code they do not name is shown by the
// API's own detail.
var settleRunErrors = map[string]i18n.Key{"controlling.settlement_run_cancelled": i18n.SettleRunErrorCancelled,
	"controlling.settlement_run_reversal_cancelled": i18n.SettleRunErrorReversalCancelled, "identity.principal_blocked": i18n.SettleRunErrorBlocked,
	"controlling.settlement_run_company": i18n.SettleRunErrorCompany, "platform.internal": i18n.SettleRunErrorInternal}

// settleRunStatusTabs are the list's statuses, each keeping the company
// and starting at its first page.
func settleRunStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(settleRunTabs))
	for _, st := range settleRunTabs {
		k := settleRunStatuses[st]
		if st == "" {
			k = i18n.SettleRunsAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.SettlementRunsFor(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// settleRunList is the settlement runs' list: every run of the companies
// the person may act in, or a company's, the latest first, by status.
func (s *Server) settleRunList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.SettleRunList{Tabs: settleRunStatusTabs(q), Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	if m.may(permSettlePost) {
		l.New = ui.NewSettlementRunFor(url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})
	}
	params := gen.ListInternalOrderSettlementRunsParams{PageSize: gen.NewOptInt32(settlePageSize), OrderBy: gen.NewOptString("created_at desc")}
	setString(&params.Status, l.Status)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status, valid := http.StatusOK, false
	if params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany)); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListInternalOrderSettlementRuns(ctx, params)
		page, isPage := res.(*gen.InternalOrderSettlementRunPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listInternalOrderSettlementRuns", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.SettleProblems, i18n.SettleRunsRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows = s.settleRunRows(ctx, p, page.Items)
			l.More = nextList(ui.SettlementRunsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.SettleRuns(s.page(i18n.SettleNav, ui.SettlementRunsPath, p, m), l))
}

// settleRunRows are runs in a list, each with who started it by name.
func (s *Server) settleRunRows(ctx context.Context, p *person, items []gen.InternalOrderSettlementRun) []ui.SettleRunRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.CreatedBy)
	}
	names := s.names(ctx, p, ids)
	out := make([]ui.SettleRunRow, 0, len(items))
	for _, it := range items {
		row := ui.SettleRunRow{Path: ui.SettlementRunPath(it.ID.String()), Company: it.CompanyCode, Year: it.FiscalYear, Period: it.FiscalPeriod,
			Status: labelOf(settleRunStatuses, it.Status), Settled: optionalInt32(it.OrdersSettled), Refused: optionalInt32(it.OrdersRefused),
			Amount: settleAmount(it.AmountSettled), Started: it.CreatedAt, By: names[it.CreatedBy]}
		if rv, ok := it.Reversal.Get(); ok {
			row.Reversal = settleReversalLabel(rv)
		}
		out = append(out, row)
	}
	return out
}

// settleAmount is an amount the API may leave out, as a page shows it.
func settleAmount(a gen.OptMoney) *ui.Money {
	v, ok := a.Get()
	if !ok {
		return nil
	}
	m := moneyOf(v)
	return &m
}

// settleReversalLabel is a run's reversal in a word: its outcome once it
// has one, its status until then.
func settleReversalLabel(rv gen.InternalOrderSettlementRunReversal) ui.Label {
	if o, ok := rv.Outcome.Get(); ok {
		return labelOf(settleReversalOutcomes, o)
	}
	return labelOf(settleRunStatuses, rv.Status)
}

// settleRunning reports whether a run's or a reversal's status is one it
// has still to leave.
func settleRunning(status string) bool { return status == "queued" || status == "running" }

// settleRunRead reads a run with its ETag; ok is false when the answer
// was written instead (not found, the API's refusal or failure).
func (s *Server) settleRunRead(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.InternalOrderSettlementRun, string, bool) {
	res, err := s.API.GetInternalOrderSettlementRun(r.Context(), gen.GetInternalOrderSettlementRunParams{ID: id})
	if got, ok := res.(*gen.InternalOrderSettlementRunHeaders); ok {
		return got.Response, got.ETag.Or(""), true
	}
	s.settleReadRefused(w, r, p, m, "getInternalOrderSettlementRun", res, err, settleBack{i18n.SettleRunTitle, i18n.SettleRunRefusedTitle,
		ui.SettlementRunsPath, i18n.SettleNav})
	return gen.InternalOrderSettlementRun{}, "", false
}

// settleRunDoc is a settlement run's page; asked for its status alone by
// the waiting page, the answer htmx takes.
func (s *Server) settleRunDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	w.Header().Add("Vary", "HX-Request")
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	run, tag, ok := s.settleRunRead(w, r, p, m, id)
	if !ok {
		return
	}
	d := settleRunOf(run)
	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get(ui.SettlePart) == ui.SettlePartStatus {
		s.settlePollAnswer(w, r, d)
		return
	}
	d.Done = settleDone[r.URL.Query().Get("done")]
	s.showSettleRun(w, r, p, m, run, tag, http.StatusOK, d)
}

// settlePollAnswer answers the waiting page's ask for the run's status:
// 204 while it or its reversal still runs, so nothing is put in place or
// read out again; once both have ended, its page is loaded again.
func (s *Server) settlePollAnswer(w http.ResponseWriter, r *http.Request, d ui.SettleRunDoc) {
	if d.Waiting {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("HX-Redirect", ui.SettlementRunPath(d.ID))
	s.render(w, r, http.StatusOK, ui.SettleRunStatus(d))
}

// settleRunOf is the run as its page shows it, before its orders and
// names are read: its counts and amount once started, the problem that
// failed it in the person's words, its reversal, and whether either still
// runs.
func settleRunOf(run gen.InternalOrderSettlementRun) ui.SettleRunDoc {
	d := ui.SettleRunDoc{ID: run.ID.String(), Company: run.CompanyCode, Year: run.FiscalYear, Period: run.FiscalPeriod, Posted: run.PostingDate,
		Started: run.CreatedAt, Status: labelOf(settleRunStatuses, run.Status), Named: int32(len(run.InternalOrderIds)),
		Selected: optionalInt32(run.OrdersSelected), Settled: optionalInt32(run.OrdersSettled), Nothing: optionalInt32(run.OrdersNothingToSettle),
		Refused: optionalInt32(run.OrdersRefused), Pending: optionalInt32(run.OrdersPending), Amount: settleAmount(run.AmountSettled),
		Waiting: settleRunning(run.Status)}
	if e, ok := run.Error.Get(); ok {
		d.Error = settleRunError("settle-run-error", i18n.SettleRunErrorTitle, e)
	}
	if rv, ok := run.Reversal.Get(); ok {
		d.Reversal = &ui.SettleRunReversal{Status: labelOf(settleRunStatuses, rv.Status), Outcome: labelOf(settleReversalOutcomes, rv.Outcome.Or("")),
			Requested: rv.RequestedAt, ToReverse: rv.OrdersToReverse, Reversed: rv.OrdersReversed, Refused: rv.OrdersRefused, Pending: rv.OrdersPending,
			Amount: moneyOf(rv.AmountReversed)}
		if e, ok := rv.Error.Get(); ok {
			d.Reversal.Error = settleRunError("settle-reversal-error", i18n.SettleReversalErrorTitle, e)
		}
		d.Waiting = d.Waiting || settleRunning(rv.Status)
	}
	return d
}

// settleRunError is the problem that failed a run or its reversal, as a
// notice with its own id.
func settleRunError(id string, title i18n.Key, e gen.InternalOrderSettlementRunRefusal) *ui.Refusal {
	return &ui.Refusal{ID: id, Title: title, Message: settleRunErrors[e.Code], Fallback: e.Detail, Code: e.Code}
}

// showSettleRun renders the run's page with status: who started it and
// who asked for its reversal, a page of its orders by the outcome the
// address names, and the reversal of a completed run that settled an
// order, for a person who may, with a fresh key.
func (s *Server) showSettleRun(w http.ResponseWriter, r *http.Request, p *person, m me, run gen.InternalOrderSettlementRun, tag string, status int,
	d ui.SettleRunDoc) {
	ctx, q := r.Context(), r.URL.Query()
	ids := []uuid.UUID{run.CreatedBy}
	rv, reversed := run.Reversal.Get()
	if reversed {
		ids = append(ids, rv.RequestedBy)
	}
	names := s.names(ctx, p, ids)
	d.By = names[run.CreatedBy]
	if reversed {
		d.Reversal.By = names[rv.RequestedBy]
	}
	if run.Status == "completed" && !reversed && run.OrdersSettled.Or(0) > 0 && m.may(permSettlePost) {
		d.Reverse = &ui.SettleAction{Action: ui.SettlementRunReversePath(d.ID), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	refused, ok := s.settleRunOrders(w, r, p, m, run.ID, q, &d)
	if !ok {
		return
	}
	if refused != 0 && status == http.StatusOK {
		status = refused
	}
	s.render(w, r, status, ui.SettleRun(s.page(i18n.SettleRunTitle, ui.SettlementRunsPath, p, m), d))
}

// settleRunOrders reads a page of the run's orders with the outcome the
// address names into d, with the outcome's tabs; the status of the API's
// refusal, said in their place, or 0. ok is false when the answer was
// written instead.
func (s *Server) settleRunOrders(w http.ResponseWriter, r *http.Request, p *person, m me, run uuid.UUID, q url.Values, d *ui.SettleRunDoc) (int, bool) {
	outcome := q.Get(ui.FieldSettleOutcome)
	for _, o := range settleOutcomeTabs {
		k := settleOutcomes[o]
		if o == "" {
			k = i18n.SettleRunsAll
		}
		d.Tabs = append(d.Tabs, ui.StatusTab{Label: k, Path: ui.SettlementRunFor(d.ID, with(q, ui.FieldSettleOutcome, o)), Current: outcome == o})
	}
	params := gen.ListInternalOrderSettlementRunOrdersParams{ID: run, PageSize: gen.NewOptInt32(settlePageSize)}
	setString(&params.Outcome, outcome)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.ListInternalOrderSettlementRunOrders(r.Context(), params)
	page, ok := res.(*gen.InternalOrderSettlementRunOrderPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listInternalOrderSettlementRunOrders", res, err)
		if !show {
			return 0, false
		}
		d.OrdersRefusal = explainIn(i18n.SettleProblems, i18n.SettleRunOrdersRefusedTitle, prob, m)
		return int(prob.Status), true
	}
	for _, o := range page.Items {
		d.Orders = append(d.Orders, settleRunOrderOf(m, o))
	}
	d.More = nextList(func(v url.Values) string { return ui.SettlementRunFor(d.ID, v) }, q, page.NextPageToken)
	return 0, true
}

// settleRunOrderOf is what became of one order of a run: its settlement's
// receiver, amount and entries, why it was refused, and what became of
// it in the run's reversal.
func settleRunOrderOf(m me, o gen.InternalOrderSettlementRunOrder) ui.SettleRunOrder {
	row := ui.SettleRunOrder{Code: o.InternalOrderCode, Name: o.InternalOrderName, Path: ui.InternalOrderPath(o.InternalOrderID.String()),
		Outcome: labelOf(settleOutcomes, o.Outcome), ReversalOutcome: labelOf(settleReversalOutcomes, o.ReversalOutcome.Or(""))}
	if st, ok := o.Settlement.Get(); ok {
		row.Receiver, row.Amount = st.ReceiverCostCenterCode, settleAmount(gen.NewOptMoney(st.Amount))
		row.Entry = settleEntryOf(m, st.JournalEntryID, st.JournalEntryNumber)
		if e, ok := st.ReversalJournalEntryID.Get(); ok {
			row.Reversal = settleEntryOf(m, e, st.ReversalJournalEntryNumber.Or(""))
		}
	}
	if rf, ok := o.Refusal.Get(); ok {
		row.Refusal = settleReason(rf)
	}
	if rf, ok := o.ReversalRefusal.Get(); ok {
		row.ReversalRefusal = settleReason(rf)
	}
	return row
}

// settleRunReverse asks for the run's reversal
// (reverseInternalOrderSettlementRun), at the run's ETag: asked, the
// run's page says so and waits for it; refused, the page is read again
// and says why, the reversal offered with a fresh key.
func (s *Server) settleRunReverse(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.SettlementRunPath(id.String()), i18n.SettleRunTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ReverseInternalOrderSettlementRun(r.Context(), gen.ReverseInternalOrderSettlementRunParams{ID: id, IfMatch: ifMatch,
		IdempotencyKey: key})
	if _, ok := res.(*gen.OperationHeaders); ok {
		http.Redirect(w, r, ui.SettlementRunPath(id.String())+"?done=reversing", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "reverseInternalOrderSettlementRun", res, err)
	if !show {
		return
	}
	run, tag, ok := s.settleRunRead(w, r, p, m, id)
	if !ok {
		return
	}
	d := settleRunOf(run)
	d.Refusal = explainIn(i18n.SettleProblems, i18n.SettleRunReverseRefusedTitle, prob, m)
	s.showSettleRun(w, r, p, m, run, tag, int(prob.Status), d)
}
