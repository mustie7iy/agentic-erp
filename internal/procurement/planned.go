package procurement

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Procurement's published API for material requirements planning (S2k;
// ADR-0084 §2): what a plant has on order, the requisitions a planning
// run proposed as they stand now, and the run's proposing and withdrawing
// of its own drafts. The planning context records which requisitions it
// proposed; procurement keeps no mark of it, so a proposal is an ordinary
// draft of the run's requester.

// OnOrder is what a plant has on order of a material in one unit: the
// open quantities of its purchase orders' stock items there.
type OnOrder struct {
	MaterialID uuid.UUID
	Unit       string
	Quantity   string
}

// openItemsFrom is the stock items (i) at the plant ($1) of the
// materials ($2) of the purchase orders (o) not closed or cancelled,
// intercompany ones included (S2h: the plant receives them as purchase
// orders).
const openItemsFrom = `
	FROM procurement.purchase_order_item i JOIN procurement.purchase_order o ON o.tenant_id = i.tenant_id AND o.id = i.purchase_order_id
	WHERE i.plant_id = $1 AND i.material_id = ANY($2) AND NOT i.is_removed AND o.status NOT IN ('closed', 'cancelled')`

// dueSQL is the day an item of openItemsFrom is due: its delivery date,
// else its order's date.
const dueSQL = `coalesce(i.delivery_date, o.order_date)`

// openItemsSQL is openItemsFrom's items, each with the day it is due,
// whether it was set delivery completed by hand (V381) and what its goods
// movements received (receipts less reversals and returns).
const openItemsSQL = `SELECT i.purchase_order_id, o.document_number, i.item_no, i.material_id, i.uom_code, ` + dueSQL + ` AS due, i.quantity,
		i.under_delivery_pct, ` + completedByHand + ` AS by_hand, coalesce((SELECT sum(g.quantity) FROM procurement.goods_movement_item g WHERE g.tenant_id = i.tenant_id
			AND g.purchase_order_id = i.purchase_order_id AND g.po_item_no = i.item_no), 0) AS received` + openItemsFrom

// openSQL keeps, of openItemsSQL's items, those with a quantity still to
// be received: not received in full, nor delivered completely within the
// under-delivery tolerance (S1e3, as Item.deliveryCompleted: something
// received, and at least the ordered quantity less the tolerance), nor set
// delivery completed by hand (V381).
const openSQL = `quantity > received AND NOT (received > 0 AND received >= quantity * (1 - under_delivery_pct / 100)) AND NOT by_hand`

// OpenReceipt is what a purchase order's item still brings of its
// material, in the item's unit, and the day it is due.
type OpenReceipt struct {
	OrderID     uuid.UUID
	OrderNumber string
	ItemNo      int32
	MaterialID  uuid.UUID
	Unit        string
	Due         time.Time
	Quantity    string
}

