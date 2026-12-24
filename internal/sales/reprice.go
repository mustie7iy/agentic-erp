package sales

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
)

// Repricing a sales document (V275; ADR-0067, As built V275), as SAP's
// "update prices" (pricing type B, from memory, for the specialist)
// determines a document's prices again on a new pricing date: a change of
// a quotation or of a sales order with reprice prices every item it may
// change that is priced from the price records again, on the company's
// date today, and keeps that day as the document's pricing date, which
// every later change prices its items on (migration 000611). An entered
// price is the final net price (T80c) and stays; an item of which
// something is billed keeps its price, as a change of it is refused.

// repricedOn is the pricing date a repricing leaves a document with: the
// company's date today, never before the document's own date; the one it
// has (nil: the document's date) when that is the same day, so a
// repricing that moves no price changes nothing (sales.nothing_changed).
func repricedOn(today, date time.Time, stored *time.Time) *time.Time {
	on := clock.Later(today, date)
	if on.Equal(pricedOn(stored, date)) {
		return stored
	}
	return &on
}

// pricedOn is the day a document's items are priced on: its pricing date,
// else its own date.
func pricedOn(pricing *time.Time, date time.Time) time.Time {
	if pricing != nil {
		return *pricing
	}
	return date
}

// repricedItems are the item changes a repricing adds to a request: one,
// with nothing changed, for each of the items given that is priced from
// the price records, that the request does not name (named) and that the
// document lets a change price again (changeable). Priced with its own
// quantity and no price, the item is determined again (changedInput).
func repricedItems(items []Item, named map[int32]bool, changeable func(Item) bool) []ItemChangeInput {
	var out []ItemChangeInput
	for _, it := range items {
		if it.PriceSource == PriceList && !named[it.ItemNo] && changeable(it) {
			out = append(out, ItemChangeInput{ItemNo: it.ItemNo})
		}
	}
	return out
}

// orderRepriced is the request's item changes with those a repricing of
// the order adds: its items priced from the records that stand (neither
// removed nor their rest rejected) and of which nothing is billed, unless
// the request changes, removes or rejects them. An item the request names
// for its requested delivery date alone (V253) is priced again too: its
// change is marked (repriced) rather than added, as a request names an
// item once.
func orderRepriced(o Order, in OrderChangeInput) []ItemChangeInput {
	named := namedItems(in, true)
	for _, r := range in.Rejected {
		named[r.ItemNo] = true
	}
	standing := make(map[int32]bool, len(o.Items))
	items := make([]Item, len(o.Items))
	for i, it := range o.Items {
		items[i] = it.Item
		standing[it.ItemNo] = it.RemovedInChange == nil && !it.rejectionStands() && money.ParseRat(it.Billed).Sign() == 0
	}
	changes := slices.Clone(in.Items)
	for i, ch := range changes {
		k := slices.IndexFunc(items, func(it Item) bool { return it.ItemNo == ch.ItemNo })
		changes[i].repriced = ch.datesOnly() && k >= 0 && items[k].PriceSource == PriceList && standing[ch.ItemNo]
	}
	return append(changes, repricedItems(items, named, func(it Item) bool { return standing[it.ItemNo] })...)
}

// quotationRepriced are the item changes a repricing of the quotation
// adds: its items priced from the records, all of which stand, unless the
// request changes or removes them.
func quotationRepriced(q Quotation, in QuotationChangeInput) []ItemChangeInput {
	named := make(map[int32]bool, len(in.Items)+len(in.Removed))
	for _, ch := range in.Items {
		named[ch.ItemNo] = true
	}
	for _, n := range in.Removed {
		named[n] = true
	}
	return repricedItems(q.Items, named, func(Item) bool { return true })
}

// asRepriced names, in a refusal of an item a repricing priced again
// rather than the request named, the request's reprice where the item
// check names items[i]: the request has no such item.
func asRepriced(err error) error {
	return refield(err, func(string) string { return "reprice" })
}

// pricedAgain prices plan's item again (itemCheck.item) and applies the
// header conditions to it again (reheaded); a refusal of an item a
// repricing added (byReprice) names reprice (asRepriced).
func pricedAgain(ctx context.Context, check itemCheck, headers []HeaderCondition, it Item, plan itemPlan, byReprice bool) (Item, error) {
	after, err := check.item(ctx, plan.i, plan.input)
	if err == nil {
		after, err = reheaded(headers, after, &it, fmt.Sprintf("items[%d]", plan.i))
	}
	if err != nil && byReprice {
		return Item{}, asRepriced(err)
	}
	return after, err
}
