package receivables_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// TestReverseInvoice (V001 acceptance): a posted customer invoice entered
// by a person is reversed from the invoice on its own posting date: the
// reversal entry is its entry with the signs turned, document type DR
// and its source kept, its tax items taken back; its item and the
// reversal's are cleared and the customer owes nothing; the invoice is
// reversed with its reversal and reason, CustomerInvoiceReversed carries
// the kind and the signed totals and no reason; reversed once.
func TestReverseInvoice(t *testing.T) {
	e := setup(t)
	invoice := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", "A1"))), "2026-03-12")
	id, entry := invoice["id"].(string), invoice["journal_entry_id"].(string)
	got := e.reverse(t, id, `{"reason": "Invoiced the wrong customer."}`)
	fields(t, "the reversed invoice", got, map[string]any{"status": "reversed", "kind": "invoice", "reversal_posting_date": "2026-03-12",
		"reversal_reason": "Invoiced the wrong customer.", "journal_entry_id": entry, "gross_amount": eur("119.00"), "version": 3})
	reversal := got["reversal_entry_id"].(string)
	var docType, text string
	pgtest.Scan(t, `SELECT document_type, header_text FROM ledger.journal_entry WHERE tenant_id = $1 AND id = $2`,
		[]any{e.Tenant.ID, reversal}, &docType, &text)
	is(t, "the reversal's document type and text", docType+" / "+text, "DR / Reversal of customer invoice "+invoice["document_number"].(string))
	if got, want := show(e.entryLines(t, reversal)), "120000 -11900 - true; 400000 10000 A1 false; 230000 1900 A1 false; "; got != want {
		t.Errorf("the reversal's lines: got %s, want %s", got, want)
	}
	is(t, "the customer's open items", len(e.openItems(t, e.customer)), 0)
	fields(t, "CustomerInvoiceReversed", e.outboxPayload(t, id, "customer_invoice_reversed"), map[string]any{"kind": "invoice",
		"gross_amount": eur("119.00"), "tax_amount": eur("19.00"), "reversal_entry_id": reversal, "status": "reversed", "status_before": "posted"})
	e.Problem(409, "receivables.invalid_status", "POST", "/v1/customer-invoices/"+id+":reverse", reverseBecause, `"3"`)
}

// TestReverseInvoiceStoodOn (V001): an invoice a posted credit memo names
// is refused, naming the memo by number and id, until the memo is reversed; a draft
// memo naming the invoice no longer posts once the invoice is reversed;
// an invoice entered from a sales document is corrected there; a paid
// invoice is refused with the clearing to undo; and nothing posts.
func TestReverseInvoiceStoodOn(t *testing.T) {
	e := setup(t)
	invoice := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", "A1"))), "2026-03-12")["id"].(string)
	memo := e.post(t, e.entered(t, e.memo(e.customer, invoice, "2026-03-13", e.item("10.00", "A1"))), "2026-03-13")
	draft := e.entered(t, e.memo(e.customer, invoice, "2026-03-14", e.item("5.00", "")))
	path := "/v1/customer-invoices/" + invoice + ":reverse"
	before := e.entries(t)
	p := e.Problem(409, "receivables.invoice_has_corrections", "POST", path, reverseBecause, `"2"`)
	if detail, _ := p["detail"].(string); !strings.Contains(detail, fmt.Sprintf("(%v %v)", memo["document_number"], memo["id"])) {
		t.Errorf("detail: got %q, want it to name credit memo %v by number and id", detail, memo["document_number"])
	}
	is(t, "journal entries the refusal posted", e.entries(t)-before, 0)
	e.reverse(t, memo["id"].(string), reverseBecause)
	if got := e.reverse(t, invoice, reverseBecause); got["status"] != "reversed" {
		t.Fatalf("the invoice once its memo is reversed: got %v, want reversed", got["status"])
	}
	t.Run("a draft memo naming the reversed invoice", func(t *testing.T) {
		p := e.Problem(422, "receivables.invalid_reference_invoice", "POST", "/v1/customer-invoices/"+draft+":post", `{"posting_date": "2026-03-15"}`, `"1"`)
		is(t, "the field refused", field(p), "reference_invoice_id")
	})
	t.Run("an invoice sales entered", func(t *testing.T) {
		billed := e.sourced(t, receivables.KindInvoice, uuid.Must(uuid.NewV7()), "BD100001").String()
		e.Problem(409, "receivables.entered_from_source", "POST", "/v1/customer-invoices/"+billed+":reverse", reverseBecause, `"2"`)
	})
	t.Run("a paid invoice", func(t *testing.T) {
		paid := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("50.00", ""))), "2026-03-10")
		e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, e.receipt(t, 5000, "2026-03-14").ID, "2026-03-15",
			itemRef(paid["journal_entry_id"], 1)), "")
		p := e.Problem(409, "receivables.document_cleared", "POST", "/v1/customer-invoices/"+paid["id"].(string)+":reverse", reverseBecause, `"2"`)
		if detail, _ := p["detail"].(string); !strings.Contains(detail, "paid") {
			t.Errorf("detail: got %q, want it to say the item may be paid", detail)
		}
	})
}

