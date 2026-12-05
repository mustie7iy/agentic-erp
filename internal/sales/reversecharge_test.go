package sales_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestReverseChargeRefused (A004; ADR-0061 As built A004): a sales order
// or quotation item under a reverse-charge supply code is refused at
// entry, naming its tax code: its customer invoice item names a goods
// type and GTIN, which a sales item does not carry to its billing.
func TestReverseChargeRefused(t *testing.T) {
	e := setupWith(t, func(doc *config.Config) {
		outputCodes(doc)
		de := doc.Company("2000")
		de.TaxCodes = append(de.TaxCodes, config.TaxCode{Code: "DRS", Description: "Reverse charge supply", Direction: config.TaxOutput,
			Kind: config.TaxReverseCharge, Category: "AE", Components: []config.TaxComponent{{Key: "vat", AccountKey: config.KeyOutput,
				Account: "230000", Rates: []config.TaxRate{{RatePercent: "0", ValidFrom: "2026-01-01"}}}}})
	})
	for name, path := range map[string]string{"a sales order": "/v1/sales-orders", "a quotation": "/v1/quotations"} {
		t.Run(name, func(t *testing.T) {
			body := e.direct(e.customer, "", e.item(line{code: "DRS"}))
			if path == "/v1/quotations" {
				body = e.body(e.customer, far, e.item(line{code: "DRS"}))
			}
			p := e.Problem(422, "sales.reverse_charge_not_supported", "POST", path, body, "")
			if f := field(p); f != "items[0].tax_code" {
				t.Errorf("the field: got %v, want items[0].tax_code", f)
			}
		})
	}
}
