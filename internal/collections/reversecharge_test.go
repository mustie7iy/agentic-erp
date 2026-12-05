package collections_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestResolveReverseCharge (A004; ADR-0061 As built A004): a case on an
// invoice of a reverse-charge supply (DRS), accepted in part, is credited
// by a credit memo whose item keeps the invoice item's code, goods type
// and GTIN, which receivables requires of it.
func TestResolveReverseCharge(t *testing.T) {
	e := setupResolvingWith(t, func(doc *config.Config) {
		resolving(doc)
		de := doc.Company("2000")
		de.TaxCodes = append(de.TaxCodes, config.TaxCode{Code: "DRS", Description: "Reverse charge supply", Direction: config.TaxOutput,
			Kind: config.TaxReverseCharge, Category: "AE", Components: []config.TaxComponent{{Key: "vat", AccountKey: config.KeyOutput,
				Account: "230000", Rates: []config.TaxRate{{RatePercent: "0", ValidFrom: "2026-01-01"}}}}})
	})
	apitest.TaxIdentifier(t, e.Tenant.ID, e.north, e.Tenant.Human.ID, "DE_VAT", "DE811111111") // a number of the company's country
	draft, tag := e.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": "2026-03-10",
		"currency": "EUR", "items": [{"account_id": %q, "net_amount": {"amount": "400.00", "currency": "EUR"}, "tax_code": "DRS",
		"goods_type": "DL8.48.8.2", "gtin": "4006381333931"}]}`, e.DE, e.north, e.revenue), "")
	invoice, _ := e.Must(200, "POST", "/v1/customer-invoices/"+apitest.String(t, draft, "id")+":post", `{"posting_date": "2026-03-10"}`, tag)
	id, tag := e.caseOn(t, apitest.String(t, invoice, "journal_entry_id")+" 100.00")
	got, _ := e.Must(200, "POST", "/v1/dispute-cases/"+id+":resolve", `{"resolution": "credit_memo", "reason": "Damaged units", "posting_date": "2026-06-30",
		"items": [{"item_no": 1, "accepted_amount": {"amount": "100.00", "currency": "EUR"}}]}`, tag)
	memo, _ := e.Must(200, "GET", fmt.Sprintf("/v1/customer-invoices/%v", objects(t, got, "items")[0]["credit_memo_id"]), "", "")
	it := objects(t, memo, "items")[0]
	if g := fmt.Sprint(memo["kind"], " ", memo["status"], " ", it["tax_code"], " ", it["goods_type"], " ", it["gtin"]); g != "credit_memo posted DRS DL8.48.8.2 4006381333931" {
		t.Errorf("the credit memo: got %s, want a posted credit memo of DRS keeping DL8.48.8.2 and 4006381333931", g)
	}
}
