package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Receipt proposals (ADR-0063 As built V008; lanes scrfin and j2): the
// list of how the matching rules, or the receipt matching agent, would
// apply the receipts that wait, the run of the rules, and a proposal's page with its two decisions.
// Reading is the receivables' read; proposing, accepting and rejecting
// are the permission that applies a receipt, each human-only, as the
// operations say. Accepting applies the receipt through the API's one
// way of posting; the workspace adds, compares and converts nothing. The
// receipts' own pages (arreceipts.go, arreceipts_form.go) link a
// receipt's open proposal.

// receiptProposalRoutes routes the proposals' pages; routes.go's
// screenRoutes calls it.
func (s *Server) receiptProposalRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ReceiptProposalsPath, s.signedIn(s.receiptProposals))
	route("POST "+ui.ReceiptProposalsPath+"/"+ui.ReceiptProposalsRun, s.signedIn(s.csrf(s.proposeReceipts)))
	route("GET "+ui.ReceiptProposalsPath+"/{id}", s.signedIn(s.receiptProposal))
	route("POST "+ui.ReceiptProposalsPath+"/{id}/"+ui.ReceiptProposalAccept, s.signedIn(s.csrf(s.acceptReceiptProposal)))
	route("POST "+ui.ReceiptProposalsPath+"/{id}/"+ui.ReceiptProposalReject, s.signedIn(s.csrf(s.rejectReceiptProposal)))
}

// The pages' reads: the list names its companies; a proposal's page is
// its one read and the name of who decided it.
var (
	opRcptProposals = Operation{ID: "listReceiptProposals", HiddenBy: permReadReceivables}
	opRcptPropList  = []Operation{opMe, opCompanies, opRcptProposals}
	opRcptPropDoc   = []Operation{opMe, {ID: "getReceiptProposal", HiddenBy: permReadReceivables}, opNames}
)

// receiptProposalScreens are the operations each route calls;
// operations.go's Screens takes them in. Every write is x-agent: false.
var receiptProposalScreens = map[string][]Operation{
	"GET /receipt-proposals": opRcptPropList,
	"POST /receipt-proposals/propose": append([]Operation{{ID: "proposeReceiptApplications", HiddenBy: permApplyArReceipts, HumanOnly: true}},
		opRcptPropList...),
	"GET /receipt-proposals/{id}": opRcptPropDoc,
	"POST /receipt-proposals/{id}/accept": append([]Operation{{ID: "acceptReceiptProposal", HiddenBy: permApplyArReceipts, HumanOnly: true}},
		opRcptPropDoc...),
	"POST /receipt-proposals/{id}/reject": append([]Operation{{ID: "rejectReceiptProposal", HiddenBy: permApplyArReceipts, HumanOnly: true}},
		opRcptPropDoc...),
}

// receiptProposalPageSize is how many proposals a list page shows;
// openProposalsRead how many open proposals of a company the receipts'
// list reads to link each receipt's (the API's largest page).
const (
	receiptProposalPageSize = 25
	openProposalsRead       = 100
)

// The proposals' statuses, rules and confidence classes the catalog
// names (open enumerations: another value is shown as the API writes
// it), the list's tabs, and the notices of what was just done to one.
var (
	rcptPropStatuses = map[string]i18n.Key{"open": i18n.RcptPropStatusOpen, "accepted": i18n.RcptPropStatusAccepted,
		"rejected": i18n.RcptPropStatusRejected, "superseded": i18n.RcptPropStatusSuperseded, ui.ReceiptProposalsAll: i18n.RcptPropAll}
	rcptPropTabs  = []string{ui.ReceiptProposalsOpen, "accepted", "rejected", "superseded", ui.ReceiptProposalsAll}
	rcptPropRules = map[string]i18n.Key{"invoice_reference": i18n.RcptPropRuleReference, "payer_amount": i18n.RcptPropRulePayerAmount,
		"payer_items": i18n.RcptPropRulePayerItems, "amount": i18n.RcptPropRuleAmount, "assistant": i18n.RcptPropRuleAssistant}
	rcptPropConfidences = map[string]i18n.Key{"high": i18n.RcptPropConfidenceHigh, "medium": i18n.RcptPropConfidenceMedium,
		"low": i18n.RcptPropConfidenceLow}
	rcptPropDone = map[string]i18n.Key{"accepted": i18n.RcptPropDoneAccepted, "rejected": i18n.RcptPropDoneRejected}
)

