package config

import (
	"fmt"
	"strconv"
	"strings"
)

// RangeRepeats refuses a number range that can issue a number another
// fiscal year's range of its company and document type issues too, or,
// for a document type numbered across the tenant (NumberedPerTenant),
// another company's range of the type in any year. Only
// journal entries are numbered per fiscal year (journal_entry_document,
// 000134). Every other document's number is unique in its legal entity
// across fiscal years: requisitions, orders, contracts and goods receipts
// (000006), supplier invoices (000007), payment runs (000008) and down
// payment requests (000079). A range that repeats an earlier year's
// numbers would have the later year's first document refused, as the
// first payment run of a new fiscal year was, by the ranges a country pack
// creates afresh for each year (review:T73g2). Two ranges of base (nil
// before the first version) that already repeat each other there are let
// be: an activated range never changes its prefix or first number
// (rangeTransitions), so such a pair, activated before this check, would
// refuse every later change request of the tenant. Any other pair is
// checked, so raising an activated range's last number into another
// year's numbers is refused.
func RangeRepeats(base, proposed *Config) []Finding {
	activated := map[string]NumberRange{}
	if base != nil {
		for _, n := range base.NumberRanges {
			activated[n.Key()] = n
		}
	}
	var out []Finding
	ranges := proposed.NumberRanges
	for i, a := range ranges {
		for _, b := range ranges[i+1:] {
			if !compared(a, b) || repeatedBefore(activated, a, b) {
				continue
			}
			number, ok := repeated(a, b)
			if !ok {
				continue
			}
			// The finding is on the range the change adds or changes, the
			// later year's when it does both.
			n, other := b, a
			if unchanged(activated, b) || !unchanged(activated, a) && a.FiscalYear > b.FiscalYear {
				n, other = a, b
			}
			out = append(out, Finding{Severity: SevError, Path: "number_ranges[" + n.Key() + "].prefix", Message: repeatMessage(n, other, number)})
		}
	}
	return out
}

// compared says whether two ranges must not issue the same number: ranges
// of one document type, numbered across fiscal years, of the same company
// in different years or, for a type numbered across the tenant, of any two
// companies; and two of a company's internal order ranges, in any years.
func compared(a, b NumberRange) bool {
	if a.Company == b.Company && a.DocumentType != b.DocumentType && IsOrderRange(a.DocumentType) && IsOrderRange(b.DocumentType) {
		return true // internal orders' codes, one space per company whatever their type (T60q)
	}
	if a.DocumentType != b.DocumentType || NumberedPerYear(a.DocumentType) {
		return false
	}
	if a.Company == b.Company {
		return a.FiscalYear != b.FiscalYear
	}
	return NumberedPerTenant(a.DocumentType)
}

// repeatMessage says which number range n would repeat of other's, and
// how to keep them apart.
func repeatMessage(n, other NumberRange, number string) string {
	what := strings.ReplaceAll(n.DocumentType, "_", " ")
	if n.DocumentType != other.DocumentType {
		return fmt.Sprintf("internal orders' codes are unique in the company whatever their type, and this range would issue %s, which its %s range "+
			"of fiscal year %d issues too; give it a prefix that range's numbers cannot begin with, or numbers outside it", number, other.DocumentType,
			other.FiscalYear)
	}
	if n.Company != other.Company {
		return fmt.Sprintf("%s numbers are unique in the tenant, and this range would issue %s, which company %s's range of fiscal year %d issues too; "+
			"give it a prefix that company %s's numbers cannot begin with, or numbers outside that range's", what, number, other.Company,
			other.FiscalYear, other.Company)
	}
	return fmt.Sprintf("%s numbers are unique across fiscal years, and this range would issue %s, which fiscal year %d's range issues too; "+
		"give it a prefix that fiscal year %d's numbers cannot begin with, or numbers outside that range's", what, number, other.FiscalYear,
		other.FiscalYear)
}

// NumberedPerYear says whether a document type's numbers are unique only
// within a fiscal year: a journal entry's, drawn from the journal_<type>
// range of its fiscal year (ledger) and unique per fiscal year
// (journal_entry_document, 000134).
func NumberedPerYear(documentType string) bool { return strings.HasPrefix(documentType, "journal_") }

// NumberedPerTenant says whether a document type's numbers are unique in
// the tenant, across its companies as well as its fiscal years: a
// material's, drawn from the material range of the company that creates it
// and unique in the tenant (material_number_once, 000373; ADR-0082 §6).
func NumberedPerTenant(documentType string) bool { return documentType == "material" }

// repeatedBefore says whether a and b were both activated and already
// repeated each other's numbers then.
func repeatedBefore(activated map[string]NumberRange, a, b NumberRange) bool {
	oldA, okA := activated[a.Key()]
	oldB, okB := activated[b.Key()]
	if !okA || !okB {
		return false
	}
	_, ok := repeated(oldA, oldB)
	return ok
}

// unchanged says whether n is activated as it is.
func unchanged(activated map[string]NumberRange, n NumberRange) bool {
	old, ok := activated[n.Key()]
	return ok && old == n
}

// repeated is the smallest number of a that b can issue too, and whether
// there is one. A number is the prefix followed by the value in decimal,
// without leading zeros (config.next_document_number), so two ranges
// share a number only when their prefixes are equal and the intervals
// meet, or when one prefix is the other followed by digits s and the
// shorter range holds a value whose decimal begins with s, the rest a
// value of the longer range.
func repeated(a, b NumberRange) (string, bool) {
	if a.Prefix == b.Prefix {
		lo, hi := max(a.First, b.First), min(a.Last, b.Last)
		if lo > hi {
			return "", false
		}
		return a.Prefix + strconv.FormatInt(lo, 10), true
	}
	short, long := a, b
	if len(long.Prefix) < len(short.Prefix) {
		short, long = b, a
	}
	s, found := strings.CutPrefix(long.Prefix, short.Prefix)
	if !found || s[0] == '0' || strings.Trim(s, "0123456789") != "" {
		return "", false
	}
	head, _ := strconv.ParseInt(s, 10, 64) // at most ten digits (prefixRe)
	// The longer range's values v of d digits are head·10^d + v in the
	// shorter one; d stops where that has more digits than its last.
	for d := digits(long.First); d <= digits(long.Last) && len(s)+d <= digits(short.Last); d++ {
		scale := pow10(d)
		if head > short.Last/scale { // head·10^d alone is above the last (and might not fit)
			break
		}
		off := head * scale
		lo, hi := max(long.First, scale/10, short.First-off), min(long.Last, scale-1, short.Last-off)
		if lo <= hi {
			return short.Prefix + strconv.FormatInt(off+lo, 10), true
		}
	}
	return "", false
}

// digits is the number of decimal digits of a positive n.
func digits(n int64) int { return len(strconv.FormatInt(n, 10)) }

// pow10 is 10^d, for d up to 18.
func pow10(d int) int64 {
	p := int64(1)
	for range d {
		p *= 10
	}
	return p
}
