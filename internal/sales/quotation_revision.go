package sales

import (
	"context"
	"fmt"
	"slices"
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

// A quotation revised while it is open (T78a2; ADR-0067, As built
// T78a2), as SAP's VA22 changes one (from memory, for the specialist):
// its items' quantities, items added and removed, and its validity. Each
// revision is kept with what it changed, before and after, in the shape
// of a sales order's change (order_change.go), and numbered from 2: the
// quotation as made is revision 1. A removed item stays, marked with its
// revision and out of the quotation's items and value, since the
// application deletes no business data (000011).

// standingQuotationItems selects a quotation's items that no revision
// removed: the items it offers (itemsJSONWhere).
const standingQuotationItems = ` AND t.removed_in_revision IS NULL`

// QuotationChangeInput is a revision of a quotation as a client sends it:
// a reason, the validity (nil: it stays), the items whose quantity
// changes, the items added and the items removed by number, and whether
// its items priced from the price records are priced again on the
// company's date today (Reprice, V275).
type QuotationChangeInput struct {
	Reason     *string
	ValidUntil *time.Time
	Items      []ItemChangeInput
	NewItems   []ItemInput
	Removed    []int32
	Reprice    bool
}

// QuotationRevision is a row of sales.quotation_revision: a revision of a
// quotation, numbered from 2 within it, with the quotation's version after
// it and what it changed before and after. Amounts are minor units of
// the quotation's currency.
type QuotationRevision struct {
	ID                      uuid.UUID
	No                      int32
	QuotationID             uuid.UUID
	Version                 int32
	Reason                  *string
	NetBefore, NetAfter     money.Minor
	ValidBefore, ValidAfter time.Time
	Items                   []RevisedItem
	CreatedAt               time.Time
	CreatedBy               uuid.UUID
	// CreatedByName is who made it, by name as it was then (review:batch110).
	CreatedByName string
}

// RevisedItem is what a revision did to one item, with what the item
// names: an item a revision removed is no longer among the quotation's
// items, so its revision says what it was.
type RevisedItem struct {
	ItemChange
	ItemKey     *string    `json:"item_key"`
	MaterialID  *uuid.UUID `json:"material_id"`
	Description string     `json:"description"`
}

// revisedItem is the change of the item it, as the item names itself.
func revisedItem(ch ItemChange, it Item) RevisedItem {
	return RevisedItem{ItemChange: ch, ItemKey: it.ItemKey, MaterialID: it.MaterialID, Description: it.Description}
}

// revised is what a revision makes of a quotation: the items that stand
// after it, the changes of those it changed, added or removed (by item
// number), the items it priced again and those it added, as they are
// after it, its net value, its output tax calculated again (V244), its
// validity and its pricing date (V275; nil: the quotation's date).
type revised struct {
	items         []Item
	changes       []RevisedItem
	priced, added []Item
	net, tax      money.Minor
	validUntil    time.Time
	pricing       *time.Time
}

// ReviseQuotation revises an open quotation in place (ADR-0067, As built
// T78a2). The quotation is read under its row lock at the version the
// caller read; one that is not open is refused (409 sales.invalid_status),
// as is one past its validity (409 sales.quotation_expired). Its items are
// changed, added and removed and its validity moved as revise says. The
// revision is kept with its values before and after, the quotation's
// revision and version move, and its audit record and QuotationChanged are
// written in the request's transaction. Nothing is posted.
func (e *Endpoints) ReviseQuotation(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, in QuotationChangeInput) (Quotation, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Quotation{}, err
	}
	q, le, err := e.openQuotation(ctx, tx, id, ifMatch, "revised")
	if err != nil {
		return Quotation{}, err
	}
	if err := noItemDates("new_items", in.NewItems); err != nil {
		return Quotation{}, err
	}
	r, err := e.revise(ctx, tx, q, le, in)
	if err != nil {
		return Quotation{}, err
	}
	people, err := e.People.PersonNames(ctx, []uuid.UUID{p.ID})
	if err != nil {
		return Quotation{}, fmt.Errorf("sales: name of the person revising quotation %s: %w", id, err)
	}
	if err := writeRevision(ctx, tx, p, people[p.ID], q, r, in.Reason); err != nil {
		return Quotation{}, err
	}
	after, err := loadQuotation(ctx, tx, id, false)
	if err != nil {
		return Quotation{}, err
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{q.CustomerID})
	if err != nil {
		return Quotation{}, fmt.Errorf("sales: customer of quotation %s: %w", id, err)
	}
	before := Open
	return after, recordQuotation(ctx, "sales.quotation.change", after, le, names[q.CustomerID], &before, revisionDetail(q, r, in.Reason))
}

