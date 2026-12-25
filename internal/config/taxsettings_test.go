package config

import (
	"slices"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// canadaTiers are SOR/91-45 s. 3's tiers as a pack states them.
func canadaTiers() []DocumentaryRequirement {
	return []DocumentaryRequirement{
		{AtLeast: "100", Requires: []string{RequiresSupplierTaxID}, Source: "SOR/91-45 s. 3(b)"},
		{AtLeast: "500", Requires: []string{RequiresSupplierTaxID, RequiresItemDescriptions}, Source: "SOR/91-45 s. 3(c)"},
	}
}

// TestTaxSettings: a company's tax settings validate (ADR-0049 §6, §8),
// the defaults are the average rate and no settings, and the section is
// tier 3.
func TestTaxSettings(t *testing.T) {
	c := fixture(t)
	if got := c.Companies[0].TaxSettings.RateTypeOrAverage(); got != "average" {
		t.Errorf("default rate type: got %s, want average", got)
	}
	if !c.Companies[0].TaxSettings.IsZero() {
		t.Errorf("fixture's tax settings: got %+v, want none", c.Companies[0].TaxSettings)
	}
	c.Companies[0].TaxSettings = TaxSettings{RateType: "bank_selling", Rounding: TaxRoundLine, DocumentaryRequirements: append(canadaTiers(),
		DocumentaryRequirement{Above: "10000.00", Requires: []string{RequiresSupplierTaxID}, Source: "UAE Executive Regulation Art. 59", PendingSignOff: true}),
		DownPayments: &DownPaymentTax{TaxAtReceipt: true, Source: "UAE Decree-Law Art. 25(7)",
			TaxInvoice: &AdvanceTaxInvoice{FinalInvoice: AdvancePaidAmount, Source: "UAE Decree-Law Art. 67(1)"}},
		AuditFile:          &AuditFileSettings{UntaxedPurchases: &UntaxedPurchases{Treatment: UntaxedList, Code: "NT", Source: "FTA FAF pp. 20-25"}},
		PaymentDifferences: differenceTaxes(),
		TaxDate:            &TaxDateRule{Basis: TaxDateEarliestSupply, LateInvoice: &LateInvoice{WithinDays: 14}, Source: "UAE Decree-Law Art. 25, 67", PendingSignOff: true}}
	if fs := Validate(c, currency.Seeded()); HasErrors(fs) {
		t.Fatalf("validate: got %v, want no errors", fs)
	}
	for kind, want := range map[string]bool{DifferenceCashDiscount: true, DifferencePriceReduction: true, DifferenceTolerance: false,
		DifferenceBadDebt: false, "": false} {
		if got := c.Companies[0].TaxSettings.CreditsDifference(kind); got != want {
			t.Errorf("CreditsDifference(%q): got %v, want %v", kind, got, want)
		}
	}
	if (TaxSettings{}).CreditsDifference(DifferencePriceReduction) {
		t.Error("CreditsDifference without rules: got true, want false")
	}
	for name, u := range map[string]*UntaxedPurchases{
		"listed as out of scope":         {Treatment: UntaxedList, Code: "OS", Source: "FTA FAF pp. 20-25"},
		"omitted":                        {Treatment: UntaxedOmit, Source: "FTA FAF p. 29"},
		"audit file readings without it": nil,
	} {
		c.Companies[0].TaxSettings.AuditFile = &AuditFileSettings{UntaxedPurchases: u}
		if fs := Validate(c, currency.Seeded()); HasErrors(fs) {
			t.Errorf("validate %s: got %v, want no errors", name, fs)
		}
	}
	if (TaxSettings{DownPayments: &DownPaymentTax{}}).IsZero() {
		t.Error("settings with a down payment rule alone: got IsZero true, want false")
	}
	if (TaxSettings{AuditFile: &AuditFileSettings{}}).IsZero() {
		t.Error("settings with audit file readings alone: got IsZero true, want false")
	}
	if (TaxSettings{PaymentDifferences: differenceTaxes()}).IsZero() {
		t.Error("settings with payment differences' rules alone: got IsZero true, want false")
	}
	if (TaxSettings{TaxDate: &TaxDateRule{}}).IsZero() {
		t.Error("settings with a tax date rule alone: got IsZero true, want false")
	}
	for name, r := range map[string]TaxDateRule{
		"the invoice date, no lateness":                        {Basis: TaxDateInvoice, Source: "ETA s. 168"},
		"the invoice date, late by the end of the month after": {Basis: TaxDateInvoice, LateInvoice: &LateInvoice{ByEndOfMonthAfter: 1}, Source: "ETA s. 168"},
	} {
		c.Companies[0].TaxSettings.TaxDate = &r
		if fs := Validate(c, currency.Seeded()); HasErrors(fs) {
			t.Errorf("validate %s: got %v, want no errors", name, fs)
		}
	}
	if got := classify("companies[1000].tax_settings.documentary_requirements[0].at_least"); got != TierPostingRelated {
		t.Errorf("tier: got %v, want %v", got, TierPostingRelated)
	}
	if amount, inclusive := canadaTiers()[0].Threshold(); amount != "100" || !inclusive {
		t.Errorf("at_least threshold: got %s %v, want 100 true", amount, inclusive)
	}
	if amount, inclusive := (DocumentaryRequirement{Above: "10000"}).Threshold(); amount != "10000" || inclusive {
		t.Errorf("above threshold: got %s %v, want 10000 false", amount, inclusive)
	}
}

// memos are tax settings of memo rules as the Canadian pack states them,
// changed by f.
func memos(f func(m *MemoTax)) TaxSettings {
	m := MemoTax{PriceReduction: PriceReductionOptional, IncreaseRateDate: RateDatePaidOrDue, AdditionalDocument: AdditionalInvoice,
		ManualReview: []string{"CA-QC", "CA-BC"}, Source: "the product owner's direction"}
	f(&m)
	return TaxSettings{Memos: &m}
}

// TestMemoTax: memo rules validate with a goodwill expense account,
// which they require (V303b), count as settings, and leave to a person
// the jurisdictions they name alone (V307b).
func TestMemoTax(t *testing.T) {
	c := fixture(t)
	c.Companies[0].TaxSettings = memos(func(*MemoTax) {})
	path := "companies[" + c.Companies[0].Code + "].account_determination.goodwill_expense"
	if got := errorPaths(Validate(c, currency.Seeded())); !slices.Contains(got, path) {
		t.Errorf("memo rules without a goodwill expense account: error paths %v, want %s (V303b)", got, path)
	}
	c.Companies[0].AccountDetermination.GoodwillExpense = "520000"
	if fs := Validate(c, currency.Seeded()); HasErrors(fs) {
		t.Fatalf("validate: got %v, want no errors", fs)
	}
	if c.Companies[0].TaxSettings.IsZero() {
		t.Error("settings with memo rules alone: got IsZero true, want false")
	}
	m := c.Companies[0].TaxSettings.Memos
	for j, want := range map[string]bool{"CA-QC": true, "CA-BC": true, "CA-ON": false, "": false} {
		if got := m.ReviewedBy(j); got != want {
			t.Errorf("ReviewedBy(%q): got %v, want %v", j, got, want)
		}
	}
}

// TestTaxSettingsRules: each mutation is refused at its path.
func TestTaxSettingsRules(t *testing.T) {
	const p = "companies[1000].tax_settings"
	tier := func(f func(r *DocumentaryRequirement)) TaxSettings {
		r := canadaTiers()[0]
		f(&r)
		return TaxSettings{DocumentaryRequirements: []DocumentaryRequirement{r}}
	}
	cases := map[string]struct {
		s    TaxSettings
		path string
	}{
		"unknown rate type":                      {TaxSettings{RateType: "spot"}, p + ".rate_type"},
		"unknown rounding":                       {TaxSettings{Rounding: "invoice"}, p + ".rounding"},
		"no threshold":                           {tier(func(r *DocumentaryRequirement) { r.AtLeast = "" }), p + ".documentary_requirements[0]"},
		"both thresholds":                        {tier(func(r *DocumentaryRequirement) { r.Above = "100" }), p + ".documentary_requirements[0]"},
		"negative threshold":                     {tier(func(r *DocumentaryRequirement) { r.AtLeast = "-1" }), p + ".documentary_requirements[0]"},
		"too many decimals":                      {tier(func(r *DocumentaryRequirement) { r.AtLeast = "1.001" }), p + ".documentary_requirements[0]"},
		"no requirement":                         {tier(func(r *DocumentaryRequirement) { r.Requires = nil }), p + ".documentary_requirements[0].requires"},
		"unknown requirement":                    {tier(func(r *DocumentaryRequirement) { r.Requires = []string{"recipient_name"} }), p + ".documentary_requirements[0].requires"},
		"a requirement twice":                    {tier(func(r *DocumentaryRequirement) { r.Requires = []string{RequiresSupplierTaxID, RequiresSupplierTaxID} }), p + ".documentary_requirements[0].requires"},
		"no source":                              {tier(func(r *DocumentaryRequirement) { r.Source = "" }), p + ".documentary_requirements[0].source"},
		"a down payment rule without its source": {TaxSettings{DownPayments: &DownPaymentTax{TaxAtReceipt: true, Source: " "}}, p + ".down_payments.source"},
		"an advance's tax invoice not taxed at receipt": {advanceInvoice(func(d *DownPaymentTax) { d.TaxAtReceipt = false }), p + ".down_payments.tax_invoice"},
		"an unknown final invoice": {advanceInvoice(func(d *DownPaymentTax) { d.TaxInvoice.FinalInvoice = "net" }),
			p + ".down_payments.tax_invoice.final_invoice"},
		"an advance's tax invoice without its source": {advanceInvoice(func(d *DownPaymentTax) { d.TaxInvoice.Source = "" }),
			p + ".down_payments.tax_invoice.source"},
		"an unknown treatment":        {untaxed(UntaxedPurchases{Treatment: "zero", Code: "NT", Source: "s"}), p + ".audit_file.untaxed_purchases.treatment"},
		"a listed line without code":  {untaxed(UntaxedPurchases{Treatment: UntaxedList, Source: "s"}), p + ".audit_file.untaxed_purchases.code"},
		"a lower-case code":           {untaxed(UntaxedPurchases{Treatment: UntaxedList, Code: "nt", Source: "s"}), p + ".audit_file.untaxed_purchases.code"},
		"a code of three letters":     {untaxed(UntaxedPurchases{Treatment: UntaxedList, Code: "NTX", Source: "s"}), p + ".audit_file.untaxed_purchases.code"},
		"an Appendix 3 category":      {untaxed(UntaxedPurchases{Treatment: UntaxedList, Code: "EX", Source: "s"}), p + ".audit_file.untaxed_purchases.code"},
		"an omitted line with a code": {untaxed(UntaxedPurchases{Treatment: UntaxedOmit, Code: "NT", Source: "s"}), p + ".audit_file.untaxed_purchases.code"},
		"a treatment without source":  {untaxed(UntaxedPurchases{Treatment: UntaxedOmit, Source: " "}), p + ".audit_file.untaxed_purchases.source"},
		"a difference of no kind":     {differences(func(d []DifferenceTax) { d[0].Kind = "" }), p + ".payment_differences[0].kind"},
		"a difference's kind twice": {differences(func(d []DifferenceTax) { d[1].Kind = DifferenceCashDiscount }),
			p + ".payment_differences[1].kind"},
		"a difference's tax not listed":   {differences(func(d []DifferenceTax) { d[2].Tax = "relief" }), p + ".payment_differences[2].tax"},
		"a difference without source":     {differences(func(d []DifferenceTax) { d[3].Source = " " }), p + ".payment_differences[3].source"},
		"an unknown tax date basis":       {taxDate(func(r *TaxDateRule) { r.Basis = "delivery" }), p + ".tax_date.basis"},
		"a tax date without source":       {taxDate(func(r *TaxDateRule) { r.Source = "" }), p + ".tax_date.source"},
		"both ways late":                  {taxDate(func(r *TaxDateRule) { r.LateInvoice.ByEndOfMonthAfter = 1 }), p + ".tax_date.late_invoice"},
		"neither way late":                {taxDate(func(r *TaxDateRule) { r.LateInvoice.WithinDays = 0 }), p + ".tax_date.late_invoice"},
		"negative days":                   {taxDate(func(r *TaxDateRule) { r.LateInvoice.WithinDays = -1 }), p + ".tax_date.late_invoice"},
		"more than a year of days":        {taxDate(func(r *TaxDateRule) { r.LateInvoice.WithinDays = 367 }), p + ".tax_date.late_invoice"},
		"negative months":                 {taxDate(func(r *TaxDateRule) { r.LateInvoice = &LateInvoice{ByEndOfMonthAfter: -1} }), p + ".tax_date.late_invoice"},
		"more than a year of months":      {taxDate(func(r *TaxDateRule) { r.LateInvoice = &LateInvoice{ByEndOfMonthAfter: 13} }), p + ".tax_date.late_invoice"},
		"an unknown price reduction":      {memos(func(m *MemoTax) { m.PriceReduction = "never" }), p + ".memos.price_reduction"},
		"credit note days below zero":     {memos(func(m *MemoTax) { m.CreditNoteDays = -1 }), p + ".memos.credit_note_days"},
		"an unknown rate date":            {memos(func(m *MemoTax) { m.IncreaseRateDate = "invoice_date" }), p + ".memos.increase_rate_date"},
		"an unknown additional document":  {memos(func(m *MemoTax) { m.AdditionalDocument = "debit_note" }), p + ".memos.additional_document"},
		"a jurisdiction twice":            {memos(func(m *MemoTax) { m.ManualReview = []string{"CA-QC", "CA-QC"} }), p + ".memos.manual_review"},
		"a blank jurisdiction":            {memos(func(m *MemoTax) { m.ManualReview = []string{" "} }), p + ".memos.manual_review"},
		"memo rules without their source": {memos(func(m *MemoTax) { m.Source = "" }), p + ".memos.source"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := fixture(t)
			c.Companies[0].TaxSettings = tc.s
			if got := errorPaths(Validate(c, currency.Seeded())); !slices.Contains(got, tc.path) {
				t.Errorf("error paths: got %v, want %s", got, tc.path)
			}
		})
	}
	if fs := CheckTaxSettings("tax.yaml", TaxSettings{DocumentaryRequirements: canadaTiers()}, 0); len(fs) != 0 {
		t.Errorf("CheckTaxSettings of whole amounts: got %v, want none", fs)
	}
}

