package einvoicing_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// exemptReason gives the pack's exempt code E0 the exemption reason of
// bare land (DL8.46.3), as a tenant configures it (ADR-0061 As built
// V029).
func exemptReason(co *config.Company) {
	for i := range co.TaxCodes {
		if co.TaxCodes[i].Code == "E0" {
			co.TaxCodes[i].ExemptionReason = "DL8.46.3"
		}
	}
}

func rulesOf(doc map[string]any) string {
	var rules []string
	for _, p := range doc["problems"].([]any) {
		rules = append(rules, p.(map[string]any)["rule"].(string)+" "+p.(map[string]any)["term"].(string))
	}
	return strings.Join(rules, ", ")
}

// TestRenderExemptAndOutOfScope (V029): an invoice of a standard-rated,
// an exempt and an out-of-scope item is valid once the exempt code names
// its exemption reason: one subtotal per category, the exempt and the
// out-of-scope ones without a rate, the exempt line with its reason code
// (IBT-186); without the reason it is invalid naming IBT-186
// (IBR-167-AE).
func TestRenderExemptAndOutOfScope(t *testing.T) {
	t.Run("without the exemption reason", func(t *testing.T) {
		s := uaeSetup(t, dubai)
		invoice := s.posted(t, s.customer, "", "AED", s.item("1000.00", "AED", "S5@AE-DU"), s.item("300.00", "AED", "E0"))
		got := s.render(t, 201, fmt.Sprintf(`{"customer_invoice_id": %q}`, invoice))
		check(t, "status and problems", words(got["status"], rulesOf(got)), "invalid einvoicing.pint_ae.exemption_reason IBT-186")
	})
	s := uaeSetup(t, dubai, exemptReason)
	invoice := s.posted(t, s.customer, "", "AED", s.item("1000.00", "AED", "S5@AE-DU"), s.item("300.00", "AED", "E0"), s.item("200.00", "AED", "OS"))
	got := s.render(t, 201, fmt.Sprintf(`{"customer_invoice_id": %q}`, invoice))
	check(t, "status, type code, problems", words(got["status"], got["type_code"], rulesOf(got)), "valid 380")
	d := s.content(t, got["id"].(string))
	var breakdown []string
	for _, b := range d.Subtotals {
		breakdown = append(breakdown, words(b.Category, b.Percent == "", int64(b.Taxable), int64(b.Tax)))
	}
	check(t, "VAT breakdown", strings.Join(breakdown, ", "), "S false 100000 5000, E true 30000 0, O true 20000 0")
	check(t, "the exempt line", words(d.Lines[1].Category, d.Lines[1].Percent == "", d.Lines[1].ExemptionCode, d.Lines[1].AccountingTax == nil), "E true DL8.46.3 true")
	check(t, "the out-of-scope line", words(d.Lines[2].Category, d.Lines[2].Percent == "", d.Lines[2].ExemptionCode == "", int64(*d.Lines[2].AccountingTax)), "O true true 0")
}
