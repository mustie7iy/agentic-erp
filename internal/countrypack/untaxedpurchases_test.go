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

// TestUAEPack2026_15 (A013): UAE 2026.15 is 2026.14 plus how the FTA VAT
// Audit File lists a purchase line without a tax code: listed under the
// product's own code NT, citing the audit file's specification, which
// names no treatment. It carries no sign-off, the treatment being a
// reading the adviser has not confirmed (packs/ae/TAX-PENDING-A013.md);
// every file but pack.yaml and tax.yaml is 2026.14's byte for byte, and
// so is the rest of tax.yaml's content; no earlier UAE version has the
// reading (2026.16, V012, and 2026.17, V294, keep it). Applied to a
// company, the document validates with the reading.
func TestUAEPack2026_15(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	prev, next := lib.Get("AE", "2026.14"), lib.Get("AE", "2026.15")
	if prev == nil || next == nil {
		t.Fatalf("Get(AE, 2026.14) and Get(AE, 2026.15): got %v and %v, want both", prev, next)
	}
	if next.SignedOff() {
		t.Errorf("sign-off: got %+v, want none: the reading waits for the tax adviser", next.Manifest.SignOff)
	}
	for _, p := range lib.All() {
		if p.Manifest.Country == "AE" && CompareVersions(p.Manifest.Version, next.Manifest.Version) < 0 && p.Tax.Settings.AuditFile != nil {
			t.Errorf("%s's audit file readings: got %+v, want none", p.Dir(), p.Tax.Settings.AuditFile)
		}
	}
	a := next.Tax.Settings.AuditFile
	if a == nil || a.UntaxedPurchases == nil {
		t.Fatalf("2026.15's audit file readings: got %+v, want the untaxed purchases'", a)
	}
	u := *a.UntaxedPurchases
	if u.Treatment != config.UntaxedList || u.Code != "NT" || !strings.Contains(u.Source, "Requirements Document for Tax Accounting Software") {
		t.Errorf("the untaxed purchases' treatment: got %+v, want list as NT citing the FTA's requirements document", u)
	}
	settings := next.Tax.Settings
	settings.AuditFile = nil
	if !reflect.DeepEqual(settings, prev.Tax.Settings) {
		t.Errorf("the rest of the tax settings: got %+v, want 2026.14's %+v", settings, prev.Tax.Settings)
	}
	if !slices.EqualFunc(next.Tax.TaxCodes, prev.Tax.TaxCodes, sameCode) {
		t.Errorf("tax codes: got %+v, want 2026.14's", next.Tax.TaxCodes)
	}
	sameFiles(t, prev.Dir(), next.Dir(), "pack.yaml", "tax.yaml")
	if next.Tax.Settings.TaxDate != nil {
		t.Errorf("2026.15's tax date rule: got %+v, want none (V294 came with 2026.17)", next.Tax.Settings.TaxDate)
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
	if got := doc.Company("1000").TaxSettings.AuditFile; got == nil || got.UntaxedPurchases == nil || got.UntaxedPurchases.Code != "NT" {
		t.Errorf("adoption: got the readings %+v, want NT", got)
	}
}
