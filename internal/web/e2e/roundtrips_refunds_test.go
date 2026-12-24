package e2e

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Batch 142's forms (lane scr142): a credit's refund asked for on a
// posted credit memo and on an incoming payment's credit on account, a
// refund cancelled, a dispute case opened on what a payment paid short,
// and a lease modified.

// withRefunds gives company 2000 the customer_refund number range (RF)
// of each of the fixture's years, each year's numbers its own
// (config.RangeRepeats).
func withRefunds(doc *config.Config) {
	for i, y := range fixture.Years() {
		first := int64(1 + i*100000)
		doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "customer_refund", FiscalYear: y, Prefix: "RF",
			First: first, Last: first + 99999})
	}
}

// refundsHeld are the tenant's refunds as the API holds them: status,
// amount and why cancelled.
func refundsHeld(t *testing.T, s stack, who pgtest.Actor) string {
	t.Helper()
	var out []string
	for _, f := range apiItems(t, s, who, "/v1/customer-refunds?page_size=100") {
		a, _ := f["amount"].(map[string]any) // a refund holds its amount
		out = append(out, fmt.Sprintf("%v %v for %v", f["status"], a["amount"], f["cancel_reason"]))
	}
	return fmt.Sprint(out)
}

// TestRoundTripsOfCustomerRefunds: a posted credit memo of EUR 25.00
// refunded from its page (a button), and that refund cancelled with its
// reason (refused first without one).
func TestRoundTripsOfCustomerRefunds(t *testing.T) {
	endToEnd(t)
	f := fixture.NewWith(t, nil, func(doc *config.Config) { withCollections(doc); withRefunds(doc) }, "tenancy.org.read",
		"receivables.invoice.read", "receivables.invoice.write", "receivables.invoice.post", "receivables.refund.request", "ledger.entry.read")
	customer := f.Customer(t, "BP70000001", "Southwind")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
			created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	memo, tag := f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "kind": "credit_memo",
		"invoice_date": "2026-04-01", "currency": "EUR", "items": [{"account_id": %q, "net_amount": {"amount": "25.00", "currency": "EUR"}}]}`,
		f.DE, customer, f.Account(t, "2000", "400000")), "")
	id := memo["id"].(string)
	f.Must(200, "POST", "/v1/customer-invoices/"+id+":post", `{"posting_date": "2026-04-01"}`, tag)
	s := stackWith(t, f.Tenant, f.Person(t, "controller"), nil)
	who := f.Tenant.Human
	v := visiting(t, s)
	number := documentNumber(t, s, who, "/v1/customer-invoices/"+id)
	held := func(t *testing.T) string { t.Helper(); return refundsHeld(t, s, who) }
	roundTrip(t, v, trip{route: "POST /customer-invoices/{id}/refund", page: "/customer-invoices/" + id, form: "arinvoice-refund",
		read: held, want: "[requested 25.00 for <nil>]", done: "The refund is requested",
		shown: []string{number, "25.00"}, list: "/customer-refunds?status=requested", listed: []string{number}})

	refunds := apiItems(t, s, who, "/v1/customer-refunds")
	if len(refunds) != 1 {
		t.Fatalf("the refunds: got %d, want 1", len(refunds))
	}
	refund := "/customer-refunds/" + fmt.Sprint(refunds[0]["id"])
	roundTrip(t, v, trip{route: "POST /customer-refunds/{id}/cancel", page: refund, form: "refund-cancel",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Southwind keeps the credit"},
		read: held, want: "[cancelled 25.00 for Southwind keeps the credit]", done: "The refund is cancelled",
		shown: []string{"Southwind keeps the credit"}, list: "/customer-refunds?status=cancelled", listed: []string{number}})
}

// TestRoundTripsOfAPaymentsCredit: a receipt left wholly on account,
// refunded from the payment's page (a button); and the waiting receipt
// of 40.00 applied to an invoice of 50.00 leaving a residual of 10.00,
// on which a dispute case is opened from the payment's page (refused
// first without a reason).
func TestRoundTripsOfAPaymentsCredit(t *testing.T) {
	endToEnd(t)
	s := newArReceipts(t)
	who := s.ten.Human
	for _, p := range []string{"receivables.refund.request", "collections.dispute.write", "collections.dispute.read"} {
		s.f.Tenant.Grant(t, p, who, s.f.Approver)
	}
	path := "/v1/incoming-payments/" + s.payment.String()
	_, first := apiRead(t, s.stack, who, path)
	apiSend(t, s.stack, who, 200, path+":reset", `{"reason": "Applied to the wrong invoice."}`, versionOf(t, s.stack, who, path))
	onAccount := apiSend(t, s.stack, who, 201, "/v1/incoming-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q,
		"receipt_journal_entry_id": %q, "on_account": true, "items": []}`, s.f.DE, s.customer, first["receipt_journal_entry_id"]), "")
	v := visiting(t, s.stack)
	held := func(t *testing.T) string { t.Helper(); return refundsHeld(t, s.stack, who) }
	roundTrip(t, v, trip{route: "POST /receipts/{id}/refund", page: fmt.Sprint("/receipts/", onAccount["id"]), form: "arreceipt-refund",
		read: held, want: "[requested 40.00 for <nil>]", done: "The refund is requested",
		shown: []string{"Northwind Traders", "40.00"}, list: "/customer-refunds", listed: []string{"Northwind Traders", "40.00"}})

	invoice := apiSend(t, s.stack, who, 201, "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-04-12",
		"posting_date": "2026-04-12", "currency": "EUR", "reference": "AR-2026-120", "lines": [{"account_id": %q, "partner_id": %q,
		"amount": {"amount": "50.00", "currency": "EUR"}}, {"account_id": %q, "amount": {"amount": "-50.00", "currency": "EUR"}}]}`,
		s.f.DE, s.f.Account(t, "2000", "120000"), s.customer, s.f.Account(t, "2000", "400000")), "")
	short := apiSend(t, s.stack, who, 201, "/v1/incoming-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q,
		"receipt_journal_entry_id": %q, "items": [{"fiscal_year": 2026, "journal_entry_id": %q, "line_no": 1,
		"residual": {"amount": {"amount": "10.00", "currency": "EUR"}, "reason": "short_payment"}}]}`, s.f.DE, s.customer, s.receipt, invoice["id"]), "")
	cases := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, who, "/v1/dispute-cases?page_size=100") {
			a, _ := c["disputed_amount"].(map[string]any) // a case holds what it disputes
			out = append(out, fmt.Sprintf("%v %v: %v", c["status"], a["amount"], c["reason"]))
		}
		return fmt.Sprint(out)
	}
	reason := "Southwind says 40.00 was the agreed price"
	roundTrip(t, v, trip{route: "POST /receipts/{id}/dispute", page: fmt.Sprint("/receipts/", short["id"]), form: "arreceipt-dispute",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": reason},
		read: cases, want: "[open 10.00: " + reason + "]", done: "The case is opened on what the payment paid short.",
		shown: []string{reason, "10.00"}, list: "/disputes", listed: []string{"10.00"}})
}

