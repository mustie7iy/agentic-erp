package receivables_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// setupCredits is setup with company 2000's payment differences and the
// tax of each kind (V012): underpayments up to 50.00 EUR and 10% within
// the tolerance; price_cut (a price reduction) and early_payment (a cash
// discount) write off to 690200 and 690100, bank_charges (no kind) to
// 690000, disputed leaves a residual item. The company's tax settings
// credit a price reduction by a credit memo and a cash discount by none,
// as the Canadian pack 2026.15 does.
func setupCredits(t *testing.T) env {
	t.Helper()
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		outputCodes("")(doc)
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "680000", Name: "Payment differences", Type: config.Expense},
			config.Account{Number: "690000", Name: "Bank charges borne", Type: config.Expense},
			config.Account{Number: "690100", Name: "Cash discounts granted", Type: config.Expense},
			config.Account{Number: "690200", Name: "Price reductions granted", Type: config.Expense})
		de.AccountDetermination.PaymentDifferenceExpense = "680000"
		de.Receivables.PaymentTolerance = config.PaymentTolerance{UnderpaymentAmount: "50.00", UnderpaymentPercent: "10"}
		de.Receivables.PaymentDifferenceReasons = []config.DifferenceReason{
			{Code: "disputed", Description: "Disputed", Treatment: config.TreatmentResidual, Kind: config.DifferencePriceReduction},
			{Code: "price_cut", Description: "Price reduced after the invoice", Treatment: config.TreatmentWriteOff, Account: "690200",
				Kind: config.DifferencePriceReduction},
			{Code: "early_payment", Description: "Cash discount taken", Treatment: config.TreatmentWriteOff, Account: "690100", Kind: config.DifferenceCashDiscount},
			{Code: "bank_charges", Description: "The customer's bank charged", Treatment: config.TreatmentWriteOff, Account: "690000"}}
		de.TaxSettings.PaymentDifferences = []config.DifferenceTax{
			{Kind: config.DifferenceCashDiscount, Tax: config.DifferenceTaxNone, Source: "ETA s. 161"},
			{Kind: config.DifferencePriceReduction, Tax: config.DifferenceTaxCreditMemo, Source: "ETA s. 232", PendingSignOff: true}}
	}, perms...)
	e := env{Env: f, revenue: f.Account(t, "2000", "400000"), other: f.Account(t, "2000", "530000"), receivable: f.Account(t, "2000", "120000"),
		tax: f.Account(t, "2000", "230000"), bank: f.Account(t, "2000", "102000"), incoming: f.Account(t, "2000", "103000")}
	e.customer = e.partner(t, "BP70000001", "Northwind Traders", "active", "customer")
	e.companyData(t, e.customer, "NT30")
	return e
}

// taxedInvoice posts the customer an invoice of 100.00 EUR at A1 (19% in
// March: 19.00) and 20.00 EUR at A0, 139.00 gross, and returns its id and
// its open item as a request names it.
func (e env) taxedInvoice(t *testing.T) (string, string) {
	t.Helper()
	got := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", "A1"), e.item("20.00", "A0"))), "2026-03-10")
	return got["id"].(string), itemRef(got["journal_entry_id"], 1)
}

// sourceOf is the source id of the credit memo of a payment's item no
// (creditSource): the payment's id and the item's number, name-based.
func sourceOf(payment string, no int) uuid.UUID {
	return uuid.NewSHA1(uuid.MustParse(payment), []byte(fmt.Sprintf("%s/%d", strings.ReplaceAll(payment, "-", ""), no)))
}

