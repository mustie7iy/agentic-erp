package taxfiling_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// untaxedReading sets 5000's reading of a purchase line without a tax
// code (A013), as UAE pack 2026.15 brings it; nil: none, as before.
func untaxedReading(u *config.UntaxedPurchases) func(*config.Company, *config.Config) {
	return func(co *config.Company, _ *config.Config) {
		if u != nil {
			co.TaxSettings.AuditFile = &config.AuditFileSettings{UntaxedPurchases: u}
		}
	}
}

// untaxedPurchase posts a supplier invoice of 5000 in AED dated and posted
// on 2026-03-05 with items "amount description [code]", a line without a
// code naming none.
func (s *ae) untaxedPurchase(t *testing.T, ref, gross, tax string, items ...string) {
	t.Helper()
	var lines []string
	for _, it := range items {
		f := strings.Fields(it)
		code := ""
		if len(f) == 3 {
			code = fmt.Sprintf(`, "tax_code": %q`, f[2])
		}
		lines = append(lines, fmt.Sprintf(`{"account_id": %q, "description": %q, "quantity": {"value": "1", "unit": "EA"}, "amount": {"amount": %q,
			"currency": "AED"}%s}`, s.expense, strings.ReplaceAll(f[1], "_", " "), f[0], code))
	}
	inv, tag := s.f.Must(201, "POST", "/v1/supplier-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "supplier_reference": %q,
		"invoice_date": "2026-03-05", "gross_amount": {"amount": %q, "currency": "AED"}, "tax_amount": {"amount": %q, "currency": "AED"}, "items": [%s]}`,
		s.le, s.supplier, ref, gross, tax, strings.Join(lines, ", ")), "")
	s.f.Must(200, "POST", "/v1/supplier-invoices/"+inv["id"].(string)+":post", `{"posting_date": "2026-03-05"}`, tag)
}

// TestAuditFileUntaxedPurchases (ADR-0061 As built A013): March's
// purchases of a UAE company hold a supplier invoice of a standard-rated
// line and a bank charge without a tax code, and the office rent's,
// without one either. Without a reading (UAE packs to 2026.14) the line
// refuses the file, as before. With 2026.15's, NT, the lines are listed
// under NT, VAT 0.00, counted in the totals, and the listing adds up to
// the expense and input VAT accounts of the file's own general ledger; OS
// (the other code a pack may name) lists them as out of scope; omitted,
// they are left out of the listing and its totals, the rent's invoice not
// counted, so the listing no longer adds up to the expense account.
func TestAuditFileUntaxedPurchases(t *testing.T) {
	for name, c := range map[string]struct {
		reading *config.UntaxedPurchases
		rows    map[string]string
		totals  string
		books   bool // the listing's values are the expense account's net debit
	}{
		"listed as NT": {&config.UntaxedPurchases{Treatment: config.UntaxedList, Code: "NT", Source: "FTA FAF"},
			map[string]string{"Office chairs": "SR 1000.00 50.00", "Bank charges": "NT 250.00 0.00", "Office rent": "NT 400.00 0.00"},
			"1650.00 50.00 2", true},
		"listed as out of scope": {&config.UntaxedPurchases{Treatment: config.UntaxedList, Code: "OS", Source: "FTA FAF"},
			map[string]string{"Office chairs": "SR 1000.00 50.00", "Bank charges": "OS 250.00 0.00", "Office rent": "OS 400.00 0.00"},
			"1650.00 50.00 2", true},
		"omitted": {&config.UntaxedPurchases{Treatment: config.UntaxedOmit, Source: "FTA FAF"},
			map[string]string{"Office chairs": "SR 1000.00 50.00"}, "1000.00 50.00 1", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := aeSetup(t, untaxedReading(c.reading))
			s.untaxedPurchase(t, "INV-91", "1300.00", "50.00", "1000.00 Office_chairs V5", "250.00 Bank_charges")
			s.untaxedPurchase(t, "RENT-03", "400.00", "0.00", "400.00 Office_rent")
			_, id := s.generate(t)
			s.round(t)
			want(t, "the file", fileStatus(t, id), "ready")
			file := s.content(t, id)
			purchases := csvTable(t, file, "SupplierName")
			got := map[string]string{}
			var values, vat []money.Minor
			for _, r := range purchases {
				got[r[8]] = strings.Join([]string{r[11], r[9], r[10]}, " ")
				values, vat = append(values, aed(t, r[9])), append(vat, aed(t, r[10]))
			}
			for line, row := range c.rows {
				want(t, line+"'s row", got[line], row)
			}
			want(t, "the purchase listing's rows", len(purchases), len(c.rows))
			want(t, "the purchase totals", strings.Join(csvTable(t, file, "PurchaseTotalAED")[0], " "), c.totals)
			credits, _ := reconciled(t, file, 0, 0)
			want(t, "the input VAT account's net debit, the listing's VAT", -credits["140000"], sum(t, vat))
			want(t, "the listing's values are the expense account's net debit", -credits["520000"] == sum(t, values), c.books)
		})
	}
}

// TestAuditFileUntaxedRefused: without a reading a purchase line without
// a tax code refuses the file naming it, as before A013; with one, a
// supply line without a code still does: the reading is of purchases.
func TestAuditFileUntaxedRefused(t *testing.T) {
	for name, c := range map[string]struct {
		reading *config.UntaxedPurchases
		post    func(t *testing.T, s *ae) string
	}{
		"a purchase line, no reading": {nil, func(t *testing.T, s *ae) string {
			t.Helper()
			s.untaxedPurchase(t, "INV-91", "1300.00", "50.00", "1000.00 Office_chairs V5", "250.00 Bank_charges")
			return "INV-91) line 2 has no tax code"
		}},
		"a supply line under the reading": {&config.UntaxedPurchases{Treatment: config.UntaxedList, Code: "NT", Source: "FTA FAF"},
			func(t *testing.T, s *ae) string {
				t.Helper()
				doc, tag := s.f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q,
					"invoice_date": "2026-03-10", "currency": "AED", "items": [{"account_id": %q, "description": "Not covered",
					"net_amount": {"amount": "100.00", "currency": "AED"}}]}`, s.le, s.customer, s.revenue), "")
				s.f.Must(200, "POST", "/v1/customer-invoices/"+doc["id"].(string)+":post", `{"posting_date": "2026-03-10"}`, tag)
				return doc["document_number"].(string) + " line 1 has no tax code"
			}},
	} {
		t.Run(name, func(t *testing.T) {
			s := aeSetup(t, untaxedReading(c.reading))
			named := c.post(t, s)
			op, id := s.generate(t)
			s.round(t)
			want(t, "the file", fileStatus(t, id), "failed tax.audit_file_tax_code_unmapped")
			got, _ := s.f.Must(200, "GET", "/v1/operations/"+op["id"].(string), "", "")
			if detail := fmt.Sprint(got["error"]); !strings.Contains(detail, named) {
				t.Errorf("the operation's error: got %s, want it to contain %q", detail, named)
			}
		})
	}
}
