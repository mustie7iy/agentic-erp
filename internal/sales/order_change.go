package sales

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// OrderChangeInput is a change of a sales order as a client sends it
// (T78d): a reason, the requested delivery date when DeliveryDateSet
// (DeliveryDate nil clears it) and the items that change; from T78e the
// items added (NewItems, as a new order's), the items removed by number
// and the payment term (nil: it stays); from T78f the items whose
// undelivered rest is rejected; from V275 whether its items priced from
// the price records are priced again on the company's date today
// (Reprice); from V259 the delivery block when DeliveryBlockSet
// (DeliveryBlockCode nil removes it); from V253 items' own requested
// delivery dates (ItemChangeInput.DateSet).
type OrderChangeInput struct {
	Reason            *string
	DeliveryDateSet   bool
	DeliveryDate      *time.Time
	DeliveryBlockSet  bool
	DeliveryBlockCode *string
	Items             []ItemChangeInput
	NewItems          []ItemInput
	Removed           []int32
	PaymentTerm       *string
	Rejected          []ItemRejectionInput
	Reprice           bool
}

// ItemChangeInput is a change of one item of a sales order: its new
// quantity (Quantity and Unit, nil when it stays), its new unit price
// per PriceUnit (nil when it stays; PriceUnit 0: per 1) and, when DateSet,
// its own requested delivery date (V253; Date nil clears it).
type ItemChangeInput struct {
	ItemNo         int32
	Quantity, Unit *string
	UnitPrice      *Amount
	PriceUnit      int32
	DateSet        bool
	Date           *time.Time
	// repriced marks a change of the item's date alone that a repricing
	// (V275) prices again too (orderRepriced).
	repriced bool
}

// ItemChange is what a change did to one item of an order: its quantity
// (decimal strings in Unit), unit price per price unit and net value
// before and after, amounts in minor units of the order's currency. Kind
// says what the change did (T78e): ItemChanged, ItemAdded (nothing
// before: a quantity and a net value of zero) or ItemRemoved (nothing
// after), or ItemRejected (T78f: what was delivered after, rejected for
// ReasonCode, described as ReasonText); a change kept before T78e has
// none and is ItemChanged. DateChanged says whether it set, changed or
// cleared the item's own requested delivery date (V253), with the date
// before and after (nil for none); ItemRedated when nothing else changed.
type ItemChange struct {
	ItemNo          int32       `json:"item_no"`
	Kind            string      `json:"change,omitempty"`
	Unit            string      `json:"unit"`
	QuantityBefore  string      `json:"quantity_before"`
	QuantityAfter   string      `json:"quantity_after"`
	UnitPriceBefore money.Minor `json:"unit_price_before"`
	UnitPriceAfter  money.Minor `json:"unit_price_after"`
	PriceUnitBefore int32       `json:"price_unit_before"`
	PriceUnitAfter  int32       `json:"price_unit_after"`
	NetBefore       money.Minor `json:"net_amount_before"`
	NetAfter        money.Minor `json:"net_amount_after"`
	ReasonCode      string      `json:"rejection_reason_code,omitempty"`
	ReasonText      string      `json:"rejection_reason,omitempty"`
	DateChanged     bool        `json:"requested_delivery_date_changed,omitempty"`
	RequestedBefore *time.Time  `json:"requested_delivery_date_before,omitempty"`
	RequestedAfter  *time.Time  `json:"requested_delivery_date_after,omitempty"`
	// ConditionsBefore are an ItemRejected item's conditions as priced,
	// which a withdrawal of the rejection gives back (T78g); none for any
	// other kind and for a rejection kept before the rejected rest kept
	// its conditions' shares, whose item kept its conditions as priced.
	ConditionsBefore []Condition `json:"conditions_before,omitempty"`
}

// OrderChange is a row of sales.sales_order_change: a change of an order,
// numbered within it, with the order's version after it and what it
// changed before and after. Amounts are minor units of Currency, whose
// minor-unit digits are Exponent. TermBefore and TermAfter are the payment
// term a change changed (T78e), nil for one that kept it.
// DeliveryBlockChanged says whether it set, removed or replaced the
// order's delivery block (V259), with the block's code and description
// before and after, nil for none and for a change that kept it.
type OrderChange struct {
	ID                            uuid.UUID
	No                            int32
	OrderID                       uuid.UUID
	Version                       int32
	Reason                        *string
	Currency                      string
	Exponent                      int
	NetBefore, NetAfter           money.Minor
	DeliveryBefore, DeliveryAfter *time.Time
	BlockBefore, BlockAfter       string
	TermBefore, TermAfter         *string
	DeliveryBlockChanged          bool
	DeliveryBlockCodeBefore       *string
	DeliveryBlockBefore           *string
	DeliveryBlockCodeAfter        *string
	DeliveryBlockAfter            *string
	Items                         []ItemChange
	CreatedAt                     time.Time
	CreatedBy                     uuid.UUID
}

