package countrypack

import (
	"slices"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/packs"
)

// drs is the code UAE 2026.13 adds (A004; ADR-0049 As built A004): the
// supplier's of a supply under the domestic reverse charge, category AE,
// charging 0 on the output tax account.
var drs = config.TaxCode{Code: "DRS", Description: "Domestic reverse charge supply, the recipient accounts for the VAT (Art. 48(3), 48(8))",
	Direction: config.TaxOutput, Kind: config.TaxReverseCharge, Category: "AE", Components: []config.TaxComponent{{Key: "vat", Jurisdiction: "AE",
		AccountKey: config.KeyOutput, Account: "2300", Rates: []config.TaxRate{{RatePercent: "0", ValidFrom: "2026-01-01"}}}}}

// TestUAEPack2026_13 (A004): UAE 2026.13 is 2026.12 plus DRS (the lane
// built it as 2026.12 on 2026.10; batch 113F's integration renumbered it
// after V005's 2026.11 and V493's 2026.12). It carries no sign-off, the
// code being a tax rule the specialist has not confirmed
// (packs/ae/TAX-PENDING-A004.md), so 2026.10 stays the latest signed-off
// version; every file but pack.yaml and tax.yaml is 2026.12's byte for
// byte, the VAT 201 included, and 2026.12's codes are unchanged. It is the
// latest UAE pack by number. Applied to a company, the document validates
// with the code.
func TestUAEPack2026_13(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	signed, prev, next := lib.Get("AE", "2026.10"), lib.Get("AE", "2026.12"), lib.Get("AE", "2026.13")
	if signed == nil || prev == nil || next == nil {
		t.Fatalf("Get(AE, 2026.10), (AE, 2026.12) and (AE, 2026.13): got %v, %v and %v, want all", signed, prev, next)
	}
	if next.SignedOff() {
		t.Errorf("sign-off: got %+v, want none: the code waits for the tax specialist", next.Manifest.SignOff)
	}
	if !signed.SignedOff() {
		t.Error("2026.10 SignedOff: got false, want true")
	}
	codes := slices.Clone(next.Tax.TaxCodes)
	at := slices.IndexFunc(codes, func(c config.TaxCode) bool { return c.Code == drs.Code })
	if at < 0 {
		t.Fatalf("tax codes: got %d without DRS, want it", len(codes))
	}
	if got := codes[at]; !sameCode(got, drs) {
		t.Errorf("DRS: got %+v, want %+v", got, drs)
	}
	if kept := slices.Delete(codes, at, at+1); !slices.EqualFunc(kept, prev.Tax.TaxCodes, sameCode) {
		t.Errorf("the other codes: got %+v, want 2026.12's %+v", kept, prev.Tax.TaxCodes)
	}
	sameFiles(t, prev.Dir(), next.Dir(), "pack.yaml", "tax.yaml")
	if got := lib.Latest("AE").Manifest.Version; got != "2026.14" { // 2026.14 (V307b) follows it: TestMemoPacks
		t.Errorf("Latest(AE): got %s, want 2026.14", got)
	}
	o := Options{Company: "1000", On: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), FiscalYear: 2026}
	doc, notes, err := Apply(companyIn(t, "AE", "AED"), next, lib, o)
	if err != nil {
		t.Fatalf("Apply %s: %v", next.Dir(), err)
	}
	for _, f := range config.Validate(doc, currency.Seeded()) {
		if f.Severity == config.SevError {
			t.Errorf("adoption: finding %s: %s", f.Path, f.Message)
		}
	}
	if !slices.ContainsFunc(notes, func(n config.Note) bool {
		return n.Message == "no tax specialist has signed this pack off; it may not be used in the pilot"
	}) {
		t.Errorf("adoption notes: got %v, want the unsigned pack's", notes)
	}
}

func sameCode(a, b config.TaxCode) bool {
	return a.Code == b.Code && a.Description == b.Description && a.Direction == b.Direction && a.Kind == b.Kind && a.Category == b.Category &&
		a.ExemptionReason == b.ExemptionReason && slices.EqualFunc(a.Components, b.Components, func(x, y config.TaxComponent) bool {
		return x.Key == y.Key && x.Jurisdiction == y.Jurisdiction && x.AccountKey == y.AccountKey && x.Account == y.Account &&
			x.JurisdictionOnLine == y.JurisdictionOnLine && x.RecoverablePercent == y.RecoverablePercent &&
			slices.Equal(x.Subdivisions, y.Subdivisions) && slices.Equal(x.Rates, y.Rates)
	})
}
