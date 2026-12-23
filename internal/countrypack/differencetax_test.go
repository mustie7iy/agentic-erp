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

// TestDifferenceTaxPacks (V012): UAE 2026.16 and Canada 2026.15 are
// 2026.15 and 2026.14 plus the tax of a customer's payment difference
// written off, by its reason's kind (the product owner's decision of
// 2026-12-21): the UAE credits a cash discount and a price reduction by
// a credit memo (a tax credit note), Canada a price reduction alone; a
// tolerance and a bad debt are credited nowhere. Neither carries a
// sign-off, every rule from memory pending the tax adviser
// (packs/<cc>/TAX-PENDING-V012.md), but Canada's cash discount, which
// the tax specialist confirmed. Every other file is the previous
// version's byte for byte, and so is the rest of tax.yaml's content; no
// earlier version has the rules, and its country's latest (UAE 2026.17,
// Canada 2026.16, V294) keeps them. Applied to a company, the document
// validates with them.
func TestDifferenceTaxPacks(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	for _, c := range []struct {
		country, currency, prev, next string
		credited, pending             []string
	}{
		{"AE", "AED", "2026.15", "2026.16", []string{config.DifferenceCashDiscount, config.DifferencePriceReduction}, config.DifferenceKinds},
		{"CA", "CAD", "2026.14", "2026.15", []string{config.DifferencePriceReduction},
			[]string{config.DifferencePriceReduction, config.DifferenceTolerance, config.DifferenceBadDebt}},
	} {
		t.Run(c.country, func(t *testing.T) {
			prev, next := lib.Get(c.country, c.prev), lib.Get(c.country, c.next)
			if prev == nil || next == nil {
				t.Fatalf("Get(%s, %s) and Get(%s, %s): got %v and %v, want both", c.country, c.prev, c.country, c.next, prev, next)
			}
			if next.SignedOff() {
				t.Errorf("sign-off: got %+v, want none: the rules wait for the tax adviser", next.Manifest.SignOff)
			}
			for _, p := range lib.All() {
				if p.Manifest.Country == c.country && CompareVersions(p.Manifest.Version, next.Manifest.Version) < 0 && len(p.Tax.Settings.PaymentDifferences) != 0 {
					t.Errorf("%s's payment differences: got %+v, want none", p.Dir(), p.Tax.Settings.PaymentDifferences)
				}
			}
			rules := next.Tax.Settings.PaymentDifferences
			if len(rules) != len(config.DifferenceKinds) {
				t.Fatalf("rules: got %+v, want one per kind", rules)
			}
			for _, r := range rules {
				if got, want := r.Tax == config.DifferenceTaxCreditMemo, slices.Contains(c.credited, r.Kind); got != want {
					t.Errorf("%s credited: got %v, want %v", r.Kind, got, want)
				}
				if got, want := r.PendingSignOff, slices.Contains(c.pending, r.Kind); got != want {
					t.Errorf("%s pending: got %v, want %v", r.Kind, got, want)
				}
				if r.PendingSignOff && !strings.Contains(r.Source, "to be confirmed by the tax adviser") {
					t.Errorf("%s's source: got %q, want it said to be confirmed by the tax adviser", r.Kind, r.Source)
				}
			}
			settings := next.Tax.Settings
			settings.PaymentDifferences = nil
			if !reflect.DeepEqual(settings, prev.Tax.Settings) {
				t.Errorf("the rest of the tax settings: got %+v, want %s's %+v", settings, c.prev, prev.Tax.Settings)
			}
			if !slices.EqualFunc(next.Tax.TaxCodes, prev.Tax.TaxCodes, sameCode) {
				t.Errorf("tax codes: got %+v, want %s's", next.Tax.TaxCodes, c.prev)
			}
			if !reflect.DeepEqual(next.Manifest.Sources, prev.Manifest.Sources) {
				t.Errorf("sources: got %+v, want %s's: no text was read for V012", next.Manifest.Sources, c.prev)
			}
			sameFiles(t, prev.Dir(), next.Dir(), "pack.yaml", "tax.yaml")
			if got := lib.Latest(c.country); !reflect.DeepEqual(got.Tax.Settings.PaymentDifferences, rules) {
				t.Errorf("Latest(%s), %s: got the rules %+v, want %s's kept", c.country, got.Dir(), got.Tax.Settings.PaymentDifferences, next.Dir())
			}
			o := Options{Company: "1000", On: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), FiscalYear: 2026}
			doc, _, err := Apply(companyIn(t, c.country, c.currency), next, lib, o)
			if err != nil {
				t.Fatalf("Apply %s: %v", next.Dir(), err)
			}
			for _, f := range config.Validate(doc, currency.Seeded()) {
				if f.Severity == config.SevError {
					t.Errorf("adoption: finding %s: %s", f.Path, f.Message)
				}
			}
			if got := doc.Company("1000").TaxSettings; got.CreditsDifference(config.DifferencePriceReduction) != true {
				t.Errorf("adoption: got the rules %+v, want a price reduction credited", got.PaymentDifferences)
			}
		})
	}
}

// TestDifferenceTaxSignedOff (V012): a pack signed off holds no payment
// difference's rule pending sign-off.
func TestDifferenceTaxSignedOff(t *testing.T) {
	p := &Pack{Manifest: Manifest{SignOff: &SignOff{TaxSpecialist: "A. Specialist", Date: "2026-12-22"}}}
	p.Tax.Settings.PaymentDifferences = []config.DifferenceTax{{Kind: config.DifferenceTolerance, Tax: config.DifferenceTaxNone, Source: "s",
		PendingSignOff: true}}
	v := &validator{}
	v.taxSettings(p)
	if !slices.ContainsFunc(v.out, func(f config.Finding) bool {
		return f.Path == "tax.yaml: tax_settings.payment_differences[0].pending_sign_off"
	}) {
		t.Errorf("findings: got %+v, want the rule pending sign-off refused", v.out)
	}
}
