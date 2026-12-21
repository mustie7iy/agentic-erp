package receivables_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// TestRefundHeldMemoNotReversed (batch 142's cross check, V015 x V001 and
// V002): a posted credit memo whose credit a refund holds is not reversed
// while the refund is requested (the ledger refuses an entry with a
// reserved line, 409 ledger.item_reserved, and nothing changes); the refund
// cancelled, the memo is reversed as any other, and a refund of the
// reversed memo is refused by its status. A memo the run has paid out is
// cleared by the run's payment, and a cleared memo is refused reversal
// (receivables.document_cleared, as TestReverseRefusals' "a memo cleared
// against its invoice" shows for another clearing). A draft memo
// is never refunded (TestRefundCreditMemo's draft case), so a draft's
// change (V002) never meets a refund. Then the tenant is erased
// (erase_tenant over V011's tables): no refund or refund item is left.
func TestRefundHeldMemoNotReversed(t *testing.T) {
	e := refundSetup(t)
	memo := e.post(t, e.entered(t, e.memo(e.customer, "", "2026-03-10", e.item("40.00", ""))), "2026-03-12")
	id, tag := memo["id"].(string), version(memo)
	refund, _ := e.Must(201, "POST", "/v1/customer-invoices/"+id+":refund", `{}`, tag)
	e.Problem(409, "ledger.item_reserved", "POST", "/v1/customer-invoices/"+id+":reverse", reverseBecause, tag)
	held, _ := e.Must(200, "GET", "/v1/customer-invoices/"+id, "", "")
	fields(t, "the memo after the refused reversal", held, map[string]any{"status": "posted", "version": memo["version"]})

	e.Must(200, "POST", "/v1/customer-refunds/"+refund["id"].(string)+":cancel", `{"reason": "Reversed instead"}`, `"1"`)
	reversed, _ := e.Must(200, "POST", "/v1/customer-invoices/"+id+":reverse", reverseBecause, tag)
	fields(t, "the memo reversed", reversed, map[string]any{"status": "reversed"})
	e.Problem(409, "receivables.invalid_status", "POST", "/v1/customer-invoices/"+id+":refund", `{}`, version(reversed))
	erasedEverywhere(t, e.Tenant.ID, "receivables.customer_refund", "receivables.customer_refund_item")
}

// TestShortPaymentDisputeAndRefund (batch 142's cross check, V078 x V011):
// a payer who paid an invoice short has a dispute case opened from the
// payment over the residual, and has a credit on account too. The residual
// is a debit, so a refund naming it is refused
// (receivables.refund_item_not_credit); the credit on account is refunded,
// and the case is unchanged: open, naming the payment, the residual
// disputed in full. The tenant is not erased here: a dispute case item's
// trigger refuses every delete, erase_tenant's included, before this batch
// (tracker, review:batch142).
func TestShortPaymentDisputeAndRefund(t *testing.T) {
	e := setupWith(t, func(doc *config.Config) {
		outputCodes("")(doc)
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "680000", Name: "Payment differences", Type: config.Expense},
			config.Account{Number: "480000", Name: "Payment differences kept", Type: config.Revenue})
		de.AccountDetermination.PaymentDifferenceExpense, de.AccountDetermination.PaymentDifferenceRevenue = "680000", "480000"
		for i, y := range fixture.Years() {
			first := int64(1 + i*100000) // a range may not repeat another year's numbers (config.RangeRepeats)
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: receivables.RefundNumberRange, FiscalYear: y,
				Prefix: "RF", First: first, Last: first + 99999})
		}
	})
	for _, p := range []string{"receivables.refund.request", "collections.dispute.write", "collections.dispute.read"} {
		e.Tenant.Grant(t, p, e.Tenant.Human)
	}
	short, _ := e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, e.receipt(t, 6000, "2026-03-20").ID, "2026-03-21",
		withResidual(e.invoiced(t, e.customer, "100.00", "2026-03-10"), "40.00", "short_payment", "")), "")
	disputed, _ := e.Must(201, "POST", "/v1/dispute-cases", fmt.Sprintf(`{"legal_entity_id": %q, "incoming_payment_id": %q, "reason": "Freight"}`,
		e.DE, short["id"]), "")
	residual := items(t, short)[0]["residual"].(map[string]any)
	debit := fmt.Sprintf(`{"fiscal_year": 2026, "journal_entry_id": %q, "line_no": %v}`, residual["journal_entry_id"], residual["line_no"])
	e.Problem(422, "receivables.refund_item_not_credit", "POST", "/v1/customer-refunds", e.refund(e.customer, "", debit), "")

	onAccount, _ := e.Must(201, "POST", "/v1/incoming-payments", e.onAccount(e.customer, e.receipt(t, 3000, "2026-03-20").ID), "")
	var year, line int
	pgtest.Scan(t, `SELECT fiscal_year, line_no FROM ledger.journal_line WHERE tenant_id = $1 AND journal_entry_id = $2 AND partner_id = $3`,
		[]any{e.Tenant.ID, onAccount["journal_entry_id"], e.customer}, &year, &line)
	credit := fmt.Sprintf(`{"fiscal_year": %d, "journal_entry_id": %q, "line_no": %d}`, year, onAccount["journal_entry_id"], line)
	refund, _ := e.Must(201, "POST", "/v1/customer-refunds", e.refund(e.customer, "", credit), "")
	fields(t, "the refund of the credit on account", refund, map[string]any{"status": "requested", "amount": eur("30.00")})
	after, _ := e.Must(200, "GET", "/v1/dispute-cases/"+disputed["id"].(string), "", "")
	fields(t, "the case after the refund", after, map[string]any{"status": "open", "incoming_payment_id": short["id"], "disputed_amount": eur("40.00"),
		"version": disputed["version"]})
}

// erasedEverywhere erases the tenant and checks that each table lost at
// least one of its rows and keeps none.
func erasedEverywhere(t *testing.T, tenant any, tables ...string) {
	t.Helper()
	var erased map[string]int64
	pgtest.Scan(t, `SELECT platform.erase_tenant($1)`, []any{tenant}, &erased)
	for _, table := range tables {
		if erased[table] < 1 {
			t.Errorf("%s erased: got %d rows, want at least 1 (counts %v)", table, erased[table], erased)
		}
		var left int
		pgtest.Scan(t, `SELECT count(*) FROM `+table+` WHERE tenant_id = $1`, []any{tenant}, &left)
		if left != 0 {
			t.Errorf("%s left: got %d rows, want 0", table, left)
		}
	}
}
