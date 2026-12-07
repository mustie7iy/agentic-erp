package einvoicing_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/countrypack"
	"github.com/mustie7iy/agentic-erp/packs"
)

// withDRS adds UAE pack 2026.13's reverse-charge supply code DRS (A004),
// on the company's output tax account, as a tenant adds it through a
// governed change while the pack waits for the tax adviser's sign-off.
func withDRS(t *testing.T) func(co *config.Company) {
	t.Helper()
	lib, err := countrypack.LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	codes := lib.Get("AE", "2026.13").Tax.TaxCodes
	drs := codes[slices.IndexFunc(codes, func(c config.TaxCode) bool { return c.Code == "DRS" })]
	drs.Components = slices.Clone(drs.Components)
	drs.Components[0].Account = "240000"
	return func(co *config.Company) { co.TaxCodes = append(co.TaxCodes, drs) }
}

// reverseChargeItem is a DRS item on 400000: phones (electronic devices,
// DL8.48.8.2) of the GTIN.
func (s *uae) reverseChargeItem(amount string) string {
	return fmt.Sprintf(`{"account_id": %q, "description": "Mobile phones", "net_amount": {"amount": %q, "currency": "AED"}, "tax_code": "DRS",
		"goods_type": "DL8.48.8.2", "gtin": "4006381333931"}`, s.revenue, amount)
}

// TestRenderReverseCharge (A004; ADR-0061 As built A004): an invoice of a
// standard-rated item and phones under DRS renders a valid tax invoice
// 380: the AE line at 0 with its type of goods (BTAE-09) and GTIN
// (IBT-157, scheme 0160), its subtotal of no VAT stating that the
// recipient accounts for it (IBT-120); read back from the XML. A credit
// memo of the phones renders a valid tax credit note 381 the same way.
func TestRenderReverseCharge(t *testing.T) {
	s := uaeSetup(t, dubai, withDRS(t))
	invoice := s.posted(t, s.customer, "", "AED", s.item("1000.00", "AED", "S5@AE-DU"), s.reverseChargeItem("4000.00"))
	got := s.render(t, 201, fmt.Sprintf(`{"customer_invoice_id": %q}`, invoice))
	check(t, "status, type code, problems", words(got["status"], got["type_code"], rulesOf(got)), "valid 380")
	d := s.content(t, got["id"].(string))
	l := d.Lines[1]
	check(t, "the reverse-charge line", words(l.Category, l.Percent, l.GoodsType, l.StandardID, l.StandardScheme, int64(*l.AccountingTax)),
		"AE 0 DL8.48.8.2 4006381333931 0160 0")
	check(t, "the standard-rated line", words(d.Lines[0].GoodsType == "", d.Lines[0].StandardID == ""), "true true")
	var breakdown []string
	for _, b := range d.Subtotals {
		breakdown = append(breakdown, words(b.Category, b.Percent, int64(b.Taxable), int64(b.Tax), b.ExemptionText != ""))
	}
	check(t, "VAT breakdown", strings.Join(breakdown, ", "), "S 5 100000 5000 false, AE 0 400000 0 true")
	check(t, "the statement", d.Subtotals[1].ExemptionText,
		"Reverse charge: the recipient is required to account for the VAT under Article 48 of Federal Decree-Law No. 8 of 2017")
	check(t, "totals", words(int64(d.TaxExclusive), int64(d.Tax), int64(d.Payable)), "500000 5000 505000")

	memo := s.posted(t, s.customer, fmt.Sprintf(`"kind": "credit_memo", "reference_invoice_id": %q, `, invoice), "AED", s.reverseChargeItem("400.00"))
	got = s.render(t, 201, fmt.Sprintf(`{"customer_invoice_id": %q, "credit_note_reason": {"code": "DL8.61.1.C", "text": "Price reduced"}}`, memo))
	check(t, "credit note: status, type code, problems", words(got["status"], got["type_code"], rulesOf(got)), "valid 381")
	c := s.content(t, got["id"].(string))
	check(t, "credit note: its line and subtotal", words(c.Lines[0].Category, c.Lines[0].GoodsType, c.Lines[0].StandardID, c.Subtotals[0].Category,
		int64(c.Subtotals[0].Taxable), int64(c.Subtotals[0].Tax), c.Subtotals[0].ExemptionText != ""), "AE DL8.48.8.2 4006381333931 AE 40000 0 true")
}
