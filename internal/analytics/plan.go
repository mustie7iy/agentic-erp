package analytics

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/config"
)

// The plans (dataset plan_lines v1, T56i3; ADR-0050 §8, ADR-0044 As built
// T56i3): one fact per current plan line of a category, a cost center's,
// a profit center's or, without a center, the account's (center_kind
// account, V169; no plan metric reads it), on an account in the company's local
// currency, debit positive as on the journal, dated the first day of its
// fiscal period, so the semantic calendar puts it in the month its actuals
// are posted in. A query of a metric read from them names one category
// (Query.PlanCategory): two categories' plans are never added together.

// PlanLines is the plans' fact dataset; the store reads its date as no
// posting date (DataThrough).
const PlanLines = "plan_lines"

// PlanFilter is the plan category q names as a filter of a metric read
// from the plans, which both paths apply to the plan's lines alone (a
// journal line has no category); ok is false for any other metric.
func PlanFilter(met *Metric, q Query) (Filter, bool) {
	if met.Source != PlanLines {
		return Filter{}, false
	}
	return Filter{Dim: "plan_category", Op: "in", Values: []string{q.PlanCategory}}, true
}

// ReadsPlan reports whether metric name of m is read from the plans, or
// derived from one that is: its value is of the plan category a query
// names.
func ReadsPlan(m *Model, name string) bool {
	return slices.ContainsFunc(m.BaseMetrics(name), func(b string) bool { return m.Metric(b).Source == PlanLines })
}

// checkPlan refuses a query of a plan that names no plan category or
// names a ledger, and a plan category that is no category's code. A plan
// is compared with the leading ledger (ADR-0050 §8: no plan per parallel
// ledger), so a parallel ledger's actuals are never set against it.
func checkPlan(m *Model, q Query) error {
	if q.PlanCategory != "" && !config.PlanCategoryCode.MatchString(q.PlanCategory) {
		return fmt.Errorf("plan category %q is not a plan category's code", q.PlanCategory)
	}
	var planned []string
	for _, name := range q.Measures {
		if ReadsPlan(m, name) {
			planned = append(planned, name)
		}
	}
	switch {
	case planned == nil:
		return nil
	case q.PlanCategory == "":
		return fmt.Errorf("%s read a plan: name its plan category (plan_category), as two categories' plans are never added together",
			strings.Join(planned, ", "))
	case q.Ledger != "":
		return fmt.Errorf("%s read a plan, which is compared with the leading ledger: leave the ledger out", strings.Join(planned, ", "))
	}
	return nil
}

// planLine is a plan line as GET /v1/plan-lines lists it: a cost center's,
// a profit center's (by id and code) or one without a center (V169).
type planLine struct {
	ID               string
	CategoryID       string `json:"plan_category_id"`
	FiscalYear       int    `json:"fiscal_year"`
	FiscalPeriod     int    `json:"fiscal_period"`
	CostCenterID     string `json:"cost_center_id"`
	CostCenterCode   string `json:"cost_center_code"`
	ProfitCenterID   string `json:"profit_center_id"`
	ProfitCenterCode string `json:"profit_center_code"`
	AccountNumber    string `json:"account_number"`
	AccountName      string `json:"account_name"`
	Amount           amount
}

// centerKind is the line's center_kind: a cost center's, a profit
// center's, or, planned without a center (V169), the account's, which
// neither center plan's metric reads.
func (l planLine) centerKind() string {
	switch {
	case l.CostCenterID != "":
		return "cost_center"
	case l.ProfitCenterID != "":
		return "profit_center"
	}
	return "account"
}

// fiscalPeriod is a posting period as GET /v1/fiscal-periods lists it.
type fiscalPeriod struct {
	FiscalYear int    `json:"fiscal_year"`
	Period     int    `json:"period"`
	StartDate  string `json:"start_date"`
}

// period keys a fiscal year's period.
type period struct{ year, number int }

// readPlanCategories records the plan categories' codes by id, for the
// plans alone.
func (s Source) readPlanCategories(ctx context.Context, b *factBuilder) error {
	if !s.builds(PlanLines) {
		return nil
	}
	list, err := apitools.List[struct{ ID, Code string }](ctx, s.API, "/v1/plan-categories", nil)
	if err != nil {
		return fmt.Errorf("analytics: the plan categories: %w", err)
	}
	b.categories = make(map[string]string, len(list))
	for _, c := range list {
		b.categories[c.ID] = c.Code
	}
	return nil
}

// addPlan adds the legal entity's current plan lines of every fiscal year
// its calendar has to plan_lines, each dated the first day of its period:
// the earliest of the company's ledgers' periods of that year and number,
// as the extractor dates them (ledger.Setup gives every ledger of a
// company one calendar's periods, ADR-0045).
func (s Source) addPlan(ctx context.Context, b *factBuilder, le legalEntity, byLE url.Values) error {
	if !s.builds(PlanLines) {
		return nil
	}
	periods, err := apitools.List[fiscalPeriod](ctx, s.API, "/v1/fiscal-periods", byLE)
	if err != nil {
		return fmt.Errorf("analytics: the fiscal periods of %s: %w", le.Code, err)
	}
	starts := map[period]string{}
	var years []int
	for _, p := range periods {
		k := period{p.FiscalYear, p.Period}
		if start, seen := starts[k]; !seen || p.StartDate < start {
			starts[k] = p.StartDate
		}
		if !slices.Contains(years, p.FiscalYear) {
			years = append(years, p.FiscalYear)
		}
	}
	slices.Sort(years)
	for _, year := range years {
		lines, err := apitools.List[planLine](ctx, s.API, "/v1/plan-lines", url.Values{"legal_entity_id": byLE["legal_entity_id"], "fiscal_year": {strconv.Itoa(year)}})
		if err != nil {
			return fmt.Errorf("analytics: the plan lines of %s in %d: %w", le.Code, year, err)
		}
		for _, l := range lines {
			if err := b.addPlanLine(le, l, starts); err != nil {
				return err
			}
		}
	}
	return nil
}

// addPlanLine adds one plan line. Its date is no posting date, so it does
// not advance DataThrough: a plan of next December says nothing of how far
// the actuals reach.
func (b *factBuilder) addPlanLine(le legalEntity, l planLine, starts map[period]string) error {
	start, ok := starts[period{l.FiscalYear, l.FiscalPeriod}]
	if !ok {
		return fmt.Errorf("plan line %s: the company has no period %d of %d", l.ID, l.FiscalPeriod, l.FiscalYear)
	}
	dims := map[string]string{"company": le.Code, "plan_category": b.categories[l.CategoryID], "center_kind": l.centerKind(),
		"account": l.AccountNumber, "account_name": l.AccountName, "cost_center": l.CostCenterCode, "profit_center": l.ProfitCenterCode}
	if b.centers != nil {
		b.centers.dims(dims, l.CostCenterID, l.ProfitCenterID, "")
	}
	amt, err := b.minor(l.Amount)
	if err == nil {
		err = b.fiscalDims(dims, start)
	}
	if err != nil {
		return fmt.Errorf("plan line %s: %w", l.ID, err)
	}
	b.f.Tables[PlanLines] = append(b.f.Tables[PlanLines], Fact{ID: l.ID, Dims: dims, Amount: amt, Currency: l.Amount.Currency})
	return nil
}
