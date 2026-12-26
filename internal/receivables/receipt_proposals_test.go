package receivables_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// said is what a bank statement line says of a payment: its text and its
// one transaction's remittance text, payer's name and payer's IBAN.
type said struct {
	text, remittance, name, iban string
}

// received posts a receipt of the amount on the day, as a bank statement
// line matched as incoming posts one, and writes the statement line
// behind it saying what s says.
func (e env) received(t *testing.T, amount int64, day string, s said) ledger.Entry {
	t.Helper()
	entry := e.receipt(t, amount, day)
	statement := e.Statement(t, e.DE, fixture.StatementLine{ValueDate: day, Amount: amount, Rule: "NTRF"})
	pgtest.Exec(t, `UPDATE payments.statement_match SET journal_entry_year = 2026, journal_entry_id = $3, posting_date = $4, version = version + 1
		WHERE tenant_id = $1 AND statement_id = $2 AND line_no = 1`, e.Tenant.ID, statement, entry.ID, day)
	pgtest.Exec(t, `UPDATE payments.bank_statement_line SET text = $3, details = jsonb_build_array(jsonb_strip_nulls(jsonb_build_object('amount', $4::bigint,
			'remittance', nullif($5, ''), 'counterparty_name', nullif($6, ''), 'counterparty_iban', nullif($7, '')))), version = version + 1
		WHERE tenant_id = $1 AND statement_id = $2 AND line_no = 1`, e.Tenant.ID, statement, s.text, amount, s.remittance, s.name, s.iban)
	return entry
}

// numberOf is the document number of the entry an item's reference names.
func (e env) numberOf(t *testing.T, ref string) string {
	t.Helper()
	var number string
	pgtest.Scan(t, `SELECT document_number FROM ledger.journal_entry WHERE tenant_id = $1 AND id = $2`, []any{e.Tenant.ID, entryOf(t, ref)}, &number)
	return number
}

// propose runs the rules over company 2000's receipts, or over the one
// named, and returns the run.
func (e env) propose(t *testing.T, receipt any) map[string]any {
	t.Helper()
	body := fmt.Sprintf(`{"legal_entity_id": %q}`, e.DE)
	if receipt != nil {
		body = fmt.Sprintf(`{"legal_entity_id": %q, "receipt_journal_entry_id": "%v"}`, e.DE, receipt)
	}
	run, _ := e.Must(200, "POST", "/v1/receipt-proposals", body, "")
	return run
}

// proposed is the run's proposals by their receipt's entry.
func proposed(t *testing.T, run map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	raw, _ := run["proposals"].([]any)
	for _, r := range raw {
		p, _ := r.(map[string]any)
		out[fmt.Sprint(p["receipt_journal_entry_id"])] = p
	}
	return out
}

// shape is a proposal as the tests compare it: its rule, confidence,
// status, customer and amount, and its items' entries in order.
func shape(t *testing.T, p map[string]any) string {
	t.Helper()
	if p == nil {
		return "none"
	}
	var entries []string
	for _, it := range items(t, p) {
		entries = append(entries, fmt.Sprintf("%v:%s", it["journal_entry_number"], amount(t, it, "amount")))
	}
	return fmt.Sprintf("%v %v %v %v %s [%s]", p["rule"], p["confidence"], p["status"], p["customer_number"], amount(t, p, "amount"), strings.Join(entries, " "))
}

// proposalScene is company 2000 with three customers' open invoices and
// five receipts, one for each rule and one no rule explains.
type proposalScene struct {
	env
	contoso, fabrikam     uuid.UUID
	a, b, c, d, f         string // invoices' items: Northwind's A 100, B 40, C 60; Contoso's D 250 (and E 70); Fabrikam's F 33
	byRef, byIBAN, byName ledger.Entry
	byAmount, unexplained ledger.Entry
	run                   map[string]any
	proposals             map[string]map[string]any
}

