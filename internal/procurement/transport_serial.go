package procurement

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Serial numbers in stock transport orders (S2g3; ADR-0082 As built
// S2g3): the goods issue of a stock transport order, within a company
// (351) or between companies (643), names the serial number of each unit
// of a serial-managed material's item, as a delivery's goods issue does;
// inventory checks them (each in stock at the location) and puts the
// units in transit, where no other movement takes them. The goods receipt
// names the units it takes in, which must be units its goods issue issued
// (serialsIssued): within a company all of them (the receipt takes the
// whole order), between companies those the receiving company receives
// now, a partial receipt naming which; inventory takes each out of
// transit once (409 inventory.serial_not_in_transit for one received
// already). Serial numbers carry no value: the issue and receipt are
// valued as before.

// serialsIssued refuses a goods receipt of item itemNo of an order that
// names a serial number its goods issue did not issue (422
// procurement.serial_not_issued naming field(i) of the i-th): the goods
// on their way are those units. An item whose issue issued none is
// inventory's to check (a material not serial-managed names none).
func serialsIssued(field func(i int) string, order string, itemNo int32, named, issued []string) error {
	if len(issued) == 0 {
		return nil
	}
	for i, s := range named {
		if !slices.Contains(issued, s) {
			return problem.Invalid("procurement.serial_not_issued", field(i), fmt.Sprintf("Item %d of order %s was issued as serial numbers %s; its "+
				"goods receipt takes in those units, not %s.", itemNo, order, strings.Join(issued, ", "), s))
		}
	}
	return nil
}

// issuedTracking gives each item of an issued intercompany order the batch
// and the serial numbers its goods issue issued (IssuedBatches, S2f4;
// IssuedSerials, S2g3), reading each goods issue once; a receipt names
// them (batchIssued, serialsIssued).
func (e *Endpoints) issuedTracking(ctx context.Context, items []orderItem) error {
	type issue struct {
		batches map[int16]string
		serials map[int16][]string
	}
	read := map[uuid.UUID]issue{}
	for i, oi := range items {
		if oi.issueDocument == nil {
			continue
		}
		got, ok := read[*oi.issueDocument]
		if !ok {
			var err error
			if got.batches, err = e.Transports.IssuedBatches(ctx, *oi.issueDocument); err != nil {
				return fmt.Errorf("procurement: batches of purchase order %s's goods issue: %w", oi.documentNumber, err)
			}
			if got.serials, err = e.Transports.IssuedSerials(ctx, *oi.issueDocument); err != nil {
				return fmt.Errorf("procurement: serial numbers of purchase order %s's goods issue: %w", oi.documentNumber, err)
			}
			read[*oi.issueDocument] = got
		}
		items[i].issuedBatch, items[i].issuedSerials = got.batches[oi.issueItem], got.serials[oi.issueItem]
	}
	return nil
}
