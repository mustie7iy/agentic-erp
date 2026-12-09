package receivables_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// Customer down payments (V005; ADR-0063 As built V005): an advance
// requested, received as the customer's special G/L item with its VAT,
// cancelled and reversed.

// advanceRule is the UAE's rule, as its pack 2026.11 brings it.
var advanceRule = config.DownPaymentTax{TaxAtReceipt: true, Source: "UAE Decree-Law No. 8 of 2017 Art. 25(7); Executive Regulation Art. 19"}

// advanceEnv is uaeEnv with the customer down payment account 260000, a
// liability customer reconciliation account, as customer_down_payment,
// the customer_down_payment number range (AD), the rule and extend's
// changes to the company.
func advanceEnv(t *testing.T, rule *config.DownPaymentTax, extend func(*config.Company)) discountEnv {
	t.Helper()
	return advanceEnvOn(t, "2026.9", rule, extend)
}

// advanceEnvOn is advanceEnv on the codes of the UAE pack's version.
func advanceEnvOn(t *testing.T, version string, rule *config.DownPaymentTax, extend func(*config.Company)) discountEnv {
	t.Helper()
	e := uaeEnvOn(t, version, func(c *config.Company, doc *config.Config) {
		c.ChartOfAccounts = append(c.ChartOfAccounts,
			config.Account{Number: "260000", Name: "Down payments received", Type: config.Liability, CustomerReconciliation: true})
		c.AccountDetermination.CustomerDownPayment = "260000"
		c.TaxSettings.DownPayments = rule
		for i, y := range fixture.Years() {
			first := int64(1 + i*100000) // a range may not repeat another year's numbers (config.RangeRepeats)
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: uaeCompany.Code, DocumentType: "customer_down_payment", FiscalYear: y,
				Prefix: "AD", First: first, Last: first + 99999})
		}
		if extend != nil {
			extend(c)
		}
	})
	e.Tenant.Grant(t, "receivables.down_payment.request", e.Tenant.Human)
	return e
}