func proposalSetup(t *testing.T) proposalScene {
	t.Helper()
	s := proposalScene{env: setup(t)}
	s.contoso = s.partner(t, "BP70000002", "Contoso GmbH", "active", "customer")
	s.companyData(t, s.contoso, "NT30")
	s.BankAccount(t, s.contoso, "DE89370400440532013000", "Contoso Holding")
	s.fabrikam = s.partner(t, "BP70000003", "Fabrikam AG", "active", "customer")
	s.companyData(t, s.fabrikam, "NT30")
	s.a, s.b, s.c = s.invoiced(t, s.customer, "100.00", "2026-03-10"), s.invoiced(t, s.customer, "40.00", "2026-03-11"), s.invoiced(t, s.customer, "60.00", "2026-03-12")
	s.d = s.invoiced(t, s.contoso, "250.00", "2026-03-10")
	s.invoiced(t, s.contoso, "70.00", "2026-03-11")
	s.f = s.invoiced(t, s.fabrikam, "33.00", "2026-03-10")
	s.byRef = s.received(t, 10000, "2026-03-20", said{text: "SEPA credit", remittance: "Invoice " + strings.ToLower(s.numberOf(t, s.a)) + ", thank you"})
	s.byIBAN = s.received(t, 25000, "2026-03-21", said{text: "SEPA credit", name: "Somebody Else", iban: "de89 3704 0044 0532 0130 00"})
	s.byName = s.received(t, 10000, "2026-03-22", said{text: "SEPA credit", name: " NORTHWIND traders "})
	s.byAmount = s.received(t, 3300, "2026-03-23", said{text: "Cash deposit"})
	s.unexplained = s.received(t, 99900, "2026-03-24", said{text: "Unknown"})
	s.run = s.propose(t, nil)
	s.proposals = proposed(t, s.run)
	return s
}

func (s proposalScene) of(entry ledger.Entry) map[string]any { return s.proposals[entry.ID.String()] }