// changeSelect reads an order's changes with the order's currency. It
// reads the currency by a subquery, not a join, for the reason orderSelect
// names the quotation by one: the keyset of the list orders by an
// unqualified id.
const changeSelect = `SELECT h.id, h.change_no, h.sales_order_id, h.order_version, h.reason, x.currency, x.exponent, h.net_amount_before,
		h.net_amount_after, h.requested_delivery_date_before, h.requested_delivery_date_after, h.credit_block_before, h.credit_block_after,
		h.payment_term_code_before, h.payment_term_code_after, h.delivery_block_changed, h.delivery_block_code_before, h.delivery_block_before,
		h.delivery_block_code_after, h.delivery_block_after, h.items, h.created_at, h.created_by
	FROM sales.sales_order_change h CROSS JOIN LATERAL (SELECT o.currency, c.exponent FROM sales.sales_order o JOIN ref.currency c ON c.code = o.currency
		WHERE o.tenant_id = h.tenant_id AND o.id = h.sales_order_id) x`

func scanChange(row pgx.Row) (OrderChange, error) {
	var h OrderChange
	err := row.Scan(&h.ID, &h.No, &h.OrderID, &h.Version, &h.Reason, &h.Currency, &h.Exponent, &h.NetBefore, &h.NetAfter, &h.DeliveryBefore,
		&h.DeliveryAfter, &h.BlockBefore, &h.BlockAfter, &h.TermBefore, &h.TermAfter, &h.DeliveryBlockChanged, &h.DeliveryBlockCodeBefore,
		&h.DeliveryBlockBefore, &h.DeliveryBlockCodeAfter, &h.DeliveryBlockAfter, &h.Items, &h.CreatedAt, &h.CreatedBy)
	for i := range h.Items {
		if h.Items[i].Kind == "" {
			h.Items[i].Kind = ItemChanged // kept before T78e, which changed items alone
		}
	}
	return h, errs.Wrapf(err, "scan sales order change")
}

// deliveryDateFrom refuses a requested delivery date before the order's
// date (422 sales.invalid_requested_delivery_date naming field): delivery
// is asked for on the order's date or later (sales_order_requested_delivery,
// and an item's own, sales_order_item_requested_delivery, V253).
func deliveryDateFrom(field string, given *time.Time, orderDate time.Time) error {
	if given == nil || !given.Before(orderDate) {
		return nil
	}
	return problem.Invalid("sales.invalid_requested_delivery_date", field,
		"The requested delivery date is the order's date, "+orderDate.Format(time.DateOnly)+", or later.")
}

// changeableOrder reads the order under its row lock (ADR-0008) at the version
// the caller read, and refuses a cancelled one (409 sales.invalid_status
// saying what was asked).
func changeableOrder(ctx context.Context, tx pgx.Tx, id uuid.UUID, ifMatch func(int32) error, what string) (Order, error) {
	o, err := order(ctx, tx, id, true)
	if err != nil {
		return Order{}, err
	}
	if err := ifMatch(o.Version); err != nil {
		return Order{}, err
	}
	if o.Status == Cancelled {
		return Order{}, problem.Conflict("sales.invalid_status", "Sales order "+o.DocumentNumber+" is cancelled; "+what)
	}
	return o, nil
}

// changed is what a change makes of an order: its items after it (a
// removed one marked, an added one numbered after the highest), the
// changes of those that changed, its net value, requested delivery date
// and payment term after it, its pricing date (V275; nil: the order's
// date), the delivery block after it (V259; nil when the change keeps the
// order's) and the credit check of an increase (nil when none was made).
type changed struct {
	items    []OrderItem
	changes  []ItemChange
	net      money.Minor
	delivery *time.Time
	term     string
	pricing  *time.Time
	block    *heldBlock
	check    *checked
}

// ChangeOrder changes a draft or confirmed order in place (ADR-0067, As
// built T78d): items' quantities and prices and the requested delivery
// date. The order is read under its row lock at the version the caller
// read; a cancelled one is refused (409 sales.invalid_status). Each item
// changed is checked and priced again (changeItems); a request that
// changes nothing is refused (422 sales.nothing_changed). A confirmed
// order whose value rises is checked for credit on the increase of what
// is open of it with its tax (increaseCheck) and blocked again over the
// limit; a blocked one whose
// value moves is checked again whole and its block lifted within the
// limit (blockedCheck, V063). The change is kept
// with its values before and after, the order's change count and version
// move, and its audit record and SalesOrderChanged (with
// SalesOrderCreditBlocked for an order blocked again) are written in the
// request's transaction. A confirmed order with a plant has the items the
// change added or changed the quantity of checked for availability again
// (quantityChanged; S2j), and, when it changes the requested delivery
// date, the items of a material with a lead time at the plant too
// (rechecked). Nothing is posted.
func (e *Endpoints) ChangeOrder(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, in OrderChangeInput) (Order, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Order{}, err
	}
	o, err := changeableOrder(ctx, tx, id, ifMatch, "a cancelled order is not changed.")
	if err != nil {
		return Order{}, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, o.LegalEntityID) // a stored order's legal entity exists
	if err != nil {
		return Order{}, fmt.Errorf("sales: company of sales order %s: %w", id, err)
	}
	c, err := e.change(ctx, tx, o, le, in)
	if err != nil {
		return Order{}, err
	}
	return e.keep(ctx, tx, p, o, le, c, in.Reason, "sales.sales_order.change")
}

