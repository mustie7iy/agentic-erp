package sales_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// memoSetup is company 2000 under memo rules as the UAE's (V307b, V303b,
// V302b): the tax of a price reduction mandatory, 14 days for the tax
// document, an increase at the original supply's rate as a tax invoice,
// goodwill on 540000; Bavaria (an item's own jurisdiction) and Germany (a
// code's component's) left to a person.
func memoSetup(t *testing.T) env {
	t.Helper()
	return memoSetupWith(t, func(m *config.MemoTax) {})
}

// memoSetupWith is memoSetup with the rules changed by f.
func memoSetupWith(t *testing.T, f func(m *config.MemoTax)) env {
	t.Helper()
	e := setupWith(t, func(doc *config.Config) {
		outputCodes(doc)
		m := &config.MemoTax{PriceReduction: config.PriceReductionMandatory, CreditNoteDays: 14,
			IncreaseRateDate: config.RateDateOriginalSupply, AdditionalDocument: config.AdditionalTaxInvoice, ManualReview: []string{"DE-BY", "DE"},
			Source: "the test's direction"}
		f(m)
		de := doc.Company("2000")
		de.TaxSettings.Memos, de.AccountDetermination.GoodwillExpense = m, "540000"
	})
	e.Tenant.Grant(t, "receivables.refund.request", e.Tenant.Human)
	return e
}

// postedCredit is a credit memo request of 20.00 (3.80 tax) on a posted
// billing document of three items at 10.00 with tax code A1, approved and
// posted on the date: the posted request.
func (e env) postedCredit(t *testing.T, on string) map[string]any {
	t.Helper()
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 20.00"))["id"].(string)
	posted, _ := e.Must(200, "POST", creditPosting(id), `{"posting_date": "`+on+`"}`, `"2"`)
	return posted
}

// TestCreditCancelledByTaxInvoice (V307b acceptance): under memo rules a
// tax credit note given to the customer is never reversed or changed:
// cancelling its request posts an additional tax invoice, a debit memo
// naming it with its items and the tax each bore, on the date given, and
// clears the two; the request names it; audited and published.
func TestCreditCancelledByTaxInvoice(t *testing.T) {
	e := memoSetup(t)
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 20.00"))["id"].(string)
	posted, _ := e.Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
	got, _ := e.Must(200, "POST", creditCancelling(id), `{"reason": "Wrong customer", "posting_date": "2026-04-02", "issued_to_customer": true}`, `"3"`)
	fields(t, got, map[string]any{"status": "cancelled", "cancellation_document": "tax_invoice", "cancellation_date": "2026-04-02",
		"customer_invoice_id": posted["customer_invoice_id"]})
	tax, _ := e.Must(200, "GET", "/v1/customer-invoices/"+got["cancellation_invoice_id"].(string), "", "")
	fields(t, tax, map[string]any{"kind": "debit_memo", "status": "posted", "document_number": got["cancellation_invoice_number"],
		"reference_invoice_id": posted["customer_invoice_id"], "invoice_date": "2026-04-02", "posting_date": "2026-04-02", "journal_entry_id": got["reversal_journal_entry_id"]})
	t.Run("the tax given back at the credit's rate", func(t *testing.T) {
		if a := amount(t, tax, "tax_amount"); a != "3.80 EUR" {
			t.Errorf("the tax invoice's tax: got %s, want 3.80 EUR", a)
		}
		if lines := e.entryLines(t, got["reversal_journal_entry_id"]); lines != "120000 2380 - t; 400000 -2000 A1 f; 230000 -380 A1 f" {
			t.Errorf("the tax invoice's lines: got %s, want the credit memo's with the signs turned", lines)
		}
	})
	t.Run("the credit note kept and cleared", func(t *testing.T) {
		fields(t, e.creditMemoOf(t, posted), map[string]any{"status": "posted"})
		if after := strings.Join(e.openItems(t), ", "); after != "35.70 EUR" {
			t.Errorf("the customer's open items: got %s, want the invoice's 35.70 EUR alone", after)
		}
		memo := e.creditMemoOf(t, posted)
		e.In(t).Problem(422, "receivables.nothing_to_refund", "POST", "/v1/customer-invoices/"+memo["id"].(string)+":refund", `{}`,
			fmt.Sprintf(`"%v"`, memo["version"]))
	})
	t.Run("audited and published", func(t *testing.T) {
		if n := e.audits(t, "sales.credit_memo_request.cancel", id); n != 1 {
			t.Errorf("audit records: got %d, want 1", n)
		}
		ev := e.events(t, "credit_memo_request_cancelled", "credit_memo_request_id", id)
		if len(ev) != 1 {
			t.Fatalf("CreditMemoRequestCancelled: got %d, want 1", len(ev))
		}
		fields(t, ev[0], map[string]any{"cancellation_document": "tax_invoice", "cancellation_invoice_id": got["cancellation_invoice_id"],
			"cancellation_invoice_number": got["cancellation_invoice_number"], "reversal_journal_entry_id": got["reversal_journal_entry_id"]})
	})
	t.Run("read back", func(t *testing.T) {
		read, _ := e.In(t).Must(200, "GET", creditRequests+"/"+id, "", "")
		if a, b := mustJSON(t, read), mustJSON(t, got); a != b {
			t.Errorf("read back: got %s, want %s", a, b)
		}
	})
}