// TestProposeReceiptsByRules (V008 slice A acceptance): each rule finds
// its receipt's customer and items, with its reason and confidence
// class; nothing is posted; a receipt no rule explains gets no proposal;
// the proposals read back and list; each writes an audit record.
func TestProposeReceiptsByRules(t *testing.T) {
	s := proposalSetup(t)
	if s.run["receipts"] != float64(5) || s.run["superseded"] != float64(0) || len(s.proposals) != 4 {
		t.Fatalf("the run: got %v receipts, %v superseded, %d proposals, want 5, 0 and 4", s.run["receipts"], s.run["superseded"], len(s.proposals))
	}
	a, b, c, d, f := s.numberOf(t, s.a), s.numberOf(t, s.b), s.numberOf(t, s.c), s.numberOf(t, s.d), s.numberOf(t, s.f)
	for _, tc := range []struct {
		name  string
		entry ledger.Entry
		want  string
	}{
		{"the remittance names the invoice", s.byRef, "invoice_reference high open BP70000001 100.00 EUR [" + a + ":100.00 EUR]"},
		{"the payer's account and the amount", s.byIBAN, "payer_amount medium open BP70000002 250.00 EUR [" + d + ":250.00 EUR]"},
		{"the payer's name and all its open items", s.byName, "payer_items medium open BP70000001 100.00 EUR [" + b + ":40.00 EUR " + c + ":60.00 EUR]"},
		{"the amount alone", s.byAmount, "amount low open BP70000003 33.00 EUR [" + f + ":33.00 EUR]"},
		{"no rule", s.unexplained, "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := shape(t, s.of(tc.entry)); got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
	p := s.of(s.byRef)
	for field, want := range map[string]any{"company_code": "2000", "customer_name": "Northwind Traders", "receipt_journal_entry_number": s.byRef.DocumentNumber,
		"receipt_journal_entry_year": float64(2026), "bank_statement_line_no": float64(1), "version": float64(1),
		"reason": "The remittance text names document " + a + " of one customer, open and adding up to the receipt."} {
		if p[field] != want {
			t.Errorf("%s: got %v, want %v", field, p[field], want)
		}
	}
	if p["incoming_payment_id"] != nil || p["decided_at"] != nil || p["decision_reason"] != nil {
		t.Errorf("an open proposal: got %v, want no decision", p)
	}
	read, headers := s.Must(200, "GET", "/v1/receipt-proposals/"+fmt.Sprint(p["id"]), "", "")
	if shape(t, read) != shape(t, p) || headers != `"1"` {
		t.Errorf("read back: got %s tagged %s, want %s tagged \"1\"", shape(t, read), headers, shape(t, p))
	}
	if n := s.payments(t); n != 0 {
		t.Errorf("incoming payments applied by proposing: got %d, want 0", n)
	}
	var audited int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'receivables.receipt_proposal.propose'`, []any{s.Tenant.ID}, &audited)
	if audited != 4 {
		t.Errorf("audit records: got %d, want 4", audited)
	}
	for _, tc := range []struct {
		name, query string
		want        int
	}{
		{"all", "", 4}, {"the company's", "?legal_entity_id=" + s.DE.String(), 4}, {"a customer's", "?customer_id=" + s.customer.String(), 2},
		{"open", "?status=open", 4}, {"rejected", "?status=rejected", 0}, {"a page", "?page_size=3", 3},
		{"a receipt's", "?receipt_journal_entry_id=" + s.byRef.ID.String(), 1}, {"a receipt's without one", "?receipt_journal_entry_id=" + s.unexplained.ID.String(), 0},
	} {
		t.Run("list "+tc.name, func(t *testing.T) {
			page, _ := s.Must(200, "GET", "/v1/receipt-proposals"+tc.query, "", "")
			if got := len(items(t, page)); got != tc.want {
				t.Errorf("got %d proposals, want %d", got, tc.want)
			}
		})
	}
	// A second run leaves the open proposals as they are and makes none.
	again := s.propose(t, nil)
	if again["receipts"] != float64(5) || again["superseded"] != float64(0) || len(proposed(t, again)) != 0 {
		t.Errorf("a second run: got %v, want 5 receipts, nothing superseded, no proposal", again)
	}
}

// TestAcceptReceiptProposal: accepting applies the receipt to the
// proposal's items through the incoming payment's application, once; the
// proposal names the payment, and the receipt and the item are no longer
// open.
func TestAcceptReceiptProposal(t *testing.T) {
	s := proposalSetup(t)
	p := s.of(s.byRef)
	path := "/v1/receipt-proposals/" + fmt.Sprint(p["id"])
	s.Problem(428, "request.precondition_required", "POST", path+":acceptProposal", `{}`, "")
	s.Problem(412, "request.version_mismatch", "POST", path+":acceptProposal", `{}`, `"7"`)
	if got := s.Problem(422, "ledger.clearing_before_item", "POST", path+":acceptProposal", `{"posting_date": "2026-03-01"}`, `"1"`); field(got) != "posting_date" ||
		!strings.HasPrefix(fmt.Sprint(got["detail"]), "The receipt proposal was not applied. ") {
		t.Errorf("a posting date before the items': got %v, want posting_date named and the detail led", got)
	}
	got, headers := s.Must(200, "POST", path+":acceptProposal", `{"posting_date": "2026-03-25"}`, `"1"`)
	if got["status"] != "accepted" || got["version"] != float64(2) || headers != `"2"` || got["decided_by"] != s.Tenant.Human.ID.String() ||
		got["decided_at"] == nil {
		t.Fatalf("accepted: got %v tagged %s, want accepted at version 2 by the caller", got, headers)
	}
	payment, _ := s.Must(200, "GET", "/v1/incoming-payments/"+fmt.Sprint(got["incoming_payment_id"]), "", "")
	if payment["document_number"] != got["incoming_payment_number"] || payment["receipt_journal_entry_id"] != s.byRef.ID.String() ||
		payment["posting_date"] != "2026-03-25" || payment["customer_id"] != s.customer.String() || amount(t, payment, "amount") != "100.00 EUR" ||
		amount(t, payment, "difference") != "0.00 EUR" {
		t.Errorf("the incoming payment: got %v, want the receipt applied to the customer on 25 March without difference", payment)
	}
	if n := s.payments(t); n != 1 {
		t.Errorf("incoming payments: got %d, want 1", n)
	}
	if left, _ := s.receipts(t, ""); len(left) != 4 {
		t.Errorf("receipts still waiting: got %d, want 4", len(left))
	}
	s.Problem(409, "receivables.invalid_status", "POST", path+":acceptProposal", `{}`, `"2"`)
	s.Problem(409, "receivables.invalid_status", "POST", path+":rejectProposal", `{"reason": "Too late"}`, `"2"`)
	var audited int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'receivables.receipt_proposal.accept' AND object_id = $2`,
		[]any{s.Tenant.ID, p["id"]}, &audited)
	if audited != 1 {
		t.Errorf("audit records of the acceptance: got %d, want 1", audited)
	}
}

// TestRejectReceiptProposal: a rejection states its reason, posts
// nothing, and what was rejected is not proposed for the receipt again.
func TestRejectReceiptProposal(t *testing.T) {
	s := proposalSetup(t)
	p := s.of(s.byAmount)
	path := "/v1/receipt-proposals/" + fmt.Sprint(p["id"])
	if got := s.Problem(422, "receivables.proposal_reason_required", "POST", path+":rejectProposal", `{"reason": "  "}`, `"1"`); field(got) != "reason" {
		t.Errorf("a blank reason: field %v, want reason", field(got))
	}
	s.Problem(412, "request.version_mismatch", "POST", path+":rejectProposal", `{"reason": "Not theirs"}`, `"9"`)
	got, _ := s.Must(200, "POST", path+":rejectProposal", `{"reason": "Not theirs: a cash sale"}`, `"1"`)
	if got["status"] != "rejected" || got["decision_reason"] != "Not theirs: a cash sale" || got["incoming_payment_id"] != nil || got["version"] != float64(2) {
		t.Errorf("rejected: got %v, want rejected with the reason and no payment", got)
	}
	if n := s.payments(t); n != 0 {
		t.Errorf("incoming payments: got %d, want 0", n)
	}
	if again := s.propose(t, s.byAmount.ID); again["receipts"] != float64(1) || len(proposed(t, again)) != 0 {
		t.Errorf("proposing for the receipt again: got %v, want the rejected proposal not made again", again)
	}
	// Another open item of the amount changes what the rules find: nothing, two candidates.
	s.invoiced(t, s.contoso, "33.00", "2026-03-12")
	if again := s.propose(t, s.byAmount.ID); len(proposed(t, again)) != 0 {
		t.Errorf("two items of the amount: got %v, want no proposal", again)
	}
}

// TestReceiptProposalNotTheOnlyItem: an item an open proposal names is
// proposed for no second receipt, and it still counts when a rule asks
// for the only item of an amount: a second receipt of 33.00 with a
// second open item of 33.00 could pay either, so it gets no proposal.
func TestReceiptProposalNotTheOnlyItem(t *testing.T) {
	s := proposalSetup(t)
	s.invoiced(t, s.contoso, "33.00", "2026-03-14")
	second := s.received(t, 3300, "2026-03-25", said{text: "Cash deposit"})
	run := s.propose(t, nil)
	if got := proposed(t, run)[second.ID.String()]; got != nil || run["superseded"] != float64(0) {
		t.Errorf("got %s and %v superseded, want no proposal for the second receipt and the first one's kept", shape(t, got), run["superseded"])
	}
}

// TestReceiptProposalSuperseded: a receipt a person applies another way
// supersedes its open proposal at once; an open proposal whose item was
// cleared is refused on acceptance in the application's own words and
// superseded by the next run, which looks at the receipt afresh.
func TestReceiptProposalSuperseded(t *testing.T) {
	s := proposalSetup(t)
	byIBAN := s.of(s.byIBAN)
	s.Must(201, "POST", "/v1/incoming-payments", s.payment(s.contoso, s.byIBAN.ID, "2026-03-25", s.d), "")
	got, _ := s.Must(200, "GET", "/v1/receipt-proposals/"+fmt.Sprint(byIBAN["id"]), "", "")
	if got["status"] != "superseded" || got["incoming_payment_id"] != nil || got["decided_at"] == nil {
		t.Errorf("after the receipt was applied by hand: got %v, want superseded without a payment", got)
	}
	// Invoice B is paid by another receipt; the proposal naming B and C no longer holds.
	other := s.receipt(t, 4000, "2026-03-24")
	s.Must(201, "POST", "/v1/incoming-payments", s.payment(s.customer, other.ID, "2026-03-25", s.b), "")
	byName := s.of(s.byName)
	path := "/v1/receipt-proposals/" + fmt.Sprint(byName["id"])
	refused := s.Problem(409, "ledger.item_already_cleared", "POST", path+":acceptProposal", `{}`, `"1"`)
	if !strings.HasPrefix(fmt.Sprint(refused["detail"]), "The receipt proposal was not applied. ") || field(refused) != nil {
		t.Errorf("accepting an outdated proposal: got %v, want the detail led and no field of another request", refused)
	}
	run := s.propose(t, nil)
	if run["superseded"] != float64(1) || len(proposed(t, run)) != 0 {
		t.Errorf("the next run: got %v, want one proposal superseded and none made (60.00 is not the receipt)", run)
	}
	got, _ = s.Must(200, "GET", path, "", "")
	if got["status"] != "superseded" {
		t.Errorf("the outdated proposal: got %v, want superseded", got["status"])
	}
	// The receipt is looked at afresh: an invoice of 40.00 makes the customer's open items the receipt again.
	b2 := s.invoiced(t, s.customer, "40.00", "2026-03-13")
	fresh := proposed(t, s.propose(t, nil))[s.byName.ID.String()]
	if want := "payer_items medium open BP70000001 100.00 EUR [" + s.numberOf(t, s.c) + ":60.00 EUR " + s.numberOf(t, b2) + ":40.00 EUR]"; shape(t, fresh) != want {
		t.Errorf("proposed afresh: got %s, want %s", shape(t, fresh), want)
	}
}

// TestReceiptProposalRuleDetails: the oldest open invoices of the payer
// that add up; several invoices named in the text; a number inside a
// longer one names nothing; invoices of two customers named, or two
// customers of one name, leave the rule without an answer.
func TestReceiptProposalRuleDetails(t *testing.T) {
	e := setup(t)
	twin := e.partner(t, "BP70000004", "Twin Trading", "active", "customer")
	e.companyData(t, twin, "NT30")
	other := e.partner(t, "BP70000005", "twin trading", "active", "customer")
	e.companyData(t, other, "NT30")
	old1, old2 := e.invoiced(t, e.customer, "30.00", "2026-03-01"), e.invoiced(t, e.customer, "50.00", "2026-03-02")
	e.invoiced(t, e.customer, "70.00", "2026-03-03")
	t1, t2 := e.invoiced(t, twin, "11.00", "2026-03-04"), e.invoiced(t, twin, "12.00", "2026-03-05")
	o1 := e.invoiced(t, other, "500.00", "2026-03-06")
	oldest := e.received(t, 8000, "2026-03-20", said{text: "Transfer", name: "Northwind Traders"})
	several := e.received(t, 2300, "2026-03-21", said{text: e.numberOf(t, t1) + "/" + e.numberOf(t, t2)})
	inside := e.received(t, 1100, "2026-03-22", said{text: "REF9" + e.numberOf(t, t1) + "7"})
	twoCustomers := e.received(t, 51100, "2026-03-23", said{text: e.numberOf(t, t1) + " " + e.numberOf(t, o1)})
	twoNames := e.received(t, 50000, "2026-03-24", said{text: "Transfer", name: "Twin Trading"})
	got := proposed(t, e.propose(t, nil))
	for _, tc := range []struct {
		name  string
		entry ledger.Entry
		want  string
	}{
		{"the payer's oldest invoices", oldest, "payer_items medium open BP70000001 80.00 EUR [" + e.numberOf(t, old1) + ":30.00 EUR " + e.numberOf(t, old2) + ":50.00 EUR]"},
		{"several invoices named", several, "invoice_reference high open BP70000004 23.00 EUR [" + e.numberOf(t, t1) + ":11.00 EUR " + e.numberOf(t, t2) + ":12.00 EUR]"},
		{"a number inside a longer one, and its item taken", inside, "none"},
		{"invoices of two customers named", twoCustomers, "none"},
		{"two customers of the name: the amount alone", twoNames, "amount low open BP70000005 500.00 EUR [" + e.numberOf(t, o1) + ":500.00 EUR]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if s := shape(t, got[tc.entry.ID.String()]); s != tc.want {
				t.Errorf("got %s, want %s", s, tc.want)
			}
		})
	}
	if reason := fmt.Sprint(got[oldest.ID.String()]["reason"]); !strings.Contains(reason, "oldest open items by due date") {
		t.Errorf("the reason of the oldest items: got %s", reason)
	}
}

