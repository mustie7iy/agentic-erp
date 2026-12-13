package ui

import "testing"

// TestControllingPaths: the addresses Controlling's lanes link to each
// other by (a cost center and its forms, a profit center, a segment, a
// hierarchy and its node, a center change, a plan version, the plan lines
// and their form, the management reports, an internal order and its
// settlement, a settlement run, an allocation cycle and run, a statistical
// key figure) are the ones their routes are registered at (batch 121
// scaffold).
func TestControllingPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"cost centers":            {CostCentersPath, "/cost-centers"},
		"cost center":             {CostCenterPath("c1"), "/cost-centers/c1"},
		"new cost center":         {NewCostCenterPath, "/cost-centers/new"},
		"cost center's texts":     {CostCenterEditPath("c1"), "/cost-centers/c1/edit"},
		"profit centers":          {ProfitCentersPath, "/profit-centers"},
		"profit center":           {ProfitCenterPath("p1"), "/profit-centers/p1"},
		"new profit center":       {NewProfitCenterPath, "/profit-centers/new"},
		"segments":                {SegmentsPath, "/segments"},
		"segment":                 {SegmentPath("s1"), "/segments/s1"},
		"hierarchies":             {HierarchiesPath, "/hierarchies"},
		"hierarchy":               {HierarchyPath("h1"), "/hierarchies/h1"},
		"hierarchy node":          {HierarchyNodePath("h1", "n1"), "/hierarchies/h1/nodes/n1"},
		"center changes":          {CenterChangesPath, "/center-changes"},
		"center change":           {CenterChangePath("x1"), "/center-changes/x1"},
		"plan versions":           {PlanCategoriesPath, "/plan-categories"},
		"plan version":            {PlanCategoryPath("v1"), "/plan-categories/v1"},
		"plan lines":              {PlanLinesPath, "/plan-lines"},
		"new plan lines":          {NewPlanLinesPath, "/plan-lines/new"},
		"plan/actual":             {PlanActualPath, "/plan-actual"},
		"plan comparison":         {PlanComparisonPath, "/plan-comparison"},
		"center balances":         {CenterBalancesPath, "/center-balances"},
		"margin":                  {MarginReportPath, "/margin-report"},
		"profitability":           {ProfitabilityPath, "/profitability"},
		"internal orders":         {InternalOrdersPath, "/internal-orders"},
		"internal order":          {InternalOrderPath("o1"), "/internal-orders/o1"},
		"new internal order":      {NewInternalOrderPath, "/internal-orders/new"},
		"settle an order":         {IntOrderSettlePath("o1"), "/internal-orders/o1/settle"},
		"an order's settlements":  {IntOrderSettlementsPath("o1"), "/internal-orders/o1/settlements"},
		"settlement runs":         {SettlementRunsPath, "/settlement-runs"},
		"settlement run":          {SettlementRunPath("r1"), "/settlement-runs/r1"},
		"new settlement run":      {NewSettlementRunPath, "/settlement-runs/new"},
		"allocation cycles":       {AllocationCyclesPath, "/allocation-cycles"},
		"allocation cycle":        {AllocationCyclePath("a1"), "/allocation-cycles/a1"},
		"allocation runs":         {AllocationRunsPath, "/allocation-runs"},
		"allocation run":          {AllocationRunPath("r1"), "/allocation-runs/r1"},
		"statistical key figures": {KeyFiguresPath, "/key-figures"},
		"statistical key figure":  {KeyFigurePath("k1"), "/key-figures/k1"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
