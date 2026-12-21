package controlling_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/controlling"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestPlanDatabaseFailures calls every handler and the ledger's port
// outside a unit of work and with each of its database statements failing
// in turn.
func TestPlanDatabaseFailures(t *testing.T) {
	c := setupCompared(t)
	h := endpoints(t)
	cat := uuid.MustParse(c.budget)
	open := uuid.MustParse(c.category(t, "OPEN"))
	locked := uuid.MustParse(c.category(t, "LOCKED"))
	c.Must(200, "POST", "/v1/plan-categories/"+locked.String()+":lock", "", `"1"`)
	// A category with a plan of a cost center, for a copy to replace.
	copied := uuid.MustParse(c.category(t, "COPIED"))
	c.batch(t, copied.String(), "old", line(c.c.Locked, c.office, 1, "1.00"))
	amount := gen.Money{Amount: "1.00", Currency: "EUR"}
	newBatch := func(key string) *gen.PlanBatchCreate {
		return &gen.PlanBatchCreate{PlanCategoryID: open, LegalEntityID: c.DE, FiscalYear: 2026, BatchKey: key, Lines: []gen.PlanBatchLine{
			{CostCenterID: gen.NewOptUUID(c.c.Admin), AccountID: c.office, FiscalPeriod: 1, Amount: amount,
				Quantity: gen.NewOptQuantity(gen.Quantity{Value: "1", Unit: "H"})}}}
	}
	lock := func(id uuid.UUID) gen.LockPlanCategoryParams {
		return gen.LockPlanCategoryParams{ID: id, IfMatch: `"1"`}
	}
	byCenter := gen.ListCostCenterPlanActualParams{PlanCategoryID: cat, LegalEntityID: c.DE, FiscalYear: 2026, CostCenterID: gen.NewOptUUID(c.c.Sales),
		PageSize: gen.NewOptInt32(1)}
	var pcRoot uuid.UUID
	pgtest.Scan(t, `SELECT n.id FROM ledger.hierarchy h JOIN ledger.hierarchy_node n ON n.tenant_id = h.tenant_id AND n.hierarchy_id = h.id
		WHERE h.tenant_id = $1 AND h.kind = 'profit_center' AND h.is_standard AND n.parent_id IS NULL`, []any{c.Tenant.ID}, &pcRoot)
	byNode := gen.ListProfitCenterPlanActualParams{PlanCategoryID: cat, LegalEntityID: c.DE, FiscalYear: 2026, HierarchyNodeID: gen.NewOptUUID(pcRoot),
		PageSize: gen.NewOptInt32(1)}
	created := uuid.MustParse(c.order(t, "CREATED"))
	charged := uuid.MustParse(c.releasedOrder(t, "CHARGED"))
	c.charge(t, charged.String(), "2026-05-10", c.office, "10.00")
	c.charge(t, charged.String(), "2026-06-10", c.office, "20.00")
	budgeted := uuid.MustParse(c.order(t, "BUDGETED"))
	c.Must(200, "PATCH", "/v1/internal-orders/"+budgeted.String()+"/budget", budgetBody("5.00", "EUR"), `"0"`)
	// An order with two versions of its budget, and one whose limit a
	// posting passes (T60h).
	history := uuid.MustParse(c.order(t, "HISTORY"))
	c.Must(200, "PATCH", "/v1/internal-orders/"+history.String()+"/budget", budgetBody("5.00", "EUR"), `"0"`)
	c.Must(201, "POST", "/v1/internal-orders/"+history.String()+"/budget-changes", changeBody("supplement", "1.00", "EUR", ""), `"1"`)
	warned := uuid.MustParse(c.order(t, "WARNED"))
	c.Must(200, "PATCH", "/v1/internal-orders/"+warned.String()+"/budget", `{"budget": {"amount": "10.00", "currency": "EUR"},
		"availability_control": {"warn_percent": 50}}`, `"0"`)
	changes := gen.ListInternalOrderBudgetChangesParams{ID: history, PageSize: gen.NewOptInt32(1)}
	// An order whose budget has annual values and a control, with an
	// actual and two versions (T60m).
	annual := uuid.MustParse(c.releasedOrder(t, "ANNUAL"))
	c.Must(200, "PATCH", "/v1/internal-orders/"+annual.String()+"/budget", `{"budget": {"amount": "100.00", "currency": "EUR"},
		"availability_control": {"warn_percent": 50}, "annual_budgets": [{"fiscal_year": 2026, "budget": {"amount": "60.00", "currency": "EUR"}}]}`, `"0"`)
	c.charge(t, annual.String(), "2026-05-10", c.office, "10.00")
	c.Must(201, "POST", "/v1/internal-orders/"+annual.String()+"/budget-changes", changeBody("supplement", "1.00", "EUR", ""), `"1"`)
	annualChanges := gen.ListInternalOrderBudgetChangesParams{ID: annual, PageSize: gen.NewOptInt32(1)}
	years := []gen.InternalOrderAnnualBudgetValue{{FiscalYear: 2026, Budget: gen.Money{Amount: "50.00", Currency: "EUR"}}}
	ruled := uuid.MustParse(c.order(t, "RULED"))
	c.Must(200, "PATCH", "/v1/internal-orders/"+ruled.String()+"/settlement-rule", ruleBody(c.c.Sales), `"1"`)
	balances := gen.ListInternalOrderBalancesParams{InternalOrderID: charged, FiscalYear: 2026, PageSize: gen.NewOptInt32(1)}
	// An order with costs to settle, and one settled twice and ready to close.
	unsettledID, _ := c.ruledOrder(t, "UNSETTLED", c.c.Sales)
	c.charge(t, unsettledID, "2026-05-10", c.office, "10.00")
	settledID, settledPath := c.ruledOrder(t, "SETTLED", c.c.Sales)
	// UNSETTLED was settled before, so that its next settlement reads its last.
	c.charge(t, unsettledID, "2026-04-10", c.office, "10.00")
	c.Must(200, "POST", "/v1/internal-orders/"+unsettledID+":settle", settleBody(2026, 4), `"3"`)
	for _, m := range []int{5, 6} {
		c.charge(t, settledID, fmt.Sprintf("2026-%02d-10", m), c.office, "10.00")
		c.Must(200, "POST", settledPath+":settle", settleBody(2026, m), `"3"`)
	}
	unsettled, settled := uuid.MustParse(unsettledID), uuid.MustParse(settledID)
	// The settled order's June settlement, its latest, to reverse (T60i).
	var lastSettlement uuid.UUID
	pgtest.Scan(t, `SELECT id FROM controlling.order_settlement WHERE tenant_id = $1 AND internal_order_id = $2 AND fiscal_period = 6`,
		[]any{c.Tenant.ID, settled}, &lastSettlement)
	settlements := gen.ListInternalOrderSettlementsParams{ID: settled, PageSize: gen.NewOptInt32(1)}
	// A cycle run for May, with costs to run for June, and a second cycle.
	ranCycle := uuid.MustParse(c.cycle(t, "RAN", share{c.c.Sales, "100"}))
	otherCycle := c.cycle(t, "OTHER", share{c.c.Sales, "100"})
	for _, m := range []int{5, 6} {
		c.post(t, fmt.Sprintf("2026-%02d-12", m), on(c.office, 1000, &c.c.Admin), on(c.bank, -1000, nil))
	}
	c.Must(200, "POST", "/v1/allocation-cycles/"+ranCycle.String()+":run", settleBody(2026, 5), `"1"`)
	// A cost posted after the first cycle's run is the second cycle's to move: two runs to list.
	c.post(t, "2026-05-13", on(c.office, 1000, &c.c.Admin), on(c.bank, -1000, nil))
	c.Must(200, "POST", "/v1/allocation-cycles/"+otherCycle+":run", settleBody(2026, 5), `"1"`)
	// An assessment cycle, the first by code, so the cycles' first page names its account.
	assessed := uuid.MustParse(c.assessment(t, "ASSESS", share{c.c.Sales, "100"}))
	// A cycle by actual values whose receiver has June costs to share by (T60s).
	byCost, _ := c.Must(201, "POST", "/v1/allocation-cycles", actualCycleBody(c.DE, "BYCOST", "distribution", c.c.Admin, []uuid.UUID{c.office}, c.c.Sales), "")
	c.post(t, "2026-06-14", on(c.office, 500, &c.c.Sales), on(c.bank, -500, nil))
	// A cycle of two segments with a further sender, whose second segment
	// sends back to the first's sender (T60t).
	chain, _ := c.Must(201, "POST", "/v1/allocation-cycles", withSegments(cycleBody(c.DE, "CHAIN", "distribution", c.c.Admin, share{c.c.Sales, "100"}),
		[]uuid.UUID{c.c.Locked}, segmentJSON([]uuid.UUID{c.c.Sales}, share{c.c.Admin, "100"})), "")
	var aRun uuid.UUID
	pgtest.Scan(t, `SELECT id FROM controlling.allocation_run WHERE tenant_id = $1 AND cycle_id = $2`, []any{c.Tenant.ID, ranCycle}, &aRun)
	allRuns := gen.ListAllocationRunsParams{PageSize: gen.NewOptInt32(1)}
	allCycles := gen.ListAllocationCyclesParams{PageSize: gen.NewOptInt32(1)}
	calls := map[string]func(ctx context.Context) error{
		"create an order": func(ctx context.Context) error {
			_, err := h.CreateInternalOrder(ctx, &gen.InternalOrderCreate{LegalEntityID: c.DE, Code: gen.NewOptString("NEW"), Name: "N", ResponsibleCostCenterID: c.c.Admin},
				gen.CreateInternalOrderParams{})
			return err
		},
		"get an order": func(ctx context.Context) error {
			_, err := h.GetInternalOrder(ctx, gen.GetInternalOrderParams{ID: created})
			return err
		},
		"list orders": func(ctx context.Context) error {
			_, err := h.ListInternalOrders(ctx, gen.ListInternalOrdersParams{})
			return err
		},
		"release an order": func(ctx context.Context) error {
			_, err := h.ReleaseInternalOrder(ctx, gen.ReleaseInternalOrderParams{ID: created, IfMatch: `"1"`})
			return err
		},
		"list an order's balances, a page after the first": func(ctx context.Context) error {
			res, err := h.ListInternalOrderBalances(ctx, balances)
			if err != nil {
				return err
			}
			next := balances
			next.PageToken = gen.NewOptString(res.(*gen.InternalOrderBalancePage).NextPageToken.Or("none"))
			_, err = h.ListInternalOrderBalances(ctx, next)
			return err
		},
		"get an order's budget": func(ctx context.Context) error {
			_, err := h.GetInternalOrderBudget(ctx, gen.GetInternalOrderBudgetParams{ID: budgeted})
			return err
		},
		"set an order's budget": func(ctx context.Context) error {
			_, err := h.UpdateInternalOrderBudget(ctx, &gen.InternalOrderBudgetUpdate{Budget: gen.NewOptMoney(amount)}, gen.UpdateInternalOrderBudgetParams{ID: budgeted, IfMatch: `"1"`})
			return err
		},
		"supplement an order's budget": func(ctx context.Context) error {
			_, err := h.CreateInternalOrderBudgetChange(ctx, &gen.InternalOrderBudgetChangeCreate{Kind: "supplement",
				Amount: amount}, gen.CreateInternalOrderBudgetChangeParams{ID: budgeted, IfMatch: `"1"`})
			return err
		},
		"return an order's budget": func(ctx context.Context) error {
			_, err := h.CreateInternalOrderBudgetChange(ctx, &gen.InternalOrderBudgetChangeCreate{Kind: "return",
				Amount: amount}, gen.CreateInternalOrderBudgetChangeParams{ID: budgeted, IfMatch: `"1"`})
			return err
		},
		"list an order budget's changes, a page after the first": func(ctx context.Context) error {
			res, err := h.ListInternalOrderBudgetChanges(ctx, changes)
			if err != nil {
				return err
			}
			next := changes
			next.PageToken = gen.NewOptString(res.(*gen.InternalOrderBudgetChangePage).NextPageToken.Or("none"))
			_, err = h.ListInternalOrderBudgetChanges(ctx, next)
			return err
		},
		"a posting checked against an order's budget, with a warning": func(ctx context.Context) error {
			_, err := controlling.CostObjects{}.Consume(ctx, c.DE, "EUR", uuid.New(), 2026, map[uuid.UUID]money.Minor{warned: 600})
			return err
		},
		"get an order's budget with annual values": func(ctx context.Context) error {
			_, err := h.GetInternalOrderBudget(ctx, gen.GetInternalOrderBudgetParams{ID: annual})
			return err
		},
		"set an order's annual budgets": func(ctx context.Context) error {
			_, err := h.UpdateInternalOrderBudget(ctx, &gen.InternalOrderBudgetUpdate{AnnualBudgets: years}, gen.UpdateInternalOrderBudgetParams{ID: annual, IfMatch: `"2"`})
			return err
		},
		"list the changes of a budget with annual values, a page after the first": func(ctx context.Context) error {
			res, err := h.ListInternalOrderBudgetChanges(ctx, annualChanges)
			if err != nil {
				return err
			}
			next := annualChanges
			next.PageToken = gen.NewOptString(res.(*gen.InternalOrderBudgetChangePage).NextPageToken.Or("none"))
			_, err = h.ListInternalOrderBudgetChanges(ctx, next)
			return err
		},
		"supplement a fiscal year's budget": func(ctx context.Context) error {
			_, err := h.CreateInternalOrderBudgetChange(ctx, &gen.InternalOrderBudgetChangeCreate{Kind: "supplement", FiscalYear: gen.NewOptInt32(2026),
				Amount: gen.Money{Amount: "1.00", Currency: "EUR"}}, gen.CreateInternalOrderBudgetChangeParams{ID: annual, IfMatch: `"2"`})
			return err
		},
		"return a fiscal year's budget": func(ctx context.Context) error {
			_, err := h.CreateInternalOrderBudgetChange(ctx, &gen.InternalOrderBudgetChangeCreate{Kind: "return", FiscalYear: gen.NewOptInt32(2026),
				Amount: gen.Money{Amount: "1.00", Currency: "EUR"}}, gen.CreateInternalOrderBudgetChangeParams{ID: annual, IfMatch: `"2"`})
			return err
		},
		"a posting checked against an order's annual budget, with a warning": func(ctx context.Context) error {
			_, err := controlling.CostObjects{}.Consume(ctx, c.DE, "EUR", uuid.New(), 2026, map[uuid.UUID]money.Minor{annual: 3000})
			return err
		},
		"the ledger's balances of an order by fiscal year": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.OrderYearBalances(ctx, c.DE, annual)
			return err
		},
		"the ledger's balance of an order": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.OrderBalance(ctx, c.DE, charged)
			return err
		},
		"get an order's settlement rule": func(ctx context.Context) error {
			_, err := h.GetInternalOrderSettlementRule(ctx, gen.GetInternalOrderSettlementRuleParams{ID: ruled})
			return err
		},
		"replace an order's settlement rule": func(ctx context.Context) error {
			_, err := h.UpdateInternalOrderSettlementRule(ctx, &gen.InternalOrderSettlementRuleUpdate{ReceiverCostCenterID: c.c.Admin},
				gen.UpdateInternalOrderSettlementRuleParams{ID: ruled, IfMatch: `"2"`})
			return err
		},
		"settle an order": func(ctx context.Context) error {
			_, err := h.SettleInternalOrder(ctx, &gen.InternalOrderSettle{FiscalYear: 2026, FiscalPeriod: 5}, gen.SettleInternalOrderParams{ID: unsettled, IfMatch: `"3"`})
			return err
		},
		"list an order's settlements, a page after the first": func(ctx context.Context) error {
			res, err := h.ListInternalOrderSettlements(ctx, settlements)
			if err != nil {
				return err
			}
			next := settlements
			next.PageToken = gen.NewOptString(res.(*gen.InternalOrderSettlementPage).NextPageToken.Or("none"))
			_, err = h.ListInternalOrderSettlements(ctx, next)
			return err
		},
		"reverse an order's settlement": func(ctx context.Context) error {
			_, err := h.ReverseInternalOrderSettlement(ctx, gen.ReverseInternalOrderSettlementParams{ID: settled, SettlementID: lastSettlement, IfMatch: `"3"`})
			return err
		},
		"close an order": func(ctx context.Context) error {
			_, err := h.CloseInternalOrder(ctx, gen.CloseInternalOrderParams{ID: settled, IfMatch: `"3"`})
			return err
		},
		"the ledger's balances of an order by account": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.OrderAccountBalances(ctx, c.DE, unsettled, &ledger.PeriodKey{FiscalYear: 2026, Period: 5})
			return err
		},
		"create an allocation cycle": func(ctx context.Context) error {
			_, err := h.CreateAllocationCycle(ctx, &gen.AllocationCycleCreate{LegalEntityID: c.DE, Code: "MADE", Name: "M", Kind: "distribution",
				SenderCostCenterID: c.c.Admin, Receivers: []gen.AllocationReceiverCreate{{CostCenterID: c.c.Sales, Percentage: gen.NewOptString("100")}}},
				gen.CreateAllocationCycleParams{})
			return err
		},
		"create an assessment cycle": func(ctx context.Context) error {
			_, err := h.CreateAllocationCycle(ctx, &gen.AllocationCycleCreate{LegalEntityID: c.DE, Code: "MADE", Name: "M", Kind: "assessment",
				SenderCostCenterID: c.c.Admin, AssessmentAccountID: gen.NewOptUUID(c.assessed),
				Receivers: []gen.AllocationReceiverCreate{{CostCenterID: c.c.Sales, Percentage: gen.NewOptString("100")}}}, gen.CreateAllocationCycleParams{})
			return err
		},
		"create a cycle by actual values": func(ctx context.Context) error {
			_, err := h.CreateAllocationCycle(ctx, &gen.AllocationCycleCreate{LegalEntityID: c.DE, Code: "MADE", Name: "M", Kind: "distribution",
				SenderCostCenterID: c.c.Admin, ShareBasis: gen.NewOptString(controlling.SharesActualValues), BasisAccountIds: []uuid.UUID{c.office},
				Receivers: []gen.AllocationReceiverCreate{{CostCenterID: c.c.Sales}}}, gen.CreateAllocationCycleParams{})
			return err
		},
		"run a cycle by actual values": func(ctx context.Context) error {
			_, err := h.RunAllocationCycle(ctx, &gen.AllocationCycleRun{FiscalYear: 2026, FiscalPeriod: 6},
				gen.RunAllocationCycleParams{ID: uuid.MustParse(byCost["id"].(string)), IfMatch: `"1"`})
			return err
		},
		"create a cycle with segments": func(ctx context.Context) error {
			_, err := h.CreateAllocationCycle(ctx, &gen.AllocationCycleCreate{LegalEntityID: c.DE, Code: "MADE", Name: "M", Kind: "distribution",
				SenderCostCenterID: c.c.Admin, AdditionalSenderCostCenterIds: []uuid.UUID{c.c.Locked},
				Receivers: []gen.AllocationReceiverCreate{{CostCenterID: c.c.Sales, Percentage: gen.NewOptString("100")}},
				Segments: []gen.AllocationSegmentCreate{{SenderCostCenterIds: []uuid.UUID{c.c.Sales},
					Receivers: []gen.AllocationReceiverCreate{{CostCenterID: c.c.Admin, Percentage: gen.NewOptString("100")}}}}}, gen.CreateAllocationCycleParams{})
			return err
		},
		"run a cycle with segments": func(ctx context.Context) error {
			_, err := h.RunAllocationCycle(ctx, &gen.AllocationCycleRun{FiscalYear: 2026, FiscalPeriod: 6},
				gen.RunAllocationCycleParams{ID: uuid.MustParse(chain["id"].(string)), IfMatch: `"1"`})
			return err
		},
		"get an assessment cycle": func(ctx context.Context) error {
			_, err := h.GetAllocationCycle(ctx, gen.GetAllocationCycleParams{ID: assessed})
			return err
		},
		"get an allocation cycle": func(ctx context.Context) error {
			_, err := h.GetAllocationCycle(ctx, gen.GetAllocationCycleParams{ID: ranCycle})
			return err
		},
		"list allocation cycles, a page after the first": func(ctx context.Context) error {
			res, err := h.ListAllocationCycles(ctx, allCycles)
			if err != nil {
				return err
			}
			next := allCycles
			next.PageToken = gen.NewOptString(res.(*gen.AllocationCyclePage).NextPageToken.Or("none"))
			_, err = h.ListAllocationCycles(ctx, next)
			return err
		},
		"run an allocation cycle": func(ctx context.Context) error {
			_, err := h.RunAllocationCycle(ctx, &gen.AllocationCycleRun{FiscalYear: 2026, FiscalPeriod: 6}, gen.RunAllocationCycleParams{ID: ranCycle, IfMatch: `"1"`})
			return err
		},
		"get an allocation run": func(ctx context.Context) error {
			_, err := h.GetAllocationRun(ctx, gen.GetAllocationRunParams{ID: aRun})
			return err
		},
		"list allocation runs, a page after the first": func(ctx context.Context) error {
			res, err := h.ListAllocationRuns(ctx, allRuns)
			if err != nil {
				return err
			}
			next := allRuns
			next.PageToken = gen.NewOptString(res.(*gen.AllocationRunPage).NextPageToken.Or("none"))
			_, err = h.ListAllocationRuns(ctx, next)
			return err
		},
		"the ledger's accounts of an allocation": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.CostAccounts(ctx, c.DE, []uuid.UUID{c.office})
			return err
		},
		"the ledger's validity of a cost center": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.CostCenterValidOn(ctx, c.c.Admin, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
			return err
		},
		"the ledger's validity of cost centers": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.CostCentersValidOn(ctx, []uuid.UUID{c.c.Admin}, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
			return err
		},
		"the orders a posting names": func(ctx context.Context) error {
			_, err := controlling.CostObjects{}.Orders(ctx, []uuid.UUID{charged}, true)
			return err
		},
		"the ledger's actuals of an order": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.OrderActuals(ctx, ledger.OrderActualsQuery{LegalEntityID: c.DE, OrderID: charged, FiscalYear: 2026,
				PeriodFrom: 1, PeriodTo: 16, Limit: 1})
			return err
		},
		"the ledger's cost centers named": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.CostCenterRefs(ctx, []uuid.UUID{c.c.Admin})
			return err
		},
		"create a category": func(ctx context.Context) error {
			_, err := h.CreatePlanCategory(ctx, &gen.PlanCategoryCreate{Code: "NEW", Name: "N"}, gen.CreatePlanCategoryParams{})
			return err
		},
		"get a category": func(ctx context.Context) error {
			_, err := h.GetPlanCategory(ctx, gen.GetPlanCategoryParams{ID: cat})
			return err
		},
		"list categories": func(ctx context.Context) error {
			_, err := h.ListPlanCategories(ctx, gen.ListPlanCategoriesParams{})
			return err
		},
		"lock a category": func(ctx context.Context) error {
			_, err := h.LockPlanCategory(ctx, lock(open))
			return err
		},
		"unlock a category": func(ctx context.Context) error {
			_, err := h.UnlockPlanCategory(ctx, gen.UnlockPlanCategoryParams{ID: locked, IfMatch: `"2"`})
			return err
		},
		"apply a batch": func(ctx context.Context) error {
			_, err := h.ApplyPlanBatch(ctx, newBatch("new"), gen.ApplyPlanBatchParams{})
			return err
		},
		"load a plan file": func(ctx context.Context) error {
			_, err := h.UploadPlanLines(ctx, &gen.PlanUploadMultipart{PlanCategoryID: open, LegalEntityID: c.DE, FiscalYear: 2026, BatchKey: "file",
				File: "fiscal_period,account,cost_center,amount,currency,quantity,unit\n1,520000,1000,1.00,EUR,1,H\n"}, gen.UploadPlanLinesParams{})
			return err
		},
		"load a plan file with a wrong row": func(ctx context.Context) error {
			_, err := h.UploadPlanLines(ctx, &gen.PlanUploadMultipart{PlanCategoryID: open, LegalEntityID: c.DE, FiscalYear: 2026, BatchKey: "file",
				File: "fiscal_period,account,cost_center,amount,currency\n1,520000,1000,1.00,EUR\n1,999999,,1.00,EUR\n"}, gen.UploadPlanLinesParams{})
			if missing := new(problem.Problem); errors.As(err, &missing) && missing.Code == "controlling.plan_upload_invalid" {
				return nil // the file's refusal, read whole
			}
			return err
		},
		"the ledger's plan codes": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.PlanCodes(ctx, c.DE, []string{"520000"}, []string{"1000"}, []string{"PC1"})
			return err
		},
		"copy a category's plan over another's": func(ctx context.Context) error {
			_, err := h.CopyPlanCategory(ctx, &gen.PlanCategoryCopy{TargetPlanCategoryID: copied, LegalEntityID: c.DE, FiscalYear: 2026, Percentage: "105",
				Replace: gen.NewOptBool(true)}, gen.CopyPlanCategoryParams{ID: cat, IfMatch: `"1"`})
			return err
		},
		"replay a batch": func(ctx context.Context) error {
			b := newBatch("budget")
			b.PlanCategoryID = cat
			b.Lines = []gen.PlanBatchLine{{CostCenterID: gen.NewOptUUID(c.c.Admin), AccountID: c.office, FiscalPeriod: 5, Amount: gen.Money{Amount: "100.00", Currency: "EUR"}},
				{CostCenterID: gen.NewOptUUID(c.c.Admin), AccountID: c.office, FiscalPeriod: 6, Amount: gen.Money{Amount: "50.00", Currency: "EUR"}},
				{CostCenterID: gen.NewOptUUID(c.c.Sales), AccountID: c.office, FiscalPeriod: 6, Amount: gen.Money{Amount: "20.00", Currency: "EUR"}}}
			_, err := h.ApplyPlanBatch(ctx, b, gen.ApplyPlanBatchParams{})
			return err
		},
		"list plan lines": func(ctx context.Context) error {
			_, err := h.ListPlanLines(ctx, gen.ListPlanLinesParams{LegalEntityID: c.DE, FiscalYear: 2026})
			return err
		},
		"list plan against actual": func(ctx context.Context) error {
			_, err := h.ListCostCenterPlanActual(ctx, gen.ListCostCenterPlanActualParams{PlanCategoryID: cat, LegalEntityID: c.DE, FiscalYear: 2026})
			return err
		},
		"list plan against actual by center, a page after the first": func(ctx context.Context) error {
			res, err := h.ListCostCenterPlanActual(ctx, byCenter)
			if err != nil {
				return err
			}
			next := byCenter
			next.PageToken = gen.NewOptString(res.(*gen.CostCenterPlanActualPage).NextPageToken.Or("none"))
			_, err = h.ListCostCenterPlanActual(ctx, next)
			return err
		},
		"list plan against actual by profit center": func(ctx context.Context) error {
			_, err := h.ListProfitCenterPlanActual(ctx, gen.ListProfitCenterPlanActualParams{PlanCategoryID: cat, LegalEntityID: c.DE, FiscalYear: 2026})
			return err
		},
		"list plan against actual by a profit center node, a page after the first": func(ctx context.Context) error {
			res, err := h.ListProfitCenterPlanActual(ctx, byNode)
			if err != nil {
				return err
			}
			next := byNode
			next.PageToken = gen.NewOptString(res.(*gen.ProfitCenterPlanActualPage).NextPageToken.Or("none"))
			_, err = h.ListProfitCenterPlanActual(ctx, next)
			return err
		},
		"the ledger's plan objects": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.PlanObjects(ctx, c.DE, 2026, []uuid.UUID{c.c.Admin}, nil, []uuid.UUID{c.office})
			return err
		},
		"the ledger's cost centers of a node": func(ctx context.Context) error {
			_, _, err := ledger.AssignmentBalances{}.CostCenters(ctx, nil, &c.c.Admin)
			return err
		},
		"the ledger's actuals": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.CostCenterActuals(ctx, ledger.ActualsQuery{LegalEntityID: c.DE, FiscalYear: 2026, PeriodFrom: 1, PeriodTo: 16, Limit: 1})
			return err
		},
		"the ledger's profit centers of a node": func(ctx context.Context) error {
			_, _, err := ledger.AssignmentBalances{}.ProfitCenters(ctx, nil, &pcRoot)
			return err
		},
		"read the margin report, every page": func(ctx context.Context) error {
			page := gen.GetMarginReportParams{LegalEntityID: c.DE, FiscalYear: 2026, PageSize: gen.NewOptInt32(1)}
			for {
				res, err := h.GetMarginReport(ctx, page)
				if err != nil {
					return err
				}
				next, more := res.(*gen.MarginReport).NextPageToken.Get()
				if !more {
					return nil
				}
				page.PageToken = gen.NewOptString(next)
			}
		},
		"the ledger's margin": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.Margin(ctx, ledger.MarginQuery{LegalEntityID: c.DE, FiscalYear: 2026, PeriodFrom: 1, PeriodTo: 16, Limit: 1})
			return err
		},
		"the ledger's profit center actuals": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.ProfitCenterActuals(ctx, ledger.ActualsQuery{LegalEntityID: c.DE, FiscalYear: 2026, PeriodFrom: 1, PeriodTo: 16, Limit: 1})
			return err
		},
		"the ledger's account groups": func(ctx context.Context) error {
			_, _, err := ledger.AssignmentBalances{}.ComparedGroupBalances(ctx, ledger.GroupsQuery{LegalEntityID: c.DE, FiscalYear: 2026, PeriodFrom: 1, PeriodTo: 16,
				Groups: []ledger.AccountGroup{{Numbers: []string{"400000"}, Revenue: true}}}, &ledger.Comparison{PreviousYear: true})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, c.Tenant, c.Tenant.Human, name, call)
		})
	}
}

