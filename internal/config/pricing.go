package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Pricing is how the tenant prices sales items (ADR-0067 §11): its
// condition types and the one procedure that applies them, in order, and
// the customer price groups price records may be for (§13). None is
// shipped. A tenant without a procedure prices an item at its price
// alone, entered or recorded (ADR-0067 §10).
type Pricing struct {
	ConditionTypes []ConditionType `yaml:"condition_types,omitempty" json:"condition_types,omitempty"`
	Procedure      []ProcedureStep `yaml:"procedure,omitempty" json:"procedure,omitempty"`
	PriceGroups    []PriceGroup    `yaml:"price_groups,omitempty" json:"price_groups,omitempty"`
}

// PriceGroup is a customer price group (ADR-0067 §13): customers of a
// group, by their sales data in a company, take the records for it before
// the general ones.
type PriceGroup struct {
	Code string `yaml:"code" json:"code"`
	Name string `yaml:"name" json:"name"`
}

// ConditionType is a kind of pricing record: a price, a discount as a
// percentage of the value before it, or a fixed amount taken off an item
// or added to it once, whatever its quantity (V265). A header condition
// type (V266) has no records: its rate is entered on a sales document and
// applied to the document's items, a percentage to each, an amount shared
// out among them.
type ConditionType struct {
	Code   string `yaml:"code" json:"code"`
	Name   string `yaml:"name" json:"name"`
	Kind   string `yaml:"kind" json:"kind"`
	Header bool   `yaml:"header,omitempty" json:"header,omitempty"`
}

// ProcedureStep is one step of the pricing procedure: the condition type
// applied at this place in the order.
type ProcedureStep struct {
	ConditionType string `yaml:"condition_type" json:"condition_type"`
}

// The kinds of condition type: a price; a discount as a percentage of the
// value before it; a fixed amount taken off an item (discount_amount) or
// added to it (surcharge_amount), once per item (V265).
const (
	ConditionPrice           = "price"
	ConditionDiscountPercent = "discount_percent"
	ConditionDiscountAmount  = "discount_amount"
	ConditionSurchargeAmount = "surcharge_amount"
)

// conditionKinds are the kinds a condition type may have.
var conditionKinds = []string{ConditionPrice, ConditionDiscountPercent, ConditionDiscountAmount, ConditionSurchargeAmount}

// FixedAmount says whether a condition kind is a fixed amount per item
// (V265): a record of it gives an amount in a currency, no rate.
func FixedAmount(kind string) bool {
	return kind == ConditionDiscountAmount || kind == ConditionSurchargeAmount
}

// headerKinds are the kinds a header condition type may have (V266): a
// discount off the whole document, as a percentage or as an amount.
var headerKinds = []string{ConditionDiscountPercent, ConditionDiscountAmount}

// MaxConditionTypes bounds the condition types, and so the conditions an
// item carries.
const MaxConditionTypes = 50

// MaxPriceGroups bounds the customer price groups.
const MaxPriceGroups = 100

var conditionCodeRe = regexp.MustCompile(`^[A-Z0-9_]{1,10}$`)

// ConditionType returns the condition type of the code, if configured.
func (p Pricing) ConditionType(code string) (ConditionType, bool) {
	for _, t := range p.ConditionTypes {
		if t.Code == code {
			return t, true
		}
	}
	return ConditionType{}, false
}

// PriceGroup returns the customer price group of the code, if
// configured.
func (p Pricing) PriceGroup(code string) (PriceGroup, bool) {
	for _, g := range p.PriceGroups {
		if g.Code == code {
			return g, true
		}
	}
	return PriceGroup{}, false
}

// Steps are the procedure's condition types in the order they apply: the
// price first, then the discounts. It is empty for a tenant without a
// procedure. The document is a validated one: every step names a
// configured type.
func (p Pricing) Steps() []ConditionType {
	out := make([]ConditionType, 0, len(p.Procedure))
	for _, s := range p.Procedure {
		if t, ok := p.ConditionType(s.ConditionType); ok {
			out = append(out, t)
		}
	}
	return out
}

