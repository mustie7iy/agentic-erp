package leases_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// byRun is the lease with its payments posted by the lease run (ADR-0073
// §13).
func (e env) byRun(t *testing.T, l lease) string {
	t.Helper()
	got, _ := e.Must(201, "POST", contracts, e.body(t, l, map[string]any{"payment_posting": "run"}), "")
	id := got["id"].(string)
	e.Must(200, "POST", contracts+"/"+id+":activate", "", `"1"`)
	return id
}

// paymentEntry is the entry's lines as "account amount date partner", by
// account number, partner "lessor" for the fixture's supplier and "-" for
// none, with its document type and reference first.
func (e env) paymentEntry(t *testing.T, entry any) string {
	t.Helper()
	var head string
	var lines []string
	pgtest.Scan(t, `SELECT j.document_type || ' ' || j.reference || ' ' || j.source_context, array_agg(a.number || ' ' || l.amount_tc::text || ' ' ||
			l.posting_date::text || ' ' || CASE WHEN l.partner_id IS NULL THEN '-' WHEN l.partner_id = $3 THEN 'lessor' ELSE 'other' END ORDER BY a.number)
		FROM ledger.journal_entry j JOIN ledger.journal_line l ON l.tenant_id = j.tenant_id AND l.journal_entry_id = j.id
		JOIN ledger.gl_account a ON a.id = l.account_id
		JOIN ledger.ledger g ON g.id = l.ledger_id AND g.is_leading
		WHERE j.tenant_id = $1 AND j.id = $2 GROUP BY j.document_type, j.reference, j.source_context`,
		[]any{e.Tenant.ID, entry, e.Supplier}, &head, &lines)
	return head + ": " + strings.Join(lines, ", ")
}

// supplierAccount is the number of the fixture supplier's reconciliation
// account in company 2000.
func (e env) supplierAccount(t *testing.T) string {
	t.Helper()
	var number string
	pgtest.Scan(t, `SELECT a.number FROM partner.supplier_company s JOIN ledger.gl_account a ON a.id = s.reconciliation_account_id
		WHERE s.tenant_id = $1 AND s.partner_id = $2 AND s.legal_entity_id = $3`, []any{e.Tenant.ID, e.Supplier, e.DE}, &number)
	return number
}