// TestPlanActualRefusals: what only a direct call can send (the contract
// refuses it first) and a variance beyond what an amount can hold.
func TestPlanActualRefusals(t *testing.T) {
	c := setupCompared(t)
	h := endpoints(t)
	in := func(fn func(ctx context.Context) error) error {
		return apitest.InRequest(t, c.Tenant, c.Tenant.Human, fn)
	}
	params := gen.ListCostCenterPlanActualParams{PlanCategoryID: uuid.MustParse(c.budget), LegalEntityID: c.DE, FiscalYear: 2026}
	err := in(func(ctx context.Context) error {
		p := params
		p.PageSize = gen.NewOptInt32(0)
		_, err := h.ListCostCenterPlanActual(ctx, p)
		return err
	})
	want(t, "page size 0", problem.From(err).Code, "request.invalid_page_size")
	// A plan line of the most negative amount: its variance from an actual
	// of zero does not fit in an amount.
	pgtest.Exec(t, `INSERT INTO controlling.plan_line (tenant_id, id, batch_id, category_id, legal_entity_id, fiscal_year, fiscal_period, cost_center_id,
			account_id, amount, created_by)
		SELECT tenant_id, gen_random_uuid(), id, category_id, legal_entity_id, fiscal_year, 1, $2, $3, -9223372036854775808, created_by
		FROM controlling.plan_batch WHERE tenant_id = $1 AND batch_key = 'budget'`, c.Tenant.ID, c.c.Locked, c.office)
	err = in(func(ctx context.Context) error {
		_, err := h.ListCostCenterPlanActual(ctx, params)
		return err
	})
	if err == nil || problem.From(err).Status != 500 {
		t.Errorf("a variance that does not fit: got %v, want an internal error", err)
	}
}