// advance is the JSON of a down payment of the customer due on 15 March.
func (e discountEnv) advance(amount, code, emirate string) string {
	tax := ""
	if code != "" {
		tax += fmt.Sprintf(`, "tax_code": %q`, code)
	}
	if emirate != "" {
		tax += fmt.Sprintf(`, "tax_jurisdiction": %q`, emirate)
	}
	return fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "amount": {"amount": %q, "currency": %q}, "due_date": "2026-03-15"%s}`,
		e.le, e.customer, amount, e.currency, tax)
}

// requested requests the down payment and returns it.
func (e discountEnv) requested(t *testing.T, body string) map[string]any {
	t.Helper()
	got, _ := e.Must(201, "POST", "/v1/customer-down-payments", body, "")
	return got
}

// received receives the requested down payment with the receipt on 21
// March.
func (e discountEnv) received(t *testing.T, dp map[string]any, receipt uuid.UUID) map[string]any {
	t.Helper()
	got, _ := e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:receive", dp["id"]),
		fmt.Sprintf(`{"receipt_journal_entry_id": %q, "posting_date": "2026-03-21"}`, receipt), fmt.Sprintf(`"%v"`, dp["version"]))
	return got
}

// TestUAEDownPayment (acceptance, V005): AED 10,500.00 requested of a
// customer in Dubai includes AED 500.00 of VAT at 5%. Received with a
// receipt of that amount, one DZ entry offsets the receipt and credits
// the customer's special G/L item A on 260000 with 10,000.00 and output
// tax 500.00 with S5 and AE-DU: the VAT 201 reports the advance in Box 1b
// in the period it was received. The item is among the customer's open
// items but no incoming payment applies it. Reversed, the receipt is open
// again and the VAT 201 shows nothing.
func TestUAEDownPayment(t *testing.T) {
	e := advanceEnv(t, &advanceRule, nil)
	dp := e.requested(t, e.advance("10500.00", "S5", "AE-DU"))
	for field, want := range map[string]string{"status": "requested", "document_number": "AD1", "tax_code": "S5", "tax_jurisdiction": "AE-DU",
		"company_code": uaeCompany.Code, "customer_number": "BP70000003"} {
		if got := fmt.Sprint(dp[field]); got != want {
			t.Errorf("requested %s: got %s, want %s", field, got, want)
		}
	}
	if got := amount(t, dp, "tax_amount"); got != "500.00 AED" {
		t.Errorf("tax_amount: got %s, want 500.00 AED", got)
	}
	receipt := e.receipt(t, 1050000, "2026-03-20")
	got := e.received(t, dp, receipt.ID)
	if got["status"] != "received" || got["receipt_journal_entry_id"] != receipt.ID.String() || got["journal_entry_number"] == nil {
		t.Errorf("received: got status %v, receipt %v, entry %v; want received, %s and its entry", got["status"], got["receipt_journal_entry_id"],
			got["journal_entry_number"], receipt.ID)
	}
	if lines, want := e.jurisdictionLines(t, got["journal_entry_id"]), "103000 1050000 - -; 260000 -1000000 S5 AE-DU; 230000 -50000 S5 AE-DU"; lines != want {
		t.Errorf("the entry: got %s, want %s", lines, want)
	}
	if boxes, want := e.vat201(t, "1b_amount", "1b_vat"), "1b_amount=10000.00 1b_vat=500.00"; boxes != want {
		t.Errorf("the VAT 201: got %s, want %s", boxes, want)
	}
	items, _ := e.Must(200, "GET", fmt.Sprintf("/v1/open-items?legal_entity_id=%s&partner_id=%s", e.le, e.customer), "", "")
	if n := len(items["items"].([]any)); n != 1 || items["items"].([]any)[0].(map[string]any)["special_gl"] != "A" {
		t.Errorf("the customer's open items: got %v, want the down payment alone, special G/L A", items["items"])
	}
	special := itemRef(got["journal_entry_id"], 2)
	e.Problem(409, "ledger.special_gl_item", "POST", "/v1/incoming-payments", e.payment(e.receipt(t, 1050000, "2026-03-20").ID, special), "")

	reversed, _ := e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:reverse", dp["id"]), `{"reason": "paid to the wrong company"}`,
		fmt.Sprintf(`"%v"`, got["version"]))
	if reversed["status"] != "reversed" || reversed["reversal_reason"] != "paid to the wrong company" || reversed["reversal_journal_entry_number"] == nil {
		t.Errorf("reversed: got %v, %v, %v; want reversed with its reason and entry", reversed["status"], reversed["reversal_reason"],
			reversed["reversal_journal_entry_number"])
	}
	if boxes, want := e.vat201(t, "1b_amount", "1b_vat"), "1b_amount=0.00 1b_vat=0.00"; boxes != want {
		t.Errorf("the VAT 201 after the reversal: got %s, want %s", boxes, want)
	}
	e.Must(201, "POST", "/v1/incoming-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "receipt_journal_entry_id": %q,
		"posting_date": "2026-03-21", "items": [], "on_account": true}`, e.le, e.customer, receipt.ID), "")
}