// keep makes the change c of the order, read under its row lock, and
// audits it under action (ChangeOrder, WithdrawRejection, T78g): a
// confirmed order without a plant is refused a stock item whose quantity
// it adds or raises (plantRequiredFor), the change is kept and written
// with the order's credit block, blocked again when the credit check of
// an increase blocks it, lifted or kept when a blocked order's check
// again finds it within the limit or not (writeChange), the items it
// adds or changes the quantity of are checked for availability again
// (recheck), and the order as it leaves it is audited and published as
// SalesOrderChanged.
func (e *Endpoints) keep(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o Order, le tenancy.Entity, c changed, reason *string,
	action string) (Order, error) {
	if o.Status == Confirmed { // a confirmed order without a plant takes no stock item unchecked (product owner 2026-11-21)
		if err := e.plantRequiredFor(ctx, o, c.items, quantityChanged(c.changes)); err != nil {
			return Order{}, err
		}
	}
	block := o.CreditBlock
	if c.check != nil && (c.check.block == Blocked || c.check.again) { // blocked by the increase, or checked again while blocked (V063)
		block = c.check.block
	}
	no, err := writeChange(ctx, tx, p, o, c, block, reason, c.check.record(clock.Now(e.Now)))
	if err != nil {
		return Order{}, err
	}
	promises, err := e.recheck(ctx, tx, o, le, c)
	if err != nil {
		return Order{}, err
	}
	after, err := loadOrder(ctx, tx, o.ID, false)
	if err != nil {
		return Order{}, err
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{o.CustomerID})
	if err != nil {
		return Order{}, fmt.Errorf("sales: customer of sales order %s: %w", o.ID, err)
	}
	return after, recordOrder(ctx, action, after, le, names[o.CustomerID].Number, &o.Status, c.check, changeDetail(o, c, no, reason, promises))
}

// changeDetail is the audit detail a change of the order adds: its
// number and reason, how many items it changed, the net value before,
// the availability it checked, the rest of items it rejected (T78f), the
// rejections it withdrew (T78g), the delivery block before a change of it
// (V259) and the default jurisdictions of the items it added.
func changeDetail(o Order, c changed, no int32, reason *string, promises []promise) map[string]any {
	extra := map[string]any{"change_no": no, "reason": reason, "items_changed": len(c.changes), "net_amount_before": money.EventAmount(o.Net, o.Currency, o.Exponent)}
	if checked := promised(promises, o.PlantID); checked != nil {
		extra["availability"] = checked
	}
	if rejected := rejectedDetail(c); rejected != nil {
		extra["rejected_items"] = rejected
	}
	if withdrawn := withdrawnDetail(c); withdrawn != nil {
		extra["rejections_withdrawn"] = withdrawn
	}
	if !clock.SameDay(c.pricing, o.PricingDate) {
		extra["repriced_on"] = c.pricing.Format(time.DateOnly) // only a repricing moves it, to a day
	}
	if c.block != nil { // the record's delivery_block_code is the block after it (V259)
		extra["delivery_block_code_before"] = o.DeliveryBlockCode
	}
	added := make([]Item, len(c.items))
	for i, it := range c.items {
		added[i] = it.Item // only an added item has a default jurisdiction
	}
	if defaults := jurisdictionDefaults(added); defaults != nil {
		extra["tax_jurisdiction_defaults"] = defaults
	}
	return extra
}

// recheck checks the availability of a confirmed order's items the
// change adds or changes the quantity of again (S2j), each for the
// requested delivery date the change leaves it with, its own or the
// order's (S2j2, V253); a change of an item's date checks it again when
// the date is judged for it as well (rechecked); a draft's change checks
// nothing.
func (e *Endpoints) recheck(ctx context.Context, tx pgx.Tx, o Order, le tenancy.Entity, c changed) ([]promise, error) {
	if o.Status != Confirmed {
		return nil, nil
	}
	dated := dateMoved(o, c)
	o.DeliveryDate = c.delivery
	return e.availability(ctx, tx, o, le, c.items, rechecked(c.changes, dated))
}