// revisionDetail is the audit detail a revision adds: its number and
// reason, how many items it changed, the net value, output tax (null for
// none, V244) and validity before, the default jurisdictions of the items
// it added and the day a repricing moved its pricing date to.
func revisionDetail(q Quotation, r revised, reason *string) map[string]any {
	detail := map[string]any{"revision": q.Revision + 1, "reason": reason, "items_changed": len(r.changes),
		"net_amount_before": money.EventAmount(q.Net, q.Currency, q.Exponent), "tax_amount_before": eventAmount(q.Tax, q.Currency, q.Exponent),
		"valid_until_before": q.ValidUntil.Format(time.DateOnly)}
	if defaults := jurisdictionDefaults(r.added); defaults != nil {
		detail["tax_jurisdiction_defaults"] = defaults
	}
	if !clock.SameDay(r.pricing, q.PricingDate) {
		detail["repriced_on"] = r.pricing.Format(time.DateOnly) // only a repricing moves it, to a day
	}
	return detail
}

// revise works out what the request makes of the open quotation q, still
// valid on the company's date today: its validity, not before that date
// (422 sales.invalid_validity), its pricing date (repricedOn) and its
// items (reviseItems) priced on it, else on the quotation's own date, the
// day its prices were determined on; a request that changes nothing is
// refused (422 sales.nothing_changed). The items' output tax is calculated
// again (quotationTax, V244) on that same day, the one their tax codes are
// checked on, also when only the validity moves: a quotation made before
// V244 shows its tax from its first revision on.
func (e *Endpoints) revise(ctx context.Context, tx pgx.Tx, q Quotation, le tenancy.Entity, in QuotationChangeInput) (revised, error) {
	doc, err := e.document(ctx, tx, le, q.CustomerID, q.Currency)
	if err != nil {
		return revised{}, err
	}
	if err := validOn(q, doc.today, doc.zone); err != nil {
		return revised{}, err
	}
	r := revised{validUntil: q.ValidUntil, pricing: q.PricingDate}
	if in.Reprice {
		r.pricing = repricedOn(doc.today, q.QuotationDate, q.PricingDate)
	}
	if in.ValidUntil != nil {
		if in.ValidUntil.Before(doc.today) {
			return revised{}, problem.Invalid("sales.invalid_validity", "valid_until",
				"A quotation is valid until a day not before the company's date today, "+doc.today.Format(time.DateOnly)+", in "+doc.zone.String()+".")
		}
		r.validUntil = *in.ValidUntil
	}
	doc.date, doc.headers = pricedOn(r.pricing, q.QuotationDate), q.Headers
	if r, err = e.reviseItems(ctx, tx, q, doc, in, r); err != nil {
		return revised{}, err
	}
	if len(r.changes) == 0 && r.validUntil.Equal(q.ValidUntil) && clock.SameDay(r.pricing, q.PricingDate) {
		return revised{}, problem.Unprocessable("sales.nothing_changed", "The request changes nothing of quotation "+q.DocumentNumber+".")
	}
	nets := make([]money.Minor, len(r.items))
	for i, it := range r.items {
		nets[i] = it.Net
	}
	if r.net, err = money.Sum(nets...); err != nil { // money.Sum's only error is the range
		return revised{}, errTooLarge()
	}
	if err := headersInRange(q.Headers, r.items); err != nil {
		return revised{}, err
	}
	if r.tax, err = e.quotationTax(ctx, le, q.DocumentNumber, doc.date, q.Currency, r.items, r.net); err != nil { // the day its codes are checked on
		return revised{}, err
	}
	return r, nil
}

