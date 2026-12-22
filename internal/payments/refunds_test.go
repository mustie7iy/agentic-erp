package payments_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Customer refunds paid by a run (V011; ADR-0038 As built V011).

// refundSetup is setup whose company 2000 has the customer reconciliation
// account 120000 and the customer_refund number range (RF), the caller may
// request refunds, and the receivables context's day is 20 March 2026.
func refundSetup(t *testing.T) env {
	t.Helper()
	return refundSetupWith(t, func(*config.Company) {})
}

// refundSetupWith is refundSetup with company 2000 configured further.
func refundSetupWith(t *testing.T, configure func(*config.Company)) env {
	t.Helper()
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		de := doc.Company("2000")
		configure(de)
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
			CustomerReconciliation: true})
		for i, y := range fixture.Years() {
			first := int64(1 + i*100000) // a range may not repeat another year's numbers (config.RangeRepeats)
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "customer_refund", FiscalYear: y, Prefix: "RF",
				First: first, Last: first + 99999})
		}
	}, append(append([]string{}, perms...), "receivables.refund.request", "receivables.invoice.read")...)
	day := time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC)
	return setupIn(t, f, func(cfg *app.Config) { cfg.Now = func() time.Time { return day } })
}

// customer is a new customer of company 2000 on account 120000.
func (e env) customer(t *testing.T, number string) uuid.UUID {
	t.Helper()
	c := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, created_by, updated_by)
		VALUES ($1, $2, $3, 'organization', $4, 'DE', 'active', $5, $5)`, e.Tenant.ID, c, number, "Customer "+number, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO partner.partner_role (tenant_id, partner_id, role, created_by) VALUES ($1, $2, 'customer', $3)`, e.Tenant.ID, c, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, e.Tenant.ID, c, e.DE, e.Account(t, "2000", "120000"), e.Tenant.Human.ID)
	return c
}

// customerCredit posts a credit of the customer on 1 March (Dr expense, Cr
// the customer) and returns its open item as a refund names it.
func (e env) customerCredit(t *testing.T, customer uuid.UUID, amount string) string {
	t.Helper()
	item, _ := e.customerCreditOn(t, customer, amount, "2026-03-01")
	return item
}

// customerCreditOn posts a credit of the customer on the date and returns
// its open item as a refund names it, and its entry's id.
func (e env) customerCreditOn(t *testing.T, customer uuid.UUID, amount, date string) (item, entry string) {
	t.Helper()
	je, _ := e.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": %q, "posting_date": %q,
		"currency": "EUR", "reference": "OVERPAID", "lines": [{"account_id": %q, "amount": {"amount": %q, "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-%s", "currency": "EUR"}, "partner_id": %q}]}`,
		e.DE, date, date, e.expense, amount, e.Account(t, "2000", "120000"), amount, customer), "")
	return fmt.Sprintf(`{"fiscal_year": 2026, "journal_entry_id": %q, "line_no": 2}`, id(je)), id(je)
}

// requestRefund requests a refund of the customer's items, with more
// fields, and returns it.
func (e env) requestRefund(t *testing.T, customer uuid.UUID, more string, items ...string) map[string]any {
	t.Helper()
	r, _ := e.Must(201, "POST", "/v1/customer-refunds", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "items": [%s]%s}`,
		e.DE, customer, strings.Join(items, ", "), more), "")
	return r
}

// refundExclusions are a run's exclusions of refunds, "reason amount" by
// refund number.
func (e env) refundExclusions(t *testing.T, run map[string]any) map[string]string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/payment-runs/"+id(run)+"/exclusions", "", "")
	out := map[string]string{}
	for _, x := range page["items"].([]any) {
		m := x.(map[string]any)
		if n, ok := m["customer_refund_number"].(string); ok {
			out[n] = m["reason_code"].(string) + " " + m["amount"].(map[string]any)["amount"].(string)
		}
	}
	return out
}

