package countrypack

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/packs"
)

// TestTaxDatePacks (V294; ADR-0067 As built V294): UAE 2026.17 and Canada
// 2026.16 are 2026.16 and 2026.15 (V012) plus the tax date rule of a billing
// document, the product owner's decision of 2026-12-21: the UAE's the
// earliest supply, an invoice late after 14 days; Canada's the invoice
// date, an invoice late after the end of the month after the supply's.
// Each cites its law, to be confirmed by the tax adviser, and waits for
// the sign-off (packs/<cc>/TAX-PENDING-V294.md); every file but pack.yaml
// and tax.yaml is the previous version's byte for byte, and so is the
// rest of tax.yaml's content; no earlier version of either country has a
// rule. Each is its country's latest by number and, applied to a company,
// gives a document that validates with the rule.
func TestTaxDatePacks(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	for _, c := range []struct {
		country, currency, prev, next string
		want                          config.TaxDateRule
		source                        string
	}{
		{"AE", "AED", "2026.16", "2026.17", config.TaxDateRule{Basis: config.TaxDateEarliestSupply, LateInvoice: &config.LateInvoice{WithinDays: 14},
			PendingSignOff: true}, "Decree-Law No. 8 of 2017 Art. 25"},
		{"CA", "CAD", "2026.15", "2026.16", config.TaxDateRule{Basis: config.TaxDateInvoice, LateInvoice: &config.LateInvoice{ByEndOfMonthAfter: 1},
			PendingSignOff: true}, "Excise Tax Act, R.S.C. 1985, c. E-15, s. 168"},
	} {
		t.Run(c.country, func(t *testing.T) {
			prev, next := lib.Get(c.country, c.prev), lib.Get(c.country, c.next)
			if prev == nil || next == nil {
				t.Fatalf("Get(%s, %s) and Get(%s, %s): got %v and %v, want both", c.country, c.prev, c.country, c.next, prev, next)
			}
			if next.SignedOff() {
				t.Errorf("sign-off: got %+v, want none: the rule waits for the tax adviser", next.Manifest.SignOff)
			}
			for _, p := range lib.All() {
				if p.Manifest.Country == c.country && p != next && p.Tax.Settings.TaxDate != nil {
					t.Errorf("%s's tax date rule: got %+v, want none", p.Dir(), p.Tax.Settings.TaxDate)
				}
			}
			r := next.Tax.Settings.TaxDate
			if r == nil {
				t.Fatalf("%s's tax date rule: got none, want %+v", next.Dir(), c.want)
			}
			if !strings.Contains(r.Source, c.source) || !strings.Contains(r.Source, "to be confirmed by the tax adviser") {
				t.Errorf("the rule's source: got %q, want %s, to be confirmed by the tax adviser", r.Source, c.source)
			}
			got := *r
			got.Source = ""
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("the rule: got %+v, want %+v", got, c.want)
			}
			settings := next.Tax.Settings
			settings.TaxDate = nil
			if !reflect.DeepEqual(settings, prev.Tax.Settings) {
				t.Errorf("the rest of the tax settings: got %+v, want %s's %+v", settings, c.prev, prev.Tax.Settings)
			}
			if !slices.EqualFunc(next.Tax.TaxCodes, prev.Tax.TaxCodes, sameCode) {
				t.Errorf("tax codes: got %+v, want %s's", next.Tax.TaxCodes, c.prev)
			}
			sameFiles(t, prev.Dir(), next.Dir(), "pack.yaml", "tax.yaml")
			if got := lib.Latest(c.country); got != next {
				t.Errorf("Latest(%s): got %s, want %s", c.country, got.Dir(), next.Dir())
			}
			doc, _, err := Apply(companyIn(t, c.country, c.currency), next, lib,
				Options{Company: "1000", On: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), FiscalYear: 2026})
			if err != nil {
				t.Fatalf("Apply %s: %v", next.Dir(), err)
			}
			for _, f := range config.Validate(doc, currency.Seeded()) {
				if f.Severity == config.SevError {
					t.Errorf("adoption: finding %s: %s", f.Path, f.Message)
				}
			}
			if got := doc.Company("1000").TaxSettings.TaxDate; got == nil || got.Basis != c.want.Basis {
				t.Errorf("adoption: got the rule %+v, want %s", got, c.want.Basis)
			}
		})
	}
}