// reviseItems checks the request's item changes, removals and additions
// against the quotation's items as they stand (quotationPlans) and prices
// each changed and added item as an item given directly is (itemCheck,
// ADR-0067 §3), against doc: a changed item from its own key, account, tax
// code and jurisdiction with the new quantity, its entered price kept
// entered and a price from the records determined again (changedInput);
// an added one as given, numbered after the quotation's highest item,
// removed ones included (422 sales.too_many_items naming new_items past
// MaxOrderItems; refusals name new_items[i]). An item that comes out as it
// was is no change. The quotation keeps at least one item (422
// sales.items_required naming removed_items). A repricing (V275) adds the
// items it prices again (quotationRepriced), whose refusals name reprice.
func (e *Endpoints) reviseItems(ctx context.Context, tx pgx.Tx, q Quotation, doc document, in QuotationChangeInput, r revised) (revised, error) {
	named := len(in.Items)
	if in.Reprice {
		in.Items = append(slices.Clone(in.Items), quotationRepriced(q, in)...)
	}
	if len(in.Items) == 0 && len(in.NewItems) == 0 && len(in.Removed) == 0 {
		r.items = q.Items
		return r, nil
	}
	plans, removed, err := quotationPlans(q, in)
	if err != nil {
		return revised{}, err
	}
	check, err := e.keptCheck(ctx, tx, doc, q.Items, in.NewItems)
	if err != nil {
		return revised{}, err
	}
	for _, it := range q.Items {
		switch plan, ok := plans[it.ItemNo]; {
		case removed[it.ItemNo]:
			r.changes = append(r.changes, revisedItem(removedRecord(it), it))
		case ok:
			after, err := pricedAgain(ctx, check, doc.headers, it, plan, plan.i >= named)
			if err != nil {
				return revised{}, err
			}
			after.ItemNo = it.ItemNo
			r.items = append(r.items, after)
			if !samePricing(it, after) {
				r.priced = append(r.priced, after)
				r.changes = append(r.changes, revisedItem(changedRecord(it, after), after))
			}
		default:
			r.items = append(r.items, it)
		}
	}
	if r, err = addQuotationItems(ctx, tx, check, q, in.NewItems, r); err != nil {
		return revised{}, err
	}
	if len(r.items) == 0 {
		return revised{}, problem.Invalid("sales.items_required", "removed_items", "Quotation "+q.DocumentNumber+
			" keeps at least one item; record that the customer declined it instead (declineQuotation).")
	}
	return r, nil
}

// quotationPlans matches the request's item changes and removals to the
// quotation's items as they stand, by number: each one of them (422
// sales.unknown_quotation_item naming items[i].item_no or
// removed_items[i]; an item a revision removed is no longer one), named
// once (sales.item_repeated), a changed one in its own unit
// (sales.unit_mismatch naming items[i].quantity.unit). It returns the
// changes by item number, with what each is checked and priced from, and
// the items removed.
func quotationPlans(q Quotation, in QuotationChangeInput) (map[int32]itemPlan, map[int32]bool, error) {
	byNo := make(map[int32]Item, len(q.Items))
	for _, it := range q.Items {
		byNo[it.ItemNo] = it
	}
	named := func(n int32, field string, seen bool) (Item, error) {
		it, ok := byNo[n]
		switch {
		case !ok:
			return Item{}, problem.Invalid("sales.unknown_quotation_item", field, fmt.Sprintf("Quotation %s has no item %d.", q.DocumentNumber, n))
		case seen:
			return Item{}, problem.Invalid("sales.item_repeated", field, fmt.Sprintf("A revision names an item once; item %d is named more than once.", n))
		}
		return it, nil
	}
	plans := make(map[int32]itemPlan, len(in.Items))
	for i, ch := range in.Items {
		field := fmt.Sprintf("items[%d]", i)
		_, seen := plans[ch.ItemNo]
		it, err := named(ch.ItemNo, field+".item_no", seen)
		if err != nil {
			return nil, nil, err
		}
		if ch.Unit != nil && *ch.Unit != it.Unit {
			return nil, nil, problem.Invalid("sales.unit_mismatch", field+".quantity.unit", fmt.Sprintf("Item %d is quoted in %s.", ch.ItemNo, it.Unit))
		}
		plans[ch.ItemNo] = itemPlan{i: i, input: changedInput(it, ch, q.Currency, q.Exponent)}
	}
	removed := make(map[int32]bool, len(in.Removed))
	for i, n := range in.Removed {
		_, changed := plans[n]
		if _, err := named(n, fmt.Sprintf("removed_items[%d]", i), changed || removed[n]); err != nil {
			return nil, nil, err
		}
		removed[n] = true
	}
	return plans, removed, nil
}

