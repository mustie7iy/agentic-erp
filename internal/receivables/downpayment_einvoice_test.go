package receivables_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// The tax invoice of an advance (A005; ADR-0061 As built A005): under a
// rule that issues one, an invoice whose e-invoice is final keeps the
// advances cleared against it.

// invoicedAdvanceRule is the UAE's rule as its pack 2026.14 brings it.
var invoicedAdvanceRule = config.DownPaymentTax{TaxAtReceipt: true, Source: advanceRule.Source,
	TaxInvoice: &config.AdvanceTaxInvoice{FinalInvoice: config.AdvanceBalance, Source: "UAE Decree-Law No. 8 of 2017 Art. 25(7), 67(1)"}}

// einvoiced records an e-invoice of the customer document in the status,
// as the e-invoicing context keeps it.
func (e discountEnv) einvoiced(t *testing.T, document any, status string) {
	t.Helper()
	content := `, sha256, size, content_ref) VALUES ($1, $2, $3, $4, 'CI1', $5, 'invoice', '380', '2026-03-24', 'AED', 0, 0, 0, 'pint', 'valid', $6, $6,
		'\x` + fmt.Sprintf("%064x", 1) + `'::bytea, 10, 'k')`
	if status == "invalid" {
		content = `, problems) VALUES ($1, $2, $3, $4, 'CI1', $5, 'invoice', '380', '2026-03-24', 'AED', 0, 0, 0, 'pint', 'invalid', $6, $6, '[{"rule": "r"}]')`
	}
	pgtest.Exec(t, `INSERT INTO einvoicing.outgoing_einvoice (tenant_id, id, legal_entity_id, customer_invoice_id, customer_invoice_number,
		customer_id, kind, type_code, issue_date, currency, net_amount, tax_amount, gross_amount, specification, status, created_by, updated_by`+content,
		e.Tenant.ID, uuid.New(), e.le, document, e.customer, e.Tenant.Human.ID)
}

// TestClearingAfterTheFinalEInvoice (A005): under the rule, an advance
// clears against an invoice whose e-invoice is invalid, but not against
// one whose e-invoice is valid, nor is a clearing against it reversed
// (409 receivables.einvoice_final); under a rule that issues no tax
// invoice for an advance (2026.11 to 2026.13) a valid e-invoice changes
// nothing.
func TestClearingAfterTheFinalEInvoice(t *testing.T) {
	t.Run("under the rule", func(t *testing.T) {
		e := advanceEnv(t, &invoicedAdvanceRule, nil)
		dp := e.received(t, e.requested(t, e.advance("1050.00", "S5", "AE-DU")), e.receipt(t, 105000, "2026-03-20").ID)
		invoice := e.invoiced(t, "2026-03-24", e.item("2000.00", "S5", "AE-DU"))
		e.einvoiced(t, invoice["id"], "invalid")
		part := e.clear(t, dp, invoice, `, "amount": {"amount": "420.00", "currency": "AED"}`)
		pgtest.Exec(t, `UPDATE einvoicing.outgoing_einvoice SET status = 'valid', problems = '[]', sha256 = '\x`+fmt.Sprintf("%064x", 1)+`'::bytea,
			size = 10, content_ref = 'k', version = version + 1 WHERE tenant_id = $1 AND customer_invoice_id = $2`, e.Tenant.ID, invoice["id"])
		path := fmt.Sprintf("/v1/customer-down-payments/%s", dp["id"])
		version := fmt.Sprintf(`"%v"`, part["version"])
		e.Problem(409, "receivables.einvoice_final", "POST", path+":clear",
			fmt.Sprintf(`{"customer_invoice_id": "%v", "posting_date": "2026-03-25"}`, invoice["id"]), version)
		e.Problem(409, "receivables.einvoice_final", "POST", path+":reverseClearing", "", version)
		other := e.invoiced(t, "2026-03-24", e.item("100.00", "S5", "AE-DU"))
		if got := e.clear(t, part, other, ""); amount(t, clearing(got, 1), "amount") != "105.00 AED" {
			t.Errorf("against another invoice: got %v, want 105.00 cleared", clearing(got, 1))
		}
	})
	t.Run("without it", func(t *testing.T) {
		e := advanceEnv(t, &advanceRule, nil)
		dp := e.received(t, e.requested(t, e.advance("1050.00", "S5", "AE-DU")), e.receipt(t, 105000, "2026-03-20").ID)
		invoice := e.invoiced(t, "2026-03-24", e.item("2000.00", "S5", "AE-DU"))
		e.einvoiced(t, invoice["id"], "valid")
		part := e.clear(t, dp, invoice, `, "amount": {"amount": "420.00", "currency": "AED"}`)
		if got, _ := e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:reverseClearing", dp["id"]), "", fmt.Sprintf(`"%v"`, part["version"])); clearing(got, 0)["status"] != "reset" {
			t.Errorf("the clearing reversed: got %v, want reset", clearing(got, 0))
		}
	})
}

