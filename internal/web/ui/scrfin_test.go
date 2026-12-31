package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// scrfinComponents are lane scrfin's screens and their parts, with the
// variants their branches need: an expense report with a line paid in
// another currency and the form with the API's words at a line's field
// (V115), and the receipt proposals' list, run and page with the
// receipts' pages that link them (V008 slice A). components() takes them
// in, so TestComponentsRender runs every write's error path.
func scrfinComponents() map[string]templ.Component {
	r := refusal()
	paid := ExpenseDoc{Number: "ER2", Company: "3000 Maple", Employee: PartyName{Number: "BP9", Name: "Sam"}, Status: Label{Raw: "entered"}, Date: day,
		Gross: Money{"400.00", "CAD"}, Tax: Money{"0.00", "CAD"}, Net: Money{"400.00", "CAD"},
		Lines: []ExpenseLineView{{No: 1, Date: day, Type: "TRAVEL", Account: "6410 Travel", Amount: Money{"370.00", "CAD"}, Tax: Money{"0.00", "CAD"},
			Net: Money{"370.00", "CAD"}, Paid: &Money{"1000.00", "AED"}, Rate: "0.37"},
			{No: 2, Date: day, Type: "TRAVEL", Account: "6410 Travel", Amount: Money{"30.00", "CAD"}, Tax: Money{"0.00", "CAD"}, Net: Money{"30.00", "CAD"}}}}
	said := ExpenseForm{CSRF: "c", Key: "k", Lines: []ExpenseLine{{No: 1, Values: map[string]string{FieldExpLineCurrency: "SEK", FieldExpLineAmount: "x"},
		Errors: map[string]i18n.Key{FieldExpLineAmount: i18n.ScrAmountInvalid}, Said: map[string]string{FieldExpLineCurrency: "No average rate from SEK."}}}}
	waiting := arUnappliedRow(true)
	waiting.Proposal = "/receipt-proposals/1"
	proposed := arUnappliedRow(false)
	proposed.Proposal = "/receipt-proposals/2"
	run := ReceiptProposalRunForm{CSRF: "c", Key: "k", Company: "c1"}
	return map[string]templ.Component{
		"Expense paid":                  Expense(signedIn(), paid),
		"NewExpense said":               NewExpense(signedIn(), said),
		"ReceiptProposals":              ReceiptProposals(signedIn(), receiptProposalList()),
		"receipt proposals invalid":     receiptProposalsPage(ReceiptProposalList{Invalid: true}),
		"receipt proposals refused":     receiptProposalsPage(ReceiptProposalList{Refusal: &r}),
		"receipt proposals empty":       receiptProposalsPage(ReceiptProposalList{}),
		"ReceiptProposal":               ReceiptProposal(signedIn(), receiptProposalDocOf("open")),
		"receipt proposal accepted":     receiptProposalDocument(receiptProposalDocOf("accepted")),
		"receipt proposal rejected":     receiptProposalDocument(receiptProposalDocOf("rejected")),
		"receipt proposal superseded":   receiptProposalDocument(receiptProposalDocOf("superseded")),
		"receipt proposal assistant":    receiptProposalDocument(receiptProposalDocOf("assistant")),
		"ar unapplied proposals":        arUnappliedPage(ArUnappliedList{Rows: []ArUnappliedRow{waiting, proposed, arUnappliedRow(false)}, Proposals: "/receipt-proposals?legal_entity_id=c1", Run: &run}),
		"ar unapplied proposals refuse": arUnappliedPage(ArUnappliedList{Refusal: &r, Run: &run}),
		"new ar receipt proposed":       arReceiptFormPage(ArReceiptForm{Receipt: &waiting}),
	}
}

