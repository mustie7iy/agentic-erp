package receivables_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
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
	apitest.TaxIdentifier(t, e.Tenant.ID, e.customer, e.Tenant.Human.ID, "AE_TRN", "100000000000103")
	invoice := e.invoiced(t, "2026-03-10", e.item("1000.00", "S5", "AE-DU"), drs(e, "4000.00"))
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
// posted only to a customer holding a UAE TRN (Decree-Law Art.
// 48(3)-(4); the Cabinet Decisions' Art. 2), the buyer's number its
// e-invoice names: to one holding only another country's identifier and
// another UAE scheme's, the post is refused naming the item and the
// customer, and the draft stays; a standard-rated invoice to it still
// posts.
func TestUAEReverseChargeUnregistered(t *testing.T) {
	e := uaeEnvOn(t, "2026.12", nil)
	apitest.TaxIdentifier(t, e.Tenant.ID, e.customer, e.Tenant.Human.ID, "CA_GST", "123456789RT0001")
	apitest.TaxIdentifier(t, e.Tenant.ID, e.customer, e.Tenant.Human.ID, "AE_OTHER", "784198012345678")
	body := func(items string) string {
		return fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": "2026-03-10", "currency": "AED", "items": [%s]}`, e.le, e.customer, items)
	}
	id := e.entered(t, body(e.item("1000.00", "S5", "AE-DU")+", "+drs(e, "4000.00")))
	p := e.Problem(422, "receivables.reverse_charge_recipient_unregistered", "POST", "/v1/customer-invoices/"+id+":post", `{"posting_date": "2026-03-10"}`, `"1"`)
	if got, want := p["detail"], "Item 2's tax code DRS is a supply under the reverse charge, which the recipient accounts for only when registered: "+
		"customer BP70000003 holds no UAE tax registration number (AE_TRN)."; got != want {
		t.Errorf("detail: got %v, want %s", got, want)
	}
	if got, _ := e.Must(200, "GET", "/v1/customer-invoices/"+id, "", ""); got["status"] != "draft" {
		t.Errorf("the refused invoice's status: got %v, want draft", got["status"])
	}
	e.post(t, e.entered(t, body(e.item("1000.00", "S5", "AE-DU"))), "2026-03-10")
}

// drs is the JSON of a DRS item on the revenue account: phones
// (electronic devices, DL8.48.8.2) of a GTIN.
func drs(e discountEnv, amount string) string {
	return goods(e.item(amount, "DRS", ""), "DL8.48.8.2", "4006381333931")
}

// goods adds a goods type and a GTIN to an item's JSON ("" leaves one out).
func goods(item, goodsType, gtin string) string {
	extra := ""
	if goodsType != "" {
		extra += fmt.Sprintf(`, "goods_type": %q`, goodsType)
	}
	if gtin != "" {
		extra += fmt.Sprintf(`, "gtin": %q`, gtin)
	}
	return strings.TrimSuffix(item, "}") + extra + "}"
}

// TestReverseChargeGoods (A004; ADR-0061 As built A004): an item under
// DRS names its type of goods (BTAE-09) from AE-GoodsType and its GTIN
// (IBT-157) with a valid check digit, each refused by its own problem
// naming the field when missing or wrong; an item under another code, or
// none, names neither. The entered item shows both, and a credit memo's
// item is held the same way.
func TestReverseChargeGoods(t *testing.T) {
	e := uaeEnvOn(t, "2026.12", nil)
	body := func(item string) string {
		return fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": "2026-03-10", "currency": "AED", "items": [%s]}`, e.le, e.customer, item)
	}
	for _, c := range []struct{ name, item, code, field string }{
		{"no goods type", goods(e.item("100.00", "DRS", ""), "", "4006381333931"), "receivables.reverse_charge_goods_type", "items[0].goods_type"},
		{"a goods type not of the list", goods(e.item("100.00", "DRS", ""), "DL8.48.9.9", "4006381333931"), "receivables.reverse_charge_goods_type",
			"items[0].goods_type"},
		{"no GTIN", goods(e.item("100.00", "DRS", ""), "DL8.48.8.2", ""), "receivables.reverse_charge_gtin", "items[0].gtin"},
		{"a wrong check digit", goods(e.item("100.00", "DRS", ""), "DL8.48.8.2", "4006381333932"), "receivables.reverse_charge_gtin", "items[0].gtin"},
		{"a goods type under S5", goods(e.item("100.00", "S5", "AE-DU"), "DL8.48.8.2", ""), "receivables.not_reverse_charge", "items[0].goods_type"},
		{"a GTIN under no code", goods(e.item("100.00", "", ""), "", "4006381333931"), "receivables.not_reverse_charge", "items[0].gtin"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := e.Problem(422, c.code, "POST", "/v1/customer-invoices", body(c.item), "")
			if got := field(p); got != c.field {
				t.Errorf("field: got %s, want %s", got, c.field)
			}
		})
	}
	got, _ := e.Must(201, "POST", "/v1/customer-invoices", body(drs(e, "100.00")), "")
	if it := items(t, got)[0]; it["goods_type"] != "DL8.48.8.2" || it["gtin"] != "4006381333931" {
		t.Errorf("the item: got goods type %v and GTIN %v, want DL8.48.8.2 and 4006381333931", it["goods_type"], it["gtin"])
	}
	memo := fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "kind": "credit_memo", "invoice_date": "2026-03-10", "currency": "AED", "items": [%s]}`,
		e.le, e.customer, e.item("10.00", "DRS", ""))
	e.Problem(422, "receivables.reverse_charge_goods_type", "POST", "/v1/customer-invoices", memo, "")
}

// TestReverseChargeDatabaseFailures posts a reverse-charge supply to an
// unregistered customer with each of its database statements failing in
// turn: the tax codes calculate reads before the refusal among them.
func TestReverseChargeDatabaseFailures(t *testing.T) {
	e := uaeEnvOn(t, "2026.12", nil)
	h := endpoints(t)
	id := e.entered(t, fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": "2026-03-10", "currency": "AED", "items": [%s]}`,
		e.le, e.customer, e.item("1000.00", "S5", "AE-DU")+", "+drs(e, "4000.00")))
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "post a reverse-charge supply to an unregistered customer", func(ctx context.Context) error {
		_, err := h.PostCustomerInvoice(ctx, gen.NewOptCustomerInvoicePost(gen.CustomerInvoicePost{PostingDate: gen.NewOptDate(date(t, "2026-03-10"))}),
			gen.PostCustomerInvoiceParams{ID: uuid.MustParse(id), IfMatch: `"1"`})
		if problem.From(err).Code == "receivables.reverse_charge_recipient_unregistered" {
			return nil // every statement ran: the refusal is the call's answer
		}
		return err
	})
}