// TestDownPaymentRequests: a down payment's request is cancelled with its
// reason, once; it is read back and listed by company, customer and
// status; a down payment receives only a receipt of its currency and
// amount, open on the house bank's incoming account, while requested, at
// the version read.
func TestDownPaymentRequests(t *testing.T) {
	e := advanceEnv(t, nil, nil)
	plain := e.requested(t, e.advance("700.00", "", ""))
	if got := amount(t, plain, "tax_amount"); got != "0.00 AED" {
		t.Errorf("without a code: got tax %s, want 0.00 AED", got)
	}
	path := fmt.Sprintf("/v1/customer-down-payments/%s", plain["id"])
	e.Problem(422, "receivables.receipt_amount_mismatch", "POST", path+":receive",
		fmt.Sprintf(`{"receipt_journal_entry_id": %q}`, e.receipt(t, 69999, "2026-03-20").ID), `"1"`)
	e.Problem(422, "receivables.receipt_not_open", "POST", path+":receive", fmt.Sprintf(`{"receipt_journal_entry_id": %q}`, uuid.New()), `"1"`)
	euros := e.committed(t, func(ctx context.Context) (ledger.Entry, error) {
		return postings().PostBank(ctx, ledger.BankPosting{LegalEntityID: e.le, DocumentType: "SA", PostingDate: date(t, "2026-03-20"), Currency: "EUR",
			BankAccountID: e.bank, Amount: 70000, CounterAccountID: e.incoming, SourceContext: "payments", SourceDocumentID: uuid.New()})
	})
	e.Problem(422, "receivables.currency_mismatch", "POST", path+":receive", fmt.Sprintf(`{"receipt_journal_entry_id": %q}`, euros.ID), `"1"`)
	e.Problem(412, "request.version_mismatch", "POST", path+":receive", fmt.Sprintf(`{"receipt_journal_entry_id": %q}`, uuid.New()), `"7"`)
	e.Problem(409, "receivables.invalid_status", "POST", path+":reverse", `{"reason": "not received"}`, `"1"`)
	cancelled, _ := e.Must(200, "POST", path+":cancel", `{"reason": "order cancelled"}`, `"1"`)
	if cancelled["status"] != "cancelled" || cancelled["cancel_reason"] != "order cancelled" {
		t.Errorf("cancelled: got %v (%v), want cancelled with its reason", cancelled["status"], cancelled["cancel_reason"])
	}
	e.Problem(409, "receivables.invalid_status", "POST", path+":cancel", `{"reason": "again"}`, `"2"`)
	got, _ := e.Must(200, "GET", path, "", "")
	if got["status"] != "cancelled" || got["version"] != float64(2) {
		t.Errorf("read back: got %v at version %v, want cancelled at 2", got["status"], got["version"])
	}
	e.requested(t, e.advance("100.00", "", ""))
	for query, want := range map[string]int{"": 2, "?status=cancelled": 1, "?legal_entity_id=" + e.le.String(): 2,
		"?customer_id=" + uuid.NewString(): 0, "?page_size=1": 1} {
		t.Run("listed by "+query, func(t *testing.T) {
			page, _ := e.Must(200, "GET", "/v1/customer-down-payments"+query, "", "")
			if n := len(page["items"].([]any)); n != want {
				t.Errorf("got %d down payments, want %d", n, want)
			}
		})
	}
	e.Problem(400, "request.invalid_order_by", "GET", "/v1/customer-down-payments?order_by=amount", "", "")
	e.Problem(404, "request.not_found", "GET", fmt.Sprintf("/v1/customer-down-payments/%s", uuid.New()), "", "")
}

// TestDownPaymentTaxRule: the company's rule says whether a down payment
// names its output tax code. Taxed at receipt (the UAE), one without a
// code is refused; taxed with the final invoice, one with a code is; an
// input code, one of several components and a code without its emirate
// are refused, as are an amount not above zero, a blank reference and an
// unknown currency.
func TestDownPaymentTaxRule(t *testing.T) {
	e := advanceEnv(t, &advanceRule, func(c *config.Company) {
		c.TaxCodes = append(c.TaxCodes, config.TaxCode{Code: "S2", Description: "two levies", Direction: config.TaxOutput, Kind: config.TaxStandard,
			Components: []config.TaxComponent{
				{Key: "vat", AccountKey: config.KeyOutput, Account: "230000", Rates: []config.TaxRate{{RatePercent: "5", ValidFrom: "2026-01-01"}}},
				{Key: "levy", AccountKey: config.KeyOutput, Account: "230000", Rates: []config.TaxRate{{RatePercent: "1", ValidFrom: "2026-01-01"}}}}})
	})
	for name, c := range map[string]struct{ body, code string }{
		"no code where taxed at receipt": {e.advance("105.00", "", ""), "receivables.down_payment_tax_required"},
		"an input code":                  {e.advance("105.00", "V5", ""), "receivables.unknown_tax_code"},
		"several components":             {e.advance("105.00", "S2", ""), "receivables.tax_code_components"},
		"no emirate":                     {e.advance("105.00", "S5", ""), "receivables.tax_jurisdiction_required"},
		"zero":                           {e.advance("0.00", "S5", "AE-DU"), "receivables.amount_not_positive"},
		"a blank reference":              {fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "amount": {"amount": "1.00", "currency": "AED"}, "due_date": "2026-03-15", "reference": " "}`, e.le, e.customer), "receivables.invalid_reference"},
		"an unknown currency":            {fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "amount": {"amount": "1.00", "currency": "XXQ"}, "due_date": "2026-03-15"}`, e.le, e.customer), "receivables.unknown_currency"},
	} {
		t.Run(name, func(t *testing.T) {
			e.Problem(422, c.code, "POST", "/v1/customer-down-payments", c.body, "")
		})
	}
	e.Problem(400, "request.invalid_amount", "POST", "/v1/customer-down-payments", e.advance("1.001", "S5", "AE-DU"), "")
	later := advanceEnv(t, &config.DownPaymentTax{TaxAtReceipt: false, Source: "a deposit is no consideration until applied"}, nil)
	later.Problem(422, "receivables.down_payment_tax_not_charged", "POST", "/v1/customer-down-payments", later.advance("105.00", "S5", "AE-DU"), "")
}

