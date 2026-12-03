package procurement

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Batches in stock transport orders (S2f4; ADR-0082 As built S2f4): the
// goods issue of a stock transport order, within a company (351) or
// between companies (643), names the batch each item of a batch-managed
// material leaves from, by number, as an outbound delivery's goods issue
// does; inventory checks it (a batch of the material, its stock enough,
// not expired where the company checks expiry). The goods receipt names
// the batch it takes in, which must be the one its goods issue issued
// (batchIssued): within a company the batch leaves the stock in transit,
// between companies the receiving company's purchase order receipt takes
// it in as any receipt names an existing batch (S2f1). One batch per
// item: a batch split is Later.

// TransportTracking names the batch an item of a stock transport order
// moves, by its number, and the serial number of each unit it moves
// (S2g3, transport_serial.go).
type TransportTracking struct {
	ItemNo        int16
	Batch         string
	SerialNumbers []string
}

// batchEntries are, by the index of an order's item, the index of the
// request's entry naming its batch or serial numbers, -1 for an item the
// request does not name.
type batchEntries []int

// batched is the order's items as inventory moves them with the batches
// and serial numbers the request's entries name: each entry an item of
// the order, once (422 procurement.stock_transport_batch_item naming
// items[j].item_no; the entries name serial numbers too since S2g3, under
// the same rule and code).
func (o TransportOrder) batched(batches []TransportTracking) ([]inventory.TransportItem, batchEntries, error) {
	items, named := o.movement(), make(batchEntries, len(o.Items))
	for k := range named {
		named[k] = -1
	}
	for j, b := range batches {
		k := -1
		for i, it := range o.Items {
			if it.ItemNo == b.ItemNo {
				k = i
			}
		}
		if k < 0 || named[k] >= 0 {
			return nil, nil, problem.Invalid("procurement.stock_transport_batch_item", fmt.Sprintf("items[%d].item_no", j), fmt.Sprintf(
				"Stock transport order %s has items 1 to %d; the request names each item's batch once.", o.Number, len(o.Items)))
		}
		named[k], items[k].Batch, items[k].SerialNumbers = j, b.Batch, b.SerialNumbers
	}
	return items, named, nil
}

// field is the request's field of the order's item k that names its batch
// or serial numbers (name: batch_number, serial_numbers or one of them,
// serial_numbers[i]): its entry's, or the entries when none names it.
func (n batchEntries) field(k int, name string) string {
	if n[k] < 0 {
		return "items"
	}
	return fmt.Sprintf("items[%d].%s", n[k], name)
}

// asRequest names a refusal of inventory's, which numbers the order's
// items as items[k], by the request's fields: an item's batch_number and
// serial_numbers by its entry's or the entries (field), and each field of fields by its
// entry's; any other field of an item is the order's, not the request's,
// and is left out, as problem.Renamed's contract has it (the detail still
// names the material and location). A field outside the items is kept.
func (n batchEntries) asRequest(err error, fields ...string) error {
	return problem.Renamed(err, func(f string) (string, bool) {
		if !strings.HasPrefix(f, "items[") {
			return f, true
		}
		for k := range n {
			rest, ok := strings.CutPrefix(f, fmt.Sprintf("items[%d].", k))
			switch {
			case !ok:
				continue
			case rest == "batch_number" || strings.HasPrefix(rest, "serial_numbers"):
				return n.field(k, rest), true
			case slices.Contains(fields, rest) && n[k] >= 0:
				return fmt.Sprintf("items[%d].%s", n[k], rest), true
			}
		}
		return "", false
	})
}

// batchIssued refuses a goods receipt of item itemNo of an order that
// names another batch than its goods issue issued (422
// procurement.batch_not_issued naming field): the goods on their way
// carry that batch. An item whose issue issued none, or a receipt naming
// none, is inventory's to check (a batch-managed material's receipt names
// its batch).
func batchIssued(field, order string, itemNo int32, named, issued string) error {
	if issued == "" || named == "" || named == issued {
		return nil
	}
	return problem.Invalid("procurement.batch_not_issued", field, fmt.Sprintf("Item %d of order %s was issued from batch %s; its goods receipt "+
		"takes in that batch, not %s.", itemNo, order, issued, named))
}
