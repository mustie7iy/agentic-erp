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

// TestMemoPacks (V307b, V303b, V302b; ADR-0067 As built V307b): UAE
// 2026.18 and Canada 2026.17 are 2026.17 and 2026.16 plus the memo rules
// of the product owner's direction of 2026-12-23, pending the tax adviser
// and citing no law: the UAE's tax on a price reduction mandatory, a
// credit note within 14 days, a price increase at the original supply's
// rate as a tax invoice; Canada's the request's choice, no day count, the
// rate of the debit's own date, an additional invoice, and Quebec,
// British Columbia, Saskatchewan and Manitoba left to a person; both add
// account 6850 as the goodwill expense account (V303b). Neither
// carries a sign-off; each is its country's latest; every other file and
// setting is the previous version's; applied, the company holds the rules.
func TestMemoPacks(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	for _, c := range []struct {
		country, currency, prev, next string
		want                          config.MemoTax
	}{
		{"AE", "AED", "2026.17", "2026.18", config.MemoTax{PriceReduction: config.PriceReductionMandatory, CreditNoteDays: 14,
			IncreaseRateDate: config.RateDateOriginalSupply, AdditionalDocument: config.AdditionalTaxInvoice, PendingSignOff: true}},
		{"CA", "CAD", "2026.16", "2026.17", config.MemoTax{PriceReduction: config.PriceReductionOptional, IncreaseRateDate: config.RateDatePaidOrDue,
			AdditionalDocument: config.AdditionalInvoice, ManualReview: []string{"CA-QC", "CA-BC", "CA-SK", "CA-MB"}, PendingSignOff: true}},
	} {
		t.Run(c.country, func(t *testing.T) {
			prev, next := lib.Get(c.country, c.prev), lib.Get(c.country, c.next)
			if prev == nil || next == nil {
				t.Fatalf("Get(%s, %s) and Get(%s, %s): got %v and %v, want both", c.country, c.prev, c.country, c.next, prev, next)
			}
			if next.SignedOff() {
				t.Errorf("sign-off: got %+v, want none: the rules wait for the tax adviser", next.Manifest.SignOff)
			}
			if got := lib.Latest(c.country); got != next {
				t.Errorf("Latest(%s): got %s, want %s", c.country, got.Dir(), next.Dir())
			}
			m := next.Tax.Settings.Memos
			if m == nil {
				t.Fatal("memo rules: got none, want them")
			}
			if !strings.Contains(m.Source, "2026-12-23") || !strings.Contains(m.Source, "to be confirmed by the tax adviser") {
				t.Errorf("source: got %q, want the product owner's direction of 2026-12-23, to be confirmed by the tax adviser", m.Source)
			}
			got := *m
			got.Source = ""
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("memo rules: got %+v, want %+v", got, c.want)
			}
			same := next.Tax
			same.Settings.Memos = nil
			if !reflect.DeepEqual(same, prev.Tax) {
				t.Errorf("tax without memo rules: got other than %s's, want it unchanged", prev.Dir())
			}
			if !slices.Equal(next.Manifest.Sources, prev.Manifest.Sources) {
				t.Errorf("sources: got %+v, want %s's: no law is cited for the rules", next.Manifest.Sources, prev.Dir())
			}
			account := config.Account{Number: "6850", Name: "Goodwill and customer relations", Type: config.Expense}
			kept := slices.DeleteFunc(slices.Clone(next.Accounts.Accounts), func(a config.Account) bool { return a == account })
			if !slices.Equal(kept, prev.Accounts.Accounts) || len(kept)+1 != len(next.Accounts.Accounts) {
				t.Errorf("accounts: got %+v, want %s's with %+v added", next.Accounts.Accounts, prev.Dir(), account)
			}
			ad := prev.Accounts.AccountDetermination
			ad.GoodwillExpense = "6850"
			if !reflect.DeepEqual(next.Accounts.AccountDetermination, ad) {
				t.Errorf("account determination: got %+v, want %+v", next.Accounts.AccountDetermination, ad)
			}
			sameFiles(t, prev.Dir(), next.Dir(), "pack.yaml", "tax.yaml", "accounts.yaml")
			doc, _, err := Apply(companyIn(t, c.country, c.currency), next, lib, Options{Company: "1000", On: time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),
				FiscalYear: 2026})
			if err != nil {
				t.Fatalf("Apply %s: %v", next.Dir(), err)
			}
			for _, f := range config.Validate(doc, currency.Seeded()) {
				if f.Severity == config.SevError {
					t.Errorf("adoption: finding %s: %s", f.Path, f.Message)
				}
			}
			co := doc.Company("1000")
			if a := co.TaxSettings.Memos; a == nil || !reflect.DeepEqual(*a, *m) || co.AccountDetermination.GoodwillExpense != "6850" {
				t.Errorf("adoption: got memo rules %+v and goodwill account %q, want the pack's", a, co.AccountDetermination.GoodwillExpense)
			}
		})
	}
}

// TestValidateMemoRules: a pack's memo rules name their source, and a
// pack signed off holds none pending sign-off.
func TestValidateMemoRules(t *testing.T) {
	ok := config.MemoTax{PriceReduction: config.PriceReductionOptional, IncreaseRateDate: config.RateDatePaidOrDue, AdditionalDocument: config.AdditionalInvoice,
		Source: "s"}
	for name, tc := range map[string]struct {
		change func(m *config.MemoTax)
		path   string
	}{
		"no source":          {func(m *config.MemoTax) { m.Source = "" }, "tax.yaml: tax_settings.memos.source"},
		"pending signed off": {func(m *config.MemoTax) { m.PendingSignOff = true }, "tax.yaml: tax_settings.memos.pending_sign_off"},
	} {
		t.Run(name, func(t *testing.T) {
			p := testPack(t, "2026.2") // signed off
			m := ok
			tc.change(&m)
			p.Tax.Settings = config.TaxSettings{Memos: &m}
			if fs := Validate(p); !hasError(fs, tc.path) {
				t.Errorf("findings: got %v, want an error at %s", fs, tc.path)
			}
		})
	}
}