// OpenReceipts is what the purchase orders not closed or cancelled have
// open of the materials ($2) for receipt at the plant ($1), item by item
// with its order (V462: a planning run names the item it proposes to
// reschedule), each due on its day (its delivery date, else the order's
// date, as IntercompanyDue dates its side), by material, day, order
// number and item in that
// order: each stock item's ordered quantity less what its goods movements
// received (receipts less reversals), an item received in full, or
// delivered completely within its under-delivery tolerance (S1e3, as
// Item.deliveryCompleted: something received, and at least the ordered
// quantity less the tolerance), or set delivery completed by hand
// (V381), counting nothing. A planning run counts
// a receipt from its day (ADR-0084 As built, dated receipts). Draft and
// pending orders count, as released ones do (SAP's MRP counts a purchase
// order item whatever its release, from memory). It reads the orders as
// they are, locking nothing. Company access is not applied: the caller
// reads a plant of a company it may act in.
func (Orders) OpenReceipts(ctx context.Context, plant uuid.UUID, materials []uuid.UUID) ([]OpenReceipt, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT purchase_order_id, document_number, item_no, material_id, uom_code, due, trim_scale(quantity - received)::text
		FROM (`+openItemsSQL+`) items
		WHERE `+openSQL+` ORDER BY material_id, due, document_number, item_no, purchase_order_id`, plant, materials)
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[OpenReceipt])
	if err != nil {
		return nil, fmt.Errorf("procurement: open receipts of %d materials at plant %s: %w", len(materials), plant, err)
	}
	return out, nil
}

// ReceiptsDueBy is what OpenReceipts gives of the items due on or before
// the day (by), overdue ones included, by material and unit in that
// order, for an availability check that counts them beside the plant's
// stock (V445; ADR-0082 As built V445), and holds them so: it first takes
// a share lock on each such item (FOR SHARE, in the order a goods
// receipt's lockItems takes its locks) and counts only the items it
// locked. A goods receipt, its reversal or a return then waits for the
// caller's transaction, so stock the caller reads afterwards cannot also
// be counted here as still to be received. An item a writer holds now
// (SKIP LOCKED: a receipt in flight, a change of its order) is not
// counted, so the caller never waits for one and two lockers never wait
// on each other; it counts no more than is on order, which is the safe
// side for a promise. Company access is not applied: the caller reads a
// plant of a company it may act in.
func (Orders) ReceiptsDueBy(ctx context.Context, plant uuid.UUID, materials []uuid.UUID, by time.Time) ([]OnOrder, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	type key struct {
		Order uuid.UUID
		Item  int32
	}
	rows, _ := tx.Query(ctx, `SELECT i.purchase_order_id, i.item_no`+openItemsFrom+` AND `+dueSQL+` <= $3
		ORDER BY i.purchase_order_id, i.item_no FOR SHARE OF i SKIP LOCKED`, plant, materials, by)
	keys, err := pgx.CollectRows(rows, pgx.RowToStructByPos[key])
	if err != nil {
		return nil, fmt.Errorf("procurement: lock the items due by %s of %d materials at plant %s: %w", by.Format(time.DateOnly), len(materials), plant, err)
	}
	if len(keys) == 0 {
		return nil, nil
	}
	orders, nos := make([]uuid.UUID, len(keys)), make([]int32, len(keys))
	for i, k := range keys {
		orders[i], nos[i] = k.Order, k.Item
	}
	rows, _ = tx.Query(ctx, `SELECT material_id, uom_code, trim_scale(sum(quantity - received))::text FROM (`+openItemsSQL+`) items
			JOIN unnest($3::uuid[], $4::int[]) AS held(o, n) ON items.purchase_order_id = held.o AND items.item_no = held.n
		WHERE `+openSQL+` AND due <= $5 GROUP BY material_id, uom_code ORDER BY material_id, uom_code`, plant, materials, orders, nos, by)
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[OnOrder])
	if err != nil {
		return nil, fmt.Errorf("procurement: receipts due by %s of %d materials at plant %s: %w", by.Format(time.DateOnly), len(materials), plant, err)
	}
	return out, nil
}

// TransportReceipts is what stock transport orders within the company
// in transit to the plant ($1) bring of the materials ($2), by material
// and unit in that order (S2h; S2n, ADR-0084 As built S2n): their stock
// left the supplying plant and is no plant's until received. An order not
// yet issued moves stock between the company's plants only, and an
// intercompany order the plant receives is a purchase order
// (OpenReceipts), so neither is here: what an S&OP review of the company
// counts. It reads the orders as they are, locking nothing. Company
// access is not applied: the caller reads a plant of a company it may act
// in.
func (Orders) TransportReceipts(ctx context.Context, plant uuid.UUID, materials []uuid.UUID) ([]OnOrder, error) {
	return transports(ctx, plant, receiving, []string{"in_transit"}, materials)
}

// TransportsDue is what the stock transport orders within the company
// the plant ($1) supplies and has not issued (open) order of the
// materials ($2), by material and unit in that order: the plant's
// requirement from the company's other plants, which a planning run
// counts as demand as it counts sales orders (S2h, S2k; ADR-0084 As built,
// stock transport orders). Once issued the stock has left the plant, so
// the order demands nothing more there. It reads the orders as they are,
// locking nothing. Company access is not applied: the caller reads a
// plant of a company it may act in.
func (Orders) TransportsDue(ctx context.Context, plant uuid.UUID, materials []uuid.UUID) ([]OnOrder, error) {
	return transports(ctx, plant, supplying, []string{"open"}, materials)
}

// TransportsOnOrder is what the stock transport orders within the
// company to the plant ($1) not yet received (open or in transit) bring of
// the materials ($2), by material and unit in that order: the plant's
// receipts from the company's other plants, which a planning run counts
// as it counts purchase orders' (S2h, S2k; ADR-0084 As built, stock
// transport orders). It reads the orders as they are, locking nothing.
// Company access is not applied: the caller reads a plant of a company it
// may act in.
func (Orders) TransportsOnOrder(ctx context.Context, plant uuid.UUID, materials []uuid.UUID) ([]OnOrder, error) {
	return transports(ctx, plant, receiving, []string{"open", "in_transit"}, materials)
}

// side is which of a stock transport order's plants a read is of.
type side string

const (
	supplying side = "supplying"
	receiving side = "receiving"
)

// transports sums the items of the materials of the stock transport
// orders the plant supplies or receives (its side), in the given
// statuses, by material and unit in that order. An order's items are
// insert-only and it moves them whole, so an item's quantity is what it
// moves. Each plant column is compared on its own, so an index of either
// could serve it.
func transports(ctx context.Context, plant uuid.UUID, of side, statuses []string, materials []uuid.UUID) ([]OnOrder, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT i.material_id, i.uom_code, trim_scale(sum(i.quantity))::text
		FROM procurement.stock_transport_order_item i JOIN procurement.stock_transport_order o ON o.tenant_id = i.tenant_id AND o.id = i.order_id
		WHERE ($3 = 'supplying' AND o.supplying_plant_id = $1 OR $3 = 'receiving' AND o.receiving_plant_id = $1) AND o.status = ANY($4)
			AND i.material_id = ANY($2)
		GROUP BY i.material_id, i.uom_code ORDER BY i.material_id, i.uom_code`, plant, materials, string(of), statuses)
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[OnOrder])
	if err != nil {
		return nil, fmt.Errorf("procurement: stock transport orders of %d materials %s at plant %s, %v: %w", len(materials), of, plant, statuses, err)
	}
	return out, nil
}

