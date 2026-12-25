package config

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// TaxSettings are how a company's tax is converted, rounded and documented
// (ADR-0049 §6, §8): settings of its country, which a country pack brings
// (countrypack.Tax), kept by the company like its tax codes. The zero value
// is the default: the average rate, rounding per document, no documentary
// requirements.
type TaxSettings struct {
	// RateType is the rate type the tax authority converts tax into local
	// currency at (the Bank of Canada's, the UAE Central Bank's, recorded
	// as a ledger rate type), on the tax date; "" is average.
	RateType string `yaml:"rate_type,omitempty" json:"rate_type,omitempty"`
	// Rounding is document (once per document, code and component, the
	// default when "") or line.
	Rounding string `yaml:"rounding,omitempty" json:"rounding,omitempty"`
	// DocumentaryRequirements are what a supplier's document must show for
	// its input tax to be recovered, by the document's total in the
	// company's currency: warnings on the invoice, not refusals (§6).
	DocumentaryRequirements []DocumentaryRequirement `yaml:"documentary_requirements,omitempty" json:"documentary_requirements,omitempty"`
	// DownPayments is whether a customer's down payment bears its output
	// tax when it is received (ADR-0063 As built V005), as the country's
	// law says; nil: the person receiving it decides, by naming an output
	// tax code or not.
	DownPayments *DownPaymentTax `yaml:"down_payments,omitempty" json:"down_payments,omitempty"`
	// AuditFile is how the country's tax audit file reports what its
	// specification leaves open (ADR-0061 As built A013); nil: as the
	// specification alone says, which refuses what it does not cover.
	AuditFile *AuditFileSettings `yaml:"audit_file,omitempty" json:"audit_file,omitempty"`
	// PaymentDifferences are, by the kind of a payment-difference reason,
	// whether what a customer's payment leaves unpaid and its reason
	// writes off reduces the output tax, and how (ADR-0063 As built V012);
	// a kind not listed, or none listed: it reduces none.
	PaymentDifferences []DifferenceTax `yaml:"payment_differences,omitempty" json:"payment_differences,omitempty"`
	// TaxDate is how a billing document's tax date is set and when its
	// invoice is late (ADR-0067 As built V294); nil: the billing date, and
	// no warning.
	TaxDate *TaxDateRule `yaml:"tax_date,omitempty" json:"tax_date,omitempty"`
	// Memos are the country's rules for the tax of a sales credit or
	// debit memo request (ADR-0067 As built V307b, V303b, V302b); nil:
	// the requests post and are cancelled as V302, V303 and V307 built
	// them, with no tax document of their own.
	Memos *MemoTax `yaml:"memos,omitempty" json:"memos,omitempty"`
}

// MemoTax is a country's rules for the tax of the memos sales requests
// post (ADR-0067 As built V307b, V303b, V302b): the product owner's
// direction of 2026-12-23 for the UAE and Canada, to be confirmed by the
// tax adviser, so a pack carrying it is not signed off.
type MemoTax struct {
	// PriceReduction is whether a credit that reduces the price of an
	// identified supply always reduces its output tax (mandatory: a tax
	// credit note) or the request chooses (optional: with or without tax).
	PriceReduction string `yaml:"price_reduction" json:"price_reduction"`
	// CreditNoteDays is the number of days after the event a tax credit
	// note or additional tax invoice is to be issued by, a warning when
	// later, never a refusal; 0: no day count is checked.
	CreditNoteDays int `yaml:"credit_note_days,omitempty" json:"credit_note_days,omitempty"`
	// IncreaseRateDate is the date whose rate a debit for an earlier
	// supply takes: original_supply (the billing document's date) or
	// paid_or_due (the debit's own date, the earlier of payment and due).
	IncreaseRateDate string `yaml:"increase_rate_date" json:"increase_rate_date"`
	// AdditionalDocument is what a debit that adds tax is issued as:
	// tax_invoice (an additional tax invoice) or additional_invoice; never
	// a debit note, which in Canada is the recipient's document. It is
	// recorded for the documents' wording: e-invoicing renders a UAE
	// company's linked debit as a tax invoice by its country, not by this.
	AdditionalDocument string `yaml:"additional_document" json:"additional_document"`
	// ManualReview are the jurisdictions (CA-QC, CA-BC) whose taxes these
	// rules are not applied to: a request whose item's code levies one is
	// refused for a person to handle by hand.
	ManualReview []string `yaml:"manual_review,omitempty" json:"manual_review,omitempty"`
	// Source is the direction the rules rest on.
	Source string `yaml:"source" json:"source"`
	// PendingSignOff marks rules the tax adviser has not confirmed yet.
	PendingSignOff bool `yaml:"pending_sign_off,omitempty" json:"pending_sign_off,omitempty"`
}

