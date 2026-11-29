package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// datedPlan is a plan of the scene by the procedure with its period lot
// date, at reorder point 50.
func (s mrpScene) datedPlan(procedure, lotDate string) stmt {
	return step(`INSERT INTO mrp.material_plan (tenant_id, id, legal_entity_id, plant_id, material_id, mrp_type, reorder_point, account_id, lot_size,
			fixed_lot_size, maximum_stock_level, period_lot_date, created_by, updated_by)
		VALUES ($1, $2, gen_random_uuid(), $3, $4, 'reorder_point', 50, gen_random_uuid(), $5, CASE WHEN $5 = 'fixed' THEN 70 END,
			CASE WHEN $5 = 'replenish_to_maximum' THEN 90 END, $6, $1, $1)`, s.tenant, s.plan, s.plant, s.material, procedure, lotDate)
}

// datedLine is a line of the scene's run, 30 short in one lot by the
// procedure, with its period lot date (nil for none).
func (s mrpScene) datedLine(procedure string, lotDate any) stmt {
	return step(`INSERT INTO mrp.run_line (tenant_id, run_id, material_id, uom_code, reorder_point, demand, stock, receipts, shortage, requisition_id,
			requisition_number, lot_size, proposed, lots, period_lot_date)
		VALUES ($1, $2, $3, 'EA', 50, 40, 10, 0, 30, $4, 'PR1', $5, 30, 1, $6)`, s.tenant, s.run, s.material, s.requisition, procedure, lotDate)
}

// TestMRPPeriodLotDate (migration 000512; ADR-0084 As built, a period
// lot's date): a plan dates its period lots by the first requirement
// date, the default, or the period's start, the latter with a period
// procedure alone; a run line names either with a period procedure, or
// none.
func TestMRPPeriodLotDate(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(s mrpScene) []stmt
		want string // empty: allowed
	}{
		{"a plan by default", func(s mrpScene) []stmt { return []stmt{s.lotPlan("lot_for_lot", nil, nil, nil, nil, nil)} }, ""},
		{"a weekly plan at the period's start", func(s mrpScene) []stmt { return []stmt{s.datedPlan("weekly", "period_start")} }, ""},
		{"a daily plan at the period's start", func(s mrpScene) []stmt { return []stmt{s.datedPlan("daily", "period_start")} }, ""},
		{"a monthly plan at the period's start", func(s mrpScene) []stmt { return []stmt{s.datedPlan("monthly", "period_start")} }, ""},
		{"a weekly plan by the first requirement date", func(s mrpScene) []stmt { return []stmt{s.datedPlan("weekly", "first_requirement")} }, ""},
		{"a fixed plan by the first requirement date", func(s mrpScene) []stmt { return []stmt{s.datedPlan("fixed", "first_requirement")} }, ""},
		{"a lot for lot plan at the period's start", func(s mrpScene) []stmt { return []stmt{s.datedPlan("lot_for_lot", "period_start")} },
			"material_plan_period_lot_date_fields"},
		{"a fixed plan at the period's start", func(s mrpScene) []stmt { return []stmt{s.datedPlan("fixed", "period_start")} },
			"material_plan_period_lot_date_fields"},
		{"a plan to the maximum at the period's start", func(s mrpScene) []stmt {
			return []stmt{s.datedPlan("replenish_to_maximum", "period_start")}
		}, "material_plan_period_lot_date_fields"},
		{"a plan at the period's end", func(s mrpScene) []stmt { return []stmt{s.datedPlan("weekly", "period_end")} },
			"material_plan_period_lot_date_check"},
		{"a plan of no period lot date", func(s mrpScene) []stmt { return []stmt{s.datedPlan("weekly", "")} }, "material_plan_period_lot_date_check"},
		{"a plan moved off a period procedure at its start", func(s mrpScene) []stmt {
			return []stmt{s.datedPlan("weekly", "period_start"), step(`UPDATE mrp.material_plan SET lot_size = 'lot_for_lot', version = version + 1`)}
		}, "material_plan_period_lot_date_fields"},
		{"a weekly line at the period's start", func(s mrpScene) []stmt { return []stmt{s.queued(), s.datedLine("weekly", "period_start")} }, ""},
		{"a monthly line by the first requirement date", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.datedLine("monthly", "first_requirement")}
		}, ""},
		{"a weekly line naming none", func(s mrpScene) []stmt { return []stmt{s.queued(), s.datedLine("weekly", nil)} }, ""},
		{"a lot for lot line naming none", func(s mrpScene) []stmt { return []stmt{s.queued(), s.datedLine("lot_for_lot", nil)} }, ""},
		{"a lot for lot line naming one", func(s mrpScene) []stmt { return []stmt{s.queued(), s.datedLine("lot_for_lot", "first_requirement")} },
			"run_line_period_lot_date_fields"},
		{"a weekly line at the period's end", func(s mrpScene) []stmt { return []stmt{s.queued(), s.datedLine("weekly", "period_end")} },
			"run_line_period_lot_date_check"},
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

// TestMRPPeriodLotDateDefault (migration 000512): a plan written without
// a period lot date, as the release before writes one, is dated by its
// first requirement dates.
func TestMRPPeriodLotDateDefault(t *testing.T) {
	need(t)
	s := mrpScene{tenant: id(), plan: id(), plant: id(), material: id(), run: id(), requisition: id()}
	var got string
	err := asApp(t, s.tenant, func(tx pgx.Tx) error {
		if err := all(tx, s.lotPlan("weekly", nil, nil, nil, nil, nil)); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(), `SELECT period_lot_date FROM mrp.material_plan WHERE id = $1`, s.plan).Scan(&got)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "first_requirement" {
		t.Errorf("got %s, want first_requirement", got)
	}
}

// TestMRPPeriodLotDateDownRefused (migration 000512): the down refuses,
// rather than drops, lots dated at their period's start, which the
// previous version cannot hold: a plan or a run line so dated (06 §6.4).
func TestMRPPeriodLotDateDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000512_mrp_period_lot_date").Down
	for name, rows := range map[string]func(s mrpScene) []stmt{
		"a weekly plan at the period's start": func(s mrpScene) []stmt { return []stmt{s.datedPlan("weekly", "period_start")} },
		"a weekly line at the period's start": func(s mrpScene) []stmt { return []stmt{s.queued(), s.datedLine("weekly", "period_start")} },
	} {
		t.Run(name, func(t *testing.T) {
			s := mrpScene{tenant: id(), plan: id(), plant: id(), material: id(), run: id(), requisition: id()}
			downRefused(t, down, s.tenant, rows(s), "period lots dated at their period's start exist")
		})
	}
}