// receiptProposalList is the list: an open proposal and one of a rule,
// a confidence and a status the catalog does not name, the run with its
// companies and a choice missing, what a run did and a run's refusal.
func receiptProposalList() ReceiptProposalList {
	r := refusal()
	return ReceiptProposalList{Status: "open", Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, More: "/receipt-proposals?page=t2",
		Tabs:      []StatusTab{{Label: i18n.RcptPropStatusOpen, Path: "/receipt-proposals?status=open", Current: true}, {Label: i18n.RcptPropAll, Path: "/receipt-proposals?status=all"}},
		Unapplied: "/receipts/unapplied?legal_entity_id=c1", Ran: &ReceiptProposalRan{Receipts: 3, Proposals: 2, Superseded: 1}, RunRefusal: &r,
		Run: &ReceiptProposalRunForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, Error: i18n.ScrCompanyNeeded},
		Rows: []ReceiptProposalRow{{Path: "/receipt-proposals/1", Company: "2000 Acme GmbH", Receipt: "100000007", Created: day,
			Status: Label{Key: i18n.RcptPropStatusOpen, Raw: "open"}, Rule: Label{Key: i18n.RcptPropRuleReference, Raw: "invoice_reference"},
			Confidence: Label{Key: i18n.RcptPropConfidenceHigh, Raw: "high"}, Payer: PartyName{Number: "C4711", Name: "Northwind"}, Amount: Money{"40.00", "EUR"}},
			{Path: "/receipt-proposals/2", Receipt: "100000008", Created: day, Status: Label{Raw: "parked"}, Rule: Label{Raw: "robot"},
				Confidence: Label{Raw: "certain"}, Amount: Money{"5.00", "EUR"}}}}
}

// receiptProposalDocOf is a proposal in the status: open, with both
// decisions and what is wrong with each; accepted, naming its payment and
// who decided; rejected, with its reason; superseded; or, of the
// assistant, naming its agent and session.
func receiptProposalDocOf(status string) ReceiptProposalDoc {
	d := ReceiptProposalDoc{Company: "2000 Acme GmbH", Reason: "The remittance text names document DR000014.", Status: Label{Raw: status},
		Rule: Label{Key: i18n.RcptPropRuleReference, Raw: "invoice_reference"}, Confidence: Label{Key: i18n.RcptPropConfidenceHigh, Raw: "high"},
		Customer: PartyName{Number: "C4711", Name: "Northwind"}, Receipt: "100000007", Amount: Money{"40.00", "EUR"}, Created: day,
		Items:     []ReceiptProposalItem{{Number: "DR000014", Entry: "/journal/entries/14", Year: 2026, Line: 1, Amount: Money{"40.00", "EUR"}}},
		Unapplied: "/receipts/unapplied?legal_entity_id=c1"}
	at := day
	switch status {
	case "open":
		r := refusal()
		d.CustomerPath, d.ReceiptPath, d.Statement, d.StatementRef, d.StatementLine = "/customers/1", "/journal/entries/7", "/bank/statements/1", "R1", 1
		d.Done, d.Refusal = i18n.RcptPropDoneRejected, &r
		d.Decide = &ReceiptProposalDecide{CSRF: "c", ETag: `"1"`, Accept: "/receipt-proposals/1/accept", Reject: "/receipt-proposals/1/reject", AcceptKey: "k1",
			RejectKey: "k2", Date: "x", DateError: i18n.FilterDateInvalid, Reason: "", ReasonError: i18n.ActionReasonNeeded}
	case "accepted":
		d.Payment, d.PaymentPath, d.DecidedAt, d.DecidedBy = "IP100000", "/receipts/9", &at, &Name{Text: "Alex"}
	case "assistant":
		d.Status, d.Rule = Label{Key: i18n.RcptPropStatusOpen, Raw: "open"}, Label{Key: i18n.RcptPropRuleAssistant, Raw: "assistant"}
		d.Agent, d.SessionPath = &Name{Text: "Receipt matching agent", Agent: true}, "/agent-sessions/5"
	case "rejected":
		d.DecisionReason, d.DecidedAt = "Another customer's payment.", &at
	}
	return d
}

