package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The receipt proposals (ADR-0063 As built V008 slice A; lane scrfin)
// from a stub behind the real sign-in.

// rcptStub is the API of a company with a receipt proposal.
type rcptStub struct {
	st                                          *stubbed
	company, proposal, receipt, customer, entry uuid.UUID
	statement, payment, decider                 uuid.UUID
	path                                        string
}

// proposalJSON is the stub's proposal in the status: accepted, it names
// its incoming payment and who decided; rejected, its reason.
func (x *rcptStub) proposalJSON(status string) string {
	extra := ""
	switch status {
	case "accepted":
		extra = fmt.Sprintf(`,"incoming_payment_id":%q,"incoming_payment_number":"IP100000","decided_at":"2026-04-20T10:00:00Z","decided_by":%q`, x.payment, x.decider)
	case "rejected":
		extra = fmt.Sprintf(`,"decision_reason":"Another customer's payment.","decided_at":"2026-04-20T10:00:00Z","decided_by":%q`, uuid.New())
	}
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-04-18T10:00:00Z","created_by":%q,"updated_at":"2026-04-18T10:00:00Z","status":%q,
		"legal_entity_id":%q,"company_code":"2000","company_name":"Acme GmbH","receipt_journal_entry_id":%q,"receipt_journal_entry_year":2026,
		"receipt_journal_entry_number":"100000007","bank_statement_id":%q,"bank_statement_ref":"R1","bank_statement_line_no":1,"customer_id":%q,
		"customer_number":"C4711","customer_name":"Northwind Traders","amount":%s,"rule":"invoice_reference","confidence":"high",
		"reason":"The remittance text names document DR000014 of one customer.","items":[{"fiscal_year":2026,"journal_entry_id":%q,
		"journal_entry_number":"DR000014","line_no":1,"amount":%s}]%s}`,
		x.proposal, uuid.New(), status, x.company, x.receipt, x.statement, x.customer, moneyJSON("40.00"), x.entry, moneyJSON("40.00"), extra)
}

func newRcptStub(status string, perms ...string) *rcptStub {
	u := uuid.New
	x := &rcptStub{company: u(), proposal: u(), receipt: u(), customer: u(), entry: u(), statement: u(), payment: u(), decider: u()}
	x.path = receiptProposalPath(x.proposal)
	x.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                answer(200, meJSON(perms...)),
		"GET /v1/legal-entities":    answer(200, `{"items":[`+companyJSON(x.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/receipt-proposals": answer(200, `{"items":[`+x.proposalJSON(status)+`],"next_page_token":"p2"}`),
		"GET /v1/receipt-proposals/": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"3"`)
			answer(200, x.proposalJSON(status))(w, r)
		},
		"GET /v1/principal-names": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"kind":"human","display_name":"Alex Accountant"}]}`, x.decider)),
		"GET /v1/unapplied-receipts": answer(200, `{"items":[`+unappliedJSON(x.receipt, x.company, x.statement)+`,`+
			unappliedJSON(uuid.New(), x.company, uuid.Nil)+`]}`),
	}}
	return x
}

// rcptEverything are the permissions of a person who reads and decides
// proposals and may open what they link.
var rcptEverything = []string{permReadReceivables, permApplyArReceipts, permReadCompanies, permReadEntries, permReadStatements, permReadSuppliers}

// TestReceiptProposalListStubbed: the list is the open proposals until
// another status is chosen, a page of a company's with a next page, each
// with its rule and confidence in words; the run is offered to a person
// who may apply receipts, with the only company chosen; a company that is
// no id, the list refused or unavailable.
func TestReceiptProposalListStubbed(t *testing.T) {
	t.Parallel()
	x := newRcptStub("open", rcptEverything...)
	_, b, _ := stubStack(t, x.st)
	r := b.get(ui.ReceiptProposalsPath + "?legal_entity_id=" + x.company.String() + "&page=p1")
	status(t, "the list", r, http.StatusOK)
	p := r.page(t)
	holds(t, "the list", p.mainText(), "Receipt proposals", "Open Accepted Rejected Superseded All",
		"2026-04-18 Open 2000 Acme GmbH 100000007 Northwind Traders C4711 Rule: invoice named in the payment's text High 40.00 EUR", "Propose matches")
	asked := x.st.queries[len(x.st.queries)-1]
	for name, want := range map[string]string{"legal_entity_id": x.company.String(), "page_token": "p1", "page_size": "25", "order_by": "created_at desc",
		"status": "open"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listReceiptProposals %s: got %q, want %q", name, got, want)
		}
	}
	if want := ui.ReceiptProposalsPath + "?legal_entity_id=" + x.company.String() + "&page=p2"; nextPageOf(p, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(p, 0), want)
	}
	if !linked(p, x.path) || !linked(p, ui.ReceiptProposalsPath+"?legal_entity_id="+x.company.String()+"&status=all") ||
		!linked(p, ui.UnappliedArReceiptsPath+"?legal_entity_id="+x.company.String()) {
		t.Error("the list: got no link to the proposal, to every status or to the receipts to apply")
	}
	run := formTo(p, ui.ReceiptProposalsPath+"/"+ui.ReceiptProposalsRun)
	if run == nil || field(run, ui.FieldIdempotency) == "" || p.selected("receipt-proposals-run-company") != x.company.String() {
		t.Error("the run: got no form with a key and the company chosen")
	}
	b.get(ui.ReceiptProposalsPath + "?status=all")
	if asked := x.st.queries[len(x.st.queries)-1]; asked.Has("status") || asked.Has("legal_entity_id") {
		t.Errorf("every status: got %v asked, want no status and no company", asked)
	}
	status(t, "a company that is no id", b.get(ui.ReceiptProposalsPath+"?legal_entity_id=x"), http.StatusBadRequest)

	reader := newRcptStub("open", permReadReceivables, permReadCompanies)
	_, rb, _ := stubStack(t, reader.st)
	if formTo(rb.get(ui.ReceiptProposalsPath).page(t), ui.ReceiptProposalsPath+"/"+ui.ReceiptProposalsRun) != nil {
		t.Error("a person who may not apply receipts: got the run offered, want none")
	}
	unnamed := newRcptStub("open", permReadReceivables, permApplyArReceipts)
	_, ub, _ := stubStack(t, unnamed.st)
	if formTo(ub.get(ui.ReceiptProposalsPath).page(t), ui.ReceiptProposalsPath+"/"+ui.ReceiptProposalsRun) != nil {
		t.Error("a person who may list no company: got the run offered, want none (the receipts' list of a company offers it)")
	}
	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"refused":     {"GET /v1/receipt-proposals", answer(403, problemJSON(403, "identity.permission_missing")), 403, "The receipt proposals could not be shown"},
		"unavailable": {"GET /v1/receipt-proposals", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"who am I":    {"GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			y := newRcptStub("open", rcptEverything...)
			y.st.routes[tc.route] = tc.answer
			_, b, _ := stubStack(t, y.st)
			r := b.get(ui.ReceiptProposalsPath)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
		})
	}
}

// TestReceiptProposalRunStubbed: the run sends the company chosen under
// the form's key and answers the company's open proposals with what the
// API says it did; no company chosen is said at the field under the same
// key and nothing is sent; the API's refusal is said on the list; a form
// without a key, the API or the sign-in unavailable.
func TestReceiptProposalRunStubbed(t *testing.T) {
	t.Parallel()
	x := newRcptStub("open", rcptEverything...)
	_, b, token := stubStack(t, x.st)
	action := ui.ReceiptProposalsPath + "/" + ui.ReceiptProposalsRun
	sent := uuid.NewString() // the key the browser's form holds
	form := func(company string) url.Values {
		return url.Values{"csrf_token": {token}, ui.FieldIdempotency: {sent}, ui.FieldCompany: {company}}
	}
	var got sentCall
	x.st.routes["POST /v1/receipt-proposals"] = receive(&got, 200, `{"receipts":3,"superseded":1,"proposals":[`+x.proposalJSON("open")+`]}`)
	r := b.do(http.MethodPost, action, form(""))
	status(t, "no company", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, "no company", p.mainText(), "Choose the company.")
	if got.body != "" || field(formTo(p, action), ui.FieldIdempotency) != sent {
		t.Errorf("no company: got %q sent or another key, want nothing sent under the same key", got.body)
	}
	r = b.do(http.MethodPost, action, form(x.company.String()))
	status(t, "the run", r, http.StatusOK)
	p = r.page(t)
	holds(t, "the run", p.mainText(), "The matching rules ran", "Receipts looked at: 3. Proposals made: 1. Proposals superseded because they no longer held: 1.",
		"100000007 Northwind Traders")
	if got.body != `{"legal_entity_id":"`+x.company.String()+`"}` || got.key != sent {
		t.Errorf("the run: got %s under %q, want the company under the form's key", got.body, got.key)
	}
	if asked := x.st.queries[len(x.st.queries)-1]; asked.Get("legal_entity_id") != x.company.String() || asked.Get("status") != "open" {
		t.Errorf("the run's list: got %v asked, want the company's open proposals", asked)
	}
	if key := field(formTo(p, action), ui.FieldIdempotency); key == "" || key == sent {
		t.Errorf("the run: the form drawn again has the key %q, want a new one", key)
	}
	x.st.routes["POST /v1/receipt-proposals"] = answer(409, problemJSON(409, "config.not_bootstrapped"))
	r = b.do(http.MethodPost, action, form(x.company.String()))
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The matching rules did not run")
	if strings.Contains(r.body, "The matching rules ran") {
		t.Error("refused: got the run reported as done")
	}
	x.st.routes["POST /v1/receipt-proposals"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, action, form(x.company.String())), http.StatusServiceUnavailable)
	status(t, "no key", b.do(http.MethodPost, action, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	x.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I", b.do(http.MethodPost, action, form(x.company.String())), http.StatusServiceUnavailable)
}

// TestReceiptProposalPageStubbed: a proposal's page: its receipt, payer,
// rule, confidence and reason, its items and the receipt's amount, each
// document linked for a person who may open it; while open, its two
// decisions at the proposal's version for a person who may apply
// receipts; accepted, its payment and who decided; rejected, its reason;
// the assistant's, its agent and, for a person who may read it, session;
// a proposal not found, refused or no id.
func TestReceiptProposalPageStubbed(t *testing.T) {
	t.Parallel()
	x := newRcptStub("open", rcptEverything...)
	_, b, _ := stubStack(t, x.st)
	r := b.get(x.path)
	status(t, "a proposal", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a proposal", p.mainText(), "Receipt proposal 100000007", "Open", "Company 2000 Acme GmbH", "Payer C4711 Northwind Traders", "R1, line 1",
		"Rule: invoice named in the payment's text", "Confidence High", "The remittance text names document DR000014 of one customer.",
		"DR000014 2026 1 40.00 EUR", "Receipt amount 40.00 EUR", "Accepting applies the receipt", "Reject the proposal")
	accept, reject := formTo(p, x.path+"/"+ui.ReceiptProposalAccept), formTo(p, x.path+"/"+ui.ReceiptProposalReject)
	if accept == nil || reject == nil || field(accept, ui.FieldIfMatch) != `"3"` || field(reject, ui.FieldIfMatch) != `"3"` ||
		field(accept, ui.FieldIdempotency) == field(reject, ui.FieldIdempotency) {
		t.Error("the decisions: got no two forms at the proposal's ETag, each with its own key")
	}
	for what, path := range map[string]string{"the customer": customerPath(x.customer), "the receipt's entry": entryPath(x.receipt), "the item's entry": entryPath(x.entry),
		"the statement": statementPath(x.statement), "the receipts to apply": ui.UnappliedArReceiptsPath + "?legal_entity_id=" + x.company.String()} {
		if !linked(p, path) {
			t.Errorf("a proposal: got no link to %s", what)
		}
	}
	reader := newRcptStub("open", permReadReceivables)
	_, rb, _ := stubStack(t, reader.st)
	rr := rb.get(reader.path)
	rp := rr.page(t)
	holds(t, "a person who may only read", rp.mainText(), "100000007", "DR000014", "R1, line 1", "Northwind Traders")
	if formTo(rp, reader.path+"/"+ui.ReceiptProposalAccept) != nil || formTo(rp, reader.path+"/"+ui.ReceiptProposalReject) != nil ||
		strings.Contains(rr.body, `href="/journal/entries/`) || linked(rp, customerPath(reader.customer)) || linked(rp, statementPath(reader.statement)) {
		t.Error("a person who may only read: got a decision or a link to an entry, the customer or the statement, want none")
	}

	accepted := newRcptStub("accepted", rcptEverything...)
	_, ab, _ := stubStack(t, accepted.st)
	ap := ab.get(accepted.path + "?done=accepted").page(t)
	holds(t, "accepted", ap.mainText(), "Accepted", "The proposal is accepted and the receipt applied.", "Incoming payment IP100000", "Decided by Alex Accountant")
	if !linked(ap, arReceiptPath(accepted.payment)) || formTo(ap, accepted.path+"/"+ui.ReceiptProposalAccept) != nil {
		t.Error("accepted: got no link to the incoming payment, or a decision still offered")
	}
	rejected := newRcptStub("rejected", rcptEverything...)
	_, jb, _ := stubStack(t, rejected.st)
	holds(t, "rejected by someone the API does not name", jb.get(rejected.path).page(t).mainText(), "Rejected",
		"Reason for the rejection Another customer's payment.", "Decided by Unknown")
	agentsOwn := newRcptStub("open", append([]string{permReadRecommendations}, rcptEverything...)...)
	session := uuid.New()
	assistant := func(w http.ResponseWriter, r *http.Request) {
		body := strings.Replace(agentsOwn.proposalJSON("open"), `"rule":"invoice_reference"`,
			fmt.Sprintf(`"rule":"assistant","session_id":%q,"agent_id":%q,"agent_name":"Receipt matching agent"`, session, uuid.New()), 1)
		answer(200, body)(w, r)
	}
	agentsOwn.st.routes["GET /v1/receipt-proposals/"] = assistant
	_, gb, _ := stubStack(t, agentsOwn.st)
	gp := gb.get(agentsOwn.path).page(t)
	holds(t, "the assistant's", gp.mainText(), "Assistant: an agent, not a rule", "Proposed by Receipt matching agent")
	if !linked(gp, ui.AgentSessionPath(session.String())) {
		t.Error("the assistant's: got no link to the agent's session")
	}
	agentsOwn.st.routes["GET /v1/me"] = answer(200, meJSON(rcptEverything...))
	if linked(gb.get(agentsOwn.path).page(t), ui.AgentSessionPath(session.String())) {
		t.Error("a person who may not read agents' sessions: got the session linked, want none")
	}
	status(t, "a proposal that is no id", b.get(ui.ReceiptProposalsPath+"/x"), http.StatusNotFound)
	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"refused":     {"GET /v1/receipt-proposals/", answer(403, problemJSON(403, "identity.permission_missing")), 403, "The receipt proposal could not be shown"},
		"not found":   {"GET /v1/receipt-proposals/", answer(404, problemJSON(404, "request.not_found")), 404, ""},
		"unavailable": {"GET /v1/receipt-proposals/", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"who am I":    {"GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			y := newRcptStub("open", rcptEverything...)
			y.st.routes[tc.route] = tc.answer
			_, b, _ := stubStack(t, y.st)
			r := b.get(y.path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
		})
	}
}