// TestReceiptProposalRefusals: who may propose, read and decide, and in
// which company; a receipt named must be waiting.
func TestReceiptProposalRefusals(t *testing.T) {
	s := proposalSetup(t)
	path := "/v1/receipt-proposals/" + fmt.Sprint(s.of(s.byRef)["id"])
	elsewhere := s.As(s.Reader(t, "us-only", s.US))
	elsewhere.Problem(404, "request.not_found", "GET", path, "", "")
	if got, _ := elsewhere.Must(200, "GET", "/v1/receipt-proposals", "", ""); len(items(t, got)) != 0 {
		t.Errorf("another company's list: got %v, want none", got["items"])
	}
	s.Problem(404, "request.not_found", "GET", "/v1/receipt-proposals/"+uuid.NewString(), "", "")
	s.Problem(404, "request.not_found", "POST", "/v1/receipt-proposals/"+uuid.NewString()+":acceptProposal", `{}`, `"1"`)
	s.Problem(404, "request.not_found", "POST", "/v1/receipt-proposals/"+uuid.NewString()+":rejectProposal", `{"reason": "No"}`, `"1"`)
	if p := s.Problem(422, "request.reference_not_found", "POST", "/v1/receipt-proposals", fmt.Sprintf(`{"legal_entity_id": %q}`, uuid.New()), ""); field(p) != "legal_entity_id" {
		t.Errorf("an unknown company: field %v, want legal_entity_id", field(p))
	}
	if p := s.Problem(422, "receivables.receipt_not_open", "POST", "/v1/receipt-proposals",
		fmt.Sprintf(`{"legal_entity_id": %q, "receipt_journal_entry_id": %q}`, s.DE, entryOf(t, s.a)), ""); field(p) != "receipt_journal_entry_id" {
		t.Errorf("an entry that is no receipt: field %v, want receipt_journal_entry_id", field(p))
	}
	s.Must(200, "POST", path+":acceptProposal", `{"posting_date": "2026-03-25"}`, `"1"`)
	s.Problem(409, "receivables.receipt_already_applied", "POST", "/v1/receipt-proposals",
		fmt.Sprintf(`{"legal_entity_id": %q, "receipt_journal_entry_id": %q}`, s.DE, s.byRef.ID), "")
	agent := s.As(s.Tenant.Agent)
	agent.Problem(403, "identity.agent_not_allowed", "POST", "/v1/receipt-proposals", fmt.Sprintf(`{"legal_entity_id": %q}`, s.DE), "")
	agent.Problem(403, "identity.agent_not_allowed", "POST", path+":acceptProposal", `{}`, `"2"`)
	agent.Problem(403, "identity.agent_not_allowed", "POST", path+":rejectProposal", `{"reason": "No"}`, `"2"`)
	none := fixture.New(t)
	none.Problem(403, "identity.permission_missing", "GET", "/v1/receipt-proposals", "", "")
	none.Problem(403, "identity.permission_missing", "POST", "/v1/receipt-proposals", fmt.Sprintf(`{"legal_entity_id": %q}`, s.DE), "")
}