// TestCreditCancelIssuedOrReported: under memo rules a credit note whose
// e-invoice was rendered or whose tax a return claims is issued or
// reported and given its tax back; one neither, and one that bore no tax,
// is reversed; a date before the credit posted is refused; without a date
// the tax invoice takes the company's date today.
func TestCreditCancelIssuedOrReported(t *testing.T) {
	e := memoSetup(t)
	cancel := func(t *testing.T, posted map[string]any, body string) map[string]any {
		t.Helper()
		got, _ := e.In(t).Must(200, "POST", creditCancelling(posted["id"].(string)), body, `"3"`)
		return got
	}
	t.Run("rendered as an e-invoice", func(t *testing.T) {
		posted := e.postedCredit(t, "2026-03-12")
		pgtest.Exec(t, `INSERT INTO einvoicing.outgoing_einvoice (tenant_id, id, legal_entity_id, customer_invoice_id, customer_invoice_number, customer_id,
				kind, type_code, issue_date, currency, net_amount, tax_amount, gross_amount, specification, status, sha256, size, content_ref, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, 'credit_note', '381', '2026-03-12', 'EUR', 2000, 380, 2380, 'test', 'valid', sha256('x'), 1, 'x', $7, $7)`,
			e.Tenant.ID, uuid.New(), e.DE, posted["customer_invoice_id"], posted["customer_invoice_number"], e.customer, e.Tenant.Human.ID)
		got := cancel(t, posted, `{"reason": "Wrong", "posting_date": "2026-04-02"}`)
		fields(t, got, map[string]any{"cancellation_document": "tax_invoice"})
	})
	t.Run("reported in a tax return", func(t *testing.T) {
		posted := e.postedCredit(t, "2026-03-12")
		e.reported(t, posted["journal_entry_id"])
		got := cancel(t, posted, `{"reason": "Wrong", "posting_date": "2026-04-02"}`)
		fields(t, got, map[string]any{"cancellation_document": "tax_invoice"})
	})
	t.Run("neither issued nor reported", func(t *testing.T) {
		posted := e.postedCredit(t, "2026-03-12")
		got := cancel(t, posted, `{"reason": "Wrong"}`)
		fields(t, got, map[string]any{"cancellation_document": "reversal", "cancellation_invoice_id": nil, "cancellation_date": "2026-03-12"})
		fields(t, e.creditMemoOf(t, posted), map[string]any{"status": "reversed"})
	})
	t.Run("no tax borne", func(t *testing.T) {
		_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3"})}, "1 3 EA")
		id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 5.00"))["id"].(string)
		posted, _ := e.Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
		got := cancel(t, posted, `{"reason": "Wrong", "issued_to_customer": true}`)
		fields(t, got, map[string]any{"cancellation_document": "reversal"})
	})
	t.Run("a date before the credit posted", func(t *testing.T) {
		posted := e.postedCredit(t, "2026-03-12")
		got := e.In(t).Problem(422, "sales.cancellation_before_posting", "POST", creditCancelling(posted["id"].(string)),
			`{"reason": "Wrong", "posting_date": "2026-03-11", "issued_to_customer": true}`, `"3"`)
		if f := field(got); f != "posting_date" {
			t.Errorf("field: got %v, want posting_date", f)
		}
	})
	t.Run("today by default", func(t *testing.T) {
		posted := e.postedCredit(t, "2026-03-12")
		got := cancel(t, posted, `{"reason": "Wrong", "issued_to_customer": true}`)
		today := time.Now().In(mustZone(t, "America/Toronto")).Format(time.DateOnly)
		if d := got["cancellation_date"]; d != today {
			t.Errorf("cancellation date: got %v, want %s, the company's today", d, today)
		}
	})
}