// rechecked selects the items a change of a confirmed order checks for
// availability again: those it adds or changes the quantity of
// (quantityChanged), and, of those whose requested delivery date it
// changes (dated: their own or, for an item without one, the order's;
// V253), those of a material with a lead time at the plant that the date
// is judged against (judged): the only items whose confirmation the
// existing rules make depend on the date (S2j2, S2j3; ADR-0082 As built,
// a recheck on a changed requested date). An item of a material without
// one is confirmed from the stock alone whatever the date, so it keeps
// what it has: confirming it again as stock arrives is back-order
// processing, Later.
func rechecked(changes []ItemChange, dated func(OrderItem) bool) func(OrderItem, bool) bool {
	changed := quantityChanged(changes)
	return func(it OrderItem, judged bool) bool { return changed(it) || judged && dated(it) }
}

// quantityChanged reports whether a change added the item or changed its
// quantity, a rejection of its rest (T78f) lowering it to what is
// delivered and the rejection's withdrawal (T78g) raising it to what it
// was: what a confirmed order's availability check confirms again (S2j),
// as far as there is stock, keeping what the item had confirmed up to its
// new quantity.
func quantityChanged(changes []ItemChange) func(OrderItem) bool {
	return func(it OrderItem) bool {
		i := slices.IndexFunc(changes, func(c ItemChange) bool { return c.ItemNo == it.ItemNo })
		return i >= 0 && (changes[i].Kind == ItemAdded || changes[i].Kind == ItemRejected || changes[i].Kind == ItemRejectionWithdrawn ||
			changes[i].Kind == ItemChanged && money.ParseRat(changes[i].QuantityBefore).Cmp(money.ParseRat(changes[i].QuantityAfter)) != 0)
	}
}

// change works out what the request makes of the order: its pricing
// date (repricedOn), its items (changeItems) priced on it, its net value,
// the items that stand added up, its requested delivery date, its payment
// term (changedTerm), its delivery block (changedBlock) and, for a
// confirmed order whose value rises, the credit check of the increase.
func (e *Endpoints) change(ctx context.Context, tx pgx.Tx, o Order, le tenancy.Entity, in OrderChangeInput) (changed, error) {
	c := changed{delivery: o.DeliveryDate, pricing: o.PricingDate}
	if in.Reprice {
		day, err := e.today(ctx, le.Code)
		if err != nil {
			return changed{}, err
		}
		c.pricing = repricedOn(day.Date, o.OrderDate, o.PricingDate)
	}
	if in.DeliveryDateSet {
		if err := deliveryDateFrom("requested_delivery_date", in.DeliveryDate, o.OrderDate); err != nil {
			return changed{}, err
		}
		c.delivery = in.DeliveryDate
	}
	var err error
	if c.term, err = e.changedTerm(ctx, tx, o, in.PaymentTerm); err != nil {
		return changed{}, err
	}
	if c.items, c.changes, err = e.changeItems(ctx, tx, o, le, pricedOn(c.pricing, o.OrderDate), in); err != nil {
		return changed{}, err
	}
	if c.items, c.changes, err = e.rejectItems(ctx, o, c.items, c.changes, in); err != nil {
		return changed{}, err
	}
	if c.items, c.changes, err = redateItems(o, c.items, c.changes, in.Items); err != nil {
		return changed{}, err
	}
	if c.block, err = e.changedBlock(ctx, o, in); err != nil {
		return changed{}, err
	}
	if len(c.changes) == 0 && clock.SameDay(c.delivery, o.DeliveryDate) && c.term == o.PaymentTermCode && clock.SameDay(c.pricing, o.PricingDate) &&
		c.block == nil {
		return changed{}, problem.Unprocessable("sales.nothing_changed", "The request changes nothing of sales order "+o.DocumentNumber+".")
	}
	if err := e.valued(ctx, tx, o, le, &c); err != nil {
		return changed{}, err
	}
	return c, nil
}

// changedBlock is the delivery block the request gives the order (V259),
// a configured one or none (deliveryBlock), or nil when it keeps the
// order's: one the request does not name, or names as the order has it.
func (e *Endpoints) changedBlock(ctx context.Context, o Order, in OrderChangeInput) (*heldBlock, error) {
	if !in.DeliveryBlockSet {
		return nil, nil
	}
	after, err := e.deliveryBlock(ctx, in.DeliveryBlockCode)
	if err != nil || after.same(blockOf(o)) {
		return nil, err
	}
	return &after, nil
}