// DueOnOrder is an OnOrder due on a day.
type DueOnOrder struct {
	MaterialID uuid.UUID
	Unit       string
	Due        time.Time
	Quantity   string
}

// IntercompanyDue is what intercompany stock transport orders (S2i) the
// plant ($1) supplies, not closed or cancelled and not yet issued, order
// of the materials ($2), by the day each item is due (its delivery date,
// else the order's date), by material, unit and day in that order: the
// plant's demand from the companies it supplies, which a planning run and
// an S&OP review count as they count sales orders (S2n; ADR-0084 As built
// S2n and batch 91). Removed items order nothing. It reads the orders as
// they are, locking nothing. Company access is not applied: the caller
// reads a plant of a company it may act in.
func (Orders) IntercompanyDue(ctx context.Context, plant uuid.UUID, materials []uuid.UUID) ([]DueOnOrder, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT i.material_id, i.uom_code, coalesce(i.delivery_date, o.order_date) AS due, trim_scale(sum(i.quantity))::text
		FROM procurement.purchase_order_item i JOIN procurement.purchase_order o ON o.tenant_id = i.tenant_id AND o.id = i.purchase_order_id
		WHERE o.supplying_plant_id = $1 AND o.issue_document_id IS NULL AND o.status NOT IN ('closed', 'cancelled') AND NOT i.is_removed
			AND i.material_id = ANY($2)
		GROUP BY i.material_id, i.uom_code, due ORDER BY i.material_id, i.uom_code, due`, plant, materials)
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[DueOnOrder])
	if err != nil {
		return nil, fmt.Errorf("procurement: intercompany orders of %d materials from plant %s: %w", len(materials), plant, err)
	}
	return out, nil
}

// RequisitionState is a requisition as a planning run reads it: its
// status and version, the day it is needed by (nil for none), and its
// live items of materials.
type RequisitionState struct {
	Status   string
	Version  int32
	NeededBy *time.Time
	Items    []OnOrder
}

// Requisitions reads the requisitions with the ids as they stand,
// keyed by id; an id that is no requisition has no entry. Items without
// a material are left out. Company access is not applied: the caller
// reads the requisitions it proposed.
func (Orders) Requisitions(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]RequisitionState, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT r.id, r.status, r.version, r.needed_by,
			coalesce((SELECT json_agg(json_build_object('MaterialID', i.material_id, 'Unit', i.uom_code, 'Quantity', trim_scale(i.quantity)::text)
				ORDER BY i.item_no) FROM procurement.requisition_item i
				WHERE i.tenant_id = r.tenant_id AND i.requisition_id = r.id AND NOT i.is_removed AND i.material_id IS NOT NULL), '[]')
		FROM procurement.requisition r WHERE r.id = ANY($1) ORDER BY r.id`, ids)
	out := map[uuid.UUID]RequisitionState{}
	var id uuid.UUID
	var s RequisitionState
	if _, err := pgx.ForEachRow(rows, []any{&id, &s.Status, &s.Version, &s.NeededBy, &s.Items}, func() error {
		out[id] = s
		return nil
	}); err != nil {
		return nil, fmt.Errorf("procurement: %d requisitions: %w", len(ids), err)
	}
	return out, nil
}

// ProposeRequisition creates a draft requisition of the caller as
// createRequisition does, with its checks, number and audit record: a
// planning run's proposal, raised as the person who started the run.
func (e *Endpoints) ProposeRequisition(ctx context.Context, in NewRequisition) (Requisition, error) {
	return e.createRequisition(ctx, in)
}

// WithdrawProposal cancels a requisition a planning run proposed while it
// is still the run's own: a draft at the version the run created it in,
// which no person changed or submitted since. It takes the requisition's
// row lock, so a person's change either commits first, moving the
// version, and the requisition is left alone (false), or waits and finds
// it cancelled. The cancellation is the requisition's as cancelRequisition
// records it (audited, RequisitionCancelled), by the caller, who need not
// be its requester: the run replacing it.
func (e *Endpoints) WithdrawProposal(ctx context.Context, id uuid.UUID, version int32) (bool, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return false, err
	}
	r, err := getRequisition(ctx, tx, id, true)
	if err != nil {
		return false, err
	}
	if r.Status != Draft || r.Version != version {
		return false, nil
	}
	if err := e.cancelProposal(ctx, tx, p, r); err != nil {
		return false, err
	}
	return true, nil
}

// cancelProposal cancels a planning run's draft proposal, as the run's
// replacement and an accepted order of it do (RequisitionCancelled).
func (e *Endpoints) cancelProposal(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r Requisition) error {
	_, err := e.setStatus(ctx, tx, p, r, Cancelled, nil, "requisition_cancelled", map[string]any{"requester_id": r.RequesterID, "workflow_request_id": nil})
	return err
}