// TestDownPaymentDatabaseFailures: every database error of requesting,
// receiving, cancelling, reversing, reading and listing down payments
// fails the request.
func TestDownPaymentDatabaseFailures(t *testing.T) {
	e := advanceEnv(t, &advanceRule, nil)
	h := endpoints(t)
	s5, du := "S5", "AE-DU"
	create := &gen.CustomerDownPaymentCreate{LegalEntityID: e.le, CustomerID: e.customer, Amount: gen.Money{Amount: "105.00", Currency: "AED"},
		TaxCode: gen.NewOptString(s5), TaxJurisdiction: gen.NewOptString(du), DueDate: date(t, "2026-03-15")}
	outside := context.Background()
	for name, call := range map[string]func() error{
		"request": func() error { _, err := h.RequestDownPayment(outside, receivables.DownPaymentInput{}); return err },
		"receive": func() error {
			_, err := h.ReceiveDownPayment(outside, uuid.New(), nil, receivables.DownPaymentReceipt{})
			return err
		},
		"cancel":  func() error { _, err := h.CancelDownPayment(outside, uuid.New(), nil, "no"); return err },
		"reverse": func() error { _, err := h.ReverseDownPayment(outside, uuid.New(), nil, "no"); return err },
		"get":     func() error { _, err := receivables.GetDownPayment(outside, uuid.New()); return err },
		"list": func() error {
			_, err := h.ListCustomerDownPayments(outside, gen.ListCustomerDownPaymentsParams{})
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("%s outside a unit of work: got nil error, want an error", name)
		}
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "request a down payment", func(ctx context.Context) error {
		_, err := h.CreateCustomerDownPayment(ctx, create, gen.CreateCustomerDownPaymentParams{})
		return err
	})
	requested := e.requested(t, e.advance("105.00", "S5", "AE-DU"))
	id := uuid.MustParse(requested["id"].(string))
	receipt := e.receipt(t, 10500, "2026-03-20")
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "receive a down payment", func(ctx context.Context) error {
		_, err := h.ReceiveCustomerDownPayment(ctx, &gen.CustomerDownPaymentReceive{ReceiptJournalEntryID: receipt.ID, PostingDate: gen.NewOptDate(date(t, "2026-03-21"))},
			gen.ReceiveCustomerDownPaymentParams{ID: id, IfMatch: `"1"`})
		return err
	})
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "cancel a down payment", func(ctx context.Context) error {
		_, err := h.CancelCustomerDownPayment(ctx, &gen.ReasonInput{Reason: "no"}, gen.CancelCustomerDownPaymentParams{ID: id, IfMatch: `"1"`})
		return err
	})
	got := e.received(t, requested, receipt.ID)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "reverse a down payment", func(ctx context.Context) error {
		_, err := h.ReverseCustomerDownPayment(ctx, &gen.ReasonInput{Reason: "no"}, gen.ReverseCustomerDownPaymentParams{ID: id, IfMatch: fmt.Sprintf(`"%v"`, got["version"])})
		return err
	})
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "read a down payment", func(ctx context.Context) error {
		_, err := h.GetCustomerDownPayment(ctx, gen.GetCustomerDownPaymentParams{ID: id})
		return err
	})
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "list down payments", func(ctx context.Context) error {
		_, err := h.ListCustomerDownPayments(ctx, gen.ListCustomerDownPaymentsParams{})
		return err
	})
}

