package einvoicing

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/gtin"
)

// reverseChargeCategory is the VAT category of a supply under the reverse
// charge (UNCL 5305 AE), whose recipient accounts for the VAT.
const reverseChargeCategory = "AE"

// The rules of a reverse-charge (AE) line (PINT AE Billing 1.0.4, PDK
// 1.4.4, read 2026-12-05; ADR-0061 As built A004), each fatal: its type of
// goods (BTAE-09) stated (IBR-166-AE) and one of AE-GoodsType
// (IBR-006-AE, config.GoodsTypes()), its item's standard identifier
// (IBT-157) stated with scheme 0160 (IBR-174-AE), and the buyer's TRN
// (IBT-048, IBR-103-AE): the reverse charge applies between registrants.
// The ERP checks a GTIN's check digit too, which no rule asks.

// reverseChargeGoods checks each AE line's type of goods.
func reverseChargeGoods(d Document) []string {
	return eachReverseCharge(d, func(l Line) string {
		switch types := config.GoodsTypes(); {
		case l.GoodsType == "":
			return "its type of goods supplied under the reverse charge (BTAE-09) is missing (IBR-166-AE)"
		case !slices.Contains(types, l.GoodsType):
			return fmt.Sprintf("its type of goods %s is not one of %s (IBR-006-AE)", quoted(l.GoodsType), strings.Join(types, ", "))
		}
		return ""
	})
}

// reverseChargeItem checks each AE line's item identifier.
func reverseChargeItem(d Document) []string {
	return eachReverseCharge(d, func(l Line) string {
		if l.StandardScheme != gtinScheme || !gtin.Valid(l.StandardID) {
			return "its item's standard identifier (IBT-157) is not a GTIN of scheme " + gtinScheme + " (IBR-174-AE)"
		}
		return ""
	})
}

// reverseChargeBuyer checks that a document with an AE line names the
// buyer's TRN.
func reverseChargeBuyer(d Document) []string {
	if d.Buyer.TRN != "" || !slices.ContainsFunc(d.Lines, func(l Line) bool { return l.Category == reverseChargeCategory }) {
		return nil
	}
	return []string{"a document with a reverse-charge line names the buyer's TRN (IBT-048, IBR-103-AE)"}
}

func eachReverseCharge(d Document, check func(Line) string) []string {
	var out []string
	for i, l := range d.Lines {
		if l.Category != reverseChargeCategory {
			continue
		}
		if m := check(l); m != "" {
			out = append(out, fmt.Sprintf("line %d: a reverse-charge line: %s", i+1, m))
		}
	}
	return out
}

// aligned is the id of PINT AE's rule number n of a category's lines and
// subtotals (ALIGNED-IBRP-S-08; the reverse charge's carry the -AE
// suffix, ALIGNED-IBRP-AE-08-AE).
func aligned(category, n string) string {
	id := "ALIGNED-IBRP-" + category + "-" + n
	if category == reverseChargeCategory {
		id += "-AE"
	}
	return id
}