// The values of MemoTax's fields.
const (
	PriceReductionMandatory = "mandatory"
	PriceReductionOptional  = "optional"
	RateDateOriginalSupply  = "original_supply"
	RateDatePaidOrDue       = "paid_or_due"
	AdditionalTaxInvoice    = "tax_invoice"
	AdditionalInvoice       = "additional_invoice"
)

// ReviewedBy tells whether a jurisdiction is one whose taxes the rules
// are not applied to automatically (MemoTax.ManualReview).
func (m *MemoTax) ReviewedBy(jurisdiction string) bool {
	return m != nil && slices.Contains(m.ManualReview, jurisdiction)
}

// TaxDateRule is the country's rule for the tax date (the date of supply)
// of what a billing document bills (ADR-0067 As built V294).
type TaxDateRule struct {
	// Basis is TaxDateInvoice (the billing date) or TaxDateEarliestSupply
	// (the earlier of the billing date and the first goods issue or
	// delivery of what the document bills).
	Basis string `yaml:"basis" json:"basis"`
	// LateInvoice is when an invoice is late after its supply; nil: never.
	LateInvoice *LateInvoice `yaml:"late_invoice,omitempty" json:"late_invoice,omitempty"`
	// Source is the law the rule rests on.
	Source string `yaml:"source" json:"source"`
	// PendingSignOff marks a rule the tax specialist has not confirmed yet.
	PendingSignOff bool `yaml:"pending_sign_off,omitempty" json:"pending_sign_off,omitempty"`
}

// Bases of TaxDateRule.Basis.
const (
	TaxDateInvoice        = "invoice_date"
	TaxDateEarliestSupply = "earliest_supply"
)

// LateInvoice is the last day an invoice of a supply is on time: so many
// days after the supply (WithinDays), or the end of the so manieth month
// after the supply's month (ByEndOfMonthAfter); exactly one is set.
type LateInvoice struct {
	WithinDays        int `yaml:"within_days,omitempty" json:"within_days,omitempty"`
	ByEndOfMonthAfter int `yaml:"by_end_of_month_after,omitempty" json:"by_end_of_month_after,omitempty"`
}

// DueBy is the last day an invoice of a supply made on supply is on time.
func (l LateInvoice) DueBy(supply time.Time) time.Time {
	if l.WithinDays > 0 {
		return supply.AddDate(0, 0, l.WithinDays)
	}
	y, m, _ := supply.Date()
	return time.Date(y, m+time.Month(l.ByEndOfMonthAfter)+1, 0, 0, 0, 0, 0, time.UTC) // day 0: the month's last day
}

// DifferenceTax is the country's rule for the tax of a payment difference
// of one kind written off (V012).
type DifferenceTax struct {
	// Kind is one of DifferenceKinds.
	Kind string `yaml:"kind" json:"kind"`
	// Tax is DifferenceTaxCreditMemo (the write-off is a credit memo
	// crediting the invoice, its tax the invoice's share, which reduces
	// the output tax: in the UAE a tax credit note) or DifferenceTaxNone
	// (a write-off without tax: the output tax stays as invoiced).
	Tax string `yaml:"tax" json:"tax"`
	// Source is the law the rule rests on.
	Source string `yaml:"source" json:"source"`
	// PendingSignOff marks a rule the tax specialist has not confirmed yet.
	PendingSignOff bool `yaml:"pending_sign_off,omitempty" json:"pending_sign_off,omitempty"`
}

// The tax of a payment difference written off (DifferenceTax.Tax).
const (
	DifferenceTaxCreditMemo = "credit_memo"
	DifferenceTaxNone       = "none"
)

// CreditsDifference reports whether a payment difference of the kind
// written off is a credit memo that reduces the output tax
// (DifferenceTaxCreditMemo); false for "" and a kind the settings do not
// list.
func (s TaxSettings) CreditsDifference(kind string) bool {
	return kind != "" && slices.ContainsFunc(s.PaymentDifferences, func(d DifferenceTax) bool {
		return d.Kind == kind && d.Tax == DifferenceTaxCreditMemo
	})
}

// AuditFileSettings are a country pack's readings of its tax audit file's
// specification where the specification names nothing (ADR-0061 As built
// A013).
type AuditFileSettings struct {
	// UntaxedPurchases is how a supplier document's line that names no tax
	// code (bank charges, rent: posted without VAT) is reported; nil: such
	// a line refuses the file.
	UntaxedPurchases *UntaxedPurchases `yaml:"untaxed_purchases,omitempty" json:"untaxed_purchases,omitempty"`
}