// TestClearedAndReceivedAdvances (A005): ClearedAdvances reads the
// clearings in force against an invoice with their down payment's number
// and receipt date, and ReceivedAdvances the company's down payments
// received in a period; both fail outside a unit of work and on every
// database error.
func TestClearedAndReceivedAdvances(t *testing.T) {
	e := advanceEnv(t, &invoicedAdvanceRule, nil)
	dp := e.received(t, e.requested(t, e.advance("1050.00", "S5", "AE-DU")), e.receipt(t, 105000, "2026-03-20").ID)
	invoice := e.invoiced(t, "2026-03-24", e.item("2000.00", "S5", "AE-DU"))
	e.clear(t, dp, invoice, `, "amount": {"amount": "420.00", "currency": "AED"}`)
	id := uuid.MustParse(invoice["id"].(string))
	march := []time.Time{date(t, "2026-03-01"), date(t, "2026-03-31")}
	outside := context.Background()
	if _, err := receivables.ClearedAdvances(outside, id, false); err == nil {
		t.Error("ClearedAdvances outside a unit of work: got nil error, want an error")
	}
	if _, err := receivables.ReceivedAdvances(outside, e.le, march[0], march[1]); err == nil {
		t.Error("ReceivedAdvances outside a unit of work: got nil error, want an error")
	}
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		cleared, err := receivables.ClearedAdvances(ctx, id, true)
		if err != nil {
			return err
		}
		if len(cleared) != 1 || fmt.Sprintln(cleared[0].DownPayment, cleared[0].ReceivedOn.Format(time.DateOnly), *cleared[0].TaxCode, int64(cleared[0].Amount),
			int64(cleared[0].Tax)) != fmt.Sprintln(dp["document_number"], "2026-03-21", "S5", 42000, 2000) {
			t.Errorf("ClearedAdvances: got %+v, want %v of 21 March, S5, 420.00 with 20.00", cleared, dp["document_number"])
		}
		received, err := receivables.ReceivedAdvances(ctx, e.le, march[0], march[1])
		if err != nil {
			return err
		}
		if len(received) != 1 || fmt.Sprintln(received[0].Number, received[0].ReceivedOn.Format(time.DateOnly), received[0].Currency, int64(received[0].Amount)) !=
			fmt.Sprintln(dp["document_number"], "2026-03-21", "AED", 105000) {
			t.Errorf("ReceivedAdvances: got %+v, want %v of 21 March, 1050.00 AED", received, dp["document_number"])
		}
		april, err := receivables.ReceivedAdvances(ctx, e.le, date(t, "2026-04-01"), date(t, "2026-04-30"))
		if len(april) != 0 {
			t.Errorf("ReceivedAdvances in April: got %+v, want none", april)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "read the cleared advances", func(ctx context.Context) error {
		_, err := receivables.ClearedAdvances(ctx, id, true)
		return err
	})
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "read the received advances", func(ctx context.Context) error {
		_, err := receivables.ReceivedAdvances(ctx, e.le, march[0], march[1])
		return err
	})
}