// TestPlanConstraintProblems: the database's rules a request meets only
// in a race its checks lose are the problems the checks give.
func TestPlanConstraintProblems(t *testing.T) {
	for constraint, code := range map[string]string{
		"plan_category_code_once": "controlling.plan_category_exists", "plan_category_open": "controlling.plan_category_locked",
		"internal_order_code_once": "controlling.internal_order_exists", "allocation_cycle_code_once": "controlling.allocation_cycle_exists",
		"allocation_run_once": "controlling.allocation_run_exists", "allocation_run_attempt_once": "controlling.allocation_run_exists",
		"allocation_run_in_force_once": "controlling.allocation_run_exists", "statistical_key_figure_code_once": "controlling.statistical_key_figure_exists",
		"settlement_run_one_at_a_time":      "controlling.settlement_run_in_progress",
		"order_budget_years_within_overall": "controlling.order_budget_invalid",
	} {
		t.Run(constraint, func(t *testing.T) {
			if got := problem.From(&pgconn.PgError{Code: "23514", ConstraintName: constraint}).Code; got != code {
				t.Errorf("problem: got %s, want %s", got, code)
			}
		})
	}
}

// TestPlanLockWaitsForABatch: a lock waits for a batch under way, which
// holds the category, and then locks the plan the batch wrote.
func TestPlanLockWaitsForABatch(t *testing.T) {
	p := setup(t)
	h := endpoints(t)
	cat := uuid.MustParse(p.category(t, "PLAN"))
	batch, lockErr := apitest.Serialized(t, p.Tenant, p.Tenant.Human, func(ctx context.Context) error {
		_, err := h.ApplyPlanBatch(ctx, &gen.PlanBatchCreate{PlanCategoryID: cat, LegalEntityID: p.DE, FiscalYear: 2026, BatchKey: "b",
			Lines: []gen.PlanBatchLine{{CostCenterID: gen.NewOptUUID(p.c.Admin), AccountID: p.office, FiscalPeriod: 1,
				Amount: gen.Money{Amount: "1.00", Currency: "EUR"}}}}, gen.ApplyPlanBatchParams{})
		return err
	}, func(ctx context.Context) error {
		_, err := h.LockPlanCategory(ctx, gen.LockPlanCategoryParams{ID: cat, IfMatch: `"1"`})
		return err
	})
	if err := errors.Join(batch, lockErr); err != nil {
		t.Fatal(err)
	}
	wantList(t, "plan locked after the batch", p.lines(t, ""), []string{"1000/520000/1 1.00"})
	p.Problem(409, "controlling.plan_category_locked", "POST", "/v1/plan-batches", p.batchBody(cat.String(), "c", line(p.c.Admin, p.office, 1, "2.00")), "")
}