// valued sets the order's net value after the change c, its items' that
// stand added up, and the credit check the change takes (ADR-0066, As
// built T78d and V063): for a confirmed order not blocked whose value the
// change raises, the check of the increase of what is open of it with
// its tax (increaseCheck); for a
// confirmed order blocked for credit whose value the change moves either
// way, the check of its whole value again (blockedCheck), which lifts the
// block when the order now fits within the limit. A change that leaves
// the value as it is takes no check. A repricing that moves the pricing
// date moves the day the order's tax is valued on (T77g), so it is
// valued again like a change of its net value: the order as the change
// prices it (to) against the order as it was, and an order not blocked
// of which what is open, with its tax, does not rise takes no check.
func (e *Endpoints) valued(ctx context.Context, tx pgx.Tx, o Order, le tenancy.Entity, c *changed) error {
	kept := itemsOf(standing(c.items))
	nets := make([]money.Minor, len(kept))
	for i, it := range kept {
		nets[i] = it.Net
	}
	var err error
	if c.net, err = money.Sum(nets...); err != nil { // money.Sum's only error is the range
		return errTooLarge()
	}
	if err := headersInRange(o.Headers, kept); err != nil {
		return err
	}
	var check checked
	to, moved := o, !clock.SameDay(c.pricing, o.PricingDate)
	to.PricingDate = c.pricing
	switch {
	case o.Status != Confirmed:
		return nil
	case o.CreditBlock == Blocked && (c.net != o.Net || moved):
		check, err = e.blockedCheck(ctx, tx, to, c.items, le, onChange)
	case o.CreditBlock != Blocked && (c.net > o.Net || moved):
		check, err = e.increaseCheck(ctx, tx, o, to, c.items, le)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	if moved && !check.again && check.amount <= 0 {
		return nil // the day moved and what is open of the order, with its tax, did not rise, whatever its net value did
	}
	c.check = &check
	return nil
}

// itemPlan is how one change of the request applies to its item: the
// request's place, the order's item and what the item is checked and
// priced from.
type itemPlan struct {
	i        int
	item     OrderItem
	input    ItemInput
	repriced bool // a change of its date alone that a repricing prices again
}

// changeItems checks the request's item changes, removals and additions
// and prices each changed and added item, returning every item of the
// order as it is after the change and the changes, by item number. An
// item is named by its number, once (422 sales.unknown_order_item,
// sales.item_repeated naming items[i].item_no), in its own unit
// (sales.unit_mismatch); an item of which something is billed keeps its
// quantity and price (422 sales.order_item_billed naming items[i]); a
// removed one changes no more (422 sales.order_item_removed), nor does
// one whose rest is rejected (sales.order_item_rejected, T78f); a new
// quantity is never below what is delivered (422
// sales.quantity_below_delivered). The item is checked and priced as an
// item given directly is (itemCheck.item, ADR-0067 §3), on the day given
// (the order's pricing date, else its date): a new price is entered;
// without one, an entered price stays entered and a price-list price is
// determined again. A repricing (V275) adds the items it prices again
// (orderRepriced), whose refusals name reprice. An item that comes out as
// it was is no change. Removals and additions are removed and added
// (T78e).
func (e *Endpoints) changeItems(ctx context.Context, tx pgx.Tx, o Order, le tenancy.Entity, on time.Time, in OrderChangeInput) ([]OrderItem, []ItemChange, error) {
	named := len(in.Items)
	if in.Reprice {
		in.Items = orderRepriced(o, in)
	}
	if len(in.Items) == 0 && len(in.NewItems) == 0 && len(in.Removed) == 0 {
		return o.Items, nil, nil
	}
	plans, err := planItems(o, in.Items)
	if err != nil || len(plans) == 0 && len(in.NewItems) == 0 && len(in.Removed) == 0 {
		return o.Items, nil, err // dates alone (V253) price nothing, and read nothing to price with
	}
	check, err := e.changeCheck(ctx, tx, o, le, on, in.NewItems)
	if err != nil {
		return nil, nil, err
	}
	items := append([]OrderItem(nil), o.Items...)
	var changes []ItemChange
	for _, plan := range plans {
		after, err := pricedAgain(ctx, check, check.doc.headers, plan.item.Item, plan, plan.i >= named || plan.repriced)
		if err != nil {
			return nil, nil, err
		}
		field := fmt.Sprintf("items[%d].quantity.value", plan.i)
		if err := notBelowDelivered(o, plan.item, after.Quantity, field); err != nil {
			return nil, nil, err
		}
		if err := wholeChange(o, plan.item, after.Quantity, field); err != nil {
			return nil, nil, err
		}
		after.ItemNo = plan.item.ItemNo
		if samePricing(plan.item.Item, after) {
			continue
		}
		items[plan.item.ItemNo-1].Item = after // items are numbered from 1 in order (insertItems), and added after the highest (T78e)
		changes = append(changes, changedRecord(plan.item.Item, after))
	}
	if items, changes, err = removeItems(o, items, changes, in); err != nil {
		return nil, nil, err
	}
	if items, changes, err = addItems(ctx, check, o, items, changes, in.NewItems); err != nil {
		return nil, nil, err
	}
	slices.SortFunc(changes, func(a, b ItemChange) int { return cmp.Compare(a.ItemNo, b.ItemNo) }) // kept by item number, as the contract says
	return items, changes, nil
}

// planItems matches the request's item changes to the order's items and
// refuses what no change could take: an unknown or repeated item, a
// removed item or one whose rest is rejected (itemChangeable), and of a
// change that prices the item again, a quantity in another unit or an
// item of which something is billed. A change of an item's requested
// delivery date alone (V253) is no pricing: redateItems makes it.
func planItems(o Order, in []ItemChangeInput) ([]itemPlan, error) {
	byNo := make(map[int32]OrderItem, len(o.Items))
	for _, it := range o.Items {
		byNo[it.ItemNo] = it
	}
	named := make(map[int32]bool, len(in))
	var plans []itemPlan
	for i, ch := range in {
		field := fmt.Sprintf("items[%d]", i)
		it, ok := byNo[ch.ItemNo]
		if err := itemChangeable(o, it, ok, named[ch.ItemNo], ch.ItemNo, field); err != nil {
			return nil, err
		}
		named[ch.ItemNo] = true
		if ch.datesOnly() {
			continue
		}
		switch {
		case ch.Unit != nil && *ch.Unit != it.Unit:
			return nil, problem.Invalid("sales.unit_mismatch", field+".quantity.unit", fmt.Sprintf("Item %d is ordered in %s.", ch.ItemNo, it.Unit))
		case money.ParseRat(it.Billed).Sign() != 0:
			return nil, problem.Invalid("sales.order_item_billed", field, fmt.Sprintf(
				"Item %d of sales order %s has %s %s billed, so its quantity and price stay; cancel its billing documents first.", ch.ItemNo, o.DocumentNumber, it.Billed, it.Unit))
		}
		plans = append(plans, itemPlan{i: i, item: it, input: changedInput(it.Item, ch, o.Currency, o.Exponent), repriced: ch.repriced})
	}
	return plans, nil
}

// itemChangeable refuses a change of item no, the order's it when found:
// one the order lacks (422 sales.unknown_order_item), one the request
// names again (sales.item_repeated), both naming field's item_no, one
// removed (sales.order_item_removed) or whose rest is rejected
// (sales.order_item_rejected).
func itemChangeable(o Order, it OrderItem, found, repeated bool, no int32, field string) error {
	switch {
	case !found:
		return problem.Invalid("sales.unknown_order_item", field+".item_no", fmt.Sprintf("Sales order %s has no item %d.", o.DocumentNumber, no))
	case repeated:
		return problem.Invalid("sales.item_repeated", field+".item_no", fmt.Sprintf("A change names an item once; item %d is named more than once.", no))
	case it.RemovedInChange != nil:
		return itemRemoved(field+".item_no", o, it)
	case it.rejectionStands():
		return itemRejected(field+".item_no", o, it)
	}
	return nil
}

// changedInput is the item as it is to be checked and priced again: what
// it names, its unit, account, tax code and jurisdiction as they are, the quantity
// given else its own, and the price given, else its own entered price,
// else none, so the price records give it again.
func changedInput(it Item, ch ItemChangeInput, currency string, exp int) ItemInput {
	in := ItemInput{ItemKey: it.ItemKey, MaterialID: it.MaterialID, Description: it.Description, Quantity: it.Quantity, Unit: it.Unit, AccountID: it.AccountID,
		TaxCode: it.TaxCode, TaxJurisdiction: it.TaxJurisdiction, BillingBasis: it.BillingBasis, Kept: true}
	if ch.Quantity != nil {
		in.Quantity = *ch.Quantity
	}
	switch {
	case ch.UnitPrice != nil:
		in.UnitPrice, in.PriceUnit = ch.UnitPrice, ch.PriceUnit
	case ch.PriceUnit != 0:
		in.PriceUnit = ch.PriceUnit // refused by unitPrice: a price unit comes with a unit price
	case it.PriceSource == Manual:
		in.UnitPrice, in.PriceUnit = &Amount{Value: it.UnitPrice.Plain(exp), Currency: currency}, it.PriceUnit
	}
	return in
}

// samePricing says whether an item priced again comes out as it was, its
// price converted at the same rate too (V274).
func samePricing(before, after Item) bool {
	return money.ParseRat(before.Quantity).Cmp(money.ParseRat(after.Quantity)) == 0 && before.UnitPrice == after.UnitPrice &&
		before.PriceUnit == after.PriceUnit && before.Net == after.Net && before.PriceSource == after.PriceSource &&
		reflect.DeepEqual(conditionsOf(before), conditionsOf(after)) && sameConversion(before.Conversion, after.Conversion)
}

// conditionsOf is an item's conditions with none as an empty list.
func conditionsOf(it Item) []Condition {
	if it.Conditions == nil {
		return []Condition{}
	}
	return it.Conditions
}

// writeChange keeps the change as the order's next and writes the
// changed, removed and added items and the order's net value, requested
// delivery date, payment term, delivery block, pricing date (nil: it
// stays), change count, credit block, the record of a block the change
// gives (rec; what it does not give is left as it is, and a lifted block's
// record is cleared by sales_order_credit_block_kept) and version. The
// change is written first: the order's change rule finds it
// (sales_order_confirmed_once). It returns the change's number.
func writeChange(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o Order, c changed, block string, reason *string, rec blockRecord) (int32, error) {
	no := o.Changes + 1
	if c.changes == nil {
		c.changes = []ItemChange{} // stored as an empty array, not null
	}
	var termBefore, termAfter *string
	if c.term != o.PaymentTermCode {
		termBefore, termAfter = &o.PaymentTermCode, &c.term
	}
	deliveryAfter, was, now := blockOf(o), heldBlock{}, heldBlock{} // a change that keeps the block names none (000637)
	if c.block != nil {
		deliveryAfter, was, now = *c.block, blockOf(o), *c.block
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, reason, net_amount_before,
			net_amount_after, requested_delivery_date_before, requested_delivery_date_after, credit_block_before, credit_block_after,
			payment_term_code_before, payment_term_code_after, items, created_by, delivery_block_changed, delivery_block_code_before,
			delivery_block_before, delivery_block_code_after, delivery_block_after)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)`,
		p.TenantID, uuid.Must(uuid.NewV7()), o.ID, no, o.Version+1, reason, o.Net, c.net, o.DeliveryDate, c.delivery, o.CreditBlock, block,
		termBefore, termAfter, c.changes, p.ID, c.block != nil, was.code, was.description, now.code, now.description); err != nil {
		return 0, fmt.Errorf("sales: keep change %d of sales order %s: %w", no, o.ID, err)
	}
	if err := updateItems(ctx, tx, o, c); err != nil {
		return 0, err
	}
	if err := writeItemDates(ctx, tx, o, c); err != nil {
		return 0, err
	}
	if err := writeRejected(ctx, tx, o, c, no); err != nil {
		return 0, err
	}
	if err := writeWithdrawn(ctx, tx, o, c); err != nil {
		return 0, err
	}
	if err := writeItemsAddedRemoved(ctx, tx, p, o, c, no); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE sales.sales_order SET net_amount = $2, requested_delivery_date = $3, changes = $4, credit_block = $5,
			credit_released_by = CASE WHEN $5 = 'released' THEN credit_released_by END,
			credit_released_by_name = CASE WHEN $5 = 'released' THEN credit_released_by_name END,
			credit_released_at = CASE WHEN $5 = 'released' THEN credit_released_at END,
			credit_blocked_at = coalesce($9, credit_blocked_at), credit_block_gross = coalesce($10, credit_block_gross),
			credit_block_gross_local = coalesce($11, credit_block_gross_local),
			payment_term_code = $8, pricing_date = coalesce($12, pricing_date), delivery_block_code = $13, delivery_block = $14,
			version = version + 1, updated_by = $6
		WHERE id = $1 AND changes = $7`, o.ID, c.net, c.delivery, no, block, p.ID, o.Changes, c.term, rec.at, rec.gross, rec.local, c.pricing,
		deliveryAfter.code, deliveryAfter.description); err != nil {
		return 0, fmt.Errorf("sales: write change %d of sales order %s: %w", no, o.ID, err)
	}
	return no, nil
}