// TestClearingUnderTheRuleDatabaseFailures (A005): under the rule, a
// clearing and its reversal fail on every database error, the e-invoice's
// read included, and a server whose receivables have no e-invoices wired
// refuses them rather than clearing past a final e-invoice.
func TestClearingUnderTheRuleDatabaseFailures(t *testing.T) {
	e := advanceEnv(t, &invoicedAdvanceRule, nil)
	h := endpoints(t)
	dp := e.received(t, e.requested(t, e.advance("1050.00", "S5", "AE-DU")), e.receipt(t, 105000, "2026-03-20").ID)
	id := uuid.MustParse(dp["id"].(string))
	invoice := e.invoiced(t, "2026-03-24", e.item("2000.00", "S5", "AE-DU"))
	part := &gen.CustomerDownPaymentClear{CustomerInvoiceID: uuid.MustParse(invoice["id"].(string)), Amount: gen.NewOptMoney(gen.Money{Amount: "420.00", Currency: "AED"}),
		PostingDate: gen.NewOptDate(date(t, "2026-03-25"))}
	clear := func(h *receivables.Endpoints, version any) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := h.ClearCustomerDownPayment(ctx, part, gen.ClearCustomerDownPaymentParams{ID: id, IfMatch: fmt.Sprintf(`"%v"`, version)})
			return err
		}
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "clear a down payment under the rule", clear(h, dp["version"]))
	unwired := *h
	unwired.EInvoices = nil
	pgtest.WantErr(t, apitest.InRequest(t, e.Tenant, e.Tenant.Human, clear(&unwired, dp["version"])), "no e-invoices are wired")
	cleared := e.clear(t, dp, invoice, `, "amount": {"amount": "420.00", "currency": "AED"}`)
	reverse := func(h *receivables.Endpoints) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := h.ReverseCustomerDownPaymentClearing(ctx, gen.ReverseCustomerDownPaymentClearingParams{ID: id, IfMatch: fmt.Sprintf(`"%v"`, cleared["version"])})
			return err
		}
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "reverse a clearing under the rule", reverse(h))
	pgtest.WantErr(t, apitest.InRequest(t, e.Tenant, e.Tenant.Human, reverse(&unwired)), "no e-invoices are wired")
}

// TestClearingWaitsForTheAdvancesRead (A005, lock order): the e-invoice's
// read of an invoice's advances locks the invoice FOR SHARE and nothing
// else; a clearing locks the down payment, then the invoice FOR UPDATE,
// and so does its reversal. A clearing that comes while a render holds
// the invoice waits for it and then clears; the render never waits for
// a down payment, so the two cannot wait for each other.
func TestClearingWaitsForTheAdvancesRead(t *testing.T) {
	e := advanceEnv(t, &invoicedAdvanceRule, nil)
	dp := e.received(t, e.requested(t, e.advance("1050.00", "S5", "AE-DU")), e.receipt(t, 105000, "2026-03-20").ID)
	invoice := e.invoiced(t, "2026-03-24", e.item("2000.00", "S5", "AE-DU"))
	id := uuid.MustParse(invoice["id"].(string))
	held, letGo, read := make(chan int32, 1), make(chan struct{}), make(chan error, 1)
	release := sync.OnceFunc(func() { close(letGo) })
	t.Cleanup(release) // a failed wait below cannot leave the reader holding its transaction
	go func() {
		read <- apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			if _, err := receivables.ClearedAdvances(ctx, id, true); err != nil {
				held <- 0
				return err
			}
			tx, _, err := reqctx.Request(ctx)
			var pid int32
			if err == nil {
				err = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
			}
			held <- pid
			<-letGo
			return err
		})
	}()
	pid := <-held
	if pid == 0 {
		release()
		t.Fatalf("the render's read: %v", <-read)
	}
	done := make(chan int, 1)
	go func() {
		code, _, _ := e.Do("POST", fmt.Sprintf("/v1/customer-down-payments/%s:clear", dp["id"]),
			fmt.Sprintf(`{"customer_invoice_id": "%v", "posting_date": "2026-03-25"}`, invoice["id"]), fmt.Sprintf(`"%v"`, dp["version"]))
		done <- code
	}()
	blockedBy(t, pid, "the clearing waits for the invoice the render holds")
	release()
	if err := <-read; err != nil {
		t.Fatalf("the render's read: %v", err)
	}
	if code := <-done; code != 200 {
		t.Errorf("the clearing after the render's read: got %d, want 200", code)
	}
}

