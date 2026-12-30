package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The accrual proposals (ADR-0058 §8): the close agent proposes an
// expense of a close's period, which the API parks as a journal entry,
// and the proposal's status is derived from that entry. The API has no
// operation that accepts a proposal: a person accepts it by posting its
// parked entry (postParkedJournalEntry, within their approval limit,
// after changing it if need be), which the workspace does on the parked
// entry's own page (/journal/parked/{id}); the proposal's page leads
// there and says so. What the proposal's own operations offer is its
// rejection with a reason (rejectAccrualProposal, people only), which
// cancels the parked entry: a real form with the proposal's ETag as
// If-Match and its own idempotency key.

// The proposal statuses and evidence kinds the catalog names, the list's
// tabs (every status first), what happens next in each status and the
// notice of a rejection done.
var (
	accrualStatuses = map[string]i18n.Key{"proposed": i18n.ClosingAccrualStatusProposed, "pending_approval": i18n.ClosingAccrualStatusPending,
		"posted": i18n.ClosingAccrualStatusPosted, "reversed": i18n.ClosingAccrualStatusReversed, "rejected": i18n.ClosingAccrualStatusRejected}
	accrualTabs = []string{"", "proposed", "pending_approval", "posted", "reversed", "rejected"}
	accrualNext = map[string]i18n.Key{"proposed": i18n.ClosingAccrualNextProposed, "pending_approval": i18n.ClosingAccrualNextPending,
		"posted": i18n.ClosingAccrualNextPosted, "reversed": i18n.ClosingAccrualNextReversed, "rejected": i18n.ClosingAccrualNextRejected}
	evidenceKinds = map[string]i18n.Key{"supplier_invoice": i18n.ClosingEvidenceInvoice, "purchase_order": i18n.ClosingEvidenceOrder,
		"journal_entry": i18n.ClosingEvidenceEntry}
	accrualDone = map[string]i18n.Key{"rejected": i18n.ClosingAccrualDoneRejected}
)

// accrualPath is an accrual proposal's page.
func accrualPath(id uuid.UUID) string { return ui.AccrualsPath + "/" + id.String() }

// accruals is the accrual proposals' list (listAccrualProposals), oldest
// first as the API orders it, with the API's totals of the filtered set.
func (s *Server) accruals(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.AccrualList{Tabs: accrualStatusTabs(q), Filters: ui.AccrualFilters{Status: q.Get(ui.FieldStatus), Close: q.Get(ui.FieldClose),
		Companies: companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))}}
	status := http.StatusOK
	if params, valid := accrualParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		if id, ok := params.CloseID.Get(); ok {
			l.Close = closePath(id)
		}
		res, err := s.API.ListAccrualProposals(r.Context(), params)
		page, ok := res.(*gen.AccrualProposalPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listAccrualProposals", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.ClosingProblems, i18n.ClosingAccrualsRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows, l.Totals = accrualRows(page.Items), accrualTotals(page.Totals)
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.AccrualsFor(with(q, "page", next))
			}
		}
	}
	s.render(w, r, status, ui.Accruals(s.page(i18n.ClosingAccrualsTitle, ui.AccrualsPath, p, m), l))
}

// accrualStatusTabs are the proposal statuses, each keeping the other
// filters.
func accrualStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(accrualTabs))
	for _, st := range accrualTabs {
		k := accrualStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.AccrualsFor(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// accrualParams are the API's filters the query asks for, and whether
// its close and company are ids.
func accrualParams(q url.Values) (gen.ListAccrualProposalsParams, bool) {
	params := gen.ListAccrualProposalsParams{PageSize: gen.NewOptInt32(closingPageSize)}
	var closeOK, companyOK bool
	params.CloseID, closeOK = idParam(q.Get(ui.FieldClose))
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	if v := q.Get(ui.FieldStatus); v != "" {
		params.Status = gen.NewOptString(v)
	}
	if v := q.Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, closeOK && companyOK
}

// accrualRows are a page of proposals as the list shows them.
func accrualRows(items []gen.AccrualProposal) []ui.AccrualRow {
	out := make([]ui.AccrualRow, 0, len(items))
	for _, a := range items {
		out = append(out, ui.AccrualRow{Path: accrualPath(a.ID), Description: a.Description, Company: a.CompanyName, Year: a.FiscalYear,
			Period: a.FiscalPeriod, Account: codeName(a.AccountNumber, a.AccountName), Supplier: a.SupplierName.Or(""), Amount: moneyOf(a.Amount),
			Status: labelOf(accrualStatuses, a.Status), Agent: a.AgentName, Modified: a.Modified})
	}
	return out
}

// optionalMoneyOf is an amount the API may leave out.
func optionalMoneyOf(m gen.OptMoney) *ui.Money {
	if v, ok := m.Get(); ok {
		amount := moneyOf(v)
		return &amount
	}
	return nil
}

// accrualTotals are the API's totals of the filtered proposals, per
// status and currency as it sums them.
func accrualTotals(totals []gen.AccrualProposalTotal) []ui.AccrualTotal {
	out := make([]ui.AccrualTotal, 0, len(totals))
	for _, t := range totals {
		out = append(out, ui.AccrualTotal{Status: labelOf(accrualStatuses, t.Status), Count: t.Count, Amount: moneyOf(t.Amount),
			Posted: optionalMoneyOf(t.PostedAmount), Modified: t.ModifiedCount})
	}
	return out
}

// accrual is an accrual proposal's page.
func (s *Server) accrual(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showAccrual(w, r, p, m, id, http.StatusOK, closeTyped{}, nil)
}

// showAccrual reads the proposal (getAccrualProposal) and renders its
// page with status: its rejection fresh (the proposal's current ETag, a
// new idempotency key) holding what the person typed, and the API's
// refusal of what they asked.
func (s *Server) showAccrual(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t closeTyped, refused *ui.Refusal) {
	res, err := s.API.GetAccrualProposal(r.Context(), gen.GetAccrualProposalParams{ID: id})
	got, ok := res.(*gen.GetAccrualProposalOKHeaders)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getAccrualProposal", res: res, err: err, title: i18n.ClosingAccrualTitle, nav: ui.AccrualsPath,
			heading: i18n.ClosingAccrualRefusedTitle, backText: i18n.ClosingAccrualsBack})
		return
	}
	a := got.Response
	ap := accrualPage(a, m)
	ap.Done, ap.Refusal = accrualDone[r.URL.Query().Get("done")], refused
	// Only a proposal whose entry is still parked is rejected (the API's
	// closing.accrual_not_open otherwise).
	switch {
	case a.Status != "proposed":
	case m.may(permDecideAccruals):
		ap.Reject = &ui.RejectForm{Action: accrualPath(id) + "/" + ui.AccrualReject, CSRF: p.CSRF, ETag: got.ETag.Or(etag.Format(a.Version)),
			Key: uuid.NewString(), Text: t.text, TextError: t.textErr}
	default:
		ap.Why = i18n.ClosingAccrualNotYours
	}
	s.render(w, r, status, ui.Accrual(s.page(i18n.ClosingAccrualTitle, ui.AccrualsPath, p, m), ap))
}

