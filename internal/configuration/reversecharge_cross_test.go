package configuration_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// downPayments are a company's customer down payment settings as one line
// (V005; ADR-0063 As built V005, batch 113 F): the reconciliation account,
// the tax rule and the AD number ranges.
func downPayments(doc *config.Config, company string) string {
	co := doc.Company(company)
	rule := "-"
	if r := co.TaxSettings.DownPayments; r != nil {
		rule = fmt.Sprint(r.TaxAtReceipt)
	}
	var ranges []string
	for _, n := range doc.NumberRanges {
		if n.Company == company && n.DocumentType == "customer_down_payment" {
			ranges = append(ranges, fmt.Sprintf("%s %d-%d", n.Prefix, n.First, n.Last))
		}
	}
	return fmt.Sprintf("account %s, tax at receipt %s, ranges %v", co.AccountDetermination.CustomerDownPayment, rule, ranges)
}

// TestReverseChargeGuardWithDownPayments (A012 x V005, batch 114 F's
// cross check; walkthrough steps 146 and 156): a UAE company on 2026.11,
// whose customer down payment settings it brought, may not add DRS, since
// 2026.11 carries no reverse-charge code; applying 2026.13 (outside
// production) or the signed 2026.14 (in production) brings DRS and keeps
// the down payment settings as they were.
func TestReverseChargeGuardWithDownPayments(t *testing.T) {
	for _, c := range []struct {
		name       string
		production bool
		version    string
	}{{"development, unsigned", false, "2026.13"}, {"production, signed", true, "2026.14"}} {
		t.Run(c.name, func(t *testing.T) {
			e := newRCEnvOn(t, c.production, "2026.11")
			doc, base := e.active(t)
			before := downPayments(doc, "1000")
			if want := "account 2400, tax at receipt true, ranges [AD 1-999999]"; before != want {
				t.Fatalf("down payments on 2026.11: got %s, want %s", before, want)
			}
			doc.Company("1000").TaxCodes = append(doc.Company("1000").TaxCodes, e.drs(t))
			refused := e.propose(t, base, doc)["id"].(string)
			e.Problem(409, "config.reverse_charge_not_signed_off", "POST", "/v1/change-requests/"+refused+":submit", "", `"1"`)

			cr, _ := e.Must(201, "POST", "/v1/country-pack-applications", `{"country": "AE", "version": "`+c.version+
				`", "company": "1000", "applied_on": "2026-12-06", "fiscal_year": 2026}`, "")
			id := cr["id"].(string)
			e.Must(200, "POST", "/v1/change-requests/"+id+":submit", "", `"1"`)
			e.approved(t, id)
			if got, _ := e.Must(200, "POST", "/v1/change-requests/"+id+":activate", "", "*"); got["status"] != "active" {
				t.Fatalf("status: got %v, want active", got["status"])
			}
			after, _ := e.active(t)
			if !slices.ContainsFunc(after.Company("1000").TaxCodes, func(c config.TaxCode) bool { return c.Code == "DRS" }) {
				t.Errorf("the active codes: got %v, want DRS among them", after.Company("1000").TaxCodes)
			}
			if got := downPayments(after, "1000"); got != before {
				t.Errorf("down payments after %s: got %s, want %s", c.version, got, before)
			}
		})
	}
}