// clear clears the down payment against the invoice with the body's
// amount and posting date and returns it.
func (e discountEnv) clear(t *testing.T, dp, invoice map[string]any, extra string) map[string]any {
	t.Helper()
	got, _ := e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:clear", dp["id"]),
		fmt.Sprintf(`{"customer_invoice_id": "%v", "posting_date": "2026-03-25"%s}`, invoice["id"], extra), fmt.Sprintf(`"%v"`, dp["version"]))
	return got
}

// clearing is the down payment's clearing i.
func clearing(dp map[string]any, i int) map[string]any {
	return dp["clearings"].([]any)[i].(map[string]any)
}

// TestUAEDownPaymentClearing (acceptance, V005): the down payment of AED
// 10,500.00 with 500.00 of VAT is cleared against the final invoice of
// 20,000.00 and 1,000.00 of VAT in two parts. The first, 4,200.00, takes
// back 200.00 of VAT, the tax left in proportion: one AB entry debits the
// special item 10,000.00, credits 6,000.00 back as the item left open,
// debits the output tax 200.00 with S5 and AE-DU and credits the customer
// 4,200.00. The second takes the rest, 6,300.00 with the 300.00 of VAT
// left, and the down payment is cleared. The VAT 201 reports the
// supply's tax once: 20,000.00 and 1,000.00 in Box 1b. The customer owes
// the invoice less the down payment. Reversing the latest clearing makes
// the rest open again; the receipt cannot be undone while a part stays
// cleared.
func TestUAEDownPaymentClearing(t *testing.T) {
	e := advanceEnv(t, &advanceRule, nil)
	dp := e.received(t, e.requested(t, e.advance("10500.00", "S5", "AE-DU")), e.receipt(t, 1050000, "2026-03-20").ID)
	invoice := e.invoiced(t, "2026-03-24", e.item("20000.00", "S5", "AE-DU"))
	first := e.clear(t, dp, invoice, `, "amount": {"amount": "4200.00", "currency": "AED"}`)
	c := clearing(first, 0)
	if first["status"] != "received" || amount(t, c, "amount") != "4200.00 AED" || amount(t, c, "tax_amount") != "200.00 AED" ||
		amount(t, first, "left_amount") != "6300.00 AED" || amount(t, first, "left_tax_amount") != "300.00 AED" {
		t.Errorf("the first part: got %v with %v, want received, 4200.00 with 200.00 cleared and 6300.00 with 300.00 left", first["status"], c)
	}
	if lines, want := e.jurisdictionLines(t, c["journal_entry_id"]),
		"260000 1000000 - -; 260000 -600000 - -; 230000 20000 S5 AE-DU; 120000 -420000 - -"; lines != want {
		t.Errorf("the first part's entry: got %s, want %s", lines, want)
	}
	var event string
	pgtest.Scan(t, `SELECT concat_ws(' ', payload->>'legal_entity_code', payload->>'customer_number', payload->'clearing'->>'customer_invoice_number',
			payload->'clearing'->'amount'->>'amount', payload->'clearing'->'tax_amount'->>'amount', payload->'left_amount'->>'amount')
		FROM receivables.outbox WHERE tenant_id = $1 AND aggregate_id = $2 AND payload->>'change' = 'clear'`, []any{e.Tenant.ID, dp["id"]}, &event)
	if want := fmt.Sprintf("%s BP70000003 %v 4200.00 200.00 6300.00", uaeCompany.Code, invoice["document_number"]); event != want {
		t.Errorf("the clear event: got %q, want %q", event, want)
	}
	e.Problem(409, "receivables.down_payment_cleared", "POST", fmt.Sprintf("/v1/customer-down-payments/%s:reverse", dp["id"]), `{"reason": "x"}`,
		fmt.Sprintf(`"%v"`, first["version"]))
	last := e.clear(t, first, invoice, "")
	if last["status"] != "cleared" || amount(t, clearing(last, 1), "amount") != "6300.00 AED" || amount(t, clearing(last, 1), "tax_amount") != "300.00 AED" {
		t.Errorf("the rest: got %v with %v, want cleared, 6300.00 with 300.00", last["status"], clearing(last, 1))
	}
	if boxes, want := e.vat201(t, "1b_amount", "1b_vat"), "1b_amount=20000.00 1b_vat=1000.00"; boxes != want {
		t.Errorf("the VAT 201: got %s, want %s, the supply's tax once", boxes, want)
	}
	items, _ := e.Must(200, "GET", fmt.Sprintf("/v1/open-items?legal_entity_id=%s&partner_id=%s", e.le, e.customer), "", "")
	var owed []string
	for _, it := range items["items"].([]any) {
		owed = append(owed, fmt.Sprintf("%v %v", amount(t, it.(map[string]any), "amount"), it.(map[string]any)["special_gl"]))
	}
	slices.Sort(owed) // the order of the entries' ids, not of their posting
	if got, want := fmt.Sprint(owed), "[-4200.00 AED <nil> -6300.00 AED <nil> 21000.00 AED <nil>]"; got != want {
		t.Errorf("the customer's open items: got %s, want %s", got, want)
	}
	reset, _ := e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:reverseClearing", dp["id"]), "", fmt.Sprintf(`"%v"`, last["version"]))
	if reset["status"] != "received" || clearing(reset, 1)["status"] != "reset" || clearing(reset, 1)["reversal_journal_entry_number"] == nil ||
		amount(t, reset, "left_amount") != "6300.00 AED" {
		t.Errorf("the rest reversed: got %v, %v, want received with 6300.00 left and the clearing reset", reset["status"], clearing(reset, 1))
	}
	if boxes, want := e.vat201(t, "1b_amount", "1b_vat"), "1b_amount=26000.00 1b_vat=1300.00"; boxes != want {
		t.Errorf("the VAT 201 with 6,300.00 of the advance not cleared: got %s, want %s", boxes, want)
	}
}