// TestReceiptProposalDatabaseFailures: every database failure of the
// proposals' operations is reported, none hidden.
func TestReceiptProposalDatabaseFailures(t *testing.T) {
	s := proposalSetup(t)
	h := endpoints(t)
	open, decided := uuid.MustParse(fmt.Sprint(s.of(s.byAmount)["id"])), uuid.MustParse(fmt.Sprint(s.of(s.byIBAN)["id"]))
	// One proposal outdated and one receipt without a proposal, so a run supersedes and proposes.
	other := s.receipt(t, 4000, "2026-03-24")
	s.Must(201, "POST", "/v1/incoming-payments", s.payment(s.customer, other.ID, "2026-03-25", s.b), "")
	s.Must(200, "POST", "/v1/receipt-proposals/"+decided.String()+":rejectProposal", `{"reason": "No"}`, `"1"`)
	s.received(t, 7000, "2026-03-25", said{text: "Transfer", name: "Contoso GmbH"})
	calls := map[string]func(ctx context.Context) error{
		"propose": func(ctx context.Context) error {
			_, err := h.ProposeReceiptApplications(ctx, &gen.ReceiptProposalRunCreate{LegalEntityID: s.DE}, gen.ProposeReceiptApplicationsParams{})
			return err
		},
		"propose one": func(ctx context.Context) error {
			_, err := h.ProposeReceiptApplications(ctx, &gen.ReceiptProposalRunCreate{LegalEntityID: s.DE,
				ReceiptJournalEntryID: gen.NewOptUUID(s.unexplained.ID)}, gen.ProposeReceiptApplicationsParams{})
			return err
		},
		"accept": func(ctx context.Context) error {
			_, err := h.AcceptReceiptProposal(ctx, &gen.ReceiptProposalAccept{}, gen.AcceptReceiptProposalParams{ID: open, IfMatch: `"1"`})
			return err
		},
		"reject": func(ctx context.Context) error {
			_, err := h.RejectReceiptProposal(ctx, &gen.ReasonInput{Reason: "No"}, gen.RejectReceiptProposalParams{ID: open, IfMatch: `"1"`})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetReceiptProposal(ctx, gen.GetReceiptProposalParams{ID: decided})
			return err
		},
		"list": func(ctx context.Context) error {
			_, err := h.ListReceiptProposals(ctx, gen.ListReceiptProposalsParams{})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, s.Tenant, s.Tenant.Human, name, call)
		})
	}
}