// TestReceiptProposalDecisionsStubbed: accepting sends the posting date
// at the version and under the key the form was sent with and lands on
// the proposal's page; a date that is none is said at its field, nothing
// sent, the form keeping its version and key; rejecting needs its reason
// and sends it; refused, the page says why with what was typed and both
// forms keep the version that was sent, never the one read since, the
// form sent taking a new key; a form that is not the page's, an address
// naming none, the API or the sign-in unavailable.
func TestReceiptProposalDecisionsStubbed(t *testing.T) {
	t.Parallel()
	x := newRcptStub("open", rcptEverything...)
	_, b, token := stubStack(t, x.st)
	accept, reject := x.path+"/"+ui.ReceiptProposalAccept, x.path+"/"+ui.ReceiptProposalReject
	sent := uuid.NewString() // the key the browser's form holds
	form := func(extra url.Values) url.Values {
		out := url.Values{"csrf_token": {token}, ui.FieldIfMatch: {`"2"`}, ui.FieldIdempotency: {sent}}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	var got sentCall
	x.st.routes["POST /v1/receipt-proposals/"+x.proposal.String()+":acceptProposal"] = receive(&got, 200, x.proposalJSON("accepted"))
	x.st.routes["POST /v1/receipt-proposals/"+x.proposal.String()+":rejectProposal"] = receive(&got, 200, x.proposalJSON("rejected"))
	r := b.do(http.MethodPost, accept, form(url.Values{ui.FieldPostingDate: {"20.04.2026"}}))
	status(t, "a date that is none", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	af, rf := formTo(p, accept), formTo(p, reject)
	if got.body != "" || field(af, ui.FieldPostingDate) != "20.04.2026" || field(af, ui.FieldIfMatch) != `"2"` || field(af, ui.FieldIdempotency) != sent ||
		field(rf, ui.FieldIfMatch) != `"2"` || field(rf, ui.FieldIdempotency) == sent {
		t.Errorf("a date that is none: got %q sent, or the forms not at the version sent with the accept's key kept", got.body)
	}
	r = b.do(http.MethodPost, accept, form(url.Values{ui.FieldPostingDate: {"2026-04-20"}}))
	if r.status != http.StatusSeeOther || r.location() != x.path+"?done=accepted" || got.body != `{"posting_date":"2026-04-20"}` || got.ifMatch != `"2"` ||
		got.key != sent {
		t.Fatalf("the accept: got %d to %q with %s at %q under %q", r.status, r.location(), got.body, got.ifMatch, got.key)
	}
	got = sentCall{}
	if r = b.do(http.MethodPost, accept, form(nil)); r.status != http.StatusSeeOther || got.body != `{}` {
		t.Errorf("the accept without a date: got %d with %s, want it sent without one", r.status, got.body)
	}
	got = sentCall{}
	r = b.do(http.MethodPost, reject, form(url.Values{ui.FieldComment: {" "}}))
	status(t, "no reason", r, http.StatusUnprocessableEntity)
	if rf = formTo(r.page(t), reject); got.body != "" || field(rf, ui.FieldIdempotency) != sent || field(rf, ui.FieldIfMatch) != `"2"` {
		t.Errorf("no reason: got %q sent, or the form not at the version and key sent", got.body)
	}
	r = b.do(http.MethodPost, reject, form(url.Values{ui.FieldComment: {"Another customer's payment."}}))
	if r.status != http.StatusSeeOther || r.location() != x.path+"?done=rejected" || got.body != `{"reason":"Another customer's payment."}` || got.ifMatch != `"2"` {
		t.Fatalf("the reject: got %d to %q with %s at %q", r.status, r.location(), got.body, got.ifMatch)
	}

	x.st.routes["POST /v1/receipt-proposals/"+x.proposal.String()+":acceptProposal"] = answer(409, problemJSON(409, "receivables.receipt_already_applied"))
	r = b.do(http.MethodPost, accept, form(url.Values{ui.FieldPostingDate: {"2026-04-20"}}))
	status(t, "refused", r, http.StatusConflict)
	p = r.page(t)
	holds(t, "refused", p.mainText(), "The proposal was not accepted and nothing was posted")
	af = formTo(p, accept)
	if field(af, ui.FieldIfMatch) != `"2"` || field(formTo(p, reject), ui.FieldIfMatch) != `"2"` || field(af, ui.FieldPostingDate) != "2026-04-20" {
		t.Error("refused: the forms drawn again are not at the version sent, or the date typed is lost")
	}
	if key := field(af, ui.FieldIdempotency); key == "" || key == sent {
		t.Errorf("refused: the accept drawn again has the key %q, want a new one", key)
	}
	x.st.routes["POST /v1/receipt-proposals/"+x.proposal.String()+":rejectProposal"] = answer(412, problemJSON(412, "request.version_mismatch"))
	r = b.do(http.MethodPost, reject, form(url.Values{ui.FieldComment: {"Wrong."}}))
	status(t, "a version passed", r, http.StatusPreconditionFailed)
	if rf = formTo(r.page(t), reject); field(rf, ui.FieldIfMatch) != `"2"` || !strings.Contains(r.body, "Wrong.") {
		t.Error("a version passed: the reject drawn again is not at the version sent, or the reason typed is lost")
	}
	x.st.routes["POST /v1/receipt-proposals/"+x.proposal.String()+":rejectProposal"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, reject, form(url.Values{ui.FieldComment: {"Wrong."}})), http.StatusServiceUnavailable)
	status(t, "an address naming none", b.do(http.MethodPost, ui.ReceiptProposalsPath+"/x/"+ui.ReceiptProposalAccept, form(nil)), http.StatusNotFound)
	status(t, "a rejection naming none", b.do(http.MethodPost, ui.ReceiptProposalsPath+"/x/"+ui.ReceiptProposalReject, form(nil)), http.StatusNotFound)
	status(t, "not the page's form", b.do(http.MethodPost, accept, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}}), http.StatusBadRequest)
	x.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I", b.do(http.MethodPost, accept, form(nil)), http.StatusServiceUnavailable)
}

