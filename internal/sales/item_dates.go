package sales

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// A requested delivery date per order item (V253; ADR-0067 As built
// V253), as SAP keeps one on each item's schedule line (VBEP-EDATU, from
// memory). An item asks for its own day, the order's date or later, or
// takes the order's (Order.requestedOf): the items of one order are
// often wanted on different days. The day an item is asked for is the
// one its availability check, its schedule lines, what its deliveries
// take of a later line and the planning run's demand go by. It is set
// when the order is created or a change adds the item, and set, changed
// or cleared by a change, which keeps it before and after (redateItems).

// ItemRedated is a change of an item's requested delivery date alone
// (V253): its quantity, price and net value stay.
const ItemRedated = "redated"

// itemDates are the days the items of a sales order ask to be delivered
// on, by place, each the order's date (orderDate) or later (422
// sales.invalid_requested_delivery_date naming
// field[i].requested_delivery_date); nil for none of them given.
func itemDates(field string, items []ItemInput, orderDate time.Time) ([]*time.Time, error) {
	dates := make([]*time.Time, len(items))
	for i, it := range items {
		if err := deliveryDateFrom(fmt.Sprintf("%s[%d].requested_delivery_date", field, i), it.Requested, orderDate); err != nil {
			return nil, err
		}
		dates[i] = it.Requested
	}
	return dates, nil
}

// noItemDates refuses a quotation's item that asks for a delivery date of
// its own (422 sales.invalid_requested_delivery_date naming
// field[i].requested_delivery_date): the day is asked for on the order
// (V253), and a quotation keeps none.
func noItemDates(field string, items []ItemInput) error {
	for i, it := range items {
		if it.Requested != nil {
			return problem.Invalid("sales.invalid_requested_delivery_date", fmt.Sprintf("%s[%d].requested_delivery_date", field, i),
				"A quotation's item asks for no delivery date of its own; the sales order's items do.")
		}
	}
	return nil
}

// datesOnly reports whether the change of an item gives its requested
// delivery date and nothing else, which leaves its pricing alone unless a
// repricing prices it again (repriced).
func (ch ItemChangeInput) datesOnly() bool {
	return ch.DateSet && !ch.repriced && ch.Quantity == nil && ch.Unit == nil && ch.UnitPrice == nil && ch.PriceUnit == 0
}

// redateItems sets the requested delivery dates the request's item
// changes give (V253), each the order's date or later (422
// sales.invalid_requested_delivery_date naming
// items[i].requested_delivery_date), on the items after the change
// (planItems has refused an unknown, removed or rejected item). A date an
// item has already is no change; any other is kept on the item's change,
// a change of its own (ItemRedated) when nothing else of the item
// changes.
func redateItems(o Order, items []OrderItem, changes []ItemChange, in []ItemChangeInput) ([]OrderItem, []ItemChange, error) {
	items = slices.Clone(items) // a change of nothing else hands over the order's own items
	for i, ch := range in {
		if !ch.DateSet {
			continue
		}
		if err := deliveryDateFrom(fmt.Sprintf("items[%d].requested_delivery_date", i), ch.Date, o.OrderDate); err != nil {
			return nil, nil, err
		}
		// items are numbered from 1 in order (insertItems), and added after the highest (T78e); planItems
		// (itemChangeable) has refused an unknown item before this runs (change), so the index is in range
		it := items[ch.ItemNo-1]
		if clock.SameDay(ch.Date, it.Requested) {
			continue
		}
		k := slices.IndexFunc(changes, func(c ItemChange) bool { return c.ItemNo == ch.ItemNo })
		if k < 0 {
			changes, k = append(changes, redatedRecord(it.Item)), len(changes)
		}
		changes[k].DateChanged, changes[k].RequestedBefore, changes[k].RequestedAfter = true, it.Requested, ch.Date
		items[ch.ItemNo-1].Requested = ch.Date
	}
	slices.SortFunc(changes, func(a, b ItemChange) int { return cmp.Compare(a.ItemNo, b.ItemNo) }) // kept by item number, as the contract says
	return items, changes, nil
}

// redatedRecord is the change of an item whose requested delivery date
// alone changes: its values after are its values before.
func redatedRecord(it Item) ItemChange {
	return ItemChange{ItemNo: it.ItemNo, Kind: ItemRedated, Unit: it.Unit, QuantityBefore: it.Quantity, QuantityAfter: it.Quantity,
		UnitPriceBefore: it.UnitPrice, UnitPriceAfter: it.UnitPrice, PriceUnitBefore: it.PriceUnit, PriceUnitAfter: it.PriceUnit,
		NetBefore: it.Net, NetAfter: it.Net}
}

// writeItemDates writes the requested delivery dates the change c gives
// the order's items, after the change is kept: the items' rule finds it
// (sales_order_item_requested_delivery_changed).
func writeItemDates(ctx context.Context, tx pgx.Tx, o Order, c changed) error {
	var nos []int32
	var dates []*time.Time
	for _, ch := range c.changes {
		if ch.DateChanged {
			nos, dates = append(nos, ch.ItemNo), append(dates, ch.RequestedAfter)
		}
	}
	if len(nos) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE sales.sales_order_item t SET requested_delivery_date = x.d
		FROM unnest($2::int[], $3::date[]) AS x(n, d) WHERE t.sales_order_id = $1 AND t.item_no = x.n`, o.ID, nos, dates); err != nil {
		return fmt.Errorf("sales: requested delivery dates of the items of sales order %s: %w", o.DocumentNumber, err)
	}
	return nil
}

// dateMoved reports, for a change of a confirmed order (before) to c,
// whether an item's requested delivery date changes: its own, or the
// order's for an item without one (Order.requestedOf). An item added had
// none before.
func dateMoved(before Order, c changed) func(OrderItem) bool {
	was := make(map[int32]*time.Time, len(before.Items))
	for _, it := range before.Items {
		was[it.ItemNo] = before.requestedOf(it)
	}
	after := before
	after.DeliveryDate = c.delivery
	return func(it OrderItem) bool { return !clock.SameDay(was[it.ItemNo], after.requestedOf(it)) }
}