// TestScrfinViews: each screen says what it is for and carries its
// forms' actions, version and key; figures are the API's, with their
// currency; a status, rule or confidence the catalog does not name is
// shown as the API writes it.
func TestScrfinViews(t *testing.T) {
	ctx := locale(t)
	c := scrfinComponents()
	for name, tc := range map[string]struct{ want, not []string }{
		"Expense paid":    {[]string{"Paid", "Exchange rate", "1,000.00", "AED", "0.37", "370.00", "CAD"}, nil},
		"NewExpense said": {[]string{`name="exp_currency"`, `value="SEK"`, "No average rate from SEK.", "Paid in", `maxlength="3"`}, nil},
		"ReceiptProposals": {[]string{"Receipt proposals", `action="/receipt-proposals/propose"`, "Propose matches", `name="legal_entity_id"`, "Choose the company.",
			"Receipts looked at: 3. Proposals made: 2. Proposals superseded because they no longer held: 1.", `href="/receipt-proposals/1"`,
			"Rule: invoice named in the payment&#39;s text", "High", "40.00", "EUR", "parked", "robot", "certain", `href="/receipts/unapplied?legal_entity_id=c1"`,
			`href="/receipt-proposals?status=all"`, `href="/receipt-proposals?page=t2"`}, nil},
		"receipt proposals empty": {[]string{"No receipt proposals here."}, []string{`action="/receipt-proposals/propose"`}},
		"ReceiptProposal": {[]string{`action="/receipt-proposals/1/accept"`, `action="/receipt-proposals/1/reject"`, `name="if_match"`, `value="k1"`, `value="k2"`,
			"Accepting applies the receipt", "Accept and apply the receipt", "Reject the proposal", `href="/journal/entries/14"`, `href="/customers/1"`,
			`href="/journal/entries/7"`, `href="/bank/statements/1"`, "The remittance text names document DR000014.", "Open amount", "40.00"},
			[]string{"Proposed by", "What the agent read and did"}},
		"receipt proposal assistant": {[]string{"Assistant: an agent, not a rule", "Proposed by", "Receipt matching agent", `href="/agent-sessions/5"`,
			"What the agent read and did"}, nil},
		"receipt proposal accepted":   {[]string{`href="/receipts/9"`, "IP100000", "Alex", "Decided by"}, []string{`action="/receipt-proposals/1/accept"`}},
		"receipt proposal rejected":   {[]string{"Another customer&#39;s payment.", "Reason for the rejection"}, []string{"Decided by"}},
		"receipt proposal superseded": {[]string{"This proposal no longer holds"}, nil},
		"ar unapplied proposals": {[]string{`href="/receipt-proposals/1"`, `href="/receipt-proposals/2"`, "Open proposal", `action="/receipt-proposals/propose"`,
			`value="c1"`, `href="/receipt-proposals?legal_entity_id=c1"`}, nil},
		"ar unapplied proposals refuse": {[]string{`action="/receipt-proposals/propose"`}, nil},
		"new ar receipt proposed":       {[]string{"This receipt has an open proposal", `href="/receipt-proposals/1"`}, nil},
	} {
		var b strings.Builder
		if err := c[name].Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		for _, w := range tc.want {
			if !strings.Contains(b.String(), w) {
				t.Errorf("%s: no %q", name, w)
			}
		}
		for _, w := range tc.not {
			if strings.Contains(b.String(), w) {
				t.Errorf("%s: got %q, want none", name, w)
			}
		}
	}
	var page strings.Builder
	if err := c["ReceiptProposal"].Render(ctx, &page); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(page.String(), "erp-btn--primary"); got != 1 {
		t.Errorf("a proposal's page: got %d primary buttons, want the accept alone", got)
	}
	if got, want := ReceiptProposalsFor(url.Values{FieldStatus: {"all"}}), "/receipt-proposals?status=all"; got != want {
		t.Errorf("the list's address: got %q, want %q", got, want)
	}
	if got, want := ReceiptProposalPath("1"), "/receipt-proposals/1"; got != want {
		t.Errorf("a proposal's address: got %q, want %q", got, want)
	}
	if got := expensePaidCells(ExpenseLineView{}, nil); got != nil {
		t.Errorf("a report paid in the company's currency: got %d cells of what was paid, want none", len(got))
	}
}