// TestReceiptsLinkTheirProposalsStubbed: the receipts to apply link each
// receipt's open proposal and the company's proposals, and offer the run
// for the company to a person who may apply; the form applying a receipt
// says the receipt has an open proposal and links it; proposals that
// cannot be read, or that the person may not read, leave both pages as
// they were.
func TestReceiptsLinkTheirProposalsStubbed(t *testing.T) {
	t.Parallel()
	x := newRcptStub("open", rcptEverything...)
	_, b, _ := stubStack(t, x.st)
	list := ui.UnappliedArReceiptsPath + "?legal_entity_id=" + x.company.String()
	r := b.get(list)
	status(t, "the receipts", r, http.StatusOK)
	p := r.page(t)
	holds(t, "the receipts", p.mainText(), "Apply Open proposal", "Propose matches")
	if !linked(p, x.path) || !linked(p, ui.ReceiptProposalsPath+"?legal_entity_id="+x.company.String()) {
		t.Error("the receipts: got no link to the receipt's proposal or to the company's proposals")
	}
	if strings.Count(r.body, `href="`+x.path+`"`) != 1 {
		t.Error("the receipts: want the proposal linked from its own receipt alone")
	}
	asked := x.st.queries[len(x.st.queries)-2] // the proposals are read before the receipts
	for name, want := range map[string]string{"legal_entity_id": x.company.String(), "status": "open", "page_size": "100", "receipt_journal_entry_id": ""} {
		if got := asked.Get(name); got != want {
			t.Errorf("the receipts' proposals %s: got %q, want %q", name, got, want)
		}
	}
	run := formTo(p, ui.ReceiptProposalsPath+"/"+ui.ReceiptProposalsRun)
	if run == nil || field(run, ui.FieldCompany) != x.company.String() || field(run, ui.FieldIdempotency) == "" {
		t.Error("the receipts: got no run for the company with its own key")
	}
	apply := ui.NewArReceiptPath + "?" + url.Values{"legal_entity_id": {x.company.String()}, "receipt": {x.receipt.String()}, "receipt_date": {"2026-04-17"}}.Encode()
	f := b.get(apply)
	status(t, "the form", f, http.StatusOK)
	fp := f.page(t)
	holds(t, "the form", fp.mainText(), "This receipt has an open proposal")
	if !linked(fp, x.path) {
		t.Error("the form: got no link to the receipt's proposal")
	}
	if asked := x.st.queries[len(x.st.queries)-1]; asked.Get("receipt_journal_entry_id") != x.receipt.String() {
		t.Errorf("the form's proposals: got %v asked, want the receipt's", asked)
	}
	x.st.routes["GET /v1/receipt-proposals"] = answer(500, problemJSON(500, "platform.internal"))
	r = b.get(list)
	status(t, "proposals unread", r, http.StatusOK)
	if linked(r.page(t), x.path) {
		t.Error("proposals unread: got a proposal linked")
	}

	reader := newRcptStub("open", permReadReceivables, permReadCompanies)
	_, rb, _ := stubStack(t, reader.st)
	if formTo(rb.get(ui.UnappliedArReceiptsPath+"?legal_entity_id="+reader.company.String()).page(t), ui.ReceiptProposalsPath+"/"+ui.ReceiptProposalsRun) != nil {
		t.Error("a person who may not apply receipts: got the run offered on the receipts' list")
	}
	applier := newRcptStub("open", permApplyArReceipts)
	_, pb, _ := stubStack(t, applier.st)
	af := pb.get(ui.NewArReceiptPath + "?" + url.Values{"legal_entity_id": {applier.company.String()}, "receipt": {applier.receipt.String()},
		"receipt_date": {"2026-04-17"}}.Encode())
	status(t, "a person who may not read proposals", af, http.StatusOK)
	if strings.Contains(af.body, "This receipt has an open proposal") {
		t.Error("a person who may not read proposals: got the receipt's proposal named")
	}
	al := pb.get(ui.UnappliedArReceiptsPath + "?legal_entity_id=" + applier.company.String()).page(t)
	if linked(al, ui.ReceiptProposalsPath+"?legal_entity_id="+applier.company.String()) || linked(al, applier.path) ||
		formTo(al, ui.ReceiptProposalsPath+"/"+ui.ReceiptProposalsRun) == nil {
		t.Error("a person who may not read proposals: got them linked from the receipts' list, or no run, want the run alone")
	}
}
