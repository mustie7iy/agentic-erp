package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// The S&OP plan as a run's demand (migration 000540; ADR-0084 As built,
// the S&OP plan as demand): a version's splits by material and plant, a
// run naming the version it reads, and the plan's quantities on its lines.

// split is a split of the scene's November line of the group in the unit,
// with the forecast.
func (s sopScene) split(group, unit, forecast string) stmt {
	return step(`INSERT INTO mrp.sop_plan_split (tenant_id, plan_id, material_group, uom_code, month, plant_id, material_id, forecast)
		VALUES ($1, $2, $3, $4, '2026-11-01', gen_random_uuid(), gen_random_uuid(), $5::numeric)`, s.tenant, s.plan, group, unit, forecast)
}

// sopRun is the run of the scene's company, started with the option and
// naming the plan given (nil for none).
func (s sopScene) sopRun(run any, demand bool, plan any) stmt {
	return step(`INSERT INTO mrp.run (tenant_id, id, legal_entity_id, plant_id, operation_id, sop_plan_demand, sop_plan_id, created_by, updated_by)
		VALUES ($1, $2, $3, gen_random_uuid(), gen_random_uuid(), $4, $5, $1, $1)`, s.tenant, run, s.company, demand, plan)
}

// planLine is a line of the run with its demand and plan quantities.
func (s sopScene) planLine(run any, demand string, quantity, planDemand any) stmt {
	return step(`INSERT INTO mrp.run_line (tenant_id, run_id, material_id, uom_code, reorder_point, demand, stock, receipts, shortage, plan_quantity,
			plan_demand)
		VALUES ($1, $2, gen_random_uuid(), 'EA', 0, $3::numeric, 100, 0, 0, $4::numeric, $5::numeric)`, s.tenant, run, demand, quantity, planDemand)
}