// addQuotationItems checks and prices the items the request adds as a new
// quotation's items are, and numbers them after the quotation's highest
// item, removed ones included; a quotation numbers at most MaxOrderItems,
// as many as a new one takes (422 sales.too_many_items naming new_items).
// A refusal names the request's new_items[i]. An added item had nothing
// before it.
func addQuotationItems(ctx context.Context, tx pgx.Tx, check itemCheck, q Quotation, in []ItemInput, r revised) (revised, error) {
	if len(in) == 0 {
		return r, nil
	}
	var highest int32
	if err := tx.QueryRow(ctx, `SELECT max(item_no) FROM sales.quotation_item WHERE quotation_id = $1`, q.ID).Scan(&highest); err != nil {
		return revised{}, fmt.Errorf("sales: highest item of quotation %s: %w", q.ID, err)
	}
	if int(highest)+len(in) > MaxOrderItems {
		return revised{}, problem.Invalid("sales.too_many_items", "new_items", fmt.Sprintf("Quotation %s has numbered %d items; a quotation numbers at most %d.",
			q.DocumentNumber, highest, MaxOrderItems))
	}
	added, err := priceAdded(ctx, check, highest, in)
	if err != nil {
		return revised{}, err
	}
	for _, it := range added {
		r.changes = append(r.changes, revisedItem(addedRecord(it), it))
	}
	r.items, r.added = append(r.items, added...), added
	return r, nil
}

// writeRevision keeps the revision as the quotation's next and writes the
// items it changed, removed and added and the quotation's validity, net
// value, output tax, pricing date (nil: it stays), revision and version. The revision is written first: the
// quotation's and its items' rules find it (quotation_answered_once,
// quotation_item_revised, quotation_item_added_kept).
func writeRevision(ctx context.Context, tx pgx.Tx, p reqctx.Principal, name string, q Quotation, r revised, reason *string) error {
	no := q.Revision + 1
	changes := r.changes
	if changes == nil {
		changes = []RevisedItem{} // stored as an empty array, not null
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales.quotation_revision (tenant_id, id, quotation_id, revision, quotation_version, reason, net_amount_before,
			net_amount_after, valid_until_before, valid_until_after, items, created_by, created_by_name)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		p.TenantID, uuid.Must(uuid.NewV7()), q.ID, no, q.Version+1, reason, q.Net, r.net, q.ValidUntil, r.validUntil, changes, p.ID, name); err != nil {
		return fmt.Errorf("sales: keep revision %d of quotation %s: %w", no, q.ID, err)
	}
	var removed []int32
	for _, ch := range r.changes {
		if ch.Kind == ItemRemoved {
			removed = append(removed, ch.ItemNo)
		}
	}
	if err := repriceItems(ctx, tx, "quotation_item", "quotation_id", q.ID, r.priced); err != nil {
		return err
	}
	if len(removed) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE sales.quotation_item SET removed_in_revision = $3 WHERE quotation_id = $1 AND item_no = ANY($2)`,
			q.ID, removed, no); err != nil {
			return fmt.Errorf("sales: remove items of quotation %s: %w", q.ID, err)
		}
	}
	if len(r.added) > 0 {
		if err := insertItems(ctx, tx, "quotation_item", "quotation_id", p.TenantID, q.ID, r.added, nil); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE sales.quotation SET valid_until = $2, net_amount = $3, tax_amount = $7, tax_revision = $4, revision = $4,
			pricing_date = coalesce($6, pricing_date), version = version + 1, updated_by = $5
		WHERE id = $1`, q.ID, r.validUntil, r.net, no, p.ID, r.pricing, r.tax); err != nil {
		return fmt.Errorf("sales: write revision %d of quotation %s: %w", no, q.ID, err)
	}
	return nil
}

// revisionSelect reads a quotation's revisions.
const revisionSelect = `SELECT r.id, r.revision, r.quotation_id, r.quotation_version, r.reason, r.net_amount_before, r.net_amount_after,
		r.valid_until_before, r.valid_until_after, r.items, r.created_at, r.created_by, r.created_by_name
	FROM sales.quotation_revision r`

func scanRevision(row pgx.Row) (QuotationRevision, error) {
	var r QuotationRevision
	err := row.Scan(&r.ID, &r.No, &r.QuotationID, &r.Version, &r.Reason, &r.NetBefore, &r.NetAfter, &r.ValidBefore, &r.ValidAfter, &r.Items,
		&r.CreatedAt, &r.CreatedBy, &r.CreatedByName)
	return r, errs.Wrapf(err, "scan quotation revision")
}

// renumbered is a quotation's items as they stand, numbered from 1 in
// their order: what an order from it copies (fromQuotation), since an
// order's items are numbered from 1 without a gap (addItems) and a
// revision may have removed one of the quotation's.
func renumbered(items []Item) []Item {
	out := slices.Clone(items)
	for i := range out {
		out[i].ItemNo = int32(i + 1)
	}
	return out
}