// TestCreditCancelLeftToAPerson: under memo rules an issued credit note
// taxed in a jurisdiction the rules leave to a person, by its item's own
// or its code's component's, is refused for a person to handle; never
// issued nor reported, it is reversed as V307 built.
func TestCreditCancelLeftToAPerson(t *testing.T) {
	e := memoSetup(t)
	for _, c := range []struct{ name, code, jurisdiction string }{{"the item's own", "AL", "DE-BY"}, {"its code's component's", "AJ", "DE-BE"}} {
		t.Run(c.name, func(t *testing.T) {
			_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: c.code, jurisdiction: c.jurisdiction})}, "1 3 EA")
			id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 5.00"))["id"].(string)
			e.In(t).Must(200, "POST", creditPosting(id), "", `"2"`)
			e.In(t).Problem(409, "sales.memo_tax_manual_review", "POST", creditCancelling(id), `{"reason": "Wrong", "issued_to_customer": true}`, `"3"`)
			got, _ := e.In(t).Must(200, "POST", creditCancelling(id), `{"reason": "Wrong"}`, `"3"`)
			fields(t, got, map[string]any{"cancellation_document": "reversal"})
		})
	}
}

// TestCreditRestoreFailures: every database failure of a cancellation by
// an additional tax invoice is an error, never a partial change.
func TestCreditRestoreFailures(t *testing.T) {
	e := memoSetup(t)
	posted := e.postedCredit(t, "2026-03-12")
	e.reported(t, posted["journal_entry_id"])
	h := endpoints(t, time.Now())
	call := func(ctx context.Context) error {
		_, err := h.CancelCreditMemoRequest(ctx, &gen.CreditMemoRequestCancel{Reason: "Wrong", PostingDate: gen.NewOptDate(time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC))},
			gen.CancelCreditMemoRequestParams{ID: uuid.MustParse(posted["id"].(string)), IfMatch: `"3"`})
		return err
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "cancel", call)
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	z, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return z
}

// reported marks the entry's tax items reported in a tax return, as a
// return prepared claims them; the trigger that holds a claim to a
// standing return is skipped here.
func (e env) reported(t *testing.T, entry any) {
	t.Helper()
	ctx := context.Background()
	if err := pgx.BeginFunc(ctx, pgtest.Admin(t), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE ledger.tax_item SET reported_in = $3 WHERE tenant_id = $1 AND journal_entry_id = $2`, e.Tenant.ID, entry, uuid.New())
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// TestTaxInvoiceKeepsTheParties (V307b, V302b x V251 billing): the
// additional tax invoice given back for a credit memo posted to the
// order's payer goes to that payer and keeps the customer as the party
// sold to, as the credit memo does, so it clears against the credit
// memo's open item; a linked debit under memo rules goes to them too,
// naming the payer's invoice.
func TestTaxInvoiceKeepsTheParties(t *testing.T) {
	e := memoSetup(t)
	billTo := e.partner(t, "BP70000012", "Northwind Accounts", "active", "customer")
	payer := e.partner(t, "BP70000013", "Northwind Holdings", "active", "customer")
	e.companyData(t, payer, e.DE, "NT30")
	e.Must(201, "POST", "/v1/customer-sales-data", e.withFunctions(e.customer, party("bill_to", billTo, false), party("payer", payer, false)), "")
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 20.00"))["id"].(string)
	posted, _ := e.Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
	fields(t, e.creditMemoOf(t, posted), map[string]any{"customer_id": payer.String(), "sold_to_id": e.customer.String()})
	got, _ := e.Must(200, "POST", creditCancelling(id), `{"reason": "Wrong customer", "posting_date": "2026-04-02", "issued_to_customer": true}`, `"3"`)
	tax, _ := e.Must(200, "GET", "/v1/customer-invoices/"+got["cancellation_invoice_id"].(string), "", "")
	fields(t, tax, map[string]any{"kind": "debit_memo", "customer_id": payer.String(), "sold_to_id": e.customer.String()})
	if items := e.openItemsOf(t, payer); items != "35.70 EUR" {
		t.Errorf("the payer's open items: got %q, want the invoice's 35.70 EUR alone", items)
	}
	t.Run("a linked debit", func(t *testing.T) {
		billing, _ := e.Must(200, "GET", billings+"/"+doc, "", "")
		debit := e.approvedRequest(t, debitByAmount(doc, "Price increase agreed after delivery", "1 40.00"))["id"].(string)
		posted, _ := e.Must(200, "POST", creditPosting(debit), "", `"2"`)
		fields(t, e.creditMemoOf(t, posted), map[string]any{"kind": "debit_memo", "customer_id": payer.String(), "sold_to_id": e.customer.String(),
			"reference_invoice_id": billing["customer_invoice_id"]})
	})
}