// differenceTaxes are the UAE pack 2026.16's rules for payment differences
// (V012): cash discounts and price reductions credited, the others not.
func differenceTaxes() []DifferenceTax {
	return []DifferenceTax{{Kind: DifferenceCashDiscount, Tax: DifferenceTaxCreditMemo, Source: "UAE Decree-Law Art. 61, 62", PendingSignOff: true},
		{Kind: DifferencePriceReduction, Tax: DifferenceTaxCreditMemo, Source: "UAE Decree-Law Art. 61, 62"},
		{Kind: DifferenceTolerance, Tax: DifferenceTaxNone, Source: "PO 2026-12-21"},
		{Kind: DifferenceBadDebt, Tax: DifferenceTaxNone, Source: "UAE Decree-Law Art. 64"}}
}

// differences are differenceTaxes changed by f (V012).
func differences(f func(d []DifferenceTax)) TaxSettings {
	d := differenceTaxes()
	f(d)
	return TaxSettings{PaymentDifferences: d}
}

// advanceInvoice is a down payment rule with a tax invoice for the advance
// (A005), changed by f.
func advanceInvoice(f func(d *DownPaymentTax)) TaxSettings {
	d := DownPaymentTax{TaxAtReceipt: true, Source: "UAE Decree-Law Art. 25(7)",
		TaxInvoice: &AdvanceTaxInvoice{FinalInvoice: AdvanceBalance, Source: "UAE Decree-Law Art. 67(1)"}}
	f(&d)
	return TaxSettings{DownPayments: &d}
}