// TestReverseInvoiceWithAdvanceCleared (V001 × V005): an invoice a down
// payment is cleared against is refused, naming the down payment once,
// until the clearing is reversed; then it is reversed.
func TestReverseInvoiceWithAdvanceCleared(t *testing.T) {
	e := advanceEnv(t, &advanceRule, nil)
	dp := e.received(t, e.requested(t, e.advance("1050.00", "S5", "AE-DU")), e.receipt(t, 105000, "2026-03-20").ID)
	invoice := e.invoiced(t, "2026-03-24", e.item("2000.00", "S5", "AE-DU"))
	cleared := e.clear(t, dp, invoice, "")
	path := fmt.Sprintf("/v1/customer-invoices/%v:reverse", invoice["id"])
	p := e.Problem(409, "receivables.down_payments_cleared", "POST", path, reverseBecause, `"2"`)
	if detail, want := p["detail"].(string), fmt.Sprintf("(%v %v)", dp["document_number"], dp["id"]); !strings.Contains(detail, want) {
		t.Errorf("detail: got %q, want it to name down payment %s once", detail, want)
	}
	e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:reverseClearing", dp["id"]), "", fmt.Sprintf(`"%v"`, cleared["version"]))
	got, _ := e.Must(200, "POST", path, reverseBecause, `"2"`)
	is(t, "the invoice once the clearing is reversed", got["status"], "reversed")
}

// final is the e-invoicing port answering that the document's e-invoice
// is final (issued).
type final struct{}

func (final) Final(context.Context, uuid.UUID) (bool, error) { return true, nil }

// failing is the e-invoicing port failing.
type failing struct{}

func (failing) Final(context.Context, uuid.UUID) (bool, error) {
	return false, fmt.Errorf("einvoicing down")
}

// TestReverseInvoiceEInvoiced (V001): an invoice whose e-invoice was
// issued is refused, naming the credit memo that corrects it; the
// port's failure is the request's error; nothing changes.
func TestReverseInvoiceEInvoiced(t *testing.T) {
	e := setup(t)
	invoice := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", "A1"))), "2026-03-12")["id"].(string)
	reverse := func(port receivables.EInvoices) error {
		h := endpoints(t)
		h.EInvoices = port
		return e.inRequest(t, func(ctx context.Context) error {
			_, err := h.ReverseInvoice(ctx, uuid.MustParse(invoice), etag.IfMatch(`"2"`), receivables.Reversal{Reason: "Wrong customer."})
			return err
		})
	}
	err := reverse(final{})
	if p := problem.From(err); p.Code != "receivables.invoice_not_reversible" || !strings.Contains(p.Detail, "credit memo") {
		t.Errorf("got %v, want 409 receivables.invoice_not_reversible naming the credit memo", err)
	}
	if err := reverse(failing{}); err == nil || !strings.Contains(err.Error(), "einvoicing down") {
		t.Errorf("got %v, want the port's error", err)
	}
	got, _ := e.Must(200, "GET", "/v1/customer-invoices/"+invoice, "", "")
	is(t, "the invoice's status", got["status"], "posted")
}