// updateItems writes the changed items' quantity and pricing.
func updateItems(ctx context.Context, tx pgx.Tx, o Order, c changed) error {
	var priced []Item
	for _, ch := range c.changes {
		if ch.Kind == ItemChanged {
			priced = append(priced, c.items[ch.ItemNo-1].Item)
		}
	}
	return repriceItems(ctx, tx, "sales_order_item", "sales_order_id", o.ID, priced)
}

// CancelOrder cancels a draft or confirmed order of which nothing is
// delivered, once, with a reason (ADR-0067, As built T78d). The order is
// read under its row lock at the version the caller read; one already
// cancelled is refused (409 sales.invalid_status), as is one with a
// quantity delivered, or billed as an item billed as ordered is (V287),
// with none delivered (409 sales.order_delivered), so nothing of it is
// billed either; an order an outbound
// delivery holds is refused alike (ADR-0083 §4). Its reason, who cancelled
// it and when, its audit record and SalesOrderChanged are written in the
// request's transaction. Nothing is posted. An order cancelled while
// blocked for credit keeps its block.
func (e *Endpoints) CancelOrder(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (Order, error) {
	tx, p, o, err := toClose(ctx, id, ifMatch, reason, "it is cancelled once.")
	if err == nil {
		err = undelivered(o)
	}
	if err != nil {
		return Order{}, err
	}
	return e.closeOrder(ctx, tx, p, o, reason, closing{action: "sales.sales_order.cancel", who: "cancelling", block: o.CreditBlock})
}

// toClose reads the order a cancellation closes, with its reason (not
// white space), under its row lock at the version the caller read, and
// refuses a cancelled one, saying what is refused.
func toClose(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason, refused string) (pgx.Tx, reqctx.Principal, Order, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, reqctx.Principal{}, Order{}, err
	}
	if err := problem.RequireText("reason", reason); err != nil {
		return nil, reqctx.Principal{}, Order{}, fmt.Errorf("sales: reason of a cancellation: %w", err)
	}
	o, err := changeableOrder(ctx, tx, id, ifMatch, refused)
	return tx, p, o, err
}

