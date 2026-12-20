package inventory

import (
	"fmt"

	"github.com/mustie7iy/agentic-erp/internal/materials"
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

// A return to the supplier out of a stock type (V377; ADR-0082 As built
// V377; SAP's 122 naming the stock type, from memory): each stock item of
// a return is taken out of the stock type it names, quality inspection or
// blocked stock as well as unrestricted, so defective goods held back
// leave without a transfer to unrestricted stock first. It is valued and
// posted exactly as a return out of unrestricted stock (S1e2), and its
// reversal (123), whose lines are its own negated, puts the goods back
// into that type.

// returnTypes is the stock type each of a return's items is taken out of,
// in item order (types, nil or "" for unrestricted), one of the three (422
// inventory.unknown_stock_type naming items[k].stock_type); a
// serial-managed material out of unrestricted stock alone, which is all
// it holds (422 inventory.serial_not_supported naming it).
func returnTypes(items []ItemInput, types []string, r refs) ([]string, error) {
	out := make([]string, len(items))
	for k, it := range items {
		t := Unrestricted
		if k < len(types) && types[k] != "" {
			t = types[k]
		}
		if err := typeFor(k, t, r.materials[it.MaterialID]); err != nil {
			return nil, err
		}
		out[k] = t
	}
	return out, nil
}

// knownStockType says whether t is one of the three stock types.
func knownStockType(t string) bool {
	return t == Unrestricted || t == QualityInspection || t == Blocked
}

// unknownStockType refuses a stock type that is none of the three, naming
// its field.
func unknownStockType(field string) error {
	return problem.Invalid("inventory.unknown_stock_type", field, "unrestricted, quality_inspection or blocked")
}

// typeFor refuses a stock type an item k of material m cannot name: one
// that is none of the three, or another than unrestricted for a
// serial-managed material, whose serial numbers are not held by stock
// type (S1c3).
func typeFor(k int, t string, m materials.Material) error {
	switch {
	case !knownStockType(t):
		return unknownStockType(fmt.Sprintf("items[%d].stock_type", k))
	case t != Unrestricted && m.SerialManaged:
		return problem.Invalid("inventory.serial_not_supported", fmt.Sprintf("items[%d].stock_type", k), "Material "+m.Number+
			" is serial-managed: its units are held in unrestricted stock alone, their serial numbers not being held by stock type yet.")
	}
	return nil
}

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
		if err := typeFor(k, t, m); err != nil {
			return nil, err
		}
		out[k] = t
	}
	return out, nil
}