// TestPlanBatchConcurrentReplay: the same batch sent twice at once is
// applied once: the second waits for the category the first holds, then
// finds the first's batch and answers it as replayed.
func TestPlanBatchConcurrentReplay(t *testing.T) {
	p := setup(t)
	h := endpoints(t)
	cat := uuid.MustParse(p.category(t, "PLAN"))
	var replayed []bool
	apply := func(ctx context.Context) error {
		res, err := h.ApplyPlanBatch(ctx, &gen.PlanBatchCreate{PlanCategoryID: cat, LegalEntityID: p.DE, FiscalYear: 2026, BatchKey: "b",
			Lines: []gen.PlanBatchLine{{CostCenterID: gen.NewOptUUID(p.c.Admin), AccountID: p.office, FiscalPeriod: 1,
				Amount: gen.Money{Amount: "1.00", Currency: "EUR"}}}}, gen.ApplyPlanBatchParams{})
		if err == nil {
			replayed = append(replayed, res.(*gen.PlanBatchHeaders).Response.Replayed)
		}
		return err
	}
	if err := errors.Join(apitest.Serialized(t, p.Tenant, p.Tenant.Human, apply, apply)); err != nil {
		t.Fatal(err)
	}
	want(t, "first and second replayed", fmt.Sprint(replayed), "[false true]")
	want(t, "events", len(p.events(t, "plan_batch_applied")), 1)
	var batches int
	pgtest.Scan(t, `SELECT count(*) FROM controlling.plan_batch WHERE tenant_id = $1`, []any{p.Tenant.ID}, &batches)
	want(t, "batches", batches, 1)
}
