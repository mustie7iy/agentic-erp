package receivables_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestUAEReverseChargeSupply (A004; ADR-0049 As built A004): on UAE pack
// 2026.12, Maple Gulf Trading sells phones to Desert Rose Retail, a
// registrant, under DRS beside a standard-rated item: DRS charges no tax
// and its item posts with its code, so the entry's tax items keep its
// base with no tax; the VAT 201 reports the S5 item in box 1b and the
// DRS supply on no box (VATP047 p. 4), so boxes 8 and 12 hold the S5
// item alone.
func TestUAEReverseChargeSupply(t *testing.T) {
	e := uaeEnvOn(t, "2026.12", nil)
	registered(t, e, e.customer)
	invoice := e.invoiced(t, "2026-03-10", e.item("1000.00", "S5", "AE-DU"), e.item("4000.00", "DRS", ""))
	if got, want := amount(t, invoice, "tax_amount")+" "+amount(t, invoice, "gross_amount"), "50.00 AED 5050.00 AED"; got != want {
		t.Errorf("the invoice's tax and gross: got %s, want %s", got, want)
	}
	if got, want := amount(t, items(t, invoice)[1], "tax_amount"), "0.00 AED"; got != want {
		t.Errorf("the DRS item's tax: got %s, want %s", got, want)
	}
	if got, want := e.taxItems(t, invoice["journal_entry_id"]), "DRS AE -400000 0; S5 AE-DU -100000 -5000"; got != want {
		t.Errorf("the entry's tax items: got %s, want %s", got, want)
	}
	want := "1b_amount=1000.00 1b_vat=50.00 3_amount=0.00 4_amount=0.00 5_amount=0.00 8_amount=1000.00 8_vat=50.00 12=50.00"
	if got := e.vat201(t, "1b_amount", "1b_vat", "3_amount", "4_amount", "5_amount", "8_amount", "8_vat", "12"); got != want {
		t.Errorf("the VAT 201: got %s, want %s", got, want)
	}
}

// TestUAEReverseChargeUnregistered (A004): a reverse-charge supply is
// posted only to a customer holding a tax registration number of the
// company's country (Decree-Law Art. 48(3)-(4); the Cabinet Decisions'
// Art. 2): to one holding none, or only another country's, the post is
// refused naming the item and the customer, and the draft stays; a
// standard-rated invoice to it still posts.
func TestUAEReverseChargeUnregistered(t *testing.T) {
	e := uaeEnvOn(t, "2026.12", nil)
	pgtest.Exec(t, `INSERT INTO partner.tax_identifier (tenant_id, partner_id, scheme, value_cipher, value_fingerprint, value_last4, created_by, updated_by)
		VALUES ($1, $2, 'CA_GST', $3, $4, '0001', $5, $5)`, e.Tenant.ID, e.customer, apitest.Seal(t, e.Tenant.ID, "123456789RT0001"),
		apitest.Fingerprint(t, e.Tenant.ID, "123456789RT0001"), e.Tenant.Human.ID)
	body := func(items string) string {
		return fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": "2026-03-10", "currency": "AED", "items": [%s]}`, e.le, e.customer, items)
	}
	id := e.entered(t, body(e.item("1000.00", "S5", "AE-DU")+", "+e.item("4000.00", "DRS", "")))
	p := e.Problem(422, "receivables.reverse_charge_recipient_unregistered", "POST", "/v1/customer-invoices/"+id+":post", `{"posting_date": "2026-03-10"}`, `"1"`)
	if got, want := p["detail"], "Item 2's tax code DRS is a supply under the reverse charge, which the recipient accounts for only when registered: "+
		"customer BP70000003 holds no tax registration number of AE."; got != want {
		t.Errorf("detail: got %v, want %s", got, want)
	}
	if got, _ := e.Must(200, "GET", "/v1/customer-invoices/"+id, "", ""); got["status"] != "draft" {
		t.Errorf("the refused invoice's status: got %v, want draft", got["status"])
	}
	e.post(t, e.entered(t, body(e.item("1000.00", "S5", "AE-DU"))), "2026-03-10")
}

// registered gives the partner a UAE TRN (AE_TRN).
func registered(t *testing.T, e discountEnv, partner any) {
	t.Helper()
	const trn = "100000000000103"
	pgtest.Exec(t, `INSERT INTO partner.tax_identifier (tenant_id, partner_id, scheme, value_cipher, value_fingerprint, value_last4, created_by, updated_by)
		VALUES ($1, $2, 'AE_TRN', $3, $4, right($5, 4), $6, $6)`, e.Tenant.ID, partner, apitest.Seal(t, e.Tenant.ID, trn),
		apitest.Fingerprint(t, e.Tenant.ID, trn), trn, e.Tenant.Human.ID)
}

// TestReverseChargeDatabaseFailures posts a reverse-charge supply to an
// unregistered customer with each of its database statements failing in
// turn: the tax codes read before the refusal among them.
func TestReverseChargeDatabaseFailures(t *testing.T) {
	e := uaeEnvOn(t, "2026.12", nil)
	h := endpoints(t)
	id := e.entered(t, fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": "2026-03-10", "currency": "AED", "items": [%s]}`,
		e.le, e.customer, e.item("1000.00", "S5", "AE-DU")+", "+e.item("4000.00", "DRS", "")))
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "post a reverse-charge supply to an unregistered customer", func(ctx context.Context) error {
		_, err := h.PostCustomerInvoice(ctx, gen.NewOptCustomerInvoicePost(gen.CustomerInvoicePost{PostingDate: gen.NewOptDate(date(t, "2026-03-10"))}),
			gen.PostCustomerInvoiceParams{ID: uuid.MustParse(id), IfMatch: `"1"`})
		if problem.From(err).Code == "receivables.reverse_charge_recipient_unregistered" {
			return nil // every statement ran: the refusal is the call's answer
		}
		return err
	})
}
