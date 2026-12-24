package config

import (
	"slices"
	"strconv"
	"strings"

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
}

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
	return s.RateType == "" && s.Rounding == "" && len(s.DocumentaryRequirements) == 0 && s.DownPayments == nil && s.Memos == nil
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

func (v *validator) taxSettings(path string, s TaxSettings, decimals int) {
	if s.DownPayments != nil && strings.TrimSpace(s.DownPayments.Source) == "" {
		v.err(path+".down_payments.source", "the law the down payments' tax rests on is required")
	}
	if s.Memos != nil {
		v.memoTax(path+".memos", *s.Memos)
	}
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
