package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// InternalOrderType is a kind of internal order a company keeps (ADR-0064
// As built T60q; SAP's order type, KOT2, from memory): trade fairs,
// maintenance jobs, investments. Its orders' codes come from its number
// range, a document type of the company's number_ranges: drawn from the
// range in the fiscal year of the company's date today (internal
// numbering), or entered by the person creating the order and checked to
// lie in it (ExternalNumbering). A type decides nothing about posting,
// budget or settlement.
type InternalOrderType struct {
	Code              string `yaml:"code" json:"code"`
	Name              string `yaml:"name" json:"name"`
	NumberRange       string `yaml:"number_range" json:"number_range"`
	ExternalNumbering bool   `yaml:"external_numbering,omitempty" json:"external_numbering,omitempty"`
}

// MaxInternalOrderTypes bounds a company's internal order types.
const MaxInternalOrderTypes = 100

var (
	// orderTypeRe is a type's code, as controlling.internal_order keeps
	// it (internal_order_type_check).
	orderTypeRe = regexp.MustCompile(`^[0-9A-Z_]{1,10}$`)
	// orderRangeRe is an order type's number range: a document type of
	// internal orders alone, so no other document's numbers are drawn.
	orderRangeRe = regexp.MustCompile(`^internal_order(_[a-z]+)*$`)
)

// maxOrderCode is the length of an internal order's code
// (internal_order_code_check): a range's prefix and its last number must
// fit it.
const maxOrderCode = 12

// InternalOrderType returns the company's internal order type of the
// code, if configured; none for a company the document does not name
// (nil).
func (co *Company) InternalOrderType(code string) (InternalOrderType, bool) {
	if co == nil {
		return InternalOrderType{}, false
	}
	for _, t := range co.InternalOrderTypes {
		if t.Code == code {
			return t, true
		}
	}
	return InternalOrderType{}, false
}

// InternalOrderTypesNumbered are the company's internally numbered
// internal order types, whose ranges draw codes nobody may enter; none for
// a company the document does not name (nil).
func (co *Company) InternalOrderTypesNumbered() []InternalOrderType {
	if co == nil {
		return nil
	}
	var out []InternalOrderType
	for _, t := range co.InternalOrderTypes {
		if !t.ExternalNumbering {
			out = append(out, t)
		}
	}
	return out
}

// IsOrderRange reports whether a document type is one internal order
// types number from: their codes share one space per company
// (internal_order_code_once), so two such ranges must not issue a number
// in common (RangeRepeats).
func IsOrderRange(documentType string) bool { return orderRangeRe.MatchString(documentType) }

// internalOrderTypes checks every company's internal order types against
// the document's number ranges.
func (v *validator) internalOrderTypes(c *Config) {
	for i := range c.Companies {
		v.companyOrderTypes(c, &c.Companies[i])
	}
}

// companyOrderTypes checks a company's internal order types: at most
// MaxInternalOrderTypes, each with a code of its own, a name, and a number
// range of internal orders that the company has in at least one fiscal
// year, whose every year's numbers, prefix included, fit an order's code;
// types sharing a range number it alike, since numbers drawn from a range
// would meet numbers entered within it.
func (v *validator) companyOrderTypes(c *Config, co *Company) {
	p := "companies[" + co.Code + "].internal_order_types"
	if len(co.InternalOrderTypes) > MaxInternalOrderTypes {
		v.err(p, "at most %d internal order types", MaxInternalOrderTypes)
	}
	seen := map[string]bool{}
	external := map[string]bool{}
	for i, t := range co.InternalOrderTypes {
		tp := fmt.Sprintf("%s[%s]", p, t.Code)
		switch {
		case !orderTypeRe.MatchString(t.Code):
			tp = fmt.Sprintf("%s[%d]", p, i)
			v.err(tp+".code", "must be 1-10 capital letters, digits or underscores")
		case seen[t.Code]:
			v.err(tp, "duplicate internal order type code")
		}
		seen[t.Code] = true
		if strings.TrimSpace(t.Name) == "" || utf8.RuneCountInString(t.Name) > 60 {
			v.err(tp+".name", "is required, at most 60 characters")
		}
		if !orderRangeRe.MatchString(t.NumberRange) {
			v.err(tp+".number_range", "must be internal_order or internal_order_<lower-case letters>: a document type of internal orders alone")
			continue
		}
		if ext, shared := external[t.NumberRange]; shared && ext != t.ExternalNumbering {
			v.err(tp+".external_numbering", "another type numbers range %s the other way: numbers drawn from a range would meet numbers entered in it",
				t.NumberRange)
		}
		external[t.NumberRange] = t.ExternalNumbering
		v.orderRanges(c, co.Code, tp, t.NumberRange)
	}
}

// orderRanges requires the company's number ranges of an order type's
// document type: one at least, each of whose codes fits an order's.
func (v *validator) orderRanges(c *Config, company, tp, documentType string) {
	found := false
	for _, n := range c.NumberRanges {
		if n.Company != company || n.DocumentType != documentType {
			continue
		}
		found = true
		if len(n.Prefix)+len(strconv.FormatInt(n.Last, 10)) > maxOrderCode {
			v.err("number_ranges["+n.Key()+"].last", "internal orders' codes are at most %d characters: prefix %q and last number %d are longer",
				maxOrderCode, n.Prefix, n.Last)
		}
	}
	if !found {
		v.err(tp+".number_range", "company %s has no %s number range; add one for the fiscal years its orders are created in", company, documentType)
	}
}
