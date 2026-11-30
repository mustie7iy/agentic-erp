package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// deliveryPlant is a material of the scene at its plant with the planned
// delivery time in days (nil for none; S2l2, migration 000525).
func (s mrpScene) deliveryPlant(days any) []stmt {
	return []stmt{
		step(`INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group,
			status, created_by, updated_by) VALUES ($1, $2, 'MA1', $1, 'Bracket', 'EA', 'trading_good', 'B', 'active', $1, $1)`, s.tenant, s.material),
		step(`INSERT INTO materials.plant_data (tenant_id, material_id, plant_id, legal_entity_id, created_by, planned_delivery_days)
			VALUES ($1, $2, $3, $1, $1, $4)`, s.tenant, s.material, s.plant, days),
	}
}

// deliveryLine is a line of the scene's run, weekly, 30 short in two lots
// of 15 when proposed (nil: nothing proposed), with its planned delivery
// days, order-by day and late quantity, each nil for none.
func (s mrpScene) deliveryLine(proposed bool, days, orderBy, late any) stmt {
	var req, number, lots any
	shortage := "0"
	if proposed {
		req, number, lots, shortage = s.requisition, "PR1", 2, "30"
	}
	return step(`INSERT INTO mrp.run_line (tenant_id, run_id, material_id, uom_code, reorder_point, demand, stock, receipts, shortage, requisition_id,
			requisition_number, lot_size, proposed, lots, planned_delivery_days, order_by, proposed_late)
		VALUES ($1, $2, $3, 'EA', 50, 40, 10, 0, $4::numeric, $5, $6, 'weekly', $4::numeric, $7, $8, $9::date, $10::numeric)`,
		s.tenant, s.run, s.material, shortage, req, number, lots, days, orderBy, late)
}

// deliveryLot is the scene's line's lot needed by 2026-12-07 with its
// order-by day (nil for none).
func (s mrpScene) deliveryLot(no int, orderBy any) stmt {
	return step(`INSERT INTO mrp.run_line_lot (tenant_id, run_id, material_id, lot_no, quantity, needed_by, order_by)
		VALUES ($1, $2, $3, $4, 15, '2026-12-07', $5::date)`, s.tenant, s.run, s.material, no, orderBy)
}

// TestPlannedDeliveryRules (S2l2, migration 000525; ADR-0084 As built
// S2l2): a plant's planned delivery time is 1 to 999 days or none; a run
// line names its days, an order-by day exactly when it proposed with
// them, and a late quantity only with an order-by day, more than nothing
// and no more than it proposed; a lot's order-by day is not after the day
// it is needed by, and it has one exactly when its line names the days.
func TestPlannedDeliveryRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(s mrpScene) []stmt
		want string // empty: allowed
	}{
		{"a plant without one", func(s mrpScene) []stmt { return s.deliveryPlant(nil) }, ""},
		{"a plant of one day", func(s mrpScene) []stmt { return s.deliveryPlant(1) }, ""},
		{"a plant of 999 days", func(s mrpScene) []stmt { return s.deliveryPlant(999) }, ""},
		{"a plant of none", func(s mrpScene) []stmt { return s.deliveryPlant(0) }, "plant_data_planned_delivery_days_check"},
		{"a plant of 1000 days", func(s mrpScene) []stmt { return s.deliveryPlant(1000) }, "plant_data_planned_delivery_days_check"},
		{"a plant's days changed and removed", func(s mrpScene) []stmt {
			return append(s.deliveryPlant(nil), step(`UPDATE materials.plant_data SET planned_delivery_days = 8`),
				step(`UPDATE materials.plant_data SET planned_delivery_days = NULL`))
		}, ""},
		{"a line dated back", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(true, 10, "2026-11-30", "15")} }, ""},
		{"a line dated back in time", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(true, 10, "2026-12-03", nil)} }, ""},
		{"a line as before", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(true, nil, nil, nil)} }, ""},
		{"a line proposing nothing with the days", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(false, 10, nil, nil)} }, ""},
		{"a line of 1000 days", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(true, 1000, "2026-11-30", nil)} },
			"run_line_planned_delivery_days_check"},
		{"a line proposing without its order-by day", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(true, 10, nil, nil)} },
			"run_line_order_by"},
		{"an order-by day without the days", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(true, nil, "2026-11-30", nil)} },
			"run_line_order_by"},
		{"an order-by day proposing nothing", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(false, 10, "2026-11-30", nil)} },
			"run_line_order_by"},
		{"late without an order-by day", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(true, nil, nil, "15")} },
			"run_line_proposed_late"},
		{"late more than proposed", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(true, 10, "2026-11-30", "31")} },
			"run_line_proposed_late"},
		{"late nothing", func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(true, 10, "2026-11-30", "0")} },
			"run_line_proposed_late"},
		{"a lot dated back", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.deliveryLine(true, 10, "2026-11-30", nil), s.deliveryLot(1, "2026-11-27")}
		}, ""},
		{"a lot ordered on its day", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.deliveryLine(true, 10, "2026-11-30", nil), s.deliveryLot(1, "2026-12-07")}
		}, ""},
		{"a lot of a line as before", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.deliveryLine(true, nil, nil, nil), s.deliveryLot(1, nil)}
		}, ""},
		{"a lot ordered after its day", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.deliveryLine(true, 10, "2026-11-30", nil), s.deliveryLot(1, "2026-12-08")}
		}, "run_line_lot_order_by"},
		{"a lot not dated back on a line that is", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.deliveryLine(true, 10, "2026-11-30", nil), s.deliveryLot(1, nil)}
		}, "dated back by its planned delivery time when it has one"},
		{"a lot dated back on a line that is not", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.deliveryLine(true, nil, nil, nil), s.deliveryLot(1, "2026-11-27")}
		}, "dated back by its planned delivery time when it has one"},
		{"a lot beyond the line's", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.deliveryLine(true, 10, "2026-11-30", nil), s.deliveryLot(3, "2026-11-27")}
		}, "dated back by its planned delivery time when it has one"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := mrpScene{tenant: id(), plan: id(), plant: id(), material: id(), run: id(), requisition: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestPlannedDeliveryDownRefused (migration 000525): the down refuses,
// rather than drops, planned delivery times, which the previous version
// cannot hold: a plant's or a run line's (06 §6.4), reading every
// tenant's rows.
func TestPlannedDeliveryDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000525_planned_delivery_time").Down
	for name, rows := range map[string]func(s mrpScene) []stmt{
		"a plant's":    func(s mrpScene) []stmt { return s.deliveryPlant(5) },
		"a run line's": func(s mrpScene) []stmt { return []stmt{s.queued(), s.deliveryLine(false, 5, nil, nil)} },
		"a dated lot's": func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.deliveryLine(true, 5, "2026-11-30", nil), s.deliveryLot(1, "2026-12-02")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := mrpScene{tenant: id(), plan: id(), plant: id(), material: id(), run: id(), requisition: id()}
			downRefused(t, down, s.tenant, rows(s), "planned delivery times exist")
		})
	}
}