// UntaxedPurchases is the treatment of a purchase line without a tax code
// in the audit file.
type UntaxedPurchases struct {
	// Treatment is UntaxedList (the line is listed under Code, its VAT
	// zero, and counted in the totals) or UntaxedOmit (it is left out of
	// the purchase listing and its totals).
	Treatment string `yaml:"treatment" json:"treatment"`
	// Code is, with UntaxedList, the code the line is listed under: two
	// capital letters, a code of the product's own, described in the
	// contract (Appendix 3 gives its codes as examples, pp. 20-25, read
	// so since A003; pending the tax adviser), never one of Appendix 3's
	// categories (untaxedReserved), so no tax category is claimed.
	Code string `yaml:"code,omitempty" json:"code,omitempty"`
	// Source is the specification the treatment rests on.
	Source string `yaml:"source" json:"source"`
}

// Treatments of UntaxedPurchases.
const (
	UntaxedList = "list"
	UntaxedOmit = "omit"
)

// untaxedReserved are the FTA audit file's own categories (Appendix 3:
// SR, RC, ZR, EX, IG, OA, IA): an untaxed line claims none of them.
var untaxedReserved = []string{"SR", "RC", "ZR", "EX", "IG", "OA", "IA"}

// DownPaymentTax is the country's rule for the output tax of a down
// payment received from a customer (ADR-0063 As built V005).
type DownPaymentTax struct {
	// TaxAtReceipt: a down payment received is consideration paid, which
	// bears its output tax when it is received (UAE Decree-Law Art. 25(7)
	// and Executive Regulation Art. 19), so every down payment names an
	// output tax code (a zero-rated or exempt supply names its own);
	// false: none bears tax until the final invoice, and none names one.
	TaxAtReceipt bool `yaml:"tax_at_receipt" json:"tax_at_receipt"`
	// Source is the law the rule rests on.
	Source string `yaml:"source" json:"source"`
	// PendingSignOff marks a rule the tax specialist has not confirmed yet.
	PendingSignOff bool `yaml:"pending_sign_off,omitempty" json:"pending_sign_off,omitempty"`
	// TaxInvoice is whether a tax invoice is issued for an advance taxed
	// at receipt and how the final invoice then shows it (ADR-0061 As
	// built A005); nil: none is issued, and the final invoice states the
	// whole supply.
	TaxInvoice *AdvanceTaxInvoice `yaml:"tax_invoice,omitempty" json:"tax_invoice,omitempty"`
}

// AdvanceTaxInvoice is the country's rule for the tax invoice of an
// advance (ADR-0061 As built A005): one is issued for it, dated its
// receipt, and the final invoice shows the advances cleared against it as
// FinalInvoice says.
type AdvanceTaxInvoice struct {
	// FinalInvoice is AdvanceBalance (the final invoice states only what
	// the advances left, its lines reduced by them) or AdvancePaidAmount
	// (it states the whole supply and the advances as its paid amount).
	FinalInvoice string `yaml:"final_invoice" json:"final_invoice"`
	// Source is the law or guidance the rule rests on.
	Source string `yaml:"source" json:"source"`
}

// How a final invoice shows the advances cleared against it
// (AdvanceTaxInvoice.FinalInvoice).
const (
	AdvanceBalance    = "balance"
	AdvancePaidAmount = "paid_amount"
)

// DocumentaryRequirement is one tier of documentary requirements: a
// document whose total, in the company's currency, is at least AtLeast or
// more than Above (exactly one of them) must show what Requires names.
type DocumentaryRequirement struct {
	AtLeast  string   `yaml:"at_least,omitempty" json:"at_least,omitempty"`
	Above    string   `yaml:"above,omitempty" json:"above,omitempty"`
	Requires []string `yaml:"requires" json:"requires"`
	// Source is the law or regulation the tier rests on.
	Source string `yaml:"source" json:"source"`
	// PendingSignOff marks a tier the tax specialist has not yet confirmed
	// (its source was read only through secondary summaries); a pack signed
	// off holds none.
	PendingSignOff bool `yaml:"pending_sign_off,omitempty" json:"pending_sign_off,omitempty"`
}

// What a documentary requirement may name: the ERP checks each against
// what it holds.
const (
	// RequiresSupplierTaxID: the supplier's tax registration number, held
	// as one of its partner's tax identifiers.
	RequiresSupplierTaxID = "supplier_tax_id"
	// RequiresItemDescriptions: a description of each supply, an item's
	// own or its order item's.
	RequiresItemDescriptions = "item_descriptions"
)

