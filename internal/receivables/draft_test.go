package receivables_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// TestChangeDraft (V002 acceptance): a draft's date, posting date, payment
// term and items are changed at the version read, its tax calculated again
// and its number, company, customer and kind kept; the change publishes
// CustomerInvoiceChanged from draft to draft; the changed draft posts
// with what it was changed to.
func TestChangeDraft(t *testing.T) {
	e := setup(t)
	id := e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", "A1")))
	entered, _ := e.Must(200, "GET", "/v1/customer-invoices/"+id, "", "")
	body := `{"invoice_date": "2026-03-11", "posting_date": "2026-03-12", "payment_term_code": "NT14", "items": [` + e.item("40.00", "A1") + `, ` + e.item("10.00", "") + `]}`
	got, tag := e.Must(200, "PATCH", "/v1/customer-invoices/"+id, body, `"1"`)
	fields(t, "the changed draft", got, map[string]any{"status": "draft", "invoice_date": "2026-03-11", "posting_date": "2026-03-12",
		"document_number": entered["document_number"], "payment_term_code": "NT14", "net_amount": eur("50.00"), "tax_amount": eur("7.60"), "gross_amount": eur("57.60"), "version": 2})
	is(t, "ETag", tag, `"2"`)
	is(t, "items", len(got["items"].([]any)), 2)
	fields(t, "CustomerInvoiceChanged", e.changedAt(t, id, 2), map[string]any{"status": "draft", "status_before": "draft",
		"invoice_date": "2026-03-11", "gross_amount": eur("57.60"), "version": float64(2)})
	t.Run("a field cleared and the items kept", func(t *testing.T) {
		got, _ := e.Must(200, "PATCH", "/v1/customer-invoices/"+id, `{"posting_date": null, "payment_term_code": null}`, `"2"`)
		fields(t, "the draft", got, map[string]any{"gross_amount": eur("57.60"), "version": 3})
		for _, f := range []string{"posting_date", "payment_term_code"} {
			if _, ok := got[f]; ok {
				t.Errorf("%s: got %v, want none", f, got[f])
			}
		}
	})
	t.Run("fewer items refused, one added", func(t *testing.T) {
		p := e.Problem(422, "receivables.draft_items_not_removable", "PATCH", "/v1/customer-invoices/"+id, `{"items": [`+e.item("50.00", "")+`]}`, `"3"`)
		if detail, _ := p["detail"].(string); !strings.Contains(detail, id+":cancel") {
			t.Errorf("detail: got %q, want it to name the draft's cancellation", detail)
		}
		more := `{"items": [` + e.item("40.00", "A1") + `, ` + e.item("10.00", "") + `, ` + e.item("5.00", "") + `]}`
		got, _ := e.Must(200, "PATCH", "/v1/customer-invoices/"+id, more, `"3"`)
		fields(t, "the draft with an item added", got, map[string]any{"gross_amount": eur("62.60"), "version": 4})
		is(t, "items", len(got["items"].([]any)), 3)
	})
	posted, _ := e.Must(200, "POST", "/v1/customer-invoices/"+id+":post", `{"posting_date": "2026-03-12"}`, `"4"`)
	fields(t, "the changed draft, posted", posted, map[string]any{"status": "posted", "gross_amount": eur("62.60"), "document_number": entered["document_number"]})
}

