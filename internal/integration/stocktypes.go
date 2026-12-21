package integration

import (
	"cmp"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// The stock types a cutover takes over (V358; ADR-0082 As built V358):
// SAP's unrestricted stock, its stock in quality inspection and its
// blocked stock at a storage location (MARD LABST, INSME, SPEME) and of
// a batch there (MCHB CLABS, CINSM, CSPEM) come over in the platform's
// three stock types, each an item of the initial entry naming its type,
// valued as the rest of the material's stock is (its share of SAP's
// value by quantity at a moving price, the standard price otherwise),
// since MBEW's stock and value (LBKUM, SALK3) count every one of them.
// Restricted stock, stock in transfer and returns (EINME, UMLME, RETME)
// are still not taken over. Field names are from memory.

// sapStockType is one of the stock types taken over, in the order a
// storage location's stock is listed: the platform's name, its MARD and
// MCHB fields, and how a message names it.
type sapStockType struct {
	name, mard, mchb, text string
}

var sapStockTypes = [...]sapStockType{
	{inventory.Unrestricted, "LABST", "CLABS", "unrestricted stock"},
	{inventory.QualityInspection, "INSME", "CINSM", "stock in quality inspection"},
	{inventory.Blocked, "SPEME", "CSPEM", "blocked stock"},
}

// typeIndex is a stock type's index in sapStockTypes; a lot's type is
// always one of them.
func typeIndex(t string) int {
	return slices.IndexFunc(sapStockTypes[:], func(st sapStockType) bool { return st.name == t })
}

// mardStock is a MARD row's stock of each type, in sapStockTypes order,
// as extracted.
func mardStock(d sap.MARD) [3]string { return [3]string{d.LABST, d.INSME, d.SPEME} }

// mchbStock is an MCHB row's stock of each type, in sapStockTypes order,
// as extracted.
func mchbStock(b sap.MCHB) [3]string { return [3]string{b.CLABS, b.CINSM, b.CSPEM} }

// typeText is what follows a quantity of the stock type in a message or
// a reconciliation's text: nothing for unrestricted stock, the type
// otherwise ("5 in quality inspection", "2 blocked").
func typeText(t string) string {
	switch t {
	case inventory.QualityInspection:
		return " in quality inspection"
	case inventory.Blocked:
		return " blocked"
	}
	return ""
}

// lotsOf are a storage location's lots of the stock type, copies its
// stock's shares are written into.
func lotsOf(lots []sapLot, t string) []sapLot {
	var out []sapLot
	for _, l := range lots {
		if l.stockType == t {
			out = append(out, l)
		}
	}
	return out
}

// holdsTyped says whether a MARD row holds stock in quality inspection
// or blocked stock: a quantity that is not zero, or not a quantity at
// all, which the stock's plan refuses.
func holdsTyped(d sap.MARD) bool {
	stock := mardStock(d)
	for _, q := range stock[1:] {
		if r := money.ParseRat(cmp.Or(strings.TrimSpace(q), "0")); r == nil || r.Sign() != 0 {
			return true
		}
	}
	return false
}
