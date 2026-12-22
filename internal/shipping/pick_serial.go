package shipping

import (
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Serial numbers named at picking (V415; ADR-0083 As built V415): a pick
// line of a serial-managed material names its units' serial numbers, one
// per unit of the base unit, as SAP's serial numbers assigned to a
// delivery item at picking do (from memory). Each is checked as a pick's
// quantities are, a read that reserves nothing: in stock at the delivery's
// storage location now and named once in the delivery's picks; the goods
// issue issues them (pickedEntries), inventory taking each under its lock.

// serialKey is a serial number of a material.
type serialKey struct {
	material uuid.UUID
	number   string
}

// serialCount refuses a line at field of a serial-managed material m
// whose quantity, base in the base unit, is no whole number of units (422
// shipping.serial_count_mismatch at its quantity) or does not name one
// serial number for each unit (the same code at its serial numbers).
func serialCount(m materials.Material, field string, l PickLine, base *big.Rat) error {
	n := len(l.SerialNumbers)
	switch {
	case !m.SerialManaged:
		return nil
	case !base.IsInt():
		return problem.Invalid("shipping.serial_count_mismatch", field+".quantity.value", fmt.Sprintf("Material %s has a serial number profile, "+
			"so a line picks whole units of its base unit %s, one serial number each; %s %s is %s %s.", m.Number, m.BaseUnit, l.Quantity, l.Unit,
			money.PlainQuantity(base), m.BaseUnit))
	case big.NewInt(int64(n)).Cmp(base.Num()) != 0:
		return problem.Invalid("shipping.serial_count_mismatch", field+".serial_numbers", fmt.Sprintf("Material %s has a serial number profile; "+
			"the line picks %s %s and names %d serial numbers, one for each unit.", m.Number, money.PlainQuantity(base), m.BaseUnit, n))
	}
	return nil
}

// serialsHeld refuses a serial number the request's lines name twice, or
// that the current lines of an item the request does not name name too
// (422 shipping.serial_repeated: a unit is picked once in a delivery), and
// one the delivery's storage location does not hold now
// (shipping.serial_not_in_stock), each at the request's first line naming
// it.
func (e *Endpoints) serialsHeld(ctx context.Context, d Delivery, ms map[uuid.UUID]materials.Material, in []PickInput) error {
	at, err := serialsNamed(d, in)
	if err != nil {
		return err
	}
	numbers := map[uuid.UUID][]string{}
	for k := range at {
		numbers[k.material] = append(numbers[k.material], k.number)
	}
	for m, ns := range numbers {
		held, err := e.Stock.HeldSerials(ctx, m, d.PlantID, d.StorageLocationID, ns)
		if err != nil {
			return fmt.Errorf("shipping: serial numbers of material %s: %w", ms[m].Number, err)
		}
		slices.Sort(ns) // the first refused in the order the numbers sort, whichever order the map gave
		for _, n := range ns {
			if _, ok := slices.BinarySearch(held, n); !ok { // held is sorted: COLLATE "C" orders as Go's strings do
				return problem.Invalid("shipping.serial_not_in_stock", at[serialKey{m, n}], fmt.Sprintf("Serial number %s of material %s is not in "+
					"stock at the storage location outbound delivery %s issues from (GET /v1/serial-numbers?material_id=%s).", n, ms[m].Number,
					d.Number, m))
			}
		}
	}
	return nil
}

// serialsNamed is the field of each serial number the request's lines
// name; it refuses one named twice in the request or by the current lines
// of an item the request does not name (422 shipping.serial_repeated).
func serialsNamed(d Delivery, in []PickInput) (map[serialKey]string, error) {
	kept, at := keptSerials(d, in), map[serialKey]string{}
	for i, it := range in {
		material := d.Items[it.ItemNo-1].MaterialID
		for k, l := range it.Lines {
			for j, s := range l.SerialNumbers {
				key, field := serialKey{material, s}, fmt.Sprintf("items[%d].lines[%d].serial_numbers[%d]", i, k, j)
				if other, ok := kept[key]; ok {
					return nil, problem.Invalid("shipping.serial_repeated", field, fmt.Sprintf("Serial number %s is picked for item %d of outbound "+
						"delivery %s already; a unit is picked once.", s, other, d.Number))
				}
				if _, ok := at[key]; ok {
					return nil, problem.Invalid("shipping.serial_repeated", field, fmt.Sprintf("Serial number %s is named twice in the pick; a unit "+
						"is picked once.", s))
				}
				at[key] = field
			}
		}
	}
	return at, nil
}

// keptSerials are the serial numbers the current lines of the items the
// request does not name name, each with its item.
func keptSerials(d Delivery, in []PickInput) map[serialKey]int32 {
	kept := map[serialKey]int32{}
	for _, it := range d.Items {
		if slices.ContainsFunc(in, func(p PickInput) bool { return p.ItemNo == it.ItemNo }) {
			continue
		}
		for _, l := range it.PickedLines {
			for _, s := range l.SerialNumbers {
				kept[serialKey{it.MaterialID, s}] = it.ItemNo
			}
		}
	}
	return kept
}