// TestRemovedItemNotRead (V002; ADR-0063 As built V002): an item marked
// removed, as the next release marks the items a change takes off a
// draft, is read by none of the draft's readers, all of which read the
// items through the context's one select: the document as answered and
// listed, its posting's entry and, posted, the document an e-invoice is
// rendered from (GetInvoice).
func TestRemovedItemNotRead(t *testing.T) {
	e := setup(t)
	id := e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("40.00", "A1"), e.item("10.00", "")))
	pgtest.Exec(t, `UPDATE receivables.customer_invoice_item SET is_removed = true WHERE customer_invoice_id = $1 AND item_no = 2`, id)
	pgtest.Exec(t, `UPDATE receivables.customer_invoice SET net_amount = 4000, gross_amount = 4760, version = version + 1 WHERE id = $1`, id)
	got, _ := e.Must(200, "GET", "/v1/customer-invoices/"+id, "", "")
	is(t, "items read", len(got["items"].([]any)), 1)
	posted, _ := e.Must(200, "POST", "/v1/customer-invoices/"+id+":post", `{"posting_date": "2026-03-12"}`, `"2"`)
	fields(t, "the posted document", posted, map[string]any{"status": "posted", "gross_amount": eur("47.60")})
	is(t, "items of the posted document", len(posted["items"].([]any)), 1)
	var lines int
	pgtest.Scan(t, `SELECT count(*) FROM ledger.journal_line WHERE journal_entry_id = $1 AND ledger_id = (SELECT ledger_id FROM ledger.journal_line
		WHERE journal_entry_id = $1 LIMIT 1)`, []any{posted["journal_entry_id"]}, &lines)
	is(t, "the entry's lines: the receivable, the one item's revenue and its tax", lines, 3)
	err := e.inRequest(t, func(ctx context.Context) error {
		v, err := receivables.GetInvoice(ctx, uuid.MustParse(id))
		if err == nil {
			is(t, "items of the document an e-invoice is rendered from", len(v.Items), 1)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestChangeMemoDraft (V002): a draft credit memo is changed to credit
// another posted invoice of the customer, and a draft debit memo's
// items are changed, each validated as its kind is on entry.
func TestChangeMemoDraft(t *testing.T) {
	e := setup(t)
	first := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", "A1"))), "2026-03-12")
	second := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("200.00", "A1"))), "2026-03-12")
	memo := e.entered(t, e.memo(e.customer, first["id"].(string), "2026-03-13", e.item("10.00", "A1")))
	got, _ := e.Must(200, "PATCH", "/v1/customer-invoices/"+memo, `{"reference_invoice_id": "`+second["id"].(string)+`"}`, `"1"`)
	fields(t, "the changed credit memo", got, map[string]any{"kind": "credit_memo", "reference_invoice_id": second["id"],
		"reference_invoice_number": second["document_number"], "gross_amount": eur("11.90")})
	e.Problem(422, "receivables.invalid_reference_invoice", "PATCH", "/v1/customer-invoices/"+memo, `{"reference_invoice_id": "`+memo+`"}`, `"2"`)
	debit := e.entered(t, e.debitMemo(e.customer, "2026-03-10", e.item("10.00", "")))
	got, _ = e.Must(200, "PATCH", "/v1/customer-invoices/"+debit, `{"items": [`+e.item("15.00", "")+`]}`, `"1"`)
	fields(t, "the changed debit memo", got, map[string]any{"kind": "debit_memo", "gross_amount": eur("15.00")})
	e.Problem(422, "receivables.reference_not_allowed", "PATCH", "/v1/customer-invoices/"+debit, `{"reference_invoice_id": "`+first["id"].(string)+`"}`, `"2"`)
}