// TestMRPSopPlanDemand (migration 000540): a split is written with its
// draft version's line, of a forecast of zero or more, and never changed
// or deleted; a run names a fixed version of its own company, only when
// started with the option, and neither changes; a line's plan quantities
// are both given or neither, the plan's demand within its quantity and the
// line's demand.
func TestMRPSopPlanDemand(t *testing.T) {
	need(t)
	run := id()
	fixedPlan := func(s sopScene) []stmt {
		return []stmt{s.planned(1), s.line("FASTENERS", "EA", "1", "0"), s.split("FASTENERS", "EA", "1"), s.fixed()}
	}
	cases := []struct {
		name string
		run  func(s sopScene) []stmt
		want string // empty: allowed
	}{
		{"a draft's split", func(s sopScene) []stmt {
			return []stmt{s.planned(1), s.line("FASTENERS", "EA", "1", "0"), s.split("FASTENERS", "EA", "0")}
		}, ""},
		{"a split of no line", func(s sopScene) []stmt { return []stmt{s.planned(1), s.split("FASTENERS", "EA", "1")} }, "sop_plan_split_line_fkey"},
		{"a negative forecast", func(s sopScene) []stmt {
			return []stmt{s.planned(1), s.line("FASTENERS", "EA", "1", "0"), s.split("FASTENERS", "EA", "-1")}
		}, "sop_plan_split_forecast_check"},
		{"a split added to a fixed version", func(s sopScene) []stmt { return append(fixedPlan(s), s.split("FASTENERS", "EA", "2")) },
			"its plan version is fixed"},
		{"a split changed", func(s sopScene) []stmt {
			return append(fixedPlan(s), step(`UPDATE mrp.sop_plan_split SET forecast = 2`))
		}, "permission denied"},
		{"a split deleted", func(s sopScene) []stmt { return append(fixedPlan(s), step(`DELETE FROM mrp.sop_plan_split`)) }, "permission denied"},
		{"a run naming a fixed version", func(s sopScene) []stmt { return append(fixedPlan(s), s.sopRun(run, true, s.plan)) }, ""},
		{"a run with the option naming none", func(s sopScene) []stmt { return []stmt{s.sopRun(run, true, nil)} }, ""},
		{"a run naming a draft", func(s sopScene) []stmt { return []stmt{s.planned(1), s.sopRun(run, true, s.plan)} }, "not an approved (fixed) version"},
		{"a run without the option naming one", func(s sopScene) []stmt { return append(fixedPlan(s), s.sopRun(run, false, s.plan)) },
			"run_sop_plan_demand"},
		{"a run naming another company's version", func(s sopScene) []stmt {
			return append(fixedPlan(s), step(`INSERT INTO mrp.run (tenant_id, id, legal_entity_id, plant_id, operation_id, sop_plan_demand, sop_plan_id,
				created_by, updated_by) VALUES ($1, $2, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), true, $3, $1, $1)`, s.tenant, run, s.plan))
		}, "run_sop_plan_fkey"},
		{"a run's version changed", func(s sopScene) []stmt {
			return append(fixedPlan(s), s.sopRun(run, true, s.plan), step(`UPDATE mrp.run SET sop_plan_id = NULL, version = version + 1`))
		}, "the S&OP plan it reads does not change"},
		{"a run's option changed", func(s sopScene) []stmt {
			return []stmt{s.sopRun(run, false, nil), step(`UPDATE mrp.run SET sop_plan_demand = true, version = version + 1`)}
		}, "the S&OP plan it reads does not change"},
		{"a line with the plan's quantities", func(s sopScene) []stmt { return []stmt{s.sopRun(run, true, nil), s.planLine(run, "40", "30", "10")} }, ""},
		{"a line with neither", func(s sopScene) []stmt { return []stmt{s.sopRun(run, true, nil), s.planLine(run, "40", nil, nil)} }, ""},
		{"a line with the quantity alone", func(s sopScene) []stmt { return []stmt{s.sopRun(run, true, nil), s.planLine(run, "40", "30", nil)} },
			"run_line_plan_demand"},
		{"a plan demand above its quantity", func(s sopScene) []stmt { return []stmt{s.sopRun(run, true, nil), s.planLine(run, "40", "30", "31")} },
			"run_line_plan_demand"},
		{"a plan demand above the demand", func(s sopScene) []stmt { return []stmt{s.sopRun(run, true, nil), s.planLine(run, "5", "30", "10")} },
			"run_line_plan_demand"},
		{"a negative plan demand", func(s sopScene) []stmt { return []stmt{s.sopRun(run, true, nil), s.planLine(run, "40", "30", "-1")} },
			"run_line_plan_demand"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := sopScene{tenant: id(), plan: id(), company: id()}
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

// TestMRPSopPlanDemandAsOwner (migration 000540): past the grants, as the
// owner, a split is neither changed nor deleted.
func TestMRPSopPlanDemandAsOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	for name, st := range map[string]stmt{
		"a split changed": step(`UPDATE mrp.sop_plan_split SET forecast = 2`),
		"a split deleted": step(`DELETE FROM mrp.sop_plan_split`),
	} {
		t.Run(name, func(t *testing.T) {
			s := sopScene{tenant: id(), plan: id(), company: id()}
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String()), s.planned(1), s.line("FASTENERS", "EA", "1", "0"),
				s.split("FASTENERS", "EA", "1")); err != nil {
				t.Fatal(err)
			}
			failsWith(t, all(tx, st), "a split is never changed or deleted")
		})
	}
}

// TestMRPSopPlanDemandDownRefused (migration 000540): the down refuses,
// rather than drops, a run started with the S&OP plan as demand, a line of
// one, and a version's splits, which the previous version cannot hold (06
// §6.4).
func TestMRPSopPlanDemandDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000540_mrp_sop_plan_demand").Down
	for name, c := range map[string]struct {
		rows func(s sopScene) []stmt
		want string
	}{
		"a run with the option": {func(s sopScene) []stmt { return []stmt{s.sopRun(id(), true, nil)} }, "planning runs with the S&OP plan as demand or S&OP plan splits by material and plant exist"},
		"a line with the plan's quantities": {func(s sopScene) []stmt {
			run := id()
			return []stmt{s.sopRun(run, false, nil), s.planLine(run, "40", "30", "10")}
		}, "planning runs with the S&OP plan as demand or S&OP plan splits by material and plant exist"},
		"a split": {func(s sopScene) []stmt {
			return []stmt{s.planned(1), s.line("FASTENERS", "EA", "1", "0"), s.split("FASTENERS", "EA", "1")}
		},
			"planning runs with the S&OP plan as demand or S&OP plan splits by material and plant exist"},
	} {
		t.Run(name, func(t *testing.T) {
			s := sopScene{tenant: id(), plan: id(), company: id()}
			downRefused(t, down, s.tenant, c.rows(s), c.want)
		})
	}
}