// TestRunPostsPayments (V102; ADR-0073 §13): a contract whose payments the
// run posts has, in January's run, its payment due on 1 January posted as
// the lessor's open item: one entry of type KR dated that day, the lease
// liability debited and the lessor's reconciliation account credited, the
// item due that day with no discount, which the ledger offers a payment
// run. The interest and depreciation post as before; a contract whose
// payments the lessor's invoice posts posts no payment. The run, its
// audit record, its event and the contract's payments say what was posted.
func TestRunPostsPayments(t *testing.T) {
	e := setup(t)
	id := e.byRun(t, office)
	e.active(t, office) // the lessor's invoice posts its payments
	run, _ := e.Must(201, "POST", runs, e.runBody(2026, 1), "")
	fields(t, run, map[string]any{"contract_count": float64(2), "posting_count": float64(2), "payment_count": float64(1)})
	if got := amount(t, run, "payment_amount"); got != "1000.00 EUR" {
		t.Errorf("run's payments: got %s, want 1000.00 EUR", got)
	}
	payments := rows(t, run, "payments")
	if len(payments) != 1 {
		t.Fatalf("payment postings: got %d, want 1", len(payments))
	}
	p := payments[0]
	fields(t, p, map[string]any{"lease_contract_id": id, "lessor_id": e.Supplier.String(), "first_payment_no": float64(1), "last_payment_no": float64(1),
		"posting_date": "2026-01-01", "journal_entry_year": float64(2026)})
	for _, f := range []string{"document_number", "lessor_number", "lessor_name", "journal_entry_number"} {
		if p[f] == nil || p[f] == "" {
			t.Errorf("payment posting's %s: got %v, want one", f, p[f])
		}
	}
	want := fmt.Sprintf("KR %s leases: %s -100000 2026-01-01 lessor, 260000 100000 2026-01-01 -", p["document_number"], e.supplierAccount(t))
	if got := e.paymentEntry(t, p["journal_entry_id"]); got != want {
		t.Errorf("payment entry: got %s, want %s", got, want)
	}
	var terms string
	pgtest.Scan(t, `SELECT t.payment_term_code || ' ' || t.baseline_date::text || ' ' || t.net_days::text || ' ' || (t.discount_days IS NULL)::text
		FROM ledger.open_item_terms t WHERE t.tenant_id = $1 AND t.journal_entry_id = $2`, []any{e.Tenant.ID, p["journal_entry_id"]}, &terms)
	if terms != "LEASE 2026-01-01 0 true" {
		t.Errorf("the open item's terms: got %s, want LEASE 2026-01-01 0 true", terms)
	}
	payable(t, e, p["journal_entry_id"].(string))
	read, _ := e.Must(200, "GET", runs+"/"+run["id"].(string), "", "")
	if a, b := mustJSON(t, read), mustJSON(t, run); a != b {
		t.Errorf("run read back: got %s, want %s", a, b)
	}
	contract, _ := e.Must(200, "GET", contracts+"/"+id, "", "")
	if got := contract["payment_posting"]; got != "run" {
		t.Errorf("contract's payment posting: got %v, want run", got)
	}
	paid := rows(t, contract, "payments")
	posting, _ := paid[0]["posting"].(map[string]any)
	if posting == nil || posting["lease_run_id"] != run["id"] || posting["journal_entry_id"] != p["journal_entry_id"] {
		t.Errorf("payment 1's posting: got %v, want the run %v and its entry", paid[0]["posting"], run["id"])
	}
	if paid[1]["posting"] != nil {
		t.Errorf("payment 2's posting: got %v, want none", paid[1]["posting"])
	}
	runPaymentRecords(t, e, run)
}

// payable checks that the ledger offers the payment entry's lessor item to
// a payment run on 1 January: due that day, 1,000.00 owed.
func payable(t *testing.T, e env, entry string) {
	t.Helper()
	var items []ledger.PayableItem
	if err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		items, err = ledger.OpenItems{}.Payable(ctx, e.DE, "EUR", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		if it.EntryID.String() == entry {
			got = append(got, fmt.Sprint(it.PartnerID == e.Supplier, " ", int64(it.Amount), " ", it.DueDate(30).Format(time.DateOnly)))
		}
	}
	if want := "true -100000 2026-01-01"; strings.Join(got, ", ") != want {
		t.Errorf("payable items of the entry: got %v, want %s", got, want)
	}
}

// runPaymentRecords checks the run's LeaseRunPosted and audit record name
// its payments.
func runPaymentRecords(t *testing.T, e env, run map[string]any) {
	t.Helper()
	for _, p := range apitest.Published(t, e.Tenant, outbox.Event{Context: "leases", Name: "lease_run_posted"}) {
		if p["lease_run_id"] == run["id"] {
			if got := fmt.Sprint(p["payment_count"], " ", amount(t, p, "payment_amount")); got != "1 1000.00 EUR" {
				t.Errorf("event's payments: got %s, want 1 1000.00 EUR", got)
			}
		}
	}
	var detail string
	pgtest.Scan(t, `SELECT detail->>'payment_amount' || ' ' || (detail->'payments'->0->>'first_payment_no') FROM audit.audit_event
		WHERE tenant_id = $1 AND action = 'leases.run.post' AND object_id = $2`, []any{e.Tenant.ID, run["id"]}, &detail)
	if detail != "1000.00 1" {
		t.Errorf("audit record's payments: got %s, want 1000.00 1", detail)
	}
}