// TestRefundPaidByRun (V011 acceptance): a run pays each requested refund
// as a payment of its own (kind refund) to the customer's bank account,
// whole and beside the suppliers' payments; one of a customer without a
// bank account, or blocked, is left out with the refund named. A refund
// in a live run is not cancelled. The release posts the payment: the
// customer's credit is cleared against the bank, the refund is paid,
// naming the run, payment and entry, the bank file tells the customer the
// refund's number, and a retried posting posts nothing twice. The refund
// left out stays requested and is paid by the next run.
func TestRefundPaidByRun(t *testing.T) {
	e := refundSetup(t)
	paid, unbanked, blocked := e.customer(t, "BP80000001"), e.customer(t, "BP80000002"), e.customer(t, "BP80000003")
	e.bankAccount(t, paid, "DE89370400440532013000", "Customer One", "2026-01-01", "", "create")
	e.bankAccount(t, blocked, "DE02120300000000202051", "Customer Three", "2026-01-01", "", "create")
	e.bankAccount(t, e.Supplier, "DE75512108001245126199", "Supplier", "2026-01-01", "", "create")
	e.invoice(t, e.Supplier, "INV-1", "500.00", "2026-03-01")
	refund := e.requestRefund(t, paid, `, "reference": "Overpaid"`, e.customerCredit(t, paid, "80.00"), e.customerCredit(t, paid, "20.00"))
	left := e.requestRefund(t, unbanked, "", e.customerCredit(t, unbanked, "30.00"))
	held := e.requestRefund(t, blocked, "", e.customerCredit(t, blocked, "15.00"))
	pgtest.Exec(t, `UPDATE partner.customer_company SET is_posting_blocked = true, version = version + 1 WHERE partner_id = $1`, blocked)

	run := e.run(t, "2026-03-31", "2026-03-31")
	pays := byKind(e.payments(t, run))
	if len(pays) != 2 {
		t.Fatalf("payments: got %v, want the supplier's items and the refund", pays)
	}
	pay := pays[paid.String()+" refund"]
	for f, want := range map[string]any{"customer_refund_id": id(refund), "customer_refund_number": refund["document_number"], "supplier_name": "Customer BP80000001",
		"payment_method_source": nil} {
		if pay[f] != want {
			t.Errorf("refund payment %s: got %v, want %v", f, pay[f], want)
		}
	}
	if got := pay["amount"].(map[string]any)["amount"]; got != "100.00" {
		t.Errorf("refund payment amount: got %v, want 100.00", got)
	}
	if items := pay["items"].([]any); len(items) != 2 {
		t.Errorf("refund payment items: got %v, want the two credits", items)
	}
	wantEx := map[string]string{left["document_number"].(string): "no_bank_account 30.00", held["document_number"].(string): "customer_blocked 15.00"}
	if got := e.refundExclusions(t, run); fmt.Sprint(got) != fmt.Sprint(wantEx) {
		t.Errorf("refund exclusions: got %v, want %v", got, wantEx)
	}
	if got := run["total_amount"].(map[string]any)["amount"]; got != "600.00" {
		t.Errorf("run total: got %v, want 600.00", got)
	}
	e.Problem(409, "receivables.refund_in_payment_run", "POST", "/v1/customer-refunds/"+id(refund)+":cancel", `{"reason": "x"}`, `"1"`)

	released := e.release(t, run, "")
	postAgain(t, e, released, pay)
	got, _ := e.Must(200, "GET", "/v1/customer-refunds/"+id(refund), "", "")
	for f, want := range map[string]any{"status": "paid", "payment_run_id": id(run), "payment_run_number": run["document_number"], "payment_id": pay["id"],
		"paid_on": "2026-03-31"} {
		if got[f] != want {
			t.Errorf("paid refund %s: got %v, want %v", f, got[f], want)
		}
	}
	checkRefundEntry(t, e, got["journal_entry_id"].(string), paid)
	files, _ := e.Must(200, "GET", "/v1/bank-files?payment_run_id="+id(run), "", "")
	e.transmit(t, id(files["items"].([]any)[0].(map[string]any)), `"1"`)
	if want := "<Ustrd>Refund " + refund["document_number"].(string) + "</Ustrd>"; !strings.Contains(string(e.connector.files[0].Content), want) {
		t.Errorf("bank file: got\n%s\nwant it to contain %s", e.connector.files[0].Content, want)
	}
	if still, _ := e.Must(200, "GET", "/v1/customer-refunds/"+id(left), "", ""); still["status"] != "requested" {
		t.Errorf("refund left out: got %v, want requested", still["status"])
	}
	e.bankAccount(t, unbanked, "DE44500105175407324931", "Customer Two", "2026-01-01", "", "create")
	next := e.run(t, "2026-04-02", "2026-04-02")
	if pays := byKind(e.payments(t, next)); len(pays) != 1 || pays[unbanked.String()+" refund"] == nil {
		t.Errorf("next run: got %v, want the refund left out", pays)
	}
}