// Rounding modes of TaxSettings.Rounding.
const (
	TaxRoundDocument = "document"
	TaxRoundLine     = "line"
)

var documentaryRequirements = []string{RequiresSupplierTaxID, RequiresItemDescriptions}

// RateTypeOrAverage is the rate type tax is converted at, average when none
// is given.
func (s TaxSettings) RateTypeOrAverage() string {
	if s.RateType == "" {
		return "average"
	}
	return s.RateType
}

// IsZero reports whether the settings are all defaults.
func (s TaxSettings) IsZero() bool {
	return s.RateType == "" && s.Rounding == "" && len(s.DocumentaryRequirements) == 0 && s.DownPayments == nil && s.AuditFile == nil &&
		len(s.PaymentDifferences) == 0 && s.TaxDate == nil && s.Memos == nil
}

// memoTax checks a country's memo rules: known values, a day count not
// below zero, jurisdictions each once and a source.
func (v *validator) memoTax(path string, m MemoTax) {
	if m.PriceReduction != PriceReductionMandatory && m.PriceReduction != PriceReductionOptional {
		v.err(path+".price_reduction", "price reduction %q must be mandatory or optional", m.PriceReduction)
	}
	if m.CreditNoteDays < 0 {
		v.err(path+".credit_note_days", "the days a credit note is issued in are not below zero")
	}
	if m.IncreaseRateDate != RateDateOriginalSupply && m.IncreaseRateDate != RateDatePaidOrDue {
		v.err(path+".increase_rate_date", "rate date %q must be original_supply or paid_or_due", m.IncreaseRateDate)
	}
	if m.AdditionalDocument != AdditionalTaxInvoice && m.AdditionalDocument != AdditionalInvoice {
		v.err(path+".additional_document", "document %q must be tax_invoice or additional_invoice", m.AdditionalDocument)
	}
	for i, j := range m.ManualReview {
		if strings.TrimSpace(j) == "" || slices.Index(m.ManualReview, j) != i {
			v.err(path+".manual_review", "jurisdiction %q must be named, each once", j)
		}
	}
	if strings.TrimSpace(m.Source) == "" {
		v.err(path+".source", "the direction the memo rules rest on is required")
	}
}

// Threshold is the tier's amount and whether a total equal to it is in the
// tier (AtLeast) or not (Above).
func (r DocumentaryRequirement) Threshold() (amount string, inclusive bool) {
	if r.AtLeast != "" {
		return r.AtLeast, true
	}
	return r.Above, false
}

// CheckTaxSettings validates tax settings at path, their amounts with the
// currency's decimals: a known rate type, document or line rounding, and
// tiers each with one non-negative threshold, known requirements, each
// once, and a source.
func CheckTaxSettings(path string, s TaxSettings, decimals int) []Finding {
	v := &validator{}
	v.taxSettings(path, s, decimals)
	return v.out
}

// downPayments checks the rule for down payments: its source, and a tax
// invoice only for an advance taxed at receipt, with how the final
// invoice shows it and its source.
func (v *validator) downPayments(path string, d DownPaymentTax) {
	if strings.TrimSpace(d.Source) == "" {
		v.err(path+".source", "the law the down payments' tax rests on is required")
	}
	t := d.TaxInvoice
	if t == nil {
		return
	}
	if !d.TaxAtReceipt {
		v.err(path+".tax_invoice", "a tax invoice is issued only for an advance taxed when received (tax_at_receipt)")
	}
	if t.FinalInvoice != AdvanceBalance && t.FinalInvoice != AdvancePaidAmount {
		v.err(path+".tax_invoice.final_invoice", "final invoice %q must be %s or %s", t.FinalInvoice, AdvanceBalance, AdvancePaidAmount)
	}
	if strings.TrimSpace(t.Source) == "" {
		v.err(path+".tax_invoice.source", "the law or guidance the tax invoice of an advance rests on is required")
	}
}