// TestRunCatchesUpPayments (V102; ADR-0073 §13): a first run in March
// posts the monthly payments of January to March as one open item dated
// the last one's due date; a quarterly contract's payment of 1 January,
// first run in February, is dated the period's first day; each payment is
// posted once, the next run posting from the next.
func TestRunCatchesUpPayments(t *testing.T) {
	e := setup(t)
	monthly := e.byRun(t, office)
	quarterly := e.byRun(t, lease{commencement: "2026-01-01", term: 36, amount: "3000.00", frequency: "quarterly", timing: "advance", rate: "6"})
	byContract := func(run map[string]any) map[any]string {
		out := map[any]string{}
		for _, p := range rows(t, run, "payments") {
			out[p["lease_contract_id"]] = fmt.Sprint(p["first_payment_no"], "-", p["last_payment_no"], " ", amount(t, p, "payment_amount"), " ", p["posting_date"])
		}
		return out
	}
	february, _ := e.Must(201, "POST", runs, e.runBody(2026, 2), "")
	got := byContract(february)
	for c, want := range map[string]string{monthly: "1-2 2000.00 EUR 2026-02-01", quarterly: "1-1 3000.00 EUR 2026-02-01"} {
		t.Run("February "+want, func(t *testing.T) {
			if got[c] != want {
				t.Errorf("got %s, want %s", got[c], want)
			}
		})
	}
	april, _ := e.Must(201, "POST", runs, e.runBody(2026, 4), "")
	got = byContract(april)
	for c, want := range map[string]string{monthly: "3-4 2000.00 EUR 2026-04-01", quarterly: "2-2 3000.00 EUR 2026-04-01"} {
		t.Run("April "+want, func(t *testing.T) {
			if got[c] != want {
				t.Errorf("got %s, want %s", got[c], want)
			}
		})
	}
	if n := e.count(t, `SELECT count(*) FROM leases.payment_posting WHERE tenant_id = $1`); n != 4 {
		t.Errorf("payment postings: got %d, want 4", n)
	}
}

// TestRunPaymentsLessorBlocked (V102): a lessor blocked for posting in the
// company refuses the run, naming the contract, and nothing is kept.
func TestRunPaymentsLessorBlocked(t *testing.T) {
	e := setup(t)
	id := e.byRun(t, office)
	pgtest.Exec(t, `UPDATE partner.supplier_company SET is_posting_blocked = true, version = version + 1 WHERE tenant_id = $1 AND partner_id = $2`,
		e.Tenant.ID, e.Supplier)
	got := e.Problem(422, "leases.lessor_not_usable", "POST", runs, e.runBody(2026, 1), "")
	contract, _ := e.Must(200, "GET", contracts+"/"+id, "", "")
	if detail, _ := got["detail"].(string); !strings.Contains(detail, contract["document_number"].(string)) {
		t.Errorf("detail: got %q, want it to name the contract", detail)
	}
	if n := e.count(t, `SELECT count(*) FROM leases.run WHERE tenant_id = $1`); n != 0 {
		t.Errorf("runs kept: got %d, want none", n)
	}
}

