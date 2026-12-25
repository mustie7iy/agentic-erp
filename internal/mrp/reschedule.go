package mrp

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Rescheduling proposals (V462; ADR-0084 As built V462; SAP MD04's
// exception messages to bring a receipt forward or postpone it and its
// tolerance value for postponing, from memory): for each open receipt of
// a planned material that carries a date of its own, a purchase order
// item or a requisition a person took over, the run finds the day the
// plant first needs it and proposes moving it there: forward when it is
// due after the first day the stock and the receipts before it do not
// cover the demand, out when it is due before the first day they no
// longer hold the plant at its reorder point by more than the plan's
// tolerance. The two days differ on purpose: a buyer chases an order only
// for demand that would go unserved, and is told to push one out only as
// far as the reorder point allows, so no proposal has the plant run below
// the level it replenishes to. A receipt nothing needs gets no proposal
// (cancelling an order is the buyer's decision, Later), nor does a stock
// transport order or a requisition without a day: there is no date to
// move. Proposals inform; the run changes no document.

// MaxPushOutDays is the longest push-out tolerance, in days, as a lead
// time's (MaxLeadDays).
const MaxPushOutDays = MaxLeadDays

// checkPushOutDays checks a push-out tolerance a plan is given, nil for
// none: one to MaxPushOutDays days (422 mrp.invalid_push_out_tolerance).
// The contract bounds it too; this answers the context's other callers.
func checkPushOutDays(days *int32) error {
	if days != nil && (*days < 1 || *days > MaxPushOutDays) {
		return problem.Invalid("mrp.invalid_push_out_tolerance", "push_out_tolerance_days", fmt.Sprintf("1 to %d days", MaxPushOutDays))
	}
	return nil
}

// withPushOut is a plan's audit detail with its push-out tolerance when
// it has one: a plan without one is recorded as before.
func withPushOut(detail map[string]any, days *int32) map[string]any {
	if days != nil {
		detail["push_out_tolerance_days"] = *days
	}
	return detail
}

// Rescheduling actions.
const (
	BringForward = "bring_forward"
	PushOut      = "push_out"
)

// Reschedule is a run's proposal to move an open receipt: the document
// (Receipt), what it still brings in the line's unit as a plain decimal,
// the day it is due now, the day proposed and the kind of the requirement
// due that day that sets it.
type Reschedule struct {
	Action      string
	Receipt     Source
	Quantity    string
	Present     time.Time
	Proposed    time.Time
	Requirement string
}

// receipt is an open receipt of a timeline: its document, what it brings,
// the day it is due and the day the run counts it on.
type receipt struct {
	src      Source
	quantity *big.Rat
	due, day time.Time
}

// need is the day a receipt is first needed and the kind of the demand
// due then.
type need struct {
	day  time.Time
	kind string
}

// received are a timeline's receipts in its order, a document's
// quantities due on one day together (a requisition's items of the
// material): a receipt without a document stays one of its own.
func received(events []event) []receipt {
	var out []receipt
	at := map[Source]int{}
	for _, x := range events {
		if !x.receipt {
			continue
		}
		if i, ok := at[x.src]; ok && x.src.Kind != "" {
			out[i].quantity = new(big.Rat).Add(out[i].quantity, x.quantity)
			continue
		}
		at[x.src] = len(out)
		out = append(out, receipt{src: x.src, quantity: x.quantity, due: x.due, day: x.day})
	}
	return out
}

// needs is the day each of the receipts is first needed to keep the
// projection at the floor, nil for one never needed: the stock less the
// timeline's demand day by day, the receipts held back and taken one
// after the other, in their order, each on the day the stock and the
// receipts taken before it fall below the floor.
func needs(stock, floor *big.Rat, receipts []receipt, events []event) []*need {
	out := make([]*need, len(receipts))
	projected, next := new(big.Rat).Set(stock), 0
	for _, x := range events {
		if x.receipt {
			continue
		}
		projected.Sub(projected, x.quantity)
		for ; projected.Cmp(floor) < 0 && next < len(receipts); next++ {
			out[next] = &need{day: x.day, kind: x.src.Kind}
			projected.Add(projected, receipts[next].quantity)
		}
	}
	return out
}

// reschedule proposes moving a material's dated receipts to the days
// they are needed, in the timeline's order: one due after the day the
// demand needs it forward to that day, else one due more than the
// tolerance (in calendar days; nil: none) before the day the reorder
// point needs it out to that day. A receipt that brings less than a
// quantity's last decimal proposes nothing.
func reschedule(stock, reorderPoint *big.Rat, events []event, tolerance *int32) []Reschedule {
	receipts := received(events)
	cover, hold := needs(stock, new(big.Rat), receipts, events), needs(stock, reorderPoint, receipts, events)
	days := 0
	if tolerance != nil {
		days = int(*tolerance)
	}
	var out []Reschedule
	for i, r := range receipts {
		quantity := money.FloorQuantity(r.quantity)
		if r.src.Kind == "" || quantity.Sign() == 0 {
			continue
		}
		p := Reschedule{Receipt: r.src, Quantity: money.PlainQuantity(quantity), Present: r.due}
		switch {
		case cover[i] != nil && cover[i].day.Before(r.day):
			p.Action, p.Proposed, p.Requirement = BringForward, cover[i].day, cover[i].kind
		case hold[i] != nil && hold[i].day.After(r.day.AddDate(0, 0, days)):
			p.Action, p.Proposed, p.Requirement = PushOut, hold[i].day, hold[i].kind
		default:
			continue
		}
		out = append(out, p)
	}
	return out
}

// writeRescheduling writes the lines' rescheduling proposals, numbered
// from 1 within their line in the order the run proposed them.
func writeRescheduling(ctx context.Context, tx pgx.Tx, p reqctx.Principal, w work) error {
	var mats, docs []uuid.UUID
	var nos []int32
	var items []*int32
	var actions, kinds, numbers, quantities, requirements []string
	var present, proposed []time.Time
	for _, l := range w.lines {
		for i, x := range l.Rescheduling {
			mats, docs, nos = append(mats, l.MaterialID), append(docs, x.Receipt.ID), append(nos, int32(i+1)) // a line's open receipts, far below 2^31
			actions, kinds, numbers = append(actions, x.Action), append(kinds, x.Receipt.Kind), append(numbers, x.Receipt.Number)
			quantities, requirements = append(quantities, x.Quantity), append(requirements, x.Requirement)
			present, proposed, items = append(present, x.Present), append(proposed, x.Proposed), append(items, x.Receipt.item())
		}
	}
	if len(mats) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO mrp.run_line_reschedule (tenant_id, run_id, material_id, proposal_no, action, receipt_kind, document_id,
			document_number, item_no, quantity, present_date, proposed_date, requirement_kind)
		SELECT $1, $2, m, n, a, k, d, dn, i, q::numeric, pr, po, rk
		FROM unnest($3::uuid[], $4::int[], $5::text[], $6::text[], $7::uuid[], $8::text[], $9::int[], $10::text[], $11::date[], $12::date[], $13::text[])
			AS t(m, n, a, k, d, dn, i, q, pr, po, rk)`,
		p.TenantID, w.run.ID, mats, nos, actions, kinds, docs, numbers, items, quantities, present, proposed, requirements)
	return errs.Wrapf(err, "mrp: rescheduling proposals of planning run %s", w.run.ID)
}

// reschedulingSQL is a line's (l) rescheduling proposals in their order
// as a JSON array of Reschedule, empty for none: a date as the instant
// its day begins, which a time.Time decodes.
const reschedulingSQL = `coalesce((SELECT json_agg(json_build_object('Action', x.action, 'Quantity', trim_scale(x.quantity)::text,
		'Present', to_char(x.present_date, 'YYYY-MM-DD"T00:00:00Z"'), 'Proposed', to_char(x.proposed_date, 'YYYY-MM-DD"T00:00:00Z"'),
		'Requirement', x.requirement_kind, 'Receipt', json_build_object('Kind', x.receipt_kind, 'ID', x.document_id,
			'Number', x.document_number, 'ItemNo', coalesce(x.item_no, 0))) ORDER BY x.proposal_no)
	FROM mrp.run_line_reschedule x WHERE x.tenant_id = l.tenant_id AND x.run_id = l.run_id AND x.material_id = l.material_id), '[]')`

// item is a purchase order's item number, nil for a requisition's
// source.
func (s Source) item() *int32 {
	if s.Kind != PurchaseOrder {
		return nil
	}
	return &s.ItemNo
}