// pricing checks the condition types (a code, unique; a name; a kind, a
// header type's a discount) and the procedure: each step a configured
// type, each type once, a price first and no other price after it, since
// one price is what the discounts and surcharges are taken from or added
// to, and the header types after every item type (V266), since a
// header condition is applied to the items' values their own conditions
// leave.
func (v *validator) pricing(c *Config) {
	types := c.Pricing.ConditionTypes
	if len(types) > MaxConditionTypes {
		v.err("pricing.condition_types", "at most %d condition types", MaxConditionTypes)
	}
	kinds := map[string]ConditionType{}
	for i, t := range types {
		p := fmt.Sprintf("pricing.condition_types[%s]", t.Code)
		if !conditionCodeRe.MatchString(t.Code) {
			p = fmt.Sprintf("pricing.condition_types[%d]", i)
			v.err(p+".code", "must be 1-10 capital letters, digits or underscores")
		} else if _, dup := kinds[t.Code]; dup {
			v.err(p, "duplicate condition type code")
		}
		v.name(p, t.Name)
		switch {
		case !slices.Contains(conditionKinds, t.Kind):
			v.err(p+".kind", "must be one of %s", strings.Join(conditionKinds, ", "))
		case t.Header && !slices.Contains(headerKinds, t.Kind):
			v.err(p+".kind", "a header condition type is one of %s", strings.Join(headerKinds, ", "))
		}
		kinds[t.Code] = t
	}
	v.procedure(c.Pricing.Procedure, kinds)
	v.priceGroups(c.Pricing.PriceGroups)
}

// procedure checks the procedure's steps against the condition types by
// code.
func (v *validator) procedure(steps []ProcedureStep, types map[string]ConditionType) {
	used, header := map[string]bool{}, false
	for i, s := range steps {
		p := fmt.Sprintf("pricing.procedure[%d].condition_type", i)
		t, known := types[s.ConditionType]
		switch {
		case !known:
			v.err(p, "%q is not a condition type", s.ConditionType)
		case used[s.ConditionType]:
			v.err(p, "the procedure names each condition type once")
		case i == 0 && t.Kind != ConditionPrice:
			v.err(p, "the procedure starts with a condition type of kind %s", ConditionPrice)
		case i > 0 && t.Kind == ConditionPrice:
			v.err(p, "the procedure has one price, its first step")
		case header && !t.Header:
			v.err(p, "the header condition types follow every item condition type")
		}
		used[s.ConditionType], header = true, header || t.Header
	}
}

// name checks the name of a condition type, a price group, a material
// type or a material group at path p: not white space alone, at most 60
// characters (runes, not bytes).
func (v *validator) name(p, name string) {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 60 {
		v.err(p+".name", "is required, at most 60 characters")
	}
}

// priceGroups checks the customer price groups: each a code, unique, and
// a name.
func (v *validator) priceGroups(groups []PriceGroup) {
	if len(groups) > MaxPriceGroups {
		v.err("pricing.price_groups", "at most %d price groups", MaxPriceGroups)
	}
	seen := map[string]bool{}
	for i, g := range groups {
		p := fmt.Sprintf("pricing.price_groups[%s]", g.Code)
		if !conditionCodeRe.MatchString(g.Code) {
			p = fmt.Sprintf("pricing.price_groups[%d]", i)
			v.err(p+".code", "must be 1-10 capital letters, digits or underscores")
		} else if seen[g.Code] {
			v.err(p, "duplicate price group code")
		}
		v.name(p, g.Name)
		seen[g.Code] = true
	}
}

// PricingTransitions checks the condition types and the price groups
// against the base document (nil for the first version): a condition
// type is never removed once activated and keeps its kind and whether it
// is a header type (V266), since price records and documents name it and
// say by it what they are, as a payment term is
// never removed (partner.PaymentTerms.Check). Its name may change, and it
// may leave the procedure. A price group is never removed either: price
// records and customers' sales data name it (ADR-0067 §13); its name may
// change.
func PricingTransitions(base, proposed *Config) []Finding {
	if base == nil {
		return nil
	}
	var out []Finding
	for _, was := range base.Pricing.ConditionTypes {
		p := "pricing.condition_types[" + was.Code + "]"
		now, ok := proposed.Pricing.ConditionType(was.Code)
		switch {
		case !ok:
			out = append(out, Finding{Severity: SevError, Path: p, Message: "a condition type cannot be removed once activated"})
		case now.Kind != was.Kind:
			out = append(out, Finding{Severity: SevError, Path: p + ".kind", Message: "a condition type's kind cannot change once activated"})
		case now.Header != was.Header:
			out = append(out, Finding{Severity: SevError, Path: p + ".header", Message: "whether a condition type is a header type cannot change once activated"})
		}
	}
	for _, was := range base.Pricing.PriceGroups {
		if _, ok := proposed.Pricing.PriceGroup(was.Code); !ok {
			out = append(out, Finding{Severity: SevError, Path: "pricing.price_groups[" + was.Code + "]", Message: "a price group cannot be removed once activated"})
		}
	}
	return out
}
