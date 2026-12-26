package mrp

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The approved S&OP plan as demand (ADR-0084 As built, the S&OP plan as
// demand; product owner 2026-11-30; SAP's planned independent requirements
// consumed by customer requirements, strategy 40, from memory, for the SAP
// specialist). A run started with it names, as it is queued, its company's
// S&OP plan version fixed last (fixed by a planner or approved: the
// approved consensus), and counts what that version gives each planned
// material at the plant as demand beside the orders:
//
//   - The split: a line's consensus is of a material group and unit in a
//     month for the company, so it is split over the group's materials and
//     plants by the forecast the review counted of each (sop_plan_split),
//     evenly where the line's forecast is nothing, and rounded up to six
//     decimals in the material's base unit, so a plan's quantity is never
//     planned short.
//   - The months: those not ended on the run's day, each due on its first
//     day in the plan's horizon or the run's day when that is later (a
//     period lot's day at its period's start, As built, a period lot's
//     date): the earlier ones are past, what they did not sell is no need.
//   - Consumption, within the month and never below nothing: the confirmed
//     sales orders and the intercompany orders the plant supplies due in
//     the month consume it (an overdue order on the run's day; one due
//     before the plan's first day in its first month, as the review counted
//     it into the forecast), and so, in the month of the run's day, do the
//     plant's goods issues of the material since the month's first day in
//     the horizon, which the forecast is of (inventory's PlantIssues), so
//     what was sold and shipped is not counted twice. Orders beyond the
//     month's plan, and stock transport orders, which the forecast does not
//     hold, are demand as before.
//
// A finished run keeps the version it read and its quantities on its
// lines, whatever is fixed later; fixed versions do not change.

// sopRef is the S&OP plan version a run reads.
type sopRef struct {
	ID     uuid.UUID
	Number int32
}

// id is the version's id, nil for none.
func (s *sopRef) id() *uuid.UUID {
	if s == nil {
		return nil
	}
	return &s.ID
}

// number is the version's number, nil for none.
func (s *sopRef) number() *int32 {
	if s == nil {
		return nil
	}
	return &s.Number
}

// approvedPlan is the company's S&OP plan version fixed last, nil for
// none; one whose review kept no split by material and plant (reviewed
// before this release) cannot be split (409 mrp.sop_plan_not_split).
func approvedPlan(ctx context.Context, tx pgx.Tx, le tenancy.Entity) (*sopRef, error) {
	var ref sopRef
	var split bool
	err := tx.QueryRow(ctx, `SELECT s.id, s.number, EXISTS (SELECT FROM mrp.sop_plan_split x WHERE x.tenant_id = s.tenant_id AND x.plan_id = s.id)
		FROM mrp.sop_plan s WHERE s.legal_entity_id = $1 AND s.status = 'fixed' ORDER BY s.fixed_at DESC, s.number DESC LIMIT 1`, le.ID).
		Scan(&ref.ID, &ref.Number, &split)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("mrp: approved S&OP plan of company %s: %w", le.Code, err)
	case !split:
		return nil, problem.Conflict("mrp.sop_plan_not_split", fmt.Sprintf("Company %s's approved S&OP plan %d was reviewed before reviews kept "+
			"their forecast by material and plant, so it cannot be split into the plant's demand; start a new review and fix it "+
			"(POST /v1/sop-plans).", le.Code, ref.Number))
	}
	return &ref, nil
}

// planMonth is what the plan gives a material at the run's plant in a
// month: its days in the plan's horizon, and its quantity in the
// material's base unit.
type planMonth struct {
	first, last time.Time
	quantity    *big.Rat
}

// planCount is what the plan gave a material in the months a run counted
// and what of it the run counted as demand.
type planCount struct{ quantity, demand *big.Rat }

