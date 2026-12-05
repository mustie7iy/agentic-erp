package countrypack

import (
	"slices"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/packs"
)

// drs is the code UAE 2026.12 adds (A004; ADR-0049 As built A004): the
// supplier's of a supply under the domestic reverse charge, category AE,
// charging 0 on the output tax account.
var drs = config.TaxCode{Code: "DRS", Description: "Domestic reverse charge supply, the recipient accounts for the VAT (Art. 48(3), 48(8))",
	Direction: config.TaxOutput, Kind: config.TaxReverseCharge, Category: "AE", Components: []config.TaxComponent{{Key: "vat", Jurisdiction: "AE",
		AccountKey: config.KeyOutput, Account: "2300", Rates: []config.TaxRate{{RatePercent: "0", ValidFrom: "2026-01-01"}}}}}

// TestUAEPack2026_12 (A004): UAE 2026.12 is 2026.10 plus DRS. It carries
// no sign-off, the code being a tax rule the specialist has not confirmed
// (packs/ae/TAX-PENDING-A004.md), so 2026.10 stays the latest signed-off
// version; every file but pack.yaml and tax.yaml is 2026.10's byte for
// byte, the VAT 201 included, and 2026.10's codes are unchanged. It is the
// latest UAE pack by number. Applied to a company, the document validates
// with the code.
func TestUAEPack2026_12(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	prev, next := lib.Get("AE", "2026.10"), lib.Get("AE", "2026.12")
	if prev == nil || next == nil {
		t.Fatalf("Get(AE, 2026.10) and Get(AE, 2026.12): got %v and %v, want both", prev, next)
	}
	if next.SignedOff() {
		t.Errorf("sign-off: got %+v, want none: the code waits for the tax specialist", next.Manifest.SignOff)
	}
	if !prev.SignedOff() {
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
		t.Errorf("the other codes: got %+v, want 2026.10's %+v", kept, prev.Tax.TaxCodes)
	}
	sameFiles(t, prev.Dir(), next.Dir(), "pack.yaml", "tax.yaml")
	if got := lib.Latest("AE"); got != next {
		t.Errorf("Latest(AE): got %s, want %s", got.Dir(), next.Dir())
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

// TestUAEPack2026_12VAT201 (A004): the supplier reports a domestic
// reverse-charge supply on no box of the VAT 201 (VATP047 p. 4, read
// 2026-12-05: it "must not report such supplies and the related VAT in its
// Tax Return"), as out-of-scope supplies are on none: no box selects
// DRS's tax items, while box 3 still selects the recipient's (DR5's owed
// part) and box 4 a zero-rated supply.
func TestUAEPack2026_12VAT201(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	ret := lib.Get("AE", "2026.12").Return("VAT201")
	if ret == nil {
		t.Fatal("Return(VAT201) of AE 2026.12: got none, want the VAT 201")
	}
	for _, c := range []struct {
		name string
		item taxItem
		want []string
	}{
		{"DRS's supply", taxItem{"output", config.TaxReverseCharge, "vat", "AE", config.KeyOutput}, nil},
		{"DR5's owed part", taxItem{"input", config.TaxReverseCharge, "vat_due", "AE", config.KeySelfOutput}, []string{"3_amount", "3_vat"}},
		{"Z0's supply", taxItem{"output", config.TaxZero, "vat", "AE", config.KeyOutput}, []string{"4_amount"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, b := range ret.Boxes {
				if b.Select != nil && c.item.selected(b.Select) {
					got = append(got, b.Code)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("boxes selecting it: got %v, want %v", got, c.want)
			}
		})
	}
}

// taxItem is what a box's selection reads of a tax item.
type taxItem struct{ direction, kind, component, jurisdiction, key string }

// selected says whether a selection chooses the item, as the ledger's
// TaxItemSelection does: its direction, and each list it names.
func (i taxItem) selected(s *Selection) bool {
	in := func(list []string, v string) bool { return len(list) == 0 || slices.Contains(list, v) }
	return s.Direction == i.direction && in(s.Kinds, i.kind) && in(s.Components, i.component) && in(s.Jurisdictions, i.jurisdiction) &&
		in(s.AccountKeys, i.key)
}