// receiptProposalPath is a proposal's page.
func receiptProposalPath(id uuid.UUID) string { return ui.ReceiptProposalPath(id.String()) }

// rcptPropRun is what a run's form sent or what its answer was: the
// company chosen and what is wrong with it, the key it keeps, what the
// API answered or why it refused.
type rcptPropRun struct {
	company, key string
	err          i18n.Key
	ran          *ui.ReceiptProposalRan
	refused      *ui.Refusal
}

// receiptProposals is the list: the open proposals until another status
// is chosen, a company's or every company's the person may see, the
// newest first.
func (s *Server) receiptProposals(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showReceiptProposals(w, r, p, m, http.StatusOK, r.URL.Query(), rcptPropRun{})
}

// showReceiptProposals reads the list q names and renders it with
// status, the run's form holding what was chosen, and what a run just
// did or why it was refused.
func (s *Server) showReceiptProposals(w http.ResponseWriter, r *http.Request, p *person, m me, status int, q url.Values, run rcptPropRun) {
	ctx := r.Context()
	current := q.Get(ui.FieldStatus)
	if current == "" {
		current = ui.ReceiptProposalsOpen
	}
	companies := s.companies(ctx, m)
	l := ui.ReceiptProposalList{Status: current, Companies: companyOptions(companies, q.Get(ui.FieldCompany)), Ran: run.ran, RunRefusal: run.refused,
		Unapplied: ui.UnappliedArReceiptsFor(url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})}
	for _, st := range rcptPropTabs {
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: rcptPropStatuses[st], Path: ui.ReceiptProposalsFor(with(q, ui.FieldStatus, st)), Current: st == current})
	}
	if m.may(permApplyArReceipts) && companies != nil {
		// The company the run is for: the one just sent, else the list's,
		// else the only one; among several none, and the person chooses.
		chosen := datedCompany(cmp.Or(run.company, q.Get(ui.FieldCompany)), l.Companies)
		l.Run = &ui.ReceiptProposalRunForm{CSRF: p.CSRF, Key: keptOrNew(run.key), Companies: companyOptions(companies, chosen), Error: run.err}
	}
	params := gen.ListReceiptProposalsParams{PageSize: gen.NewOptInt32(receiptProposalPageSize), OrderBy: gen.NewOptString("created_at desc")}
	if current != ui.ReceiptProposalsAll {
		params.Status = gen.NewOptString(current)
	}
	valid := false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, max(status, http.StatusBadRequest)
	} else {
		res, err := s.API.ListReceiptProposals(ctx, params)
		listed := http.StatusOK
		page, ok := readList[gen.ReceiptProposalPage](s, w, r, p, m, "listReceiptProposals", res, err, i18n.RcptPropRefused, &l.Refusal, &listed)
		if !ok {
			return
		}
		status = max(status, listed)
		if page != nil {
			l.Rows, l.More = receiptProposalRows(page.Items), nextList(ui.ReceiptProposalsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.ReceiptProposals(s.page(i18n.RcptPropTitle, ui.ArReceiptsPath, p, m), l))
}

// receiptProposalRows are a page of proposals as the API gives them.
func receiptProposalRows(items []gen.ReceiptProposal) []ui.ReceiptProposalRow {
	out := make([]ui.ReceiptProposalRow, 0, len(items))
	for _, rp := range items {
		out = append(out, ui.ReceiptProposalRow{Path: receiptProposalPath(rp.ID), Company: codeName(rp.CompanyCode, rp.CompanyName),
			Receipt: rp.ReceiptJournalEntryNumber, Created: rp.CreatedAt, Status: labelOf(rcptPropStatuses, rp.Status), Rule: labelOf(rcptPropRules, rp.Rule),
			Confidence: labelOf(rcptPropConfidences, rp.Confidence), Payer: ui.PartyName{Number: rp.CustomerNumber, Name: rp.CustomerName},
			Amount: moneyOf(rp.Amount)})
	}
	return out
}

// proposeReceipts runs the matching rules over the chosen company's
// waiting receipts: done, the open proposals of the company are listed
// with what the run did, as the API answered; no company chosen, the form
// says so and nothing is sent; refused, the list says why.
func (s *Server) proposeReceipts(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.ReceiptProposalsPath, i18n.RcptPropBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	run := rcptPropRun{company: strings.TrimSpace(r.PostForm.Get(ui.FieldCompany)), key: key}
	company, err := uuid.Parse(run.company)
	if err != nil {
		run.company, run.err = "", i18n.ScrCompanyNeeded
		s.showReceiptProposals(w, r, p, m, http.StatusUnprocessableEntity, url.Values{ui.FieldStatus: {ui.ReceiptProposalsOpen}}, run)
		return
	}
	res, err := s.API.ProposeReceiptApplications(r.Context(), &gen.ReceiptProposalRunCreate{LegalEntityID: company},
		gen.ProposeReceiptApplicationsParams{IdempotencyKey: key})
	run.key = "" // sent: what is sent again is another run
	q := url.Values{ui.FieldCompany: {run.company}, ui.FieldStatus: {ui.ReceiptProposalsOpen}}
	if got, ok := res.(*gen.ReceiptProposalRunHeaders); ok {
		ran := got.Response
		run.ran = &ui.ReceiptProposalRan{Receipts: int(ran.Receipts), Proposals: len(ran.Proposals), Superseded: int(ran.Superseded)}
		s.showReceiptProposals(w, r, p, m, http.StatusOK, q, run)
		return
	}
	if prob, show := s.refusal(w, r, p, "proposeReceiptApplications", res, err); show {
		run.refused = explainIn(arReceiptProblems, i18n.RcptPropRunRefused, prob, m)
		s.showReceiptProposals(w, r, p, m, int(prob.Status), q, run)
	}
}

// rcptPropTyped is what a decision's form sent: which decision, the
// version and key it was sent with, the posting date or the reason typed
// and what is wrong with it.
type rcptPropTyped struct {
	verb, etag, key string
	date, reason    string
	dateErr         i18n.Key
	reasonErr       i18n.Key
}

// receiptProposal is a proposal's page.
func (s *Server) receiptProposal(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showReceiptProposal(w, r, p, m, id, http.StatusOK, rcptPropTyped{}, nil)
}

// showReceiptProposal reads the proposal and renders its page with
// status: its decisions while it is open, holding what the person typed
// and the API's refusal. Drawn again after a decision was sent, both
// forms keep the version that was sent, never the one read now: what
// the person decides is the proposal they read.
func (s *Server) showReceiptProposal(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, typed rcptPropTyped,
	refused *ui.Refusal) {
	res, err := s.API.GetReceiptProposal(r.Context(), gen.GetReceiptProposalParams{ID: id})
	got, ok := res.(*gen.ReceiptProposalHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getReceiptProposal", res, err, ui.ReceiptProposalsPath, i18n.RcptPropDocTitle, i18n.RcptPropDocRefused, i18n.RcptPropBack)
		return
	}
	rp := got.Response
	d := receiptProposalDoc(rp, m)
	d.Done, d.Refusal = rcptPropDone[r.URL.Query().Get("done")], refused
	if by, decided := rp.DecidedBy.Get(); decided {
		name := s.names(r.Context(), p, []uuid.UUID{by})[by] // unknown when the API names none
		d.DecidedBy = &name
	}
	if rp.Status == ui.ReceiptProposalsOpen && m.may(permApplyArReceipts) {
		tag := typed.etag
		if tag == "" {
			tag = got.ETag.Or(etag.Format(rp.Version))
		}
		f := ui.ReceiptProposalDecide{CSRF: p.CSRF, ETag: tag, Accept: receiptProposalPath(id) + "/" + ui.ReceiptProposalAccept,
			Reject: receiptProposalPath(id) + "/" + ui.ReceiptProposalReject, AcceptKey: uuid.NewString(), RejectKey: uuid.NewString(),
			Date: typed.date, DateError: typed.dateErr, Reason: typed.reason, ReasonError: typed.reasonErr}
		switch typed.verb {
		case ui.ReceiptProposalAccept:
			f.AcceptKey = keptOrNew(typed.key)
		case ui.ReceiptProposalReject:
			f.RejectKey = keptOrNew(typed.key)
		}
		d.Decide = &f
	}
	s.render(w, r, status, ui.ReceiptProposal(s.page(i18n.RcptPropDocTitle, ui.ArReceiptsPath, p, m), d))
}

// receiptProposalDoc is the proposal as its page shows it: its receipt's
// and items' entries, its statement, its customer, the incoming payment
// that applied it and, for the assistant's, the agent's session linked for
// a person who may read them.
func receiptProposalDoc(rp gen.ReceiptProposal, m me) ui.ReceiptProposalDoc {
	d := ui.ReceiptProposalDoc{Company: codeName(rp.CompanyCode, rp.CompanyName), Reason: rp.Reason, Status: labelOf(rcptPropStatuses, rp.Status),
		Rule: labelOf(rcptPropRules, rp.Rule), Confidence: labelOf(rcptPropConfidences, rp.Confidence),
		Customer: ui.PartyName{Number: rp.CustomerNumber, Name: rp.CustomerName}, Receipt: rp.ReceiptJournalEntryNumber,
		ReceiptPath: entryIf(m, rp.ReceiptJournalEntryID), StatementRef: rp.BankStatementRef.Or(""), StatementLine: rp.BankStatementLineNo.Or(0),
		Amount: moneyOf(rp.Amount), Created: rp.CreatedAt, Payment: rp.IncomingPaymentNumber.Or(""), DecisionReason: rp.DecisionReason.Or(""),
		Unapplied: ui.UnappliedArReceiptsFor(url.Values{ui.FieldCompany: {rp.LegalEntityID.String()}})}
	if m.may(permReadSuppliers) {
		d.CustomerPath = customerPath(rp.CustomerID)
	}
	if sid, ok := rp.BankStatementID.Get(); ok && m.may(permReadStatements) {
		d.Statement = statementPath(sid)
	}
	if name, ok := rp.AgentName.Get(); ok {
		d.Agent = &ui.Name{Text: name, Agent: true}
	}
	if sid, ok := rp.SessionID.Get(); ok && m.may(permReadRecommendations) {
		d.SessionPath = ui.AgentSessionPath(sid.String())
	}
	if pid, ok := rp.IncomingPaymentID.Get(); ok {
		d.PaymentPath = arReceiptPath(pid)
	}
	if at, ok := rp.DecidedAt.Get(); ok {
		d.DecidedAt = &at
	}
	for _, it := range rp.Items {
		d.Items = append(d.Items, ui.ReceiptProposalItem{Number: it.JournalEntryNumber, Entry: entryIf(m, it.JournalEntryID), Year: it.FiscalYear,
			Line: it.LineNo, Amount: moneyOf(it.Amount)})
	}
	return d
}

// acceptReceiptProposal accepts the proposal at the version the page was
// read at, which applies the receipt on the date typed or the company's
// today: done, its page says so and links the incoming payment; a date
// that is none is said beside its field, nothing sent; refused (the
// receipt applied meanwhile, an item cleared, a period closed, a version
// passed), the page says why and nothing was posted.
func (s *Server) acceptReceiptProposal(w http.ResponseWriter, r *http.Request, p *person) {
	id, t, m, ok := s.rcptPropDecision(w, r, p, ui.ReceiptProposalAccept)
	if !ok {
		return
	}
	t.date = strings.TrimSpace(r.PostForm.Get(ui.FieldPostingDate))
	var day gen.OptDate
	if day, t.dateErr = dateParam(t.date); t.dateErr != "" {
		s.showReceiptProposal(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.AcceptReceiptProposal(r.Context(), &gen.ReceiptProposalAccept{PostingDate: day},
		gen.AcceptReceiptProposalParams{ID: id, IfMatch: t.etag, IdempotencyKey: t.key})
	s.rcptPropDecided(w, r, p, m, id, t, "acceptReceiptProposal", "accepted", i18n.RcptPropAcceptRefused, res, err)
}

// rejectReceiptProposal rejects the proposal at the version the page was
// read at, with the reason typed: done, its page says so; no reason, its
// field says so and nothing is sent; refused, the page says why.
func (s *Server) rejectReceiptProposal(w http.ResponseWriter, r *http.Request, p *person) {
	id, t, m, ok := s.rcptPropDecision(w, r, p, ui.ReceiptProposalReject)
	if !ok {
		return
	}
	t.reason = r.PostForm.Get(ui.FieldComment)
	if t.reasonErr = reasonError(t.reason, true); t.reasonErr != "" {
		s.showReceiptProposal(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.RejectReceiptProposal(r.Context(), &gen.ReasonInput{Reason: t.reason},
		gen.RejectReceiptProposalParams{ID: id, IfMatch: t.etag, IdempotencyKey: t.key})
	s.rcptPropDecided(w, r, p, m, id, t, "rejectReceiptProposal", "rejected", i18n.RcptPropRejectRefused, res, err)
}

// rcptPropDecision is a decision's form as posted: the proposal, and the
// version and key the form was sent with; ok is false when the answer is
// already written.
func (s *Server) rcptPropDecision(w http.ResponseWriter, r *http.Request, p *person, verb string) (uuid.UUID, rcptPropTyped, me, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, rcptPropTyped{}, me{}, false
	}
	ifMatch, key, ok := s.formFields(w, r, receiptProposalPath(id), i18n.RcptPropBack)
	if !ok {
		return uuid.Nil, rcptPropTyped{}, me{}, false
	}
	m, ok := s.whoami(w, r, p)
	return id, rcptPropTyped{verb: verb, etag: ifMatch, key: key}, m, ok
}

// rcptPropDecided answers a decision the API was sent: decided, the
// proposal's page says so; refused, the page says why with what was
// typed, at the version that was sent and under a new key.
func (s *Server) rcptPropDecided(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, t rcptPropTyped, operation, done string,
	title i18n.Key, res any, err error) {
	if _, ok := res.(*gen.AcceptReceiptProposalOKHeaders); ok {
		http.Redirect(w, r, receiptProposalPath(id)+"?done="+done, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, operation, res, err); show {
		t.key = "" // sent: the API keeps its refusal under the key
		s.showReceiptProposal(w, r, p, m, id, int(prob.Status), t, explainIn(arReceiptProblems, title, prob, m))
	}
}

// openProposals are the pages of the company's open proposals by their
// receipt's entry, for the receipts' list to link each receipt's: one
// read of at most openProposalsRead, so a company with more open
// proposals than that links only those. Nothing for a person who may not
// read them; a call that fails leaves the receipts unlinked, logged: a
// link is no reason to refuse the list.
func (s *Server) openProposals(ctx context.Context, m me, company uuid.UUID, receipt gen.OptUUID) map[uuid.UUID]string {
	if !m.may(permReadReceivables) {
		return nil
	}
	res, err := s.API.ListReceiptProposals(ctx, gen.ListReceiptProposalsParams{LegalEntityID: gen.NewOptUUID(company), ReceiptJournalEntryID: receipt,
		Status: gen.NewOptString(ui.ReceiptProposalsOpen), PageSize: gen.NewOptInt32(openProposalsRead)})
	page, ok := res.(*gen.ReceiptProposalPage)
	if !ok {
		s.Log.WarnContext(ctx, "web: a receipt's open proposals could not be read", unanswered("listReceiptProposals", res, err)...)
		return nil
	}
	out := make(map[uuid.UUID]string, len(page.Items))
	for _, rp := range page.Items {
		out[rp.ReceiptJournalEntryID] = receiptProposalPath(rp.ID)
	}
	return out
}

// unappliedProposals are what the receipts' list of a company offers of
// its proposals: their list for a person who may read them, and the run
// that proposes matches for a person who may apply receipts.
func (s *Server) unappliedProposals(p *person, m me, company uuid.UUID) (string, *ui.ReceiptProposalRunForm) {
	list := ""
	if m.may(permReadReceivables) {
		list = ui.ReceiptProposalsFor(url.Values{ui.FieldCompany: {company.String()}})
	}
	if !m.may(permApplyArReceipts) {
		return list, nil
	}
	return list, &ui.ReceiptProposalRunForm{CSRF: p.CSRF, Key: uuid.NewString(), Company: company.String()}
}

// linkOpenProposal gives the receipt the form applies its open
// proposal's page, when it has one.
func (s *Server) linkOpenProposal(ctx context.Context, m me, t arReceiptSent, receipt *ui.ArUnappliedRow) {
	company, id, _, valid := t.source()
	if receipt == nil || !valid {
		return
	}
	receipt.Proposal = s.openProposals(ctx, m, company, gen.NewOptUUID(id))[id]
}