// TestRenderWaitsForTheClearing (A005, the opposite order): a render that
// comes while a clearing holds the invoice builds its document from the
// advances committed before it, then waits for the clearing at its
// locked read and, finding the clearing committed, is refused (409
// einvoicing.advances_changed) rather than keep an e-invoice that does
// not state it.
func TestRenderWaitsForTheClearing(t *testing.T) {
	e := advanceEnv(t, &invoicedAdvanceRule, nil)
	e.API = apitest.NewWith(t, func(c *app.Config) { c.Objects = blobstore.Dir{Root: t.TempDir()} })
	e.Tenant.Grant(t, "einvoicing.outgoing.render", e.Tenant.Human)
	h := endpoints(t)
	dp := e.received(t, e.requested(t, e.advance("1050.00", "S5", "AE-DU")), e.receipt(t, 105000, "2026-03-20").ID)
	invoice := e.invoiced(t, "2026-03-24", e.item("2000.00", "S5", "AE-DU"))
	held, letGo, cleared := make(chan int32, 1), make(chan struct{}), make(chan error, 1)
	release := sync.OnceFunc(func() { close(letGo) })
	t.Cleanup(release)
	go func() {
		cleared <- apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			_, err := h.ClearCustomerDownPayment(ctx, &gen.CustomerDownPaymentClear{CustomerInvoiceID: uuid.MustParse(invoice["id"].(string)),
				PostingDate: gen.NewOptDate(date(t, "2026-03-25"))}, gen.ClearCustomerDownPaymentParams{ID: uuid.MustParse(dp["id"].(string)),
				IfMatch: fmt.Sprintf(`"%v"`, dp["version"])})
			var pid int32
			if err == nil {
				tx, _, rerr := reqctx.Request(ctx)
				if err = rerr; err == nil {
					err = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
				}
			}
			held <- pid
			<-letGo
			return err
		})
	}()
	pid := <-held
	if pid == 0 {
		release()
		t.Fatalf("the clearing: %v", <-cleared)
	}
	done := make(chan map[string]any, 1)
	go func() {
		_, got, _ := e.Do("POST", "/v1/outgoing-e-invoices", fmt.Sprintf(`{"customer_invoice_id": "%v"}`, invoice["id"]), "")
		done <- got
	}()
	blockedBy(t, pid, "the render's locked read waits for the clearing")
	release()
	if err := <-cleared; err != nil {
		t.Fatalf("the clearing: %v", err)
	}
	if got := <-done; got["code"] != "einvoicing.advances_changed" {
		t.Errorf("the render after the clearing: got %v, want einvoicing.advances_changed", got)
	}
}

