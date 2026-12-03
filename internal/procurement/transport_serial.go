package procurement

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Serial numbers in stock transport orders (S2g3; ADR-0082 As built
// S2g3): the goods issue of a stock transport order, within a company
// (351) or between companies (643), names the serial number of each unit
// of a serial-managed material's item, as a delivery's goods issue does;
// inventory checks them (each in stock at the location) and puts the
// units in transit by that goods issue, where no other movement takes
// them. The goods receipt names the units it takes in, which must be
// units its goods issue put in transit that no receipt took out yet
// (serialsInTransit): within a company all of them (the receipt takes the
// whole order), between companies those the receiving company receives
// now, a partial receipt naming which; inventory takes each out of that
// goods issue's transit once (409 inventory.serial_not_in_transit
// otherwise). The receiving company reads them on the intercompany
// order's items (serial_numbers_in_transit, inTransitOnItems), as it may
// not read the supplying company's goods issue. Serial numbers carry no
// value: the issue and receipt are valued as before.

// serialsInTransit refuses a goods receipt of item itemNo of an order
// that names a serial number not among those its goods issue put in
// transit and no receipt took out yet (inTransit; 422
// procurement.serial_not_issued naming field(i) of the i-th): the goods
// on their way are those units. An item with none in transit is
// inventory's to check (a material not serial-managed names none; once
// every unit is received, receivedWithin refuses more).
func serialsInTransit(field func(i int) string, order string, itemNo int32, named, inTransit []string) error {
	if len(inTransit) == 0 {
		return nil
	}
	for i, s := range named {
		if !slices.Contains(inTransit, s) {
			return problem.Invalid("procurement.serial_not_issued", field(i), fmt.Sprintf("Item %d of order %s has serial numbers %s in transit by "+
				"its goods issue; its goods receipt takes in those units, not %s.", itemNo, order, strings.Join(inTransit, ", "), s))
		}
	}
	return nil
}

// issuedTracking gives each item of an issued intercompany order the batch
// its goods issue issued and the serial numbers it put in transit that are
// there still (IssuedBatches, S2f4; SerialsInTransit, S2g3), reading each
// goods issue once; a receipt names them (batchIssued, serialsInTransit).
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
			if got.serials, err = e.Transports.SerialsInTransit(ctx, *oi.issueDocument); err != nil {
				return fmt.Errorf("procurement: serial numbers of purchase order %s's goods issue: %w", oi.documentNumber, err)
			}
			read[*oi.issueDocument] = got
		}
		items[i].issuedBatch, items[i].issuedSerials = got.batches[oi.issueItem], got.serials[oi.issueItem]
	}
	return nil
}

// inTransitOnItems shows on each item of an issued intercompany order the
// serial numbers its goods issue put in transit that no receipt has taken
// in yet (serial_numbers_in_transit, S2g3): the receiving company names
// them on its receipt and may not read the supplying company's goods
// issue or serial numbers. The goods issue's item k+1 issued the order's
// item k (issueItems).
func (e *Endpoints) inTransitOnItems(ctx context.Context, out *gen.PurchaseOrder) error {
	issue, ok := out.IssueDocumentID.Get()
	if !ok {
		return nil
	}
	serials, err := e.Transports.SerialsInTransit(ctx, issue)
	if err != nil {
		return fmt.Errorf("procurement: serial numbers in transit of purchase order %s: %w", out.DocumentNumber, err)
	}
	for k := range out.Items {
		out.Items[k].SerialNumbersInTransit = serials[int16(k+1)]
	}
	return nil
}