// TestHoldInvoice: e-invoicing holds a document of a company the caller
// may act in and reads its status; another's, or none, is not found.
func TestHoldInvoice(t *testing.T) {
	e := setup(t)
	invoice := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", "A1"))), "2026-03-12")["id"].(string)
	for _, c := range []struct {
		name, id, want string
	}{
		{"a posted invoice", invoice, "posted"},
		{"none", uuid.Must(uuid.NewV7()).String(), "404"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got string
			err := e.inRequest(t, func(ctx context.Context) error {
				var err error
				got, err = receivables.HoldInvoice(ctx, uuid.MustParse(c.id))
				return err
			})
			if p := problem.From(err); err != nil {
				got = fmt.Sprint(p.Status)
			}
			is(t, "the status held", got, c.want)
		})
	}
	t.Run("another company's", func(t *testing.T) {
		err := apitest.InRequest(t, e.Tenant, e.Reader(t, "us-only", e.US), func(ctx context.Context) error {
			_, err := receivables.HoldInvoice(ctx, uuid.MustParse(invoice))
			return err
		})
		is(t, "the status", problem.From(err).Status, 404)
	})
}

// TestReverseInvoiceTakesTheSegmentBack (batch 141's cross check, V001 ×
// V158, V157): where revenue carries a profitability segment, an
// invoice's revenue line derives the customer's, and its reversal's line
// carries the same segment with the sign turned, so the segment's revenue
// nets to nothing and its margin (ledger.profitability_segment_balance,
// read with the lines not yet projected) loses the invoice. A person's
// invoice posts no cost of sales: a goods issue does, which this does not
// reverse.
func TestReverseInvoiceTakesTheSegmentBack(t *testing.T) {
	e := setupWith(t, func(doc *config.Config) {
		outputCodes("")(doc)
		doc.Controlling.ProfitabilitySegments = []config.SegmentChart{{Chart: "2000", SegmentAccounts: []config.AccountRange{{From: "400000"}}}}
	})
	invoice := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", "A1"))), "2026-03-12")
	got := e.reverse(t, invoice["id"].(string), `{"reason": "Invoiced the wrong customer."}`)
	segmented := func(entry any) string {
		t.Helper()
		var shown string
		pgtest.Scan(t, `SELECT coalesce(string_agg(format('%s %s %s', a.number, l.amount_lc, s.customer_id), '; ' ORDER BY l.line_no), '')
			FROM ledger.journal_line l JOIN ledger.gl_account a ON a.tenant_id = l.tenant_id AND a.id = l.account_id
			JOIN ledger.profitability_segment s ON s.tenant_id = l.tenant_id AND s.id = l.profitability_segment_id
			WHERE l.tenant_id = $1 AND l.journal_entry_id = $2`, []any{e.Tenant.ID, entry}, &shown)
		return shown
	}
	if got, want := segmented(invoice["journal_entry_id"]), "400000 -10000 "+e.customer.String(); got != want {
		t.Errorf("the invoice's lines with a segment: got %q, want %q", got, want)
	}
	if got, want := segmented(got["reversal_entry_id"]), "400000 10000 "+e.customer.String(); got != want {
		t.Errorf("the reversal's lines with a segment: got %q, want %q, the invoice's turned", got, want)
	}
	var lines, net int64
	pgtest.Scan(t, `SELECT count(*), coalesce(sum(l.amount_lc), 0) FROM ledger.journal_line l
		JOIN ledger.profitability_segment s ON s.tenant_id = l.tenant_id AND s.id = l.profitability_segment_id
		WHERE l.tenant_id = $1 AND s.customer_id = $2`, []any{e.Tenant.ID, e.customer}, &lines, &net)
	if lines != 2 || net != 0 {
		t.Errorf("the customer's segment: got %d lines netting %d, want the invoice's and the reversal's, netting 0", lines, net)
	}
}