// TestRoundTripsOfALeaseModification: the active contract's term
// extended to 48 months from March at a revised rate (refused first for
// a payment that is no amount).
func TestRoundTripsOfALeaseModification(t *testing.T) {
	endToEnd(t)
	s := newLeases(t)
	who := s.ten.Human
	s.ten.Grant(t, "leases.contract.modify", who)
	v := visiting(t, s.stack)
	id := uuid.MustParse(s.active[len("/leases/"):])
	mods := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, fmt.Sprintf("/v1/lease-contracts/%s/modifications", id), "kind", "term_months_before", "term_months_after")
	}
	roundTrip(t, v, trip{route: "POST /leases/{id}/modify", page: s.active + "/modify", form: "lease-modify",
		wrong: map[string]string{"kind": "modification", "effective_date": "2026-02-15", "changes_from": "2026-03-01", "term_months": "48",
			"payment_amount": "a little more", "annual_discount_rate_percent": "6.5", "reason": "Extended to four years"},
		field: "payment_amount", right: map[string]string{"payment_amount": ""},
		read: mods, want: "kind=modification term_months_before=36 term_months_after=48", done: "The lease is remeasured and the change is posted.",
		shown: []string{"Extended to four years", "36 to 48"}, list: s.active + "/modifications", listed: []string{"36 to 48"}})
}
