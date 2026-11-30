package inventory

import (
	"fmt"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// A purchase order's goods receipt into a stock type (S1c4; ADR-0082 As
// built S1c4; SAP's 101 into stock type X or S, and MARC's INSMK, from
// memory): each stock item of a receipt goes into the stock type it names,
// or, naming none, into quality inspection where its material's plant
// sends its receipts there (materials' ReceiptsToQualityInspection), else
// into unrestricted stock. It is valued and posted exactly as a receipt
// into unrestricted stock (the valuation counts every type, S1c3); only
// the stock type its line moves differs, so the quantity is not available
// until a person releases it (321, 343), and the receipt's reversal (102),
// whose lines are its own negated, takes it back out of that type, refused
// below zero as any reversal is once the stock has gone (takeStock). A
// serial-managed material's serial numbers are not held by stock type
// (S1c3), so it is received into unrestricted stock alone.

// receiptTypes is the stock type each of a receipt's items goes into, in
// item order, by its own or its material's plant's (refs r read the
// materials), one of the three (422 inventory.unknown_stock_type naming
// items[k].stock_type); a serial-managed material into unrestricted stock
// alone (422 inventory.serial_not_supported naming it).
func receiptTypes(items []OrderItem, r refs) ([]string, error) {
	out := make([]string, len(items))
	for k, it := range items {
		m := r.materials[it.MaterialID] // read by inputRefs, which refuses an unknown one
		t := it.StockType
		if t == "" {
			t = Unrestricted
			if pl, ok := m.Plant(it.PlantID); ok && pl.ReceiptsToQualityInspection {
				t = QualityInspection
			}
		}
		switch {
		case t != Unrestricted && t != QualityInspection && t != Blocked:
			return nil, problem.Invalid("inventory.unknown_stock_type", fmt.Sprintf("items[%d].stock_type", k), "unrestricted, quality_inspection or blocked")
		case t != Unrestricted && m.SerialManaged:
			return nil, problem.Invalid("inventory.serial_not_supported", fmt.Sprintf("items[%d].stock_type", k), "Material "+m.Number+
				" is serial-managed: it is received into unrestricted stock, its serial numbers not being held by stock type yet.")
		}
		out[k] = t
	}
	return out, nil
}