// memos counts the tenant's customer credit memos.
func (e env) memos(t *testing.T) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM receivables.customer_invoice WHERE tenant_id = $1 AND kind = 'credit_memo'`, []any{e.Tenant.ID}, &n)
	return n
}

// TestDifferenceCreditMemo (V012 acceptance): Northwind pays 129.00 of an
// invoice of 139.00, the 10.00 a price reduced after the invoice; the
// company's country credits a price reduction by a credit memo, so the
// payment posts one crediting the invoice: 10.00 shared out over its
// items by their gross amounts (8.56 and 1.44), the first's share split
// into 7.19 net and 1.37 of A1's tax, both nets on the reason's account;
// its source the payment. The payment's first item is the invoice, paid
// in full, with the memo as its credit_memo; its second the memo's item,
// -10.00; the clearing entry offsets the receipt, the invoice and the
// memo; nothing stays open. It reads back the same; the audit record
// counts the credit memo.
func TestDifferenceCreditMemo(t *testing.T) {
	e := setupCredits(t)
	invoiceID, invoice := e.taxedInvoice(t)
	got, _ := e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, e.receipt(t, 12900, "2026-03-20").ID, "2026-03-21",
		withResidual(invoice, "10.00", "price_cut", "Agreed by phone on 18 March")), "")
	its := items(t, got)
	if len(its) != 2 {
		t.Fatalf("items: got %d, want the invoice and the memo's item", len(its))
	}
	memo, _ := its[0]["credit_memo"].(map[string]any)
	if memo == nil || its[0]["write_off"] != nil || its[0]["residual"] != nil {
		t.Fatalf("item 1: got %v, want its credit memo, no write-off and no residual", its[0])
	}
	for f, want := range map[string]any{"reason": "price_cut", "reason_text": "Agreed by phone on 18 March"} {
		if memo[f] != want {
			t.Errorf("credit memo %s: got %v, want %v", f, memo[f], want)
		}
	}
	if a := amount(t, memo, "amount"); a != "10.00 EUR" {
		t.Errorf("credit memo amount: got %s, want 10.00 EUR", a)
	}
	if a, b := amount(t, its[0], "amount"), amount(t, its[1], "amount"); a != "139.00 EUR" || b != "-10.00 EUR" {
		t.Errorf("items' amounts: got %s and %s, want 139.00 EUR and -10.00 EUR", a, b)
	}
	doc, _ := e.Must(200, "GET", "/v1/customer-invoices/"+memo["customer_invoice_id"].(string), "", "")
	for f, want := range map[string]any{"kind": "credit_memo", "status": "posted", "reference_invoice_id": invoiceID, "document_number": memo["document_number"],
		"posting_date": "2026-03-21", "source_document_id": sourceOf(got["id"].(string), 1).String()} {
		if doc[f] != want {
			t.Errorf("the memo's %s: got %v, want %v", f, doc[f], want)
		}
	}
	if n, tx, g := amount(t, doc, "net_amount"), amount(t, doc, "tax_amount"), amount(t, doc, "gross_amount"); n != "8.63 EUR" || tx != "1.37 EUR" || g != "10.00 EUR" {
		t.Errorf("the memo's amounts: got %s, %s and %s, want 8.63, 1.37 and 10.00 EUR", n, tx, g)
	}
	if got, want := show(e.entryLines(t, doc["journal_entry_id"])), "120000 -1000 - true; 690200 719 A1 false; 690200 144 A0 false; 230000 137 A1 false; "; got != want {
		t.Errorf("the memo's lines: got %s, want %s", got, want)
	}
	if got, want := show(e.entryLines(t, got["journal_entry_id"])), "103000 12900 - false; 120000 -13900 - true; 120000 1000 - true; "; got != want {
		t.Errorf("the clearing entry's lines: got %s, want %s", got, want)
	}
	if amount(t, got, "difference") != "0.00 EUR" {
		t.Errorf("difference: got %s, want none", amount(t, got, "difference"))
	}
	read, _ := e.Must(200, "GET", "/v1/incoming-payments/"+got["id"].(string), "", "")
	if a, b := mustJSON(t, read), mustJSON(t, got); a != b {
		t.Errorf("read back: got %s, want %s", a, b)
	}
	page, _ := e.Must(200, "GET", "/v1/open-items?partner_id="+e.customer.String(), "", "")
	if open := items(t, page); len(open) != 0 {
		t.Errorf("the customer's open items: got %v, want none", open)
	}
	var credited float64
	pgtest.Scan(t, `SELECT (detail->>'credit_memos')::numeric FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2
		AND action = 'receivables.incoming_payment.apply'`, []any{e.Tenant.ID, got["id"]}, &credited)
	if credited != 1 {
		t.Errorf("the audit record's credit memos: got %v, want 1", credited)
	}
}

// TestDifferenceWithoutTax (V012): a reason of a kind the company's
// country reduces no tax for (a cash discount in Canada) and a reason of
// no kind write off as before (T75o), without a memo; a residual reason
// of a crediting kind still leaves a residual item.
func TestDifferenceWithoutTax(t *testing.T) {
	e := setupCredits(t)
	_, first := e.taxedInvoice(t)
	_, second := e.taxedInvoice(t)
	_, third := e.taxedInvoice(t)
	got, _ := e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, e.receipt(t, 39200, "2026-03-20").ID, "2026-03-21",
		withResidual(first, "2.78", "early_payment", ""), withResidual(second, "1.50", "bank_charges", ""), withResidual(third, "20.72", "disputed", "")), "")
	its := items(t, got)
	if len(its) != 3 {
		t.Fatalf("items: got %d, want the three invoices alone", len(its))
	}
	for i, want := range []string{"write_off", "write_off", "residual"} {
		if its[i][want] == nil || its[i]["credit_memo"] != nil {
			t.Errorf("item %d: got %v, want its %s and no credit memo", i+1, its[i], want)
		}
	}
	if n := e.memos(t); n != 0 {
		t.Errorf("credit memos: got %d, want none", n)
	}
}

// TestDifferenceCreditRefusals (V012): a credit reason on an item that is
// no invoice of receivables (a residual item a payment left), on a
// difference not less than the invoice, beyond the tolerance with what it
// credits, or beyond what earlier memos left of the invoice to credit is
// refused naming its field (an item also taking its cash discount:
// TestUAEDifferenceCreditMemo);
// nothing posts, no memo either.
func TestDifferenceCreditRefusals(t *testing.T) {
	e := setupCredits(t)
	_, invoice := e.taxedInvoice(t)
	left, _ := e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, e.receipt(t, 3900, "2026-03-20").ID, "2026-03-21",
		withResidual(invoice, "100.00", "disputed", "")), "")
	line := items(t, left)[0]["residual"].(map[string]any)["line_no"]
	residual := itemRef(left["journal_entry_id"], int(line.(float64)))
	_, other := e.taxedInvoice(t)
	// An invoice a credit memo already credited 130.00 of: 9.00 is left to credit.
	creditedID, credited := e.taxedInvoice(t)
	memo := e.post(t, e.entered(t, e.memo(e.customer, creditedID, "2026-03-12", e.item("130.00", ""))), "2026-03-12")
	for _, c := range []struct {
		name, item, code, field, detail string
		receipt                         int64
	}{
		{"a residual item", withResidual(residual, "10.00", "price_cut", ""), "receivables.no_credited_invoice", "items[0].residual.reason",
			"Item 1 is no posted customer invoice in EUR", 9000},
		{"an entry of no invoice", withResidual(itemRef(e.receipt(t, 1000, "2026-03-19").ID, 1), "10.00", "price_cut", ""), "receivables.no_credited_invoice",
			"items[0].residual.reason", "Item 1 is no posted customer invoice in EUR", 9000},
		{"a credit memo", withResidual(itemRef(memo["journal_entry_id"], 1), "10.00", "price_cut", ""), "receivables.no_credited_invoice",
			"items[0].residual.reason", "Item 1 is no posted customer invoice in EUR", 9000},
		{"the whole invoice", withResidual(other, "139.00", "price_cut", ""), "receivables.invalid_residual", "items[0].residual.amount",
			"less than its invoice, 139.00 EUR", 1},
		{"beyond the tolerance", withResidual(other, "15.00", "price_cut", ""), "ledger.clearing_not_balanced", "items", "an underpayment beyond", 12400},
		{"beyond what the invoice has left to credit", withResidual(credited, "10.00", "price_cut", ""), "receivables.credit_exceeds_invoice",
			"items[0].residual.reason", "crediting 10.00 EUR", 12900},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := e.In(t).Problem(422, c.code, "POST", "/v1/incoming-payments", e.payment(e.customer, e.receipt(t, c.receipt, "2026-03-20").ID, "2026-03-21", c.item), "")
			if field(p) != c.field || !strings.Contains(fmt.Sprint(p["detail"]), c.detail) {
				t.Errorf("got %v naming %v, want %q naming %s", p["detail"], field(p), c.detail, c.field)
			}
		})
	}
	if e.payments(t) != 1 || e.memos(t) != 1 {
		t.Errorf("payments and memos: got %d and %d, want the first payment and the memo entered alone", e.payments(t), e.memos(t))
	}
}

// TestDifferenceMemoRefused (V012): a credit memo the company cannot post
// (its reason's account no longer the company's) refuses the payment, the
// refusal led by the item and naming its reason; nothing posts.
func TestDifferenceMemoRefused(t *testing.T) {
	e := setupCredits(t)
	_, invoice := e.taxedInvoice(t)
	pgtest.Exec(t, `UPDATE ledger.company_account SET is_posting_blocked = true, version = version + 1 WHERE tenant_id = $1 AND account_id = $2`, e.Tenant.ID, e.Account(t, "2000", "690200"))
	p := e.In(t).Problem(422, "receivables.account_not_postable", "POST", "/v1/incoming-payments", e.payment(e.customer, e.receipt(t, 12900, "2026-03-20").ID,
		"2026-03-21", withResidual(invoice, "10.00", "price_cut", "")), "")
	if field(p) != "items[0].residual.reason" || !strings.HasPrefix(fmt.Sprint(p["detail"]), "Item 1's credit memo, crediting 10.00 EUR of customer invoice") {
		t.Errorf("got %v naming %v, want the memo's refusal naming items[0].residual.reason", p["detail"], field(p))
	}
	if e.payments(t) != 0 || e.memos(t) != 0 {
		t.Errorf("payments and memos: got %d and %d, want none", e.payments(t), e.memos(t))
	}
}

// TestDifferenceCreditTwice (V012): a payment crediting the differences of
// two invoices posts a memo for each, each its own source (the payment's
// items 1 and 2 it credits), and applies both.
func TestDifferenceCreditTwice(t *testing.T) {
	e := setupCredits(t)
	_, first := e.taxedInvoice(t)
	_, second := e.taxedInvoice(t)
	got, _ := e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, e.receipt(t, 26200, "2026-03-20").ID, "2026-03-21",
		withResidual(first, "10.00", "price_cut", ""), withResidual(second, "6.00", "price_cut", "")), "")
	its := items(t, got)
	if len(its) != 4 {
		t.Fatalf("items: got %d, want the two invoices and the two memos' items", len(its))
	}
	for i, want := range []string{"10.00 EUR", "6.00 EUR"} {
		memo, _ := its[i]["credit_memo"].(map[string]any)
		if memo == nil || amount(t, memo, "amount") != want {
			t.Fatalf("item %d's credit memo: got %v, want one of %s", i+1, memo, want)
		}
		var source uuid.UUID
		pgtest.Scan(t, `SELECT source_document_id FROM receivables.customer_invoice WHERE tenant_id = $1 AND id = $2`, []any{e.Tenant.ID,
			memo["customer_invoice_id"]}, &source)
		if want := sourceOf(got["id"].(string), i+1); source != want {
			t.Errorf("item %d's memo's source: got %s, want %s", i+1, source, want)
		}
	}
}

// TestDifferenceCreditOnAccount (V012): an application of a payment's
// credit on account credits a price reduction by a memo too, its item
// numbered after the payment's; undoing the application leaves the memo
// posted and its credit open again beside the invoice.
func TestDifferenceCreditOnAccount(t *testing.T) {
	e := setupCredits(t)
	_, invoice := e.taxedInvoice(t)
	credit, _ := e.Must(201, "POST", "/v1/incoming-payments", e.onAccount(e.customer, e.receipt(t, 20000, "2026-03-14").ID), "")
	id := credit["id"].(string)
	got, _ := e.Must(201, "POST", "/v1/incoming-payments/"+id+"/applications",
		fmt.Sprintf(`{"posting_date": "2026-03-22", "items": [%s]}`, withResidual(invoice, "10.00", "price_cut", "")), `"1"`)
	its := items(t, got)
	if len(its) != 2 || its[0]["credit_memo"] == nil || its[1]["application_no"] != float64(1) || amount(t, its[1], "amount") != "-10.00 EUR" {
		t.Fatalf("items: got %v, want the invoice with its memo and the memo's item, both of application 1", its)
	}
	var number string
	pgtest.Scan(t, `SELECT source_document_number FROM receivables.customer_invoice WHERE tenant_id = $1 AND kind = 'credit_memo'`, []any{e.Tenant.ID}, &number)
	if want := strings.ReplaceAll(id, "-", "") + "/1"; number != want {
		t.Errorf("the memo's source number: got %s, want %s", number, want)
	}
	e.Must(200, "POST", "/v1/incoming-payments/"+id+"/applications/1:reset", `{"reason": "Wrong invoice"}`, `"2"`)
	page, _ := e.Must(200, "GET", "/v1/open-items?partner_id="+e.customer.String(), "", "")
	if open := items(t, page); len(open) != 3 {
		t.Errorf("the customer's open items: got %v, want the invoice, the memo's credit and the credit on account", open)
	}
	// A second application credits a difference again: its memo is its own source, the payment's item 3.
	_, other := e.taxedInvoice(t)
	again, _ := e.Must(201, "POST", "/v1/incoming-payments/"+id+"/applications",
		fmt.Sprintf(`{"posting_date": "2026-03-23", "items": [%s]}`, withResidual(other, "5.00", "price_cut", "")), `"3"`)
	its = items(t, again)
	if len(its) != 4 || its[2]["credit_memo"] == nil || its[3]["application_no"] != float64(2) {
		t.Fatalf("items: got %v, want application 2's invoice with its memo and the memo's item", its)
	}
	if n := e.memos(t); n != 2 {
		t.Errorf("credit memos: got %d, want one per application", n)
	}
}

// TestDifferenceCreditFailures (V012): applying a payment and a credit on
// account that credit a difference, outside a unit of work and with each
// database statement failing in turn.
func TestDifferenceCreditFailures(t *testing.T) {
	e := setupCredits(t)
	h := endpoints(t)
	_, invoice := e.taxedInvoice(t)
	residual := gen.NewOptIncomingPaymentResidualCreate(gen.IncomingPaymentResidualCreate{Amount: gen.Money{Amount: "10.00", Currency: "EUR"}, Reason: "price_cut"})
	ref := gen.IncomingPaymentItemRef{FiscalYear: 2026, JournalEntryID: entryOf(t, invoice), LineNo: 1, Residual: residual}
	receipt := e.receipt(t, 12900, "2026-03-20")
	credit, _ := e.Must(201, "POST", "/v1/incoming-payments", e.onAccount(e.customer, e.receipt(t, 20000, "2026-03-14").ID), "")
	calls := map[string]func(ctx context.Context) error{
		"apply a payment": func(ctx context.Context) error {
			_, err := h.CreateIncomingPayment(ctx, &gen.IncomingPaymentCreate{LegalEntityID: e.DE, CustomerID: e.customer, ReceiptJournalEntryID: receipt.ID,
				PostingDate: gen.NewOptDate(date(t, "2026-03-21")), Items: []gen.IncomingPaymentItemRef{ref}}, gen.CreateIncomingPaymentParams{})
			return err
		},
		"apply a credit on account": func(ctx context.Context) error {
			_, err := h.ApplyIncomingPaymentOnAccount(ctx, &gen.IncomingPaymentApplicationCreate{Items: []gen.IncomingPaymentItemRef{ref},
				PostingDate: gen.NewOptDate(date(t, "2026-03-22"))}, gen.ApplyIncomingPaymentOnAccountParams{ID: uuid.MustParse(credit["id"].(string))})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}

// TestUAEDifferenceCreditMemo (V012, UAE pack 2026.16's rules): a cash
// discount the customer took and its reason writes off is credited by a
// tax credit note: Desert Rose pays AED 1,543.50 of an invoice of
// 1,575.00 (1,000.00 in Dubai and 500.00 in Abu Dhabi at 5%), the 31.50 a
// discount it took; the memo's items keep their emirates, 21.00 (20.00 and
// 1.00 of VAT) in Dubai and 10.50 (10.00 and 0.50) in Abu Dhabi. An item
// both taking its cash discount by its terms and crediting a difference is
// refused, as any item paid in part taking one.
func TestUAEDifferenceCreditMemo(t *testing.T) {
	e := uaeEnv(t, func(c *config.Company) {
		c.Receivables.PaymentTolerance = config.PaymentTolerance{UnderpaymentAmount: "50.00", UnderpaymentPercent: "5"}
		c.Receivables.PaymentDifferenceReasons = []config.DifferenceReason{{Code: "early_payment", Description: "Cash discount taken",
			Treatment: config.TreatmentWriteOff, Account: "680000", Kind: config.DifferenceCashDiscount}}
		c.TaxSettings.PaymentDifferences = []config.DifferenceTax{
			{Kind: config.DifferenceCashDiscount, Tax: config.DifferenceTaxCreditMemo, Source: "to be confirmed by the tax adviser", PendingSignOff: true}}
	})
	residual := func(ref string) string {
		return strings.ReplaceAll(withResidual(ref, "31.50", "early_payment", ""), `"EUR"`, `"AED"`)
	}
	invoice := e.invoiced(t, "2026-03-10", e.item("1000.00", "S5", "AE-DU"), e.item("500.00", "S5", "AE-AZ"))
	got, _ := e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.receipt(t, 154350, "2026-03-20").ID, residual(itemRef(invoice["journal_entry_id"], 1))), "")
	memo, _ := items(t, got)[0]["credit_memo"].(map[string]any)
	if memo == nil {
		t.Fatalf("item 1: got %v, want its credit memo", items(t, got)[0])
	}
	doc, _ := e.Must(200, "GET", "/v1/customer-invoices/"+memo["customer_invoice_id"].(string), "", "")
	lines := e.jurisdictionLines(t, doc["journal_entry_id"])
	for _, want := range []string{"680000 2000 S5 AE-DU", "680000 1000 S5 AE-AZ", "230000 100 S5 AE-DU", "230000 50 S5 AE-AZ"} {
		if !strings.Contains(lines, want) {
			t.Errorf("the memo's lines: got %s, want %s among them", lines, want)
		}
	}
	// An item taking its cash discount by its terms (2% of 105.00) beside an item whose difference is credited.
	small := e.invoiced(t, "2026-03-10", e.item("100.00", "S5", "AE-DU"))
	both := e.invoiced(t, "2026-03-10", e.item("1000.00", "S5", "AE-DU"), e.item("500.00", "S5", "AE-AZ"))
	got, _ = e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.receipt(t, 164640, "2026-03-20").ID,
		discounted(itemRef(small["journal_entry_id"], 1)), residual(itemRef(both["journal_entry_id"], 1))), "")
	if a := amount(t, items(t, got)[0], "cash_discount"); a != "2.10 AED" {
		t.Errorf("item 1's cash discount: got %s, want 2.10 AED", a)
	}
	if items(t, got)[1]["credit_memo"] == nil {
		t.Errorf("item 2: got %v, want its credit memo", items(t, got)[1])
	}
	again := e.invoiced(t, "2026-03-10", e.item("1000.00", "S5", "AE-DU"), e.item("500.00", "S5", "AE-AZ"))
	p := e.In(t).Problem(422, "ledger.invalid_discount", "POST", "/v1/incoming-payments", e.payment(e.receipt(t, 154350, "2026-03-20").ID,
		discounted(residual(itemRef(again["journal_entry_id"], 1)))), "")
	if field(p) != "items[0].cash_discount" {
		t.Errorf("the refused field: got %v, want items[0].cash_discount", field(p))
	}
}
