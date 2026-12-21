package receivables_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
)

// TestRefundCreditMemo (V015 acceptance, receivables side): a posted credit
// memo is paid out by :refund, the refund holding its open credit, naming
// the memo and taking its number as the reference, at the memo's version;
// a second refund of it
// is refused by the reservation; cancelled, the memo is refunded again
// with a reference of the caller's. A draft memo, an invoice,
// a memo cleared against its invoice and an unknown document are refused.
func TestRefundCreditMemo(t *testing.T) {
	e := refundSetup(t)
	memo := e.post(t, e.entered(t, e.memo(e.customer, "", "2026-03-10", e.item("40.00", ""))), "2026-03-12")
	id, number, tag := memo["id"].(string), memo["document_number"].(string), version(memo)
	got, _ := e.Must(201, "POST", "/v1/customer-invoices/"+id+":refund", `{}`, tag)
	fields(t, "the refund", got, map[string]any{"status": "requested", "customer_invoice_id": id, "customer_invoice_number": number,
		"reference": number, "amount": eur("40.00")})
	if lines := items(t, got); len(lines) != 1 || lines[0]["journal_entry_id"] != memo["journal_entry_id"] {
		t.Errorf("items: got %v, want the memo's credit", lines)
	}
	fields(t, "the event", e.outboxPayload(t, got["id"].(string), "customer_refund_changed"), map[string]any{"customer_invoice_id": id,
		"customer_invoice_number": number})
	e.Problem(412, "request.version_mismatch", "POST", "/v1/customer-invoices/"+id+":refund", `{}`, `"9"`)
	e.Problem(409, "ledger.item_reserved", "POST", "/v1/customer-invoices/"+id+":refund", `{}`, tag)
	e.Must(200, "POST", "/v1/customer-refunds/"+got["id"].(string)+":cancel", `{"reason": "Paid out by cheque instead"}`, `"1"`)
	again, _ := e.Must(201, "POST", "/v1/customer-invoices/"+id+":refund", `{"reference": "Letter 12"}`, tag)
	fields(t, "refunded again", again, map[string]any{"reference": "Letter 12", "customer_invoice_number": number})

	draft := e.entered(t, e.memo(e.customer, "", "2026-03-10", e.item("5.00", "")))
	invoice := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("10.00", ""))), "2026-03-12")
	cleared := e.post(t, e.entered(t, e.memo(e.customer, "", "2026-03-10", e.item("10.00", ""))), "2026-03-12")
	e.Must(201, "POST", "/v1/clearings", fmt.Sprintf(`{"legal_entity_id": %q, "clearing_date": "2026-03-15", "items": [%s, %s]}`, e.DE,
		itemRef(invoice["journal_entry_id"], 1), itemRef(cleared["journal_entry_id"], 1)), "")
	for name, c := range map[string]struct {
		id, tag, code string
		status        int
	}{
		"a draft":    {draft, `"1"`, "receivables.invalid_status", 409},
		"an invoice": {invoice["id"].(string), version(invoice), "receivables.not_a_credit_memo", 422},
		"cleared":    {cleared["id"].(string), version(cleared), "receivables.nothing_to_refund", 422},
		"none such":  {uuid.NewString(), `"1"`, "request.not_found", 404},
	} {
		t.Run(name, func(t *testing.T) {
			e.Problem(c.status, c.code, "POST", "/v1/customer-invoices/"+c.id+":refund", `{}`, c.tag)
		})
	}
	e.Problem(422, "receivables.unknown_payment_method", "POST", "/v1/customer-invoices/"+id+":refund", `{"payment_method": "Z"}`, tag)
	e.As(e.Tenant.Agent).Problem(403, "identity.agent_not_allowed", "POST", "/v1/customer-invoices/"+id+":refund", `{}`, tag)
}

// version is the ETag of a document as the API answers it, from its
// version.
func version(doc map[string]any) string {
	return fmt.Sprintf(`"%v"`, doc["version"])
}