// blockedBy waits until a backend of the test's own database waits for a
// lock the backend pid holds.
func blockedBy(t *testing.T, pid int32, what string) {
	t.Helper()
	admin := pgtest.Admin(t)
	pgtest.Eventually(t, 10*time.Second, func() bool {
		var n int
		if err := admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND $1::int = ANY(pg_blocking_pids(pid))`, pid).Scan(&n); err != nil {
			t.Fatalf("read the lock waits: %v", err)
		}
		return n > 0
	}, "%s", what)
}

// TestAdvanceEInvoices (A005, through the API): with object storage, a
// received advance renders as its tax invoice, a 380 numbered as the down
// payment, dated its receipt, of its net and VAT, and the worklist lists
// it as a down payment; an invoice it is cleared against renders the
// balance; a requested advance is not posted; under a rule that issues no
// tax invoice for an advance it is refused.
func TestAdvanceEInvoices(t *testing.T) {
	stored := func(e discountEnv) discountEnv {
		e.API = apitest.NewWith(t, func(c *app.Config) { c.Objects = blobstore.Dir{Root: t.TempDir()} })
		for _, p := range []string{"einvoicing.outgoing.render", "einvoicing.outgoing.read"} {
			e.Tenant.Grant(t, p, e.Tenant.Human)
		}
		return e
	}
	t.Run("under the rule", func(t *testing.T) {
		e := stored(advanceEnv(t, &invoicedAdvanceRule, nil))
		// with a reference, which its line's text carries after its number
		requested := e.requested(t, strings.Replace(e.advance("1050.00", "S5", "AE-DU"), `"due_date"`, `"reference": "Shelving", "due_date"`, 1))
		e.Problem(409, "einvoicing.document_not_posted", "POST", "/v1/outgoing-e-invoices", fmt.Sprintf(`{"customer_invoice_id": "%v"}`, requested["id"]), "")
		dp := e.received(t, requested, e.receipt(t, 105000, "2026-03-20").ID)
		got, _ := e.Must(201, "POST", "/v1/outgoing-e-invoices", fmt.Sprintf(`{"customer_invoice_id": "%v"}`, dp["id"]), "")
		if w, want := fmt.Sprintln(got["type_code"], got["customer_document"], got["customer_invoice_number"], got["issue_date"], amount(t, got, "net_amount"),
			amount(t, got, "tax_amount"), amount(t, got, "gross_amount"), advanceProblems(got)),
			fmt.Sprintln("380", "customer_down_payment", dp["document_number"], "2026-03-21", "1000.00 AED", "50.00 AED", "1050.00 AED", false); w != want {
			t.Errorf("the advance's tax invoice: got %s, want %s", w, want)
		}
		list, _ := e.Must(200, "GET", fmt.Sprintf("/v1/e-invoice-transmission-deadlines?legal_entity_id=%s&key_date=2026-03-31", e.le), "", "")
		var kinds []string
		for _, it := range list["items"].([]any) {
			if m := it.(map[string]any); m["customer_invoice_id"] == dp["id"] {
				kinds = append(kinds, fmt.Sprint(m["kind"], " ", m["issue_date"]))
			}
		}
		if w, want := fmt.Sprint(kinds), "[down_payment 2026-03-21]"; w != want {
			t.Errorf("the worklist's advance: got %s, want %s", w, want)
		}
		invoice := e.invoiced(t, "2026-03-24", e.item("1200.00", "S5", "AE-DU"), e.item("800.00", "S5", "AE-DU"))
		e.clear(t, dp, invoice, "")
		got, _ = e.Must(201, "POST", "/v1/outgoing-e-invoices", fmt.Sprintf(`{"customer_invoice_id": "%v"}`, invoice["id"]), "")
		if w, want := fmt.Sprintln(got["customer_document"], amount(t, got, "net_amount"), amount(t, got, "tax_amount"), amount(t, got, "gross_amount"),
			advanceProblems(got)), fmt.Sprintln("customer_invoice", "1000.00 AED", "50.00 AED", "1050.00 AED", false); w != want {
			t.Errorf("the final invoice: got %s, want %s, the balance", w, want)
		}
	})
	t.Run("without it", func(t *testing.T) {
		e := stored(advanceEnv(t, &advanceRule, nil))
		dp := e.received(t, e.requested(t, e.advance("1050.00", "S5", "AE-DU")), e.receipt(t, 105000, "2026-03-20").ID)
		e.Problem(422, "einvoicing.advance_not_invoiced", "POST", "/v1/outgoing-e-invoices", fmt.Sprintf(`{"customer_invoice_id": "%v"}`, dp["id"]), "")
	})
}

// advanceProblems says whether the e-invoice's problems name its advances.
func advanceProblems(got map[string]any) bool {
	problems, _ := got["problems"].([]any) // none when absent
	for _, p := range problems {
		if p.(map[string]any)["rule"] == "einvoicing.pint_ae.advance" {
			return true
		}
	}
	return false
}

// TestAdvanceEInvoicesDatabaseFailures (A005): under the rule, rendering
// an advance's tax invoice, rendering an invoice an advance is cleared
// against, and the transmission worklist each fail cleanly on every
// database error (the app adapter's reads of the down payment, its
// company, rule, code, entry and amounts, and the locked re-read).
func TestAdvanceEInvoicesDatabaseFailures(t *testing.T) {
	e := advanceEnv(t, &invoicedAdvanceRule, nil)
	pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	if err != nil {
		t.Fatal(err)
	}
	h := app.EInvoicing(app.Config{Objects: blobstore.Dir{Root: t.TempDir()}, FieldKeys: apitest.FieldKeys(), Pages: pages})
	dp := e.received(t, e.requested(t, e.advance("1050.00", "S5", "AE-DU")), e.receipt(t, 105000, "2026-03-20").ID)
	invoice := e.invoiced(t, "2026-03-24", e.item("2000.00", "S5", "AE-DU"))
	e.clear(t, dp, invoice, `, "amount": {"amount": "420.00", "currency": "AED"}`)
	render := func(id any) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := h.CreateOutgoingEInvoice(ctx, &gen.OutgoingEInvoiceRender{CustomerInvoiceID: uuid.MustParse(id.(string))}, gen.CreateOutgoingEInvoiceParams{})
			return err
		}
	}
	for name, call := range map[string]func(ctx context.Context) error{
		"render the advance's tax invoice": render(dp["id"]),
		"render the final invoice":         render(invoice["id"]),
		"the worklist": func(ctx context.Context) error {
			_, err := h.ListEInvoiceTransmissionDeadlines(ctx, gen.ListEInvoiceTransmissionDeadlinesParams{LegalEntityID: e.le, KeyDate: date(t, "2026-03-31")})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call) })
	}
}
