package e2e

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The receipt proposals (ADR-0063 As built V008 slice A; lane scrfin)
// against the real API, each form both ways: sent and read back on the
// page and through the API, and refused with the message at its field and
// what was typed kept.

// rcptProposals is the stack of a configured tenant whose approver
// applies incoming payments in company 2000: customer C4711's two
// invoices, of EUR 40.00 and 30.00, and two receipts that statement
// lines matched as incoming posted, each naming its invoice's reference
// in its remittance text; nothing is applied. proposed, the matching
// rules have run, through the API.
type rcptProposals struct {
	stack
	f        fixture.Env
	customer uuid.UUID
}

func newRcptProposals(t *testing.T, proposed bool) rcptProposals {
	t.Helper()
	f := fixture.NewWith(t, nil, withReceivables, append([]string{"tenancy.org.read", "partner.supplier.read", "receivables.invoice.read",
		"receivables.payment.apply", "ledger.entry.read", "ledger.entry.post"}, fixture.StatementPermissions...)...)
	objects := blobstore.Dir{Root: t.TempDir()}
	s := rcptProposals{f: f, customer: f.Customer(t, "C4711", "Northwind Traders")}
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, s.customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	invoice := func(ref, amount string) {
		f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-04-10", "posting_date": "2026-04-10",
			"currency": "EUR", "reference": %q, "lines": [{"account_id": %q, "partner_id": %q, "amount": {"amount": %q, "currency": "EUR"}},
			{"account_id": %q, "amount": {"amount": %q, "currency": "EUR"}}]}`, f.DE, ref, f.Account(t, "2000", "120000"), s.customer, amount,
			f.Account(t, "2000", "400000"), "-"+amount), "")
	}
	invoice("INV-2026-701", "40.00")
	invoice("INV-2026-702", "30.00")
	receipt := func(ref, seq, opening, closing, amount, names string) {
		statement := f.ImportStatement(t, objects, fixture.MT940(ref, seq, opening, "260416", closing, "260417",
			":61:2604170417C"+amount+"NTRFNONREF//"+ref+"\n:86:/NAME/CUSTOMER 4711/REMI/"+names+"\n"))[0]
		path := "/v1/bank-statements/" + statement.String()
		_, tag := f.Must(200, "GET", path, "", "")
		_, tag = f.Must(201, "POST", path+"/lines/1:match", `{"incoming": true, "reason": "Customer 4711 paid."}`, tag)
		f.Must(200, "POST", path+"/lines/1:post", `{}`, tag)
	}
	receipt("R1", "1", "0,00", "40,00", "40,00", "INV-2026-701")
	receipt("R2", "2", "40,00", "70,00", "30,00", "INV-2026-702")
	if proposed {
		f.Must(200, "POST", "/v1/receipt-proposals", fmt.Sprintf(`{"legal_entity_id": %q}`, f.DE), "")
	}
	s.stack = stackWith(t, f.Tenant, f.Approver, func(cfg *app.Config) { cfg.Objects = objects })
	return s
}

// proposals are the company's proposals as the API lists them.
func (s rcptProposals) proposals(t *testing.T) []map[string]any {
	t.Helper()
	return apiItems(t, s.stack, s.f.Tenant.Human, "/v1/receipt-proposals?page_size=100&legal_entity_id="+s.f.DE.String())
}

// held is how many of the company's proposals the API holds in each
// status.
func (s rcptProposals) held(t *testing.T) string {
	t.Helper()
	n := map[string]int{}
	for _, p := range s.proposals(t) {
		n[fmt.Sprint(p["status"])]++
	}
	return fmt.Sprintf("open %d accepted %d rejected %d", n["open"], n["accepted"], n["rejected"])
}

// of is the proposal for the receipt of the amount.
func (s rcptProposals) of(t *testing.T, amount string) map[string]any {
	t.Helper()
	for _, p := range s.proposals(t) {
		if p["amount"].(map[string]any)["amount"] == amount {
			return p
		}
	}
	t.Fatalf("no proposal for a receipt of %s", amount)
	return nil
}

// TestRoundTripsOfReceiptProposals: the matching rules run from the
// proposals' list (refused first without a company) and propose each
// receipt's invoice by the reference its payment names; the receipts to
// apply and the form applying one link the receipt's proposal; the first
// proposal is accepted on a date (refused first for a date that is none),
// which applies the receipt: the API names its incoming payment; the
// second is rejected with a reason (refused first without one), and its
// receipt still waits.
func TestRoundTripsOfReceiptProposals(t *testing.T) {
	endToEnd(t)
	s := newRcptProposals(t, false)
	v := visiting(t, s.stack)
	company := s.f.DE.String()
	list := func(status string) string {
		return ui.ReceiptProposalsFor(url.Values{ui.FieldCompany: {company}, ui.FieldStatus: {status}})
	}
	roundTrip(t, v, trip{route: "POST /receipt-proposals/propose", page: ui.ReceiptProposalsPath, form: "receipt-proposals-run",
		wrong: map[string]string{ui.FieldCompany: ""}, field: ui.FieldCompany, right: map[string]string{ui.FieldCompany: company},
		read: s.held, want: "open 2 accepted 0 rejected 0", answered: true,
		done: "The matching rules ran", shown: []string{"Receipts looked at: 2. Proposals made: 2.", "Northwind Traders"},
		list: list("open"), listed: []string{"40.00", "30.00", "Rule: invoice named in the payment's text", "High"}})
	first, second := s.of(t, "40.00"), s.of(t, "30.00")
	page := ui.ReceiptProposalPath(fmt.Sprint(first["id"]))
	waiting := v.get(ui.UnappliedArReceiptsFor(url.Values{ui.FieldCompany: {company}}))
	shows(t, waiting, "Open proposal", "Propose matches")
	if !strings.Contains(waiting.body, `href="`+page+`"`) {
		t.Errorf("the receipts to apply: got no link to the receipt's proposal %s", page)
	}
	applying := v.get(ui.NewArReceiptFor(url.Values{ui.FieldCompany: {company}, ui.FieldArReceipt: {fmt.Sprint(first["receipt_journal_entry_id"])},
		ui.FieldArReceiptDay: {"2026-04-17"}}))
	shows(t, applying, "This receipt has an open proposal")
	if !strings.Contains(applying.body, `href="`+page+`"`) {
		t.Errorf("the form applying the receipt: got no link to its proposal %s", page)
	}
	open := v.get(page)
	item := first["items"].([]any)[0].(map[string]any)
	shows(t, open, "Accepting applies the receipt", fmt.Sprint(item["journal_entry_number"]), "40.00 EUR", fmt.Sprint(first["reason"]))
	for what, id := range map[string]any{"its receipt's entry": first["receipt_journal_entry_id"], "its invoice's entry": item["journal_entry_id"]} {
		if !strings.Contains(open.body, fmt.Sprintf(`href="%s/%v"`, ui.EntriesPath, id)) {
			t.Errorf("the proposal: got no link to %s", what)
		}
	}
	roundTrip(t, v, trip{route: "POST /receipt-proposals/{id}/accept", page: page, form: "receipt-proposal-accept",
		wrong: map[string]string{ui.FieldPostingDate: "20.04.2026"}, field: ui.FieldPostingDate, right: map[string]string{ui.FieldPostingDate: "2026-04-20"},
		read: s.held, want: "open 1 accepted 1 rejected 0",
		done: "The proposal is accepted and the receipt applied.", shown: []string{"Accepted", "Incoming payment"},
		list: list("accepted"), listed: []string{"Accepted", "40.00"}})
	payment := fmt.Sprint(s.of(t, "40.00")["incoming_payment_id"])
	if got, want := apiFields(t, s.stack, s.f.Tenant.Human, "/v1/incoming-payments/"+payment, "status", "posting_date"), "status=applied posting_date=2026-04-20"; got != want {
		t.Errorf("the accepted proposal's incoming payment: the API holds %q, want %q", got, want)
	}
	if !strings.Contains(v.get(page).body, `href="`+ui.ArReceiptPath(payment)+`"`) {
		t.Error("the accepted proposal: got no link to its incoming payment")
	}
	roundTrip(t, v, trip{route: "POST /receipt-proposals/{id}/reject", page: ui.ReceiptProposalPath(fmt.Sprint(second["id"])), form: "receipt-proposal-reject",
		wrong: map[string]string{ui.FieldComment: ""}, field: ui.FieldComment, right: map[string]string{ui.FieldComment: "Paid by another customer."},
		read: s.held, want: "open 0 accepted 1 rejected 1",
		done: "The proposal is rejected.", shown: []string{"Rejected", "Paid by another customer."},
		list: list("rejected"), listed: []string{"Rejected", "30.00"}})
	if left := apiItems(t, s.stack, s.f.Tenant.Human, "/v1/unapplied-receipts?legal_entity_id="+company); len(left) != 1 {
		t.Errorf("after both decisions: %d receipts wait, want the rejected proposal's alone", len(left))
	}
}

// TestReceiptProposalsInTheBrowser: the proposals' list by status, an
// open proposal with its decisions, and the receipts' pages that link it,
// in English, French and the right-to-left pseudo-locale.
func TestReceiptProposalsInTheBrowser(t *testing.T) {
	s := newRcptProposals(t, true)
	company := s.f.DE.String()
	p := s.of(t, "40.00")
	checkScrfinPages(t, s.stack, []string{ui.ReceiptProposalsPath, ui.ReceiptProposalsFor(url.Values{ui.FieldCompany: {company}, ui.FieldStatus: {"all"}}),
		ui.ReceiptProposalPath(fmt.Sprint(p["id"])), ui.UnappliedArReceiptsFor(url.Values{ui.FieldCompany: {company}}),
		ui.NewArReceiptFor(url.Values{ui.FieldCompany: {company}, ui.FieldArReceipt: {fmt.Sprint(p["receipt_journal_entry_id"])},
			ui.FieldArReceiptDay: {"2026-04-17"}})},
		[]lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}
