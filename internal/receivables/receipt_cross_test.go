package receivables_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// Batch 149's cross checks of receipt proposals (V008 slice A) against
// billing to a payer (ADR-0067 As built V251 billing, batch 146) and
// against collections' dunning blocks and dispute cases (ADR-0065), and
// batch 150's of the assistant's proposals against billing to a payer.

// TestReceiptProposalNamesThePayer (batch 149: V008 × V251 billing): an
// invoice billed to a payer other than the party sold to is the payer's
// open item, so the rules propose the payer and its item, whether the
// remittance text names the invoice or the payment came from the payer's
// bank account; the party sold to, which owes nothing, is never the
// proposal's customer. Accepting applies the receipt to the payer.
func TestReceiptProposalNamesThePayer(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	payer := e.partner(t, "BP70000009", "Northwind Holdings", "active", "customer")
	e.companyData(t, payer, "NT30")
	e.BankAccount(t, payer, "DE89370400440532013000", "Northwind Holdings")
	day := date(t, "2026-03-10")
	billed := func(amount string) ledger.Entry {
		return e.committed(t, func(ctx context.Context) (ledger.Entry, error) {
			v, err := h.CreateInvoice(ctx, receivables.Input{LegalEntityID: e.DE, CustomerID: payer, SoldToID: &e.customer, InvoiceDate: day,
				Currency: "EUR", Items: []receivables.ItemInput{{AccountID: e.revenue, Net: receivables.Amount{Value: amount, Currency: "EUR"}}},
				Source: &receivables.Source{ID: uuid.Must(uuid.NewV7()), Number: "BD100251"}})
			if err != nil {
				return ledger.Entry{}, err
			}
			if v, err = h.PostInvoice(ctx, v.ID, func(int32) error { return nil }, &day); err != nil {
				return ledger.Entry{}, err
			}
			return ledger.Entry{ID: *v.EntryID}, nil
		})
	}
	first, second := billed("10.00"), billed("25.00")
	a, b := e.numberOf(t, itemRef(first.ID, 1)), e.numberOf(t, itemRef(second.ID, 1))
	// The party sold to pays the first from its own account, naming the invoice; the payer pays the second, naming nothing.
	byRef := e.received(t, 1000, "2026-03-20", said{text: "SEPA credit", remittance: "Invoice " + a, name: "Northwind Traders"})
	byIBAN := e.received(t, 2500, "2026-03-21", said{text: "SEPA credit", iban: "DE89370400440532013000"})
	got := proposed(t, e.propose(t, nil))
	for _, tc := range []struct {
		name  string
		entry ledger.Entry
		want  string
	}{
		{"named by the remittance, paid by the party sold to", byRef, "invoice_reference high open BP70000009 10.00 EUR [" + a + ":10.00 EUR]"},
		{"paid from the payer's account", byIBAN, "payer_amount medium open BP70000009 25.00 EUR [" + b + ":25.00 EUR]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := shape(t, got[tc.entry.ID.String()]); got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
	p := got[byIBAN.ID.String()]
	if p["customer_id"] != payer.String() {
		t.Errorf("the proposal's customer: got %v, want the payer %s", p["customer_id"], payer)
	}
	if p["customer_name"] != "Northwind Holdings" {
		t.Errorf("the proposal's customer name: got %v, want Northwind Holdings", p["customer_name"])
	}
	accepted, _ := e.Must(200, "POST", "/v1/receipt-proposals/"+fmt.Sprint(p["id"])+":acceptProposal", `{"posting_date": "2026-03-25"}`, `"1"`)
	payment, _ := e.Must(200, "GET", "/v1/incoming-payments/"+fmt.Sprint(accepted["incoming_payment_id"]), "", "")
	if payment["customer_id"] != payer.String() {
		t.Errorf("the incoming payment's customer: got %v, want the payer %s", payment["customer_id"], payer)
	}
	if got := amount(t, payment, "amount"); got != "25.00 EUR" {
		t.Errorf("the incoming payment's amount: got %s, want 25.00 EUR", got)
	}
	if got := amount(t, payment, "difference"); got != "0.00 EUR" {
		t.Errorf("the incoming payment's difference: got %s, want 0.00 EUR", got)
	}
}

// TestReceiptMatchNamesThePayer (batch 150: V008's assistant × V251
// billing, batch 146): an invoice billed to a payer other than the party
// sold to is the payer's open item. The receipt matching agent reads it
// among a waiting receipt's candidates under the payer, proposes it for
// the payer, and is refused for the party sold to, which owes nothing; a
// person accepts the proposal, which applies the receipt to the payer.
func TestReceiptMatchNamesThePayer(t *testing.T) {
	s := matchSetup(t)
	h := endpoints(t)
	payer := s.partner(t, "BP70000009", "Northwind Holdings", "active", "customer")
	s.companyData(t, payer, "NT30")
	day := date(t, "2026-03-12")
	billed := func(amount string) string {
		entry := s.committed(t, func(ctx context.Context) (ledger.Entry, error) {
			v, err := h.CreateInvoice(ctx, receivables.Input{LegalEntityID: s.DE, CustomerID: payer, SoldToID: &s.customer, InvoiceDate: day,
				Currency: "EUR", Items: []receivables.ItemInput{{AccountID: s.revenue, Net: receivables.Amount{Value: amount, Currency: "EUR"}}},
				Source: &receivables.Source{ID: uuid.Must(uuid.NewV7()), Number: "BD100251"}})
			if err != nil {
				return ledger.Entry{}, err
			}
			if v, err = h.PostInvoice(ctx, v.ID, func(int32) error { return nil }, &day); err != nil {
				return ledger.Entry{}, err
			}
			return ledger.Entry{ID: *v.EntryID}, nil
		})
		return itemRef(entry.ID, 1)
	}
	first, second := billed("70.00"), billed("45.00")
	// 115.00 from an account no customer has, naming nothing a rule reads.
	receipt := s.received(t, 11500, "2026-03-22", said{text: "SEPA credit", remittance: "Holdings, two invoices of March"})
	got := s.candidates(t, receipt.ID)
	if got["state"] != "unmatched" {
		t.Fatalf("the receipt: got state %v, want unmatched", got["state"])
	}
	owners := map[string]string{}
	for _, raw := range got["open_items"].([]any) {
		it, _ := raw.(map[string]any)
		owners[fmt.Sprint(it["journal_entry_number"])] = fmt.Sprint(it["customer_number"], " ", it["customer_name"])
	}
	for _, item := range []string{first, second} {
		if owner := owners[s.numberOf(t, item)]; owner != "BP70000009 Northwind Holdings" {
			t.Errorf("the candidate %s: got customer %q, want the payer, BP70000009 Northwind Holdings", s.numberOf(t, item), owner)
		}
	}
	path := "/v1/unapplied-receipts/" + receipt.ID.String() + "/proposals"
	refused := s.agent.Problem(422, "receivables.proposal_item_not_open", "POST", path, s.match(s.session, s.customer, first, second), "")
	errs, _ := refused["errors"].([]any)
	if len(errs) == 0 {
		t.Fatalf("proposed for the party sold to: got %v, want a field error naming items[0]", refused)
	}
	if first, _ := errs[0].(map[string]any); first["field"] != "items[0]" {
		t.Errorf("proposed for the party sold to: got field error %v, want items[0]", first)
	}
	p, _ := s.agent.Must(201, "POST", path, s.match(s.session, payer, first, second), "")
	if p["customer_id"] != payer.String() {
		t.Errorf("the proposal's customer: got %v, want the payer %s", p["customer_id"], payer)
	}
	if p["customer_name"] != "Northwind Holdings" {
		t.Errorf("the proposal's customer name: got %v, want Northwind Holdings", p["customer_name"])
	}
	accepted, _ := s.Must(200, "POST", "/v1/receipt-proposals/"+fmt.Sprint(p["id"])+":acceptProposal", `{"posting_date": "2026-03-25"}`, `"1"`)
	payment, _ := s.Must(200, "GET", "/v1/incoming-payments/"+fmt.Sprint(accepted["incoming_payment_id"]), "", "")
	if payment["customer_id"] != payer.String() {
		t.Errorf("the incoming payment's customer: got %v, want the payer %s", payment["customer_id"], payer)
	}
	if got := amount(t, payment, "amount"); got != "115.00 EUR" {
		t.Errorf("the incoming payment's amount: got %s, want 115.00 EUR", got)
	}
}

// TestReceiptProposalOnABlockedOrDisputedItem (batch 149: V008 ×
// collections' dunning block and dispute case): a dunning block and an
// open dispute case hold an item back from dunning, not from payment:
// the rules propose the item as any other and accepting applies the
// receipt, as applying it by hand does. The block and the case are
// collections' records and stay as they were: the case is still open on
// the item the payment cleared, for its owner to close.
func TestReceiptProposalOnABlockedOrDisputedItem(t *testing.T) {
	f := fixture.NewWith(t, nil, outputCodes(""), append([]string{"collections.dunning.block", "collections.dunning.read", "collections.dispute.read",
		"collections.dispute.write"}, perms...)...)
	e := env{Env: f, revenue: f.Account(t, "2000", "400000"), other: f.Account(t, "2000", "530000"), receivable: f.Account(t, "2000", "120000"),
		tax: f.Account(t, "2000", "230000"), bank: f.Account(t, "2000", "102000"), incoming: f.Account(t, "2000", "103000")}
	e.customer = e.partner(t, "BP70000001", "Northwind Traders", "active", "customer")
	e.companyData(t, e.customer, "NT30")
	blocked, disputed := e.invoiced(t, e.customer, "100.00", "2026-03-10"), e.invoiced(t, e.customer, "40.00", "2026-03-11")
	block, _ := e.Must(201, "POST", "/v1/dunning-blocks", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "fiscal_year": 2026,
		"journal_entry_id": %q, "line_no": 1, "reason": "Payment plan agreed", "valid_to": "2099-12-31"}`, e.DE, e.customer, entryOf(t, blocked)), "")
	dispute, _ := e.Must(201, "POST", "/v1/dispute-cases", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "journal_entry_id": %q, "line_no": 1,
		"disputed_amount": {"amount": "40.00", "currency": "EUR"}, "reason": "Priced above the quotation"}`, e.DE, entryOf(t, disputed)), "")
	// Each is proposed and accepted in turn, outside subtests: the checks after depend on both.
	for _, c := range []struct {
		name, item string
		cents      int64
		day, want  string
	}{
		{"blocked for dunning", blocked, 10000, "2026-03-20", "100.00 EUR"},
		{"in dispute", disputed, 4000, "2026-03-21", "40.00 EUR"},
	} {
		number := e.numberOf(t, c.item)
		receipt := e.received(t, c.cents, c.day, said{text: "SEPA credit", remittance: "Invoice " + number})
		p := proposed(t, e.propose(t, receipt.ID))[receipt.ID.String()]
		if got, want := shape(t, p), "invoice_reference high open BP70000001 "+c.want+" ["+number+":"+c.want+"]"; got != want {
			t.Fatalf("%s, proposed: got %s, want %s", c.name, got, want)
		}
		accepted, _ := e.Must(200, "POST", "/v1/receipt-proposals/"+fmt.Sprint(p["id"])+":acceptProposal", `{"posting_date": "2026-03-25"}`, `"1"`)
		if accepted["status"] != "accepted" {
			t.Errorf("%s, accepted: got status %v, want accepted", c.name, accepted["status"])
		}
		if accepted["incoming_payment_id"] == nil {
			t.Errorf("%s, accepted: got no incoming payment, want the receipt applied", c.name)
		}
	}
	if left, _ := e.receipts(t, ""); len(left) != 0 {
		t.Errorf("receipts still waiting: got %d, want none", len(left))
	}
	if open, _ := e.Must(200, "GET", "/v1/open-items?legal_entity_id="+e.DE.String()+"&partner_id="+e.customer.String(), "", ""); len(items(t, open)) != 0 {
		t.Errorf("the customer's open items: got %v, want none", items(t, open))
	}
	if c, _ := e.Must(200, "GET", "/v1/dispute-cases/"+apitest.String(t, dispute, "id"), "", ""); c["status"] != "open" {
		t.Errorf("the dispute case after its item was paid: got %v, want it still open", c["status"])
	}
	if b, _ := e.Must(200, "GET", "/v1/dunning-blocks/"+apitest.String(t, block, "id"), "", ""); b["released_at"] != nil {
		t.Errorf("the dunning block after its item was paid: got released at %v, want it as placed", b["released_at"])
	}
}