// auditFile checks the audit file's readings: an untaxed purchase listed
// under two capital letters of the vendor's own, or omitted with no code,
// and the specification it rests on.
func (v *validator) auditFile(path string, a AuditFileSettings) {
	u := a.UntaxedPurchases
	if u == nil {
		return
	}
	path += ".untaxed_purchases"
	switch u.Treatment {
	case UntaxedList:
		if !twoCapitals(u.Code) || slices.Contains(untaxedReserved, u.Code) {
			v.err(path+".code", "code %q must be two capital letters other than the audit file's own categories %v", u.Code, untaxedReserved)
		}
	case UntaxedOmit:
		if u.Code != "" {
			v.err(path+".code", "an omitted line is listed under no code")
		}
	default:
		v.err(path+".treatment", "treatment %q must be %s or %s", u.Treatment, UntaxedList, UntaxedOmit)
	}
	if strings.TrimSpace(u.Source) == "" {
		v.err(path+".source", "the specification the treatment rests on is required")
	}
}

// paymentDifferences checks the rules for payment differences: each of a
// kind the list knows, once, with a tax treatment the list knows and the
// law it rests on.
func (v *validator) paymentDifferences(path string, ds []DifferenceTax) {
	seen := map[string]bool{}
	for i, d := range ds {
		dp := path + "[" + strconv.Itoa(i) + "]"
		if !slices.Contains(DifferenceKinds, d.Kind) || seen[d.Kind] {
			v.err(dp+".kind", "kind %q must be one of %v, once", d.Kind, DifferenceKinds)
		}
		seen[d.Kind] = true
		if d.Tax != DifferenceTaxCreditMemo && d.Tax != DifferenceTaxNone {
			v.err(dp+".tax", "tax %q must be %s or %s", d.Tax, DifferenceTaxCreditMemo, DifferenceTaxNone)
		}
		if strings.TrimSpace(d.Source) == "" {
			v.err(dp+".source", "the law the payment difference's tax rests on is required")
		}
	}
}

// taxDate checks the tax date rule: a known basis, at most one way an
// invoice is late, within a year, and the law it rests on.
func (v *validator) taxDate(path string, r TaxDateRule) {
	if r.Basis != TaxDateInvoice && r.Basis != TaxDateEarliestSupply {
		v.err(path+".basis", "basis %q must be %s or %s", r.Basis, TaxDateInvoice, TaxDateEarliestSupply)
	}
	if l := r.LateInvoice; l != nil {
		days, months := l.WithinDays, l.ByEndOfMonthAfter
		if (days == 0) == (months == 0) || days < 0 || days > 366 || months < 0 || months > 12 {
			v.err(path+".late_invoice", "exactly one of within_days (1 to 366) and by_end_of_month_after (1 to 12) is required")
		}
	}
	if strings.TrimSpace(r.Source) == "" {
		v.err(path+".source", "the law the tax date rests on is required")
	}
}

func twoCapitals(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z'
}

// taxSections checks the settings' optional sections, each when given.
func (v *validator) taxSections(path string, s TaxSettings) {
	if s.DownPayments != nil {
		v.downPayments(path+".down_payments", *s.DownPayments)
	}
	if s.AuditFile != nil {
		v.auditFile(path+".audit_file", *s.AuditFile)
	}
	v.paymentDifferences(path+".payment_differences", s.PaymentDifferences)
	if s.TaxDate != nil {
		v.taxDate(path+".tax_date", *s.TaxDate)
	}
	if s.Memos != nil {
		v.memoTax(path+".memos", *s.Memos)
	}
}

func (v *validator) taxSettings(path string, s TaxSettings, decimals int) {
	v.taxSections(path, s)
	if !slices.Contains(rateTypes, s.RateTypeOrAverage()) {
		v.err(path+".rate_type", "rate type %q must be one of %v", s.RateType, rateTypes)
	}
	if s.Rounding != "" && s.Rounding != TaxRoundDocument && s.Rounding != TaxRoundLine {
		v.err(path+".rounding", "rounding %q must be document or line", s.Rounding)
	}
	for i, r := range s.DocumentaryRequirements {
		rp := path + ".documentary_requirements[" + strconv.Itoa(i) + "]"
		amount, _ := r.Threshold()
		if (r.AtLeast == "") == (r.Above == "") {
			v.err(rp, "exactly one of at_least and above is required")
		} else if m, err := money.ParseDecimal(amount, decimals); err != nil || m < 0 {
			v.err(rp, "threshold %q must be a non-negative amount with at most %d decimals", amount, decimals)
		}
		if len(r.Requires) == 0 {
			v.err(rp+".requires", "at least one of %v is required", documentaryRequirements)
		}
		for j, q := range r.Requires {
			if !slices.Contains(documentaryRequirements, q) || slices.Index(r.Requires, q) != j {
				v.err(rp+".requires", "%q must be one of %v, each once", q, documentaryRequirements)
			}
		}
		if r.Source == "" {
			v.err(rp+".source", "the law or regulation the tier rests on is required")
		}
	}
}