// TestDownPaymentClearingRefusals: a down payment clears only while
// received, at the version read, against a posted invoice of its customer
// (an unknown or draft one refused), for more than zero in its currency,
// at most what is left of it and what the invoice can still take, not
// before the invoice; a clearing is reversed only when one is in force.
// An invoice's credit memos and the clearings against it together never
// take more than its gross, whichever comes first.
func TestDownPaymentClearingRefusals(t *testing.T) {
	e := advanceEnv(t, &advanceRule, nil)
	requested := e.requested(t, e.advance("1050.00", "S5", "AE-DU"))
	path := fmt.Sprintf("/v1/customer-down-payments/%s", requested["id"])
	invoice := e.invoiced(t, "2026-03-24", e.item("500.00", "S5", "AE-DU"))
	body := func(id any, extra string) string {
		return fmt.Sprintf(`{"customer_invoice_id": "%v", "posting_date": "2026-03-25"%s}`, id, extra)
	}
	e.Problem(409, "receivables.invalid_status", "POST", path+":clear", body(invoice["id"], ""), `"1"`)
	e.Problem(409, "receivables.invalid_status", "POST", path+":reverseClearing", "", `"1"`)
	dp := e.received(t, requested, e.receipt(t, 105000, "2026-03-20").ID)
	version := fmt.Sprintf(`"%v"`, dp["version"])
	draft := e.entered(t, fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": "2026-03-24", "currency": "AED", "items": [%s]}`,
		e.le, e.customer, e.item("10.00", "S5", "AE-DU")))
	for name, c := range map[string]struct{ body, code string }{
		"an unknown invoice":         {body(uuid.New(), ""), "request.reference_not_found"},
		"a draft":                    {body(draft, ""), "receivables.not_the_customers_invoice"},
		"zero":                       {body(invoice["id"], `, "amount": {"amount": "0.00", "currency": "AED"}`), "receivables.amount_not_positive"},
		"another currency":           {body(invoice["id"], `, "amount": {"amount": "1.00", "currency": "EUR"}`), "receivables.currency_mismatch"},
		"more than the down payment": {body(invoice["id"], `, "amount": {"amount": "1050.01", "currency": "AED"}`), "receivables.clearing_exceeds_down_payment"},
		"more than the invoice":      {body(invoice["id"], `, "amount": {"amount": "525.01", "currency": "AED"}`), "receivables.clearing_exceeds_invoice"},
		"before the invoice":         {fmt.Sprintf(`{"customer_invoice_id": "%v", "posting_date": "2026-03-23"}`, invoice["id"]), "receivables.clearing_before_invoice"},
	} {
		t.Run(name, func(t *testing.T) { e.Problem(422, c.code, "POST", path+":clear", c.body, version) })
	}
	e.Problem(400, "request.invalid_amount", "POST", path+":clear", body(invoice["id"], `, "amount": {"amount": "1.001", "currency": "AED"}`), version)
	e.Problem(412, "request.version_mismatch", "POST", path+":clear", body(invoice["id"], ""), `"9"`)
	e.Problem(409, "receivables.no_clearing", "POST", path+":reverseClearing", "", version)
	whole := e.clear(t, dp, invoice, "")
	if whole["status"] != "received" || amount(t, clearing(whole, 0), "amount") != "525.00 AED" || amount(t, clearing(whole, 0), "tax_amount") != "25.00 AED" {
		t.Errorf("without an amount: got %v with %v, want received, the invoice's 525.00 with 25.00", whole["status"], clearing(whole, 0))
	}
	e.Problem(422, "receivables.amount_not_positive", "POST", path+":clear", body(invoice["id"], ""), fmt.Sprintf(`"%v"`, whole["version"]))
	memo := func(of any) string {
		return e.entered(t, fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "kind": "credit_memo", "reference_invoice_id": "%v", "invoice_date": "2026-03-25",
			"currency": "AED", "items": [%s]}`, e.le, e.customer, of, e.item("500.00", "S5", "AE-DU")))
	}
	e.Problem(422, "receivables.credit_exceeds_invoice", "POST", "/v1/customer-invoices/"+memo(invoice["id"])+":post", `{"posting_date": "2026-03-25"}`, `"1"`)
	credited := e.invoiced(t, "2026-03-24", e.item("500.00", "S5", "AE-DU"))
	e.post(t, memo(credited["id"]), "2026-03-25")
	e.Problem(422, "receivables.clearing_exceeds_invoice", "POST", path+":clear", body(credited["id"], `, "amount": {"amount": "1.00", "currency": "AED"}`),
		fmt.Sprintf(`"%v"`, whole["version"]))
}

// TestDownPaymentClearingDatabaseFailures: every database error of
// clearing a down payment and reversing a clearing fails the request, as
// does either outside a unit of work.
func TestDownPaymentClearingDatabaseFailures(t *testing.T) {
	e := advanceEnv(t, &advanceRule, nil)
	h := endpoints(t)
	outside := context.Background()
	if _, err := h.ClearDownPayment(outside, uuid.New(), nil, receivables.DownPaymentClearingInput{}); err == nil {
		t.Error("clear outside a unit of work: got nil error, want an error")
	}
	if _, err := h.ReverseDownPaymentClearing(outside, uuid.New(), nil); err == nil {
		t.Error("reverse a clearing outside a unit of work: got nil error, want an error")
	}
	dp := e.received(t, e.requested(t, e.advance("1050.00", "S5", "AE-DU")), e.receipt(t, 105000, "2026-03-20").ID)
	id := uuid.MustParse(dp["id"].(string))
	invoice := e.invoiced(t, "2026-03-24", e.item("2000.00", "S5", "AE-DU"))
	part := &gen.CustomerDownPaymentClear{CustomerInvoiceID: uuid.MustParse(invoice["id"].(string)), Amount: gen.NewOptMoney(gen.Money{Amount: "420.00", Currency: "AED"}),
		PostingDate: gen.NewOptDate(date(t, "2026-03-25"))}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "clear a down payment", func(ctx context.Context) error {
		_, err := h.ClearCustomerDownPayment(ctx, part, gen.ClearCustomerDownPaymentParams{ID: id, IfMatch: fmt.Sprintf(`"%v"`, dp["version"])})
		return err
	})
	cleared := e.clear(t, dp, invoice, `, "amount": {"amount": "420.00", "currency": "AED"}`)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "reverse a clearing", func(ctx context.Context) error {
		_, err := h.ReverseCustomerDownPaymentClearing(ctx, gen.ReverseCustomerDownPaymentClearingParams{ID: id, IfMatch: fmt.Sprintf(`"%v"`, cleared["version"])})
		return err
	})
}
