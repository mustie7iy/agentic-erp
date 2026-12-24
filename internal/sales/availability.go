package sales

import (
	"bytes"
	"context"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Available-to-promise (S2j; ADR-0082 As built S2j). An order may name
// the plant it delivers from. Confirming such an order checks each of its
// items of a material kept in stock against what the plant has available
// of the material: the stock its storage locations hold (the inventory
// context's PlantStock) less what other confirmed orders of the plant
// promised and have not delivered, and confirms what is available, all
// of the item or part of it, possibly nothing. The check is of stock on
// hand: with no planned receipts it confirms the same quantity for the
// item's requested delivery date (its own or its order's, V253) as for
// today, unless the material has a replenishment lead time at the plant
// that the date reaches, when it confirms the rest on the lead time
// (leadtime.go, S2j2). The item keeps
// its confirmed quantity, in its own unit, and its outbound deliveries
// take at most that (OrderItem.open). Checks of one material at one
// plant are serialized by a lock of their own, so two orders racing for
// the last quantity confirm it once.

// Stock is what the availability check reads of a plant's stock (the
// inventory context's published API).
type Stock interface {
	PlantStock(ctx context.Context, plant uuid.UUID, materials []uuid.UUID) (map[uuid.UUID]string, error)
}

// kindPlant is the org unit kind of a plant (tenancy context).
const kindPlant = "plant"

// orderPlant is the plant a new order delivers from: the one it names,
// an active plant of the order's company (422 sales.plant_invalid naming
// plant_id), else the company's only active plant when it has exactly one
// (product owner 2026-11-21), else none: such an order is confirmed only
// without an item of a material kept in stock (plantRequired).
func (e *Endpoints) orderPlant(ctx context.Context, plant *uuid.UUID, le tenancy.Entity) (*tenancy.Unit, error) {
	if plant == nil {
		only, ok, err := e.LegalEntities.OnlyPlant(ctx, le.ID)
		if err != nil || !ok {
			return nil, errs.Wrapf(err, "sales: the plant of company %s", le.Code)
		}
		return &only, nil
	}
	units, err := e.LegalEntities.OrgUnits(ctx, []uuid.UUID{*plant})
	if err != nil {
		return nil, fmt.Errorf("sales: plant %s of a sales order: %w", *plant, err)
	}
	u, ok := units[*plant]
	if !ok || u.Kind != kindPlant || u.Status != tenancy.Active || u.LegalEntityID != le.ID {
		return nil, problem.Invalid("sales.plant_invalid", "plant_id", "No active plant with this id in company "+le.Code+", the order's.")
	}
	return &u, nil
}

// unitID is the unit's id, nil for none.
func unitID(u *tenancy.Unit) *uuid.UUID {
	if u == nil {
		return nil
	}
	return &u.ID
}

// plantRequired refuses to confirm an order without a plant that has a
// standing item of a material kept in stock (422 sales.plant_required
// naming plant_id; product owner 2026-11-21): its availability could not
// be checked, so it could promise stock another order was promised. An
// order of services and non-stock items needs none.
func (e *Endpoints) plantRequired(ctx context.Context, o Order) error {
	return e.plantRequiredFor(ctx, o, o.Items, func(OrderItem) bool { return true })
}

// plantRequiredFor is plantRequired for the items check selects: what a
// confirmation confirms, or what a change of a confirmed order adds or
// changes the quantity of (quantityChanged), which an order without a
// plant would otherwise promise unchecked.
func (e *Endpoints) plantRequiredFor(ctx context.Context, o Order, items []OrderItem, check func(OrderItem) bool) error {
	if o.PlantID != nil {
		return nil
	}
	p, err := e.checkPlan(ctx, items, check)
	if err != nil || len(p.checked) == 0 {
		return err
	}
	return problem.Invalid("sales.plant_required", "plant_id", fmt.Sprintf("Sales order %s names no plant, and its item %d is of material %s, "+
		"kept in stock: an order takes a stock item only with the plant it delivers from, which checks the item's availability there; "+
		"create the order with its plant_id.", o.DocumentNumber, p.checked[0].ItemNo, p.materials[*p.checked[0].MaterialID].Number))
}

// promise is one item's availability check: the item, its quantity, what
// it had confirmed before (nil: nothing) and what it confirms now, in
// its unit, with the part of it that rests on the lead time (nil: none);
// unvalued when its unit is no longer one of the material's, so it kept
// what it had. leadDays is the material's lead time at the plant, nil
// for none or for an order asked for no date. receipts is what the
// check counted of the material's planned receipts (V445), nil where the
// company counts none.
type promise struct {
	item      OrderItem
	material  uuid.UUID
	before    *string
	confirmed string
	lead      *LeadPart
	leadDays  *int32
	unvalued  bool
	receipts  map[string]any
}

// detail is the audit record's account of the check of one item, with
// the lead time it was judged on and what rests on it when the material
// has one or the item rests on one, and the planned receipts it counted
// where its company counts them (V445).
func (p promise) detail() map[string]any {
	d := map[string]any{"item_no": p.item.ItemNo, "material_id": p.material, "quantity": p.item.Quantity, "unit": p.item.Unit,
		"confirmed_before": p.before, "confirmed_quantity": p.confirmed, "unvalued": p.unvalued}
	if p.leadDays != nil || p.lead != nil {
		d["lead_time_days"], d["lead_time_before"], d["lead_time"] = p.leadDays, p.item.LeadTime, p.lead
	}
	if p.receipts != nil {
		d["planned_receipts"] = p.receipts
	}
	return d
}

// promised is the audit detail of an order's availability check, nil
// when it checked nothing.
func promised(ps []promise, plant *uuid.UUID) map[string]any {
	if len(ps) == 0 {
		return nil
	}
	items := make([]map[string]any, len(ps))
	for i, p := range ps {
		items[i] = p.detail()
	}
	return map[string]any{"plant_id": plant, "items": items}
}

// availability checks the items of an order with a plant whose row lock
// the caller holds, those check selects, and writes and returns what each
// confirms, in item order; each item is checked for the day it is asked
// for, its own or o's requested delivery date (Order.requestedOf, V253),
// and le is its company, whose date today the materials' lead times are
// counted from. check is told whether the item's material has a lead time
// at the plant that the item's day is judged against (judged: S2j2,
// S2j3), which a change of that day checks again (rechecked). The order
// of its steps is what makes it safe: the lead times, planning data read
// without a lock (ADR-0084 As built), and
// then the materials' locks (lockMaterials), under which what is promised
// (demand) is read before the stock (Stock.PlantStock), so a goods issue
// committed between the two reads counts out of the stock but still in
// the demand and the check promises less, never more. Where the company
// counts planned receipts (V445), they are read and held between the two
// (addReceipts), so a goods receipt cannot count both as a receipt and as
// stock.
func (e *Endpoints) availability(ctx context.Context, tx pgx.Tx, o Order, le tenancy.Entity, items []OrderItem,
	check func(it OrderItem, judged bool) bool) ([]promise, error) {
	if o.PlantID == nil {
		return nil, nil
	}
	plan, err := e.checkPlan(ctx, items, func(it OrderItem) bool { return check(it, true) })
	if err != nil || len(plan.checked) == 0 {
		return nil, err // nothing to check: no lock, no read
	}
	leads, err := e.leadTimesOf(ctx, o, le, plan.checked, plan.ids)
	if err != nil {
		return nil, err
	}
	selected := func(it OrderItem) bool {
		_, judged := leads.of(it, o.requestedOf(it))
		return check(it, judged)
	}
	// An item check would not select without a lead time judged for the
	// date is checked again for the requested date alone (S2j4).
	forDateAlone := func(it OrderItem) bool { return !check(it, false) }
	plan = plan.narrowed(selected, forDateAlone)
	if len(plan.checked) == 0 {
		return nil, nil // a change of the date alone, of no item it is judged for: no lock, no more reads
	}
	if err := lockMaterials(ctx, tx, *o.PlantID, plan.ids); err != nil {
		return nil, err
	}
	available, err := demand(ctx, tx, o, plan.materials)
	if err != nil {
		return nil, err
	}
	if available.receipts, err = e.addReceipts(ctx, o, le, plan); err != nil {
		return nil, err
	}
	if err := e.addStock(ctx, *o.PlantID, plan.ids, available); err != nil {
		return nil, err
	}
	out := available.allocate(plan, leads, o)
	return out, writePromises(ctx, tx, o, out)
}

// plan is what an availability check works on: the order's standing items
// of a material kept in stock, in item order, split into those it checks
// and those that keep what they confirmed, with their materials, by id
// and in the order their locks are taken; held names, by item number, the
// checked items checked for the requested date alone (S2j4), whose part on
// the lead time keeps its day (leadTime.held).
type plan struct {
	checked, kept []OrderItem
	materials     map[uuid.UUID]materials.Material
	ids           []uuid.UUID
	held          map[int32]bool
}

// checkPlan reads the items' materials and plans the check.
func (e *Endpoints) checkPlan(ctx context.Context, items []OrderItem, check func(OrderItem) bool) (plan, error) {
	var ids []uuid.UUID
	for _, it := range standing(items) {
		if it.MaterialID != nil {
			ids = append(ids, *it.MaterialID)
		}
	}
	ms, err := e.Materials.Materials(ctx, ids)
	if err != nil {
		return plan{}, fmt.Errorf("sales: materials of the order's items: %w", err)
	}
	p := plan{materials: ms}
	for _, it := range standing(items) {
		switch {
		case it.MaterialID == nil || !ms[*it.MaterialID].Stocked():
			continue
		case check(it):
			p.checked = append(p.checked, it)
		default:
			p.kept = append(p.kept, it)
		}
		if !slices.Contains(p.ids, *it.MaterialID) {
			p.ids = append(p.ids, *it.MaterialID)
		}
	}
	// As PostgreSQL orders uuids (bytewise): the order lockMaterials takes their locks in.
	slices.SortFunc(p.ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return p, nil
}

// narrowed moves the checked items that selected rejects to kept: they
// keep what they confirmed, which counts as promised. Of those it keeps
// checked, the ones dateOnly reports are checked for the requested date
// alone, so held.
func (p plan) narrowed(selected, dateOnly func(OrderItem) bool) plan {
	checked, kept, held := []OrderItem(nil), slices.Clone(p.kept), map[int32]bool{}
	for _, it := range p.checked {
		if !selected(it) {
			kept = append(kept, it)
			continue
		}
		checked, held[it.ItemNo] = append(checked, it), dateOnly(it)
	}
	p.checked, p.kept, p.held = checked, kept, held
	return p
}

// lockMaterials takes, for each material in order, the transaction's
// advisory lock on the material at the plant, so two availability checks
// of it wait for one another and the second counts what the first
// promised (ADR-0008). Each is taken by a statement of its own, in the
// materials' order, so two checks never wait on each other in a cycle;
// an order's row lock, then its customer's credit lock (credit.Check),
// is taken before them by every caller, and nothing that holds one of
// them waits for an order or a customer.
func lockMaterials(ctx context.Context, tx pgx.Tx, plant uuid.UUID, ids []uuid.UUID) error {
	for _, m := range ids {
		if err := database.LockTenant(ctx, tx, "sales.availability", plant.String(), m.String()); err != nil {
			return fmt.Errorf("sales: lock material %s at plant %s: %w", m, plant, err)
		}
	}
	return nil
}

// stockLeft is what is available of each material at the plant, in its
// base unit, as the check counts it down; unknown marks a material of
// which a promise could not be valued (its unit is no longer one of the
// material's), which then has nothing available; receipts are the
// planned receipts counted by each item's day (V445, V253), nil where the
// company counts none, added to what is left for the item asked for
// that day (free).
type stockLeft struct {
	left     map[uuid.UUID]*big.Rat
	unknown  map[uuid.UUID]bool
	receipts *counted
}

// take counts q, in the base unit, out of the material's stock; nil: q
// could not be valued.
func (s stockLeft) take(material uuid.UUID, q *big.Rat) {
	if q == nil {
		s.unknown[material] = true
		return
	}
	s.left[material] = new(big.Rat).Sub(s.left[material], q)
}

// free is what is available of the material for an item asked for
// requested (nil: none), never below zero, as a value of its own: what is
// left of the stock and the receipts due by the item's day (V253). As
// what an item takes is counted out of what is left whatever its day, an
// item never counts a receipt due after its day, nor one another item
// already took.
func (s stockLeft) free(material uuid.UUID, requested *time.Time) *big.Rat {
	q := new(big.Rat).Add(s.left[material], s.receipts.on(material, requested))
	if s.unknown[material] || q.Sign() < 0 {
		return new(big.Rat)
	}
	return q
}

// promisedSQL is what the confirmed orders of the plant ($2) other than
// the one checked ($3) promised of the materials ($1) and have not
// delivered: each standing item's confirmed quantity less what is
// delivered of it; an item delivered as far as it was confirmed promises
// nothing. What an order with a plant has in delivery is inside it.
const promisedSQL = `SELECT i.material_id, i.uom_code, i.confirmed_quantity - i.delivered_quantity AS q
	FROM sales.sales_order_item i JOIN sales.sales_order o ON o.tenant_id = i.tenant_id AND o.id = i.sales_order_id
	WHERE i.material_id = ANY($1) AND i.confirmed_quantity > i.delivered_quantity AND i.removed_in_change IS NULL
		AND o.plant_id = $2 AND o.status = 'confirmed' AND o.id <> $3`

// heldSQL is what outbound deliveries from the plant ($2) hold of the
// materials ($1) for orders that name no plant: their assignments there,
// taken less given back at the goods issue, read only for items something
// is still in delivery of (sales_order_item_in_delivery_held), so a
// plant's delivery history is not read.
const heldSQL = `SELECT i.material_id, i.uom_code, a.quantity
	FROM sales.sales_order_item i
		JOIN sales.delivery_assignment a ON a.tenant_id = i.tenant_id AND a.sales_order_id = i.sales_order_id AND a.order_item_no = i.item_no
		JOIN sales.sales_order o ON o.tenant_id = i.tenant_id AND o.id = i.sales_order_id
	WHERE i.material_id = ANY($1) AND i.in_delivery_quantity > 0 AND a.plant_id = $2 AND o.plant_id IS NULL`

// demand is what promisedSQL and heldSQL find, read in one statement and
// counted out of a stock of nothing, in the base unit at the material's
// factor now.
func demand(ctx context.Context, tx pgx.Tx, o Order, ms map[uuid.UUID]materials.Material) (stockLeft, error) {
	ids := make([]uuid.UUID, 0, len(ms))
	s := stockLeft{left: map[uuid.UUID]*big.Rat{}, unknown: map[uuid.UUID]bool{}}
	for id := range ms {
		ids, s.left[id] = append(ids, id), new(big.Rat)
	}
	type open struct {
		Material uuid.UUID
		Unit     string
		Quantity string
	}
	rows, _ := tx.Query(ctx, `SELECT material_id, uom_code, trim_scale(sum(q))::text FROM (`+promisedSQL+` UNION ALL `+heldSQL+`) promised
		GROUP BY material_id, uom_code HAVING sum(q) > 0 ORDER BY material_id, uom_code`, ids, *o.PlantID, o.ID)
	opens, err := pgx.CollectRows(rows, pgx.RowToStructByPos[open])
	if err != nil {
		return stockLeft{}, fmt.Errorf("sales: what is promised at plant %s: %w", *o.PlantID, err)
	}
	for _, d := range opens {
		s.take(d.Material, inBase(ms[d.Material], money.ParseRat(d.Quantity), d.Unit))
	}
	return s, nil
}

// addStock adds what the plant holds of the materials to what is
// available of them.
func (e *Endpoints) addStock(ctx context.Context, plant uuid.UUID, ids []uuid.UUID, s stockLeft) error {
	held, err := e.Stock.PlantStock(ctx, plant, ids)
	if err != nil {
		return fmt.Errorf("sales: stock at plant %s: %w", plant, err)
	}
	for id, q := range held {
		s.left[id].Add(s.left[id], money.ParseRat(q))
	}
	return nil
}

// inBase is q of unit in the material's base unit at its factor now; nil
// when the unit is no longer one of the material's.
func inBase(m materials.Material, q *big.Rat, unit string) *big.Rat {
	f, err := m.Factor(unit)
	if err != nil {
		return nil
	}
	return q.Mul(q, f)
}

// promisedOpen is what the item promised with its confirmed quantity and
// has not delivered, in the material's base unit (nil: it cannot be
// valued); nothing for one delivered as far as it was confirmed.
func promisedOpen(m materials.Material, confirmed *big.Rat, it OrderItem) *big.Rat {
	open := new(big.Rat).Sub(confirmed, money.ParseRat(it.Delivered))
	if open.Sign() <= 0 {
		return new(big.Rat)
	}
	return inBase(m, open, it.Unit)
}

// allocate counts what the kept items promised out of what is available,
// then confirms the checked ones of the order o in item order (confirm),
// each with its material's lead time, if it has one, for the day the item
// is asked for (V253: its own, else the order's; nil for none).
func (s stockLeft) allocate(p plan, leads leadDays, o Order) []promise {
	for _, it := range p.kept {
		if it.Confirmed != nil {
			s.take(*it.MaterialID, promisedOpen(p.materials[*it.MaterialID], money.ParseRat(*it.Confirmed), it))
		}
	}
	out := make([]promise, len(p.checked))
	for i, it := range p.checked {
		requested := o.requestedOf(it)
		lt, ok := leads.of(it, requested)
		out[i] = s.confirm(it, p.materials[*it.MaterialID], lt, ok, p.held[it.ItemNo], requested)
	}
	return out
}

// confirm confirms the item as far as the material is available, in the
// item's unit and rounded down to its decimals, and at most its quantity;
// all of it when the material has a lead time (hasLead) that the order's
// date reaches, or that its company confirms on a later day (S2j3), what
// the stock does not reach resting on the lead time. An item checked again
// for its requested date alone (held, S2j4) is confirmed again by redated;
// any other, at its confirmation or when a change adds it or changes its
// quantity, keeps what it had promised up to its quantity, each schedule
// line on its day, and has only the rest checked (keptPromise, rest;
// product owner 2026-11-30), its part on the lead time later only while
// its day is after the item's requested delivery date (requested, its
// own or its order's, nil for none), as its schedule lines read it. In a
// unit that is no longer the material's nothing more is promised. What it promises, on the lead time
// too, is counted out of what is available, so later items take no stock
// it was promised.
func (s stockLeft) confirm(it OrderItem, m materials.Material, lt leadTime, hasLead, held bool, requested *time.Time) promise {
	quantity := money.ParseRat(it.Quantity)
	p := promise{item: it, material: *it.MaterialID, before: it.Confirmed, receipts: s.receipts.detail(m, requested)}
	if hasLead {
		p.leadDays = &lt.days
	}
	f, err := m.Factor(it.Unit)
	p.unvalued = err != nil
	var reach *big.Rat // what the stock reaches, with what is delivered; not known (nil) in a unit the material lacks
	if !p.unvalued {
		reach = new(big.Rat).Add(money.ParseRat(it.Delivered), money.FloorQuantity(new(big.Rat).Quo(s.free(*it.MaterialID, requested), f)))
	}
	var confirmed *big.Rat
	if held {
		confirmed, p.lead = redated(it, quantity, reach, lt, hasLead)
	} else {
		kept, part := keptPromise(it, quantity, reach, requested)
		confirmed, p.lead = rest(kept, quantity, reach, part, lt, lt.decides(hasLead, reach != nil))
	}
	p.confirmed = money.PlainQuantity(confirmed)
	s.take(*it.MaterialID, promisedOpen(m, confirmed, it))
	return p
}

// redated confirms an item checked again for its requested date alone
// (S2j4) as far as the stock reaches (reach, nil: not known), keeping at
// least what it had confirmed; all of it when the lead time decides,
// what the stock does not reach resting on the lead time (onLead). Its
// part on the lead time keeps its day while that day is sooner than the
// lead time's end and the part does not grow (leadTime.held).
func redated(it OrderItem, quantity, reach *big.Rat, lt leadTime, hasLead bool) (*big.Rat, *LeadPart) {
	kept := new(big.Rat)
	if it.Confirmed != nil {
		kept = money.MinRat(money.ParseRat(*it.Confirmed), quantity)
	}
	valued := reach != nil
	if !valued {
		reach = kept
	} else if hasLead {
		lt = lt.held(it, new(big.Rat).Sub(quantity, reach))
	}
	confirmed := money.MaxRat(kept, money.MinRat(quantity, reach))
	full := lt.decides(hasLead, valued)
	if full {
		confirmed = quantity
	}
	beyond := confirmed // in a unit the material lacks, all of it may rest on the lead time
	if valued {
		beyond = money.MaxRat(new(big.Rat), new(big.Rat).Sub(confirmed, reach))
	}
	return confirmed, onLead(it, beyond, full, lt)
}

// writePromises writes the checked items' confirmed quantities with the
// part of each that rests on the lead time and whether it is confirmed
// for its later day (S2j3), of which availability has at least one.
func writePromises(ctx context.Context, tx pgx.Tx, o Order, ps []promise) error {
	nos, quantities, leads, ends := make([]int32, len(ps)), make([]string, len(ps)), make([]*string, len(ps)), make([]*time.Time, len(ps))
	later := make([]bool, len(ps))
	for i, p := range ps {
		nos[i], quantities[i] = p.item.ItemNo, p.confirmed
		if p.lead != nil {
			leads[i], ends[i], later[i] = &p.lead.Quantity, &p.lead.Date, p.lead.Later
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE sales.sales_order_item t SET confirmed_quantity = x.q::numeric, lead_time_quantity = x.l::numeric,
			lead_time_date = x.d, lead_time_later = x.later
		FROM unnest($2::int[], $3::text[], $4::text[], $5::date[], $6::boolean[]) AS x(n, q, l, d, later) WHERE t.sales_order_id = $1 AND t.item_no = x.n`,
		o.ID, nos, quantities, leads, ends, later); err != nil {
		return fmt.Errorf("sales: confirmed quantities of sales order %s: %w", o.DocumentNumber, err)
	}
	return nil
}