// readPlan reads what the run's plan gives each planned material at the
// plant in the months not ended on the run's day, in month order (the
// split's rule, above); nothing for a run that reads no plan.
func (w *work) readPlan(ctx context.Context, tx pgx.Tx) error {
	if w.run.SopPlanID == nil {
		return nil
	}
	rows, _ := tx.Query(ctx, `SELECT s.material_id, s.uom_code, l.first_day, l.last_day, trim_scale(l.consensus)::text,
			trim_scale(s.forecast)::text, trim_scale(g.forecast)::text, g.splits
		FROM mrp.sop_plan_split s
		JOIN mrp.sop_plan_line l ON l.tenant_id = s.tenant_id AND l.plan_id = s.plan_id AND l.material_group = s.material_group
			AND l.uom_code = s.uom_code AND l.month = s.month
		CROSS JOIN LATERAL (SELECT sum(x.forecast) AS forecast, count(*) AS splits FROM mrp.sop_plan_split x
			WHERE x.tenant_id = s.tenant_id AND x.plan_id = s.plan_id AND x.material_group = s.material_group AND x.uom_code = s.uom_code
				AND x.month = s.month) g
		WHERE s.plan_id = $1 AND s.plant_id = $2 AND s.material_id = ANY($3) AND l.last_day >= $4
		ORDER BY s.material_id, s.month`, *w.run.SopPlanID, w.run.PlantID, w.ids, w.day)
	var material uuid.UUID
	var m planMonth
	var unit, consensus, forecast, total string
	var splits int64
	w.plan = map[uuid.UUID][]planMonth{}
	_, err := pgx.ForEachRow(rows, []any{&material, &unit, &m.first, &m.last, &consensus, &forecast, &total, &splits}, func() error {
		share := new(big.Rat).SetFrac64(1, splits) // a line's forecast of nothing: split evenly
		if t := money.ParseRat(total); t.Sign() > 0 {
			share.Quo(money.ParseRat(forecast), t)
		}
		q, err := w.inBase(Open{MaterialID: material, Unit: unit, Quantity: consensus})
		if err != nil {
			return err
		}
		m.quantity = money.CeilQuantity(q.Mul(q, share))
		w.plan[material] = append(w.plan[material], m)
		return nil
	})
	return errs.Wrapf(err, "mrp: S&OP plan %d at plant %s", *w.run.SopPlanNumber, w.plant.Code)
}

// monthOf is the index of the month a day falls in: the first month for a
// day before it, -1 for one after the last.
func monthOf(months []planMonth, day time.Time) int {
	for i, m := range months {
		if !day.After(m.last) {
			return i
		}
	}
	return -1
}

// issuedThisMonth reads the plant's goods issues of the planned materials
// since the first day in the plan's horizon of the month the run's day
// falls in, nil when the run's day is in none of the plan's months.
func (e *Endpoints) issuedThisMonth(ctx context.Context, w *work) (map[uuid.UUID]string, error) {
	// Every line of a version holds the same months, the plan's horizon
	// (sop_plan_horizon: a line's first_day..last_day is its month's days in
	// the horizon), and readPlan reads them all from the same day on, so any
	// material with months gives the same month of the run's day and the
	// same first day; the first one in the run's order is taken.
	for _, id := range w.ids {
		months := w.plan[id]
		if len(months) == 0 {
			continue
		}
		i := monthOf(months, w.day)
		if i < 0 || w.day.Before(months[i].first) {
			return nil, nil
		}
		issued, err := e.Supply.Issues(ctx, w.run.PlantID, w.ids, months[i].first, w.day)
		if err != nil {
			return nil, fmt.Errorf("mrp: goods issues at plant %s: %w", w.plant.Code, err)
		}
		return issued, nil
	}
	return nil, nil
}

// consumed is what consumes each of a material's plan months: the orders
// due in it (each on its day as the run counts it, not before the run's
// day) and, in the month of the run's day, the goods issued since its
// first day in the horizon, never less than nothing.
func consumed(months []planMonth, orders []dated, day time.Time, issued *big.Rat) []*big.Rat {
	out := zeros(len(months))
	for _, o := range orders {
		if i := monthOf(months, notBefore(o.day, day)); i >= 0 {
			out[i].Add(out[i], o.quantity)
		}
	}
	if i := monthOf(months, day); i >= 0 && !day.Before(months[i].first) && issued.Sign() > 0 {
		out[i].Add(out[i], issued)
	}
	return out
}

// planDemand adds to each planned material's demand what its plan months
// leave after their consumption, each month due on its first day in the
// horizon (the run's day when that is later), and keeps per material what
// the plan gave and what of it is demand; nothing for a run that reads no
// plan.
func (e *Endpoints) planDemand(ctx context.Context, w *work, c *counts, orders map[uuid.UUID][]dated) error {
	if w.run.SopPlanID == nil {
		return nil
	}
	issued, err := e.issuedThisMonth(ctx, w)
	if err != nil {
		return err
	}
	c.plan = map[uuid.UUID]planCount{}
	for _, id := range w.ids {
		months := w.plan[id]
		used := consumed(months, orders[id], w.day, orZero(money.ParseRat(issued[id])))
		p := planCount{quantity: new(big.Rat), demand: new(big.Rat)}
		for i, m := range months {
			p.quantity.Add(p.quantity, m.quantity)
			if rest := new(big.Rat).Sub(m.quantity, used[i]); rest.Sign() > 0 {
				p.demand.Add(p.demand, rest)
				c.due[id] = append(c.due[id], dated{day: notBefore(m.first, w.day), quantity: rest, src: Source{Kind: FromSopPlan}})
			}
		}
		c.demand[id] = new(big.Rat).Add(orZero(c.demand[id]), p.demand)
		c.plan[id] = p
	}
	return nil
}
