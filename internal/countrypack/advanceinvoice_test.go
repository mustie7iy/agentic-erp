package countrypack

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/packs"
)

// TestUAEPack2026_14 (A005): UAE 2026.14 is 2026.13 plus the tax invoice
// of an advance under the down payment rule, the final invoice stating the
// balance (the Ministry of Finance's e-invoicing guidelines v2.1, Appendix
// 5). It carries no sign-off, the rule being a reading the adviser has not
// confirmed (packs/ae/TAX-PENDING-A005.md); every file but pack.yaml and
// tax.yaml is 2026.13's byte for byte, and so is the rest of tax.yaml's
// content. Applied to a company, the document validates with the rule.
func TestUAEPack2026_14(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	prev, next := lib.Get("AE", "2026.13"), lib.Get("AE", "2026.14")
	if prev == nil || next == nil {
		t.Fatalf("Get(AE, 2026.13) and Get(AE, 2026.14): got %v and %v, want both", prev, next)
	}
	if next.SignedOff() {
		t.Errorf("sign-off: got %+v, want none: the rule waits for the tax adviser", next.Manifest.SignOff)
	}
	if prev.Tax.Settings.DownPayments.TaxInvoice != nil {
		t.Errorf("2026.13's rule: got a tax invoice %+v, want none", prev.Tax.Settings.DownPayments.TaxInvoice)
	}
	rule := *next.Tax.Settings.DownPayments
	ti := rule.TaxInvoice
	if ti == nil || ti.FinalInvoice != config.AdvanceBalance || !strings.Contains(ti.Source, "Art. 25(7)") || !strings.Contains(ti.Source, "§17.1") {
		t.Errorf("the advance's tax invoice: got %+v, want balance citing Art. 25(7) and §17.1", ti)
	}
	rule.TaxInvoice = nil
	if got, want := rule, *prev.Tax.Settings.DownPayments; got != want {
		t.Errorf("the rest of the down payment rule: got %+v, want 2026.13's %+v", got, want)
	}
	if !slices.EqualFunc(next.Tax.TaxCodes, prev.Tax.TaxCodes, sameCode) {
		t.Errorf("tax codes: got %+v, want 2026.13's", next.Tax.TaxCodes)
	}
	sameFiles(t, prev.Dir(), next.Dir(), "pack.yaml", "tax.yaml")
	if next.Tax.Settings.AuditFile != nil {
		t.Errorf("2026.14's audit file readings: got %+v, want none (A013 came with 2026.15)", next.Tax.Settings.AuditFile)
	}
	o := Options{Company: "1000", On: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), FiscalYear: 2026}
	doc, _, err := Apply(companyIn(t, "AE", "AED"), next, lib, o)
	if err != nil {
		t.Fatalf("Apply %s: %v", next.Dir(), err)
	}
	for _, f := range config.Validate(doc, currency.Seeded()) {
		if f.Severity == config.SevError {
			t.Errorf("adoption: finding %s: %s", f.Path, f.Message)
		}
	}
	if got := doc.Company("1000").TaxSettings.DownPayments; got == nil || got.TaxInvoice == nil || got.TaxInvoice.FinalInvoice != config.AdvanceBalance {
		t.Errorf("adoption: got the rule %+v, want the tax invoice's balance", got)
	}
}