// TestChangeDraftRefused (V002): what an entry refuses is refused, a date
// in another fiscal year than the number's, a document that is not a
// draft, one another context entered; nothing changes.
func TestChangeDraftRefused(t *testing.T) {
	e := setup(t)
	id := e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", "A1")))
	path := "/v1/customer-invoices/" + id
	// January 2027, a fiscal year of the company's calendar other than the
	// draft's.
	pgtest.Exec(t, `INSERT INTO ledger.fiscal_period (tenant_id, calendar_id, fiscal_year, period, start_date, end_date)
		SELECT tenant_id, fiscal_calendar_id, 2027, 1, '2027-01-01', '2027-01-31' FROM tenancy.legal_entity WHERE id = $1`, e.DE)
	e.Problem(400, "request.invalid_body", "PATCH", path, `{"items": []}`, `"1"`)
	for _, c := range []struct{ name, body, code, field string }{
		{"an unknown tax code", `{"items": [` + e.item("1.00", "ZZ") + `]}`, "receivables.unknown_tax_code", "items[0].tax_code"},
		{"a reference on an invoice", `{"reference_invoice_id": "` + uuid.NewString() + `"}`, "receivables.reference_not_allowed", "reference_invoice_id"},
		{"another fiscal year", `{"invoice_date": "2027-01-04"}`, "receivables.invoice_date_other_year", "invoice_date"},
		{"another currency than the items'", `{"currency": "USD"}`, "receivables.currency_mismatch", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := e.Problem(422, c.code, "PATCH", path, c.body, `"1"`)
			if c.field != "" {
				is(t, "the field refused", field(p), c.field)
			}
		})
	}
	e.Problem(412, "request.version_mismatch", "PATCH", path, `{"invoice_date": "2026-03-11"}`, `"7"`)
	e.post(t, id, "2026-03-12")
	e.Problem(409, "receivables.invalid_status", "PATCH", path, `{"invoice_date": "2026-03-11"}`, `"2"`)
	e.Problem(409, "receivables.invalid_status", "POST", path+":cancel", `{"reason": "Too late."}`, `"2"`)
	t.Run("a draft another context entered", func(t *testing.T) {
		draft := e.sourcedDraft(t)
		e.Problem(409, "receivables.entered_from_source", "PATCH", "/v1/customer-invoices/"+draft, `{"invoice_date": "2026-03-11"}`, `"1"`)
		e.Problem(409, "receivables.entered_from_source", "POST", "/v1/customer-invoices/"+draft+":cancel", `{"reason": "Wrong."}`, `"1"`)
	})
}

// TestCancelDraft (V002 acceptance): a draft is cancelled once with its
// reason, keeps its number, publishes CustomerInvoiceChanged without the
// reason, and is neither changed nor posted after.
func TestCancelDraft(t *testing.T) {
	e := setup(t)
	id := e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", "A1")))
	path := "/v1/customer-invoices/" + id
	e.Problem(422, "request.validation_failed", "POST", path+":cancel", `{"reason": "  "}`, `"1"`)
	e.Problem(400, "request.invalid_body", "POST", path+":cancel", `{"reason": "`+strings.Repeat("r", 201)+`"}`, `"1"`)
	got, _ := e.Must(200, "POST", path+":cancel", `{"reason": "Entered twice."}`, `"1"`)
	fields(t, "the cancelled draft", got, map[string]any{"status": "cancelled", "cancellation_reason": "Entered twice.", "version": 2})
	payload := e.changedAt(t, id, 2)
	fields(t, "CustomerInvoiceChanged", payload, map[string]any{"status": "cancelled", "status_before": "draft"})
	if _, ok := payload["reason"]; ok {
		t.Errorf("the event: got a reason, want none")
	}
	e.Problem(409, "receivables.invalid_status", "POST", path+":cancel", `{"reason": "Again."}`, `"2"`)
	e.Problem(409, "receivables.invalid_status", "PATCH", path, `{"invoice_date": "2026-03-11"}`, `"2"`)
	e.Problem(409, "receivables.invalid_status", "POST", path+":post", `{"posting_date": "2026-03-12"}`, `"2"`)
}

// sourcedDraft is a draft debit memo another context entered from its
// document and has not posted.
func (e env) sourcedDraft(t *testing.T) string {
	t.Helper()
	h := endpoints(t)
	var id uuid.UUID
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		v, err := h.CreateInvoice(ctx, receivables.Input{LegalEntityID: e.DE, CustomerID: e.customer, Kind: receivables.KindDebitMemo,
			InvoiceDate: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), Currency: "EUR",
			Items:  []receivables.ItemInput{{AccountID: e.revenue, Net: receivables.Amount{Value: "5.00", Currency: "EUR"}}},
			Source: &receivables.Source{ID: uuid.Must(uuid.NewV7()), Number: "DN100001"}})
		id = v.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id.String()
}

// changedAt is the payload of the document's CustomerInvoiceChanged at
// the version.
func (e env) changedAt(t *testing.T, id string, version int) map[string]any {
	t.Helper()
	var payload map[string]any
	pgtest.Scan(t, `SELECT payload FROM receivables.outbox WHERE tenant_id = $1 AND aggregate_id = $2
		AND event_type = 'com.example.erp.receivables.customer_invoice_changed.v1' AND (payload->>'version')::int = $3`,
		[]any{e.Tenant.ID, id, version}, &payload)
	return payload
}
