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

// TestUAEPack2026_11 (V005; ADR-0048 and ADR-0063 As built V005): UAE
// 2026.11 is 2026.10 plus customer down payments: account 2400, a
// liability that reconciles customers, as customer_down_payment, the
// number range customer_down_payment (AD) and the rule that an advance
// bears its VAT when received, citing the Decree-Law and the Executive
// Regulation and pending the tax specialist; it carries no sign-off.
// Every other file is 2026.10's byte for byte, and it is the latest UAE
// pack, after 2026.10 and 2026.9 by number, not by text. Applied to a
// company, the document validates with the account, the key, the range
// and the rule.
func TestUAEPack2026_11(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	prev, next := lib.Get("AE", "2026.10"), lib.Get("AE", "2026.11")
	if prev == nil || next == nil {
		t.Fatalf("Get(AE, 2026.10) and Get(AE, 2026.11): got %v and %v, want both", prev, next)
	}
	if next.SignedOff() {
		t.Errorf("sign-off: got %+v, want none: the rule waits for the tax specialist", next.Manifest.SignOff)
	}
	account := config.Account{Number: "2400", Name: "Down payments received from customers", Type: config.Liability, CustomerReconciliation: true}
	kept := slices.DeleteFunc(slices.Clone(next.Accounts.Accounts), func(a config.Account) bool { return a == account })
	if !slices.Equal(kept, prev.Accounts.Accounts) || len(kept)+1 != len(next.Accounts.Accounts) {
		t.Errorf("accounts: got %+v, want %s's with %+v added", next.Accounts.Accounts, prev.Dir(), account)
	}
	ad := prev.Accounts.AccountDetermination
	ad.CustomerDownPayment = "2400"
	if !reflect.DeepEqual(next.Accounts.AccountDetermination, ad) {
		t.Errorf("account determination: got %+v, want %+v", next.Accounts.AccountDetermination, ad)
	}
	rule := next.Tax.Settings.DownPayments
	if rule == nil || !rule.TaxAtReceipt || !rule.PendingSignOff || !strings.Contains(rule.Source, "Art. 25(7)") || !strings.Contains(rule.Source, "Art. 19") {
		t.Errorf("the down payment rule: got %+v, want tax at receipt, pending, citing Art. 25(7) and Art. 19", rule)
	}
	sameFiles(t, prev.Dir(), next.Dir(), "pack.yaml", "accounts.yaml", "numbering.yaml", "tax.yaml")
	if got := lib.Latest("AE"); got != next {
		t.Errorf("Latest(AE): got %s, want %s", got.Dir(), next.Dir())
	}

	o := Options{Company: "1000", On: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), FiscalYear: 2026}
	doc, _, err := Apply(companyIn(t, "AE", "AED"), next, lib, o)
	if err != nil {
		t.Fatalf("Apply %s: %v", next.Dir(), err)
	}
	for _, f := range config.Validate(doc, currency.Seeded()) {
		if f.Severity == config.SevError {
			t.Errorf("adoption: finding %s: %s", f.Path, f.Message)
		}
	}
	co := doc.Company("1000")
	if co.AccountDetermination.CustomerDownPayment != "2400" || co.TaxSettings.DownPayments == nil {
		t.Errorf("adoption: got customer_down_payment %q and rule %+v, want 2400 and the rule", co.AccountDetermination.CustomerDownPayment, co.TaxSettings.DownPayments)
	}
	if !slices.ContainsFunc(doc.NumberRanges, func(r config.NumberRange) bool {
		return r.Company == "1000" && r.DocumentType == "customer_down_payment" && r.Prefix == "AD"
	}) {
		t.Error("adoption: got no customer_down_payment range, want AD")
	}
}

// TestValidateDownPaymentRule: a pack's down payment rule names its
// source, and a pack signed off holds none pending sign-off.
func TestValidateDownPaymentRule(t *testing.T) {
	for name, tc := range map[string]struct {
		rule config.DownPaymentTax
		path string
	}{
		"no source":          {config.DownPaymentTax{TaxAtReceipt: true}, "tax.yaml: tax_settings.down_payments.source"},
		"pending signed off": {config.DownPaymentTax{TaxAtReceipt: true, Source: "s", PendingSignOff: true}, "tax.yaml: tax_settings.down_payments.pending_sign_off"},
	} {
		t.Run(name, func(t *testing.T) {
			p := testPack(t, "2026.2") // signed off
			p.Tax.Settings = config.TaxSettings{DownPayments: &tc.rule}
			if fs := Validate(p); !hasError(fs, tc.path) {
				t.Errorf("findings: got %v, want an error at %s", fs, tc.path)
			}
		})
	}
}