// TestModifyAfterPaymentPosted (V102; ADR-0073 §12, §13): a quarterly
// contract paid in advance has its April payment posted by April's run
// before the interval's line ends; a change from that interval is refused,
// one from the next is taken.
func TestModifyAfterPaymentPosted(t *testing.T) {
	e := setup(t)
	id := e.byRun(t, lease{commencement: "2026-01-01", term: 36, amount: "3000.00", frequency: "quarterly", timing: "advance", rate: "6"})
	e.Must(201, "POST", runs, e.runBody(2026, 4), "")
	body := map[string]any{"kind": "reassessment", "effective_date": "2026-04-01", "payment_amount": map[string]any{"amount": "3300.00", "currency": "EUR"},
		"reason": "Indexed."}
	got := e.Problem(409, "leases.modification_before_posted", "POST", modifications(id), mustJSON(t, body), `"2"`)
	if detail, _ := got["detail"].(string); !strings.Contains(detail, "line or payment 2") || !strings.Contains(detail, "2026-07-01") {
		t.Errorf("detail: got %q, want payment 2 named and the next interval from 2026-07-01", detail)
	}
	body["changes_from"] = "2026-07-01"
	m, _ := e.modify(t, id, `"2"`, body)
	if m["first_line_no"] != float64(3) {
		t.Errorf("modification's first line: got %v, want 3", m["first_line_no"])
	}
	july, _ := e.Must(201, "POST", runs, e.runBody(2026, 7), "")
	payments := rows(t, july, "payments")
	if len(payments) != 1 {
		t.Fatalf("July's payment postings: got %d, want 1", len(payments))
	}
	p := payments[0]
	if got := fmt.Sprint(p["first_payment_no"], "-", p["last_payment_no"], " ", amount(t, p, "payment_amount"), " ", p["posting_date"]); got != "3-3 3300.00 EUR 2026-07-01" {
		t.Errorf("July's payments: got %s, want 3-3 3300.00 EUR 2026-07-01, the revised payment", got)
	}
	var version int
	pgtest.Scan(t, `SELECT schedule_version FROM leases.payment_posting WHERE tenant_id = $1 AND run_id = $2`, []any{e.Tenant.ID, july["id"]}, &version)
	if version != 2 {
		t.Errorf("July's posting's schedule version: got %d, want 2", version)
	}
	contract, _ := e.Must(200, "GET", contracts+"/"+id, "", "")
	if posting, _ := rows(t, contract, "payments")[2]["posting"].(map[string]any); posting == nil || posting["lease_run_id"] != july["id"] {
		t.Errorf("payment 3's posting: got %v, want July's run %v", posting, july["id"])
	}
}

// TestRunPaymentsKeepTheLessor (V102): a run's payment posting names the
// lessor whose open item it posted, after the contract's lessor is
// corrected too.
func TestRunPaymentsKeepTheLessor(t *testing.T) {
	e := setup(t)
	id := e.byRun(t, office)
	run, _ := e.Must(201, "POST", runs, e.runBody(2026, 1), "")
	e.correct(t, id, `"2"`, map[string]any{"lessor_id": e.Vendor, "reason": "The landlord sold the building."})
	read, _ := e.Must(200, "GET", runs+"/"+run["id"].(string), "", "")
	if got := rows(t, read, "payments")[0]["lessor_id"]; got != e.Supplier.String() {
		t.Errorf("payment posting's lessor: got %v, want the one credited, %s", got, e.Supplier)
	}
}

// TestPaymentPostingOfContracts (V102; ADR-0073 §10, §13): a contract is
// entered with its payments posted by the invoice when it says nothing,
// an unknown way is refused naming the field; a draft's way is corrected,
// an active contract's is fixed.
func TestPaymentPostingOfContracts(t *testing.T) {
	e := setup(t)
	draft := e.create(t, office)
	if draft["payment_posting"] != "invoice" {
		t.Errorf("default: got %v, want invoice", draft["payment_posting"])
	}
	got := e.Problem(422, "leases.unknown_payment_posting", "POST", contracts, e.body(t, office, map[string]any{"payment_posting": "cash"}), "")
	if f := field(got); f != "payment_posting" {
		t.Errorf("field refused: got %v, want payment_posting", f)
	}
	id := draft["id"].(string)
	corrected, _ := e.Must(200, "PATCH", contracts+"/"+id, `{"payment_posting": "run"}`, `"1"`)
	if corrected["payment_posting"] != "run" || corrected["version"] != float64(2) {
		t.Errorf("corrected draft: got %v at version %v, want run at 2", corrected["payment_posting"], corrected["version"])
	}
	events := e.events(t, id)
	if last := events[len(events)-1]; last["payment_posting"] != "run" || fmt.Sprint(last["corrected_fields"]) != "[payment_posting]" {
		t.Errorf("event: got %v of %v, want run of [payment_posting]", last["payment_posting"], last["corrected_fields"])
	}
	e.Must(200, "POST", contracts+"/"+id+":activate", "", `"2"`)
	refused := e.Problem(409, "leases.terms_fixed_once_active", "PATCH", contracts+"/"+id, `{"payment_posting": "invoice", "reason": "x"}`, `"3"`)
	if f := field(refused); f != "payment_posting" {
		t.Errorf("field refused: got %v, want payment_posting", f)
	}
}
