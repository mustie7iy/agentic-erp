package reader

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// planLineRow is a plan_lines row as the extractor writes it (T56i3).
type planLineRow struct {
	TenantID     uuid.UUID   `parquet:"tenant_id,uuid"`
	LineID       uuid.UUID   `parquet:"line_id,uuid"`
	Company      string      `parquet:"company"`
	PlanCategory string      `parquet:"plan_category"`
	CenterKind   string      `parquet:"center_kind"`
	PeriodStart  int32       `parquet:"period_start,date"`
	Account      string      `parquet:"account"`
	CostCenter   *string     `parquet:"cost_center,optional"`
	ProfitCenter *string     `parquet:"profit_center,optional"`
	AmountMinor  money.Minor `parquet:"amount_minor"`
	Currency     string      `parquet:"currency"`
	Exponent     int32       `parquet:"exponent"`
}

// TestPlanLines: the plans are filtered by their category, an attribute
// no semantic dimension names, and by the kind of center, grouped by the
// cost center, its name (joined by the line's company and code) and the
// fiscal month of the period's first day; a scope of one company sees its
// plan alone, and a scope without the plans' fact type is refused
// (ADR-0044 As built T56i3).
func TestPlanLines(t *testing.T) {
	e := setup(t)
	cc, pc := "1100", "PC-MTL"
	plan := func(company, category string, center *string, profit bool, start string, amount money.Minor) planLineRow {
		r := planLineRow{TenantID: e.a, LineID: uuid.New(), Company: company, PlanCategory: category, CenterKind: "cost_center", PeriodStart: day(start),
			Account: "610000", CostCenter: center, AmountMinor: amount, Currency: "EUR", Exponent: 2}
		if profit {
			r.CenterKind, r.CostCenter, r.ProfitCenter = "profit_center", nil, center
		}
		return r
	}
	lines := encode(t, []planLineRow{plan("1000", "PLAN", &cc, false, "2026-04-01", 300), plan("1000", "FC", &cc, false, "2026-04-01", 999),
		plan("2000", "PLAN", &pc, true, "2026-05-01", -50), plan("2000", "PLAN", &cc, false, "2026-05-01", 20)})
	centers := encode(t, []costCenterRow{{TenantID: e.a, Company: "1000", CostCenter: cc, CostCenterName: "Detroit office"},
		{TenantID: e.a, Company: "2000", CostCenter: cc, CostCenterName: "Berlin office"}})
	m := e.manifs[e.a]
	m.Datasets["plan_lines"] = dataset(e.put(part(e.a, "plan_lines", "2026-04", lines), lines))
	m.Datasets["cost_centers"] = dataset(e.put(part(e.a, "cost_centers", "", centers), centers))
	key := e.publish(e.a, m)
	scope := Scope{AllCompanies: true, Datasets: []string{"plan_lines"}}
	category := func(code string) Filter { return Filter{Column: "plan_category", Op: "in", Values: []string{code}} }
	costCenters := Filter{Column: "center_kind", Op: "in", Values: []string{"cost_center"}}
	for name, c := range map[string]struct {
		plan Plan
		want map[string]money.Minor
	}{
		"the budget by cost center": {Plan{Dataset: "plan_lines", Aggregate: "sum", By: []string{"cost_center"}, Where: []Filter{category("PLAN")}},
			map[string]money.Minor{"|EUR": -50, "1100|EUR": 320}},
		"the forecast's cost centers by month": {Plan{Dataset: "plan_lines", Aggregate: "sum", By: []string{"fiscal_month"}, Where: []Filter{costCenters, category("FC")}},
			map[string]money.Minor{"4|EUR": 999}},
		"by the cost center's name": {Plan{Dataset: "plan_lines", Aggregate: "sum", By: []string{"cost_center_name"}, Where: []Filter{costCenters, category("PLAN")}},
			map[string]money.Minor{"Detroit office|EUR": 300, "Berlin office|EUR": 20}},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := e.r.Query(context.Background(), Request{TenantID: e.a, ManifestKey: key, Scope: scope, Plan: c.plan})
			if err != nil {
				t.Fatal(err)
			}
			wantSums(t, res.Rows, c.want)
		})
	}
	t.Run("a company not granted", func(t *testing.T) {
		only := Scope{Companies: []string{"2000"}, Datasets: []string{"plan_lines"}}
		res, err := e.r.Query(context.Background(), Request{TenantID: e.a, ManifestKey: key, Scope: only,
			Plan: Plan{Dataset: "plan_lines", Aggregate: "sum", Where: []Filter{category("PLAN")}}})
		if err != nil {
			t.Fatal(err)
		}
		wantSums(t, res.Rows, map[string]money.Minor{"|EUR": -30})
	})
	t.Run("a scope without the plans", func(t *testing.T) {
		_, err := e.r.Query(context.Background(), Request{TenantID: e.a, ManifestKey: key, Scope: everything,
			Plan: Plan{Dataset: "plan_lines", Aggregate: "sum", Where: []Filter{category("PLAN")}}})
		refusedErr(t, err)
	})
}
