package taxfiling_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// Batch 113F's integration: lane A004's output reverse-charge code in the
// audit file lane A003 opened to out-of-scope lines.

// TestAuditFileOfAReverseChargeSupply: March of one invoice with a
// standard-rated line, a supply under the domestic reverse charge (DRS)
// and an out-of-scope line gets its file. The DRS line is listed RC, as
// Appendix 3 lists a supply whose recipient accounts for the VAT (p. 21;
// ADR-0049 As built A004), with its value and VAT 0.00, beside SR and OS;
// the totals row adds up the three, and the file reconciles with its own
// general ledger to the fils.
func TestAuditFileOfAReverseChargeSupply(t *testing.T) {
	s := aeSetup(t, func(co *config.Company, doc *config.Config) {
		// On 2026.13, the version carrying the code (A012).
		co.TaxCodes, doc.Pack(co.Code).Version = append(co.TaxCodes, fixture.ReverseChargeSupply("240000")), "2026.13"
	})
	item := func(amount, description, code, extra string) string {
		return fmt.Sprintf(`{"account_id": %q, "description": %q, "net_amount": {"amount": %q, "currency": "AED"}, "tax_code": %q%s}`,
			s.revenue, description, amount, code, extra)
	}
	doc, tag := s.f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": "2026-03-10",
		"currency": "AED", "items": [%s, %s, %s]}`, s.le, s.customer,
		item("1000.00", "Office fit-out", "S5", `, "tax_jurisdiction": "AE-DU"`),
		item("2000.00", "Mobile phones", "DRS", `, "goods_type": "DL8.48.8.1", "gtin": "4006381333931"`),
		item("500.00", "Goods within a designated zone", "OS", "")), "")
	s.f.Must(200, "POST", "/v1/customer-invoices/"+doc["id"].(string)+":post", `{"posting_date": "2026-03-10"}`, tag)
	_, id := s.generate(t)
	s.round(t)
	want(t, "the file", fileStatus(t, id), "ready")
	file := s.content(t, id)

	supplies := csvTable(t, file, "Customer Name")
	got := map[string]string{}
	var values, vat []money.Minor
	for _, r := range supplies {
		got[r[7]] = strings.Join([]string{r[10], r[8], r[9]}, " ")
		values, vat = append(values, aed(t, r[8])), append(vat, aed(t, r[9]))
	}
	for line, row := range map[string]string{
		"Office fit-out":                 "SR 1000.00 50.00",
		"Mobile phones":                  "RC 2000.00 0.00",
		"Goods within a designated zone": "OS 500.00 0.00",
	} {
		want(t, line+"'s row", got[line], row)
	}
	want(t, "the supply listing's rows", len(supplies), 3)

	totals := csvTable(t, file, "SupplyTotalAED")
	want(t, "the supply totals", strings.Join(totals[0], " "), "3500.00 50.00 1")
	reconciled(t, file, sum(t, values), sum(t, vat))
}