// undelivered refuses an order of which something is delivered, billed
// beyond what is delivered (an item billed as ordered, V287) or held by
// an outbound delivery (409 sales.order_delivered).
func undelivered(o Order) error {
	for _, it := range o.Items {
		if taken := it.taken(); taken != "" {
			return problem.Conflict("sales.order_delivered", fmt.Sprintf(
				"Item %d of sales order %s has %s; an order is cancelled while nothing of it is delivered, billed or in an outbound delivery.", it.ItemNo,
				o.DocumentNumber, taken))
		}
	}
	return nil
}

// closing is one way an order is cancelled: its audit action, who does it,
// in words, and the credit block it leaves.
type closing struct {
	action, who, block string
}

// closeOrder cancels the order, read by toClose and found closable, as
// how says (CancelOrder, RejectCreditBlock).
func (e *Endpoints) closeOrder(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o Order, reason string, how closing) (Order, error) {
	le, _, err := e.LegalEntities.Entity(ctx, o.LegalEntityID) // a stored order's legal entity exists
	if err != nil {
		return Order{}, fmt.Errorf("sales: company of sales order %s: %w", o.ID, err)
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{o.CustomerID})
	if err != nil {
		return Order{}, fmt.Errorf("sales: customer of sales order %s: %w", o.ID, err)
	}
	people, err := e.People.PersonNames(ctx, []uuid.UUID{p.ID})
	if err != nil {
		return Order{}, fmt.Errorf("sales: name of the person %s sales order %s: %w", how.who, o.ID, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales.sales_order SET status = $2, cancellation_reason = $3, cancelled_at = $4, cancelled_by = $5,
			cancelled_by_name = $7, credit_block = $8, version = version + 1, updated_by = $5 WHERE id = $1 AND status = $6`,
		o.ID, Cancelled, reason, clock.Now(e.Now), p.ID, o.Status, people[p.ID], how.block); err != nil {
		return Order{}, fmt.Errorf("sales: cancel sales order %s: %w", o.ID, err)
	}
	cancelled, err := loadOrder(ctx, tx, o.ID, false)
	if err != nil {
		return Order{}, err
	}
	return cancelled, recordOrder(ctx, how.action, cancelled, le, names[o.CustomerID].Number, &o.Status, nil,
		map[string]any{"reason": reason, "credit_block_before": o.CreditBlock})
}

// notBelowDelivered refuses an item's new quantity below what is
// delivered of it and what outbound deliveries hold (422
// sales.quantity_below_delivered naming field; ADR-0083 §4).
func notBelowDelivered(o Order, it OrderItem, quantity, field string) error {
	taken := new(big.Rat).Add(money.ParseRat(it.Delivered), money.ParseRat(it.InDelivery))
	if money.ParseRat(quantity).Cmp(taken) >= 0 {
		return nil
	}
	return problem.Invalid("sales.quantity_below_delivered", field, fmt.Sprintf("Item %d of sales order %s has %s; its quantity is not below that.",
		it.ItemNo, o.DocumentNumber, it.taken()))
}

// taken words what is delivered of the item, what is billed of it beyond
// that, which only an item billed as ordered has (V287), and what
// outbound deliveries hold of it ("5 EA delivered", "2 H billed", "5 EA
// delivered and 3 EA in outbound deliveries"), "" when there is none of
// them.
func (it OrderItem) taken() string {
	var parts []string
	delivered := money.ParseRat(it.Delivered)
	if delivered.Sign() != 0 {
		parts = append(parts, it.Delivered+" "+it.Unit+" delivered")
	}
	if money.ParseRat(it.Billed).Cmp(delivered) > 0 {
		parts = append(parts, it.Billed+" "+it.Unit+" billed")
	}
	if money.ParseRat(it.InDelivery).Sign() != 0 {
		parts = append(parts, it.InDelivery+" "+it.Unit+" in outbound deliveries")
	}
	return strings.Join(parts, " and ")
}