// checkRefundEntry checks a refund payment's entry: Dr 100.00 on the
// customer, clearing its credits, Cr 100.00 to the bank.
func checkRefundEntry(t *testing.T, e env, entry string, customer uuid.UUID) {
	t.Helper()
	je, _ := e.Must(200, "GET", "/v1/journal-entries/"+entry, "", "")
	lines := je["lines"].([]any)
	var customerSide, bankSide money.Minor
	for _, l := range lines {
		m := l.(map[string]any)
		a, err := money.ParseDecimal(m["amount"].(map[string]any)["amount"].(string), 2)
		if err != nil {
			t.Fatal(err)
		}
		if m["partner_id"] == customer.String() {
			customerSide += a // one line for each credit paid
		} else if a < 0 {
			bankSide += a
		}
	}
	if customerSide != 10000 || bankSide != -10000 {
		t.Errorf("refund entry: got customer %s and bank %s, want 100.00 and -100.00 (%v)", customerSide, bankSide, lines)
	}
	page, _ := e.Must(200, "GET", "/v1/open-items?partner_id="+customer.String(), "", "")
	if open := page["items"].([]any); len(open) != 0 {
		t.Errorf("customer's open items after the refund: got %v, want none", open)
	}
}

// TestRejectedRunFreesRefund: a rejected run no longer pays its refund, so
// the refund can be cancelled, its credit free again.
func TestRejectedRunFreesRefund(t *testing.T) {
	e := refundSetup(t)
	c := e.customer(t, "BP80000004")
	e.bankAccount(t, c, "DE89370400440532013000", "Customer Four", "2026-01-01", "", "create")
	credit := e.customerCredit(t, c, "40.00")
	refund := e.requestRefund(t, c, "", credit)
	run := e.run(t, "2026-03-31", "2026-03-31")
	if other := e.run(t, "2026-04-01", "2026-04-01"); len(e.payments(t, other)) != 0 {
		t.Errorf("second run: got payments, want none for a refund the first run pays")
	}
	e.decide(t, 200, run, "reject", `{"reason": "Wrong date"}`)
	e.Must(200, "POST", "/v1/customer-refunds/"+id(refund)+":cancel", `{"reason": "Customer keeps the credit"}`, `"1"`)
	e.requestRefund(t, c, "", credit)
}

// TestRefundNamingMethod: in a run for one house bank a refund naming a
// payment method is left out with fixed_method_in_bank_run; in a run
// without a house bank it is paid by the method, the source `refund`, and
// one naming none by the first method of the run order, the source
// `refund` too.
func TestRefundNamingMethod(t *testing.T) {
	e := refundSetup(t)
	pgtest.Exec(t, `INSERT INTO payments.payment_method (tenant_id, legal_entity_id, code, description, is_active, run_order, created_by, updated_by)
		VALUES ($1, $2, 'T', 'Transfer', true, 1, $3, $3)`, e.Tenant.ID, e.DE, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO payments.bank_ranking (tenant_id, legal_entity_id, method, currency, house_banks, created_by, updated_by)
		VALUES ($1, $2, 'T', 'EUR', '{MAIN}', $3, $3)`, e.Tenant.ID, e.DE, e.Tenant.Human.ID)
	c := e.customer(t, "BP80000005")
	e.bankAccount(t, c, "DE89370400440532013000", "Customer Five", "2026-01-01", "", "create")
	named := e.requestRefund(t, c, `, "payment_method": "T"`, e.customerCredit(t, c, "25.00"))
	bank := e.run(t, "2026-03-31", "2026-03-31")
	if got := e.refundExclusions(t, bank); got[named["document_number"].(string)] != "fixed_method_in_bank_run 25.00" {
		t.Errorf("a bank run: got %v, want the refund left out with fixed_method_in_bank_run", got)
	}
	e.decide(t, 200, bank, "reject", `{"reason": "By method"}`)
	other := e.customer(t, "BP80000012")
	e.bankAccount(t, other, "DE02120300000000202051", "Customer Twelve", "2026-01-01", "", "create")
	e.requestRefund(t, other, "", e.customerCredit(t, other, "5.00"))
	run := e.runByMethod(t)
	pays := byKind(e.payments(t, run))
	for _, who := range []uuid.UUID{c, other} {
		if p := pays[who.String()+" refund"]; p == nil || p["payment_method"] != "T" || p["payment_method_source"] != "refund" {
			t.Errorf("a run by method, customer %s: got %v, want the refund paid by T, source refund", who, pays)
		}
	}
	t.Run("too large", func(t *testing.T) {
		e := refundSetupWith(t, func(de *config.Company) { de.ManualEntryApprovalLimit = "90000000000000000.00" })
		big := e.customer(t, "BP80000013")
		e.bankAccount(t, big, "DE89370400440532013000", "Customer Thirteen", "2026-01-01", "", "create")
		e.requestRefund(t, big, "", e.customerCredit(t, big, "50000000000000000.00"))
		e.requestRefund(t, big, "", e.customerCredit(t, big, "50000000000000000.00"))
		op := e.propose(t, "2026-03-31", "2026-03-31")
		work(t)
		if got := e.operationError(t, op); got != "payments.amount_too_large" {
			t.Errorf("proposal: got %v, want payments.amount_too_large", got)
		}
	})
}