// accrualPage is a proposal as its page shows it: what the API says of
// it, its parked entry, the journal entry it became and the entry that
// reversed it linked, and who rejected it, when and why.
func accrualPage(a gen.AccrualProposal, m me) ui.AccrualPage {
	ap := ui.AccrualPage{Description: a.Description, Reason: a.Reason, Status: labelOf(accrualStatuses, a.Status), Company: a.CompanyName,
		Year: a.FiscalYear, Period: a.FiscalPeriod, Close: closePath(a.CloseID), Agent: a.AgentName, Account: codeName(a.AccountNumber, a.AccountName),
		AccrualAccount: codeName(a.AccrualAccountNumber, a.AccrualAccountName), CostCenter: codeName(a.CostCenterCode.Or(""), a.CostCenterName.Or("")),
		Profit: codeName(a.ProfitCenterCode.Or(""), a.ProfitCenterName.Or("")), Supplier: codeName(a.SupplierNumber.Or(""), a.SupplierName.Or("")),
		Amount: moneyOf(a.Amount), Posting: a.PostingDate, Evidence: evidenceOf(a.Evidence, m), Next: accrualNext[a.Status],
		Parked: parkedPath(a.ParkedEntryID), EntryNumber: a.JournalEntryNumber.Or(""), ReversalNo: a.ReversalEntryNumber.Or(""),
		Posted: optionalMoneyOf(a.PostedAmount), Modified: a.Modified, DecidedBy: a.DecidedByName.Or(""), DecisionReason: a.DecisionReason.Or(""),
		Audit: auditLink(m, a.ID)}
	if entry, ok := a.JournalEntryID.Get(); ok {
		ap.Entry = entryPath(entry)
	}
	if reversal, ok := a.ReversalEntryID.Get(); ok {
		ap.Reversal = entryPath(reversal)
	}
	if at, ok := a.DecidedAt.Get(); ok {
		ap.DecidedAt = &at
	}
	ap.Session = sessionLink(m, a.SessionID)
	return ap
}

// sessionLink is the agent's session a proposal was made in, what the
// agent read and did, for a person who may read agents' sessions; ""
// otherwise.
func sessionLink(m me, id uuid.UUID) string {
	if !m.may(permReadRecommendations) {
		return ""
	}
	return ui.AgentSessionPath(id.String())
}

// evidenceOf are the documents a proposal rests on: a journal entry
// linked, a supplier invoice for a person who may read invoices; the
// workspace has no page of a purchase order.
func evidenceOf(cited []gen.AccrualEvidence, m me) []ui.Evidence {
	out := make([]ui.Evidence, 0, len(cited))
	for _, ev := range cited {
		e := ui.Evidence{Kind: labelOf(evidenceKinds, ev.Kind), Number: ev.DocumentNumber, Supplier: codeName(ev.SupplierNumber.Or(""), ev.SupplierName.Or(""))}
		switch {
		case ev.Kind == "journal_entry":
			e.Path = entryPath(ev.DocumentID)
		case ev.Kind == "supplier_invoice" && m.may(permReadInvoices):
			e.Path = invoicePath(ev.DocumentID)
		}
		out = append(out, e)
	}
	return out
}

// rejectAccrual rejects the proposal with the reason typed
// (rejectAccrualProposal): done, its page says so; refused, it is
// rendered again with the refusal and the reason.
func (s *Server) rejectAccrual(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, accrualPath(id), i18n.ClosingAccrualBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := closeTyped{verb: ui.AccrualReject, text: r.PostForm.Get(ui.FieldComment)}
	if t.textErr = reasonError(t.text, true); t.textErr != "" {
		s.showAccrual(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.RejectAccrualProposal(r.Context(), &gen.ReasonInput{Reason: t.text},
		gen.RejectAccrualProposalParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.RejectAccrualProposalOKHeaders); ok {
		http.Redirect(w, r, accrualPath(id)+"?done=rejected", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "rejectAccrualProposal", res, err); show {
		s.showAccrual(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ClosingProblems, i18n.ClosingAccrualRejectRefusedTitle, prob, m))
	}
}