// taxDate is a tax date rule of the UAE's kind (V294), changed by f.
func taxDate(f func(r *TaxDateRule)) TaxSettings {
	r := TaxDateRule{Basis: TaxDateEarliestSupply, LateInvoice: &LateInvoice{WithinDays: 14}, Source: "UAE Decree-Law Art. 25, 67"}
	f(&r)
	return TaxSettings{TaxDate: &r}
}

// TestLateInvoiceDueBy: an invoice is on time so many days after its
// supply, or to the last day of the month so many months after the
// supply's, a short month and a year's end included.
func TestLateInvoiceDueBy(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		l            LateInvoice
		supply, want time.Time
	}{
		"14 days":                     {LateInvoice{WithinDays: 14}, day(2026, 12, 20), day(2027, 1, 3)},
		"the end of the month after":  {LateInvoice{ByEndOfMonthAfter: 1}, day(2026, 1, 31), day(2026, 2, 28)},
		"across the year":             {LateInvoice{ByEndOfMonthAfter: 1}, day(2026, 12, 1), day(2027, 1, 31)},
		"the end of two months after": {LateInvoice{ByEndOfMonthAfter: 2}, day(2026, 11, 15), day(2027, 1, 31)},
	} {
		t.Run(name, func(t *testing.T) {
			if got := c.l.DueBy(c.supply); !got.Equal(c.want) {
				t.Errorf("DueBy(%s): got %s, want %s", c.supply.Format(time.DateOnly), got.Format(time.DateOnly), c.want.Format(time.DateOnly))
			}
		})
	}
}

// untaxed is audit file readings with u (A013).
func untaxed(u UntaxedPurchases) TaxSettings {
	return TaxSettings{AuditFile: &AuditFileSettings{UntaxedPurchases: &u}}
}
