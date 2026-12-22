package controlling

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The margin levels compared (ADR-0075 As built V165): the margin level
// report's figures beside the same periods of the fiscal year before, read
// by the ledger in the same statement, or beside a plan category's current
// plan of the year and periods, one kind of its lines (as a close's plan
// basis, ADR-0058 §9, so an amount planned on a cost center and on a
// profit center counts once), read here and added up by the ledger into
// the same groups. A line's variance is its amount less the comparison's,
// in percent of the comparison's absolute value as the close's variance
// report gives it.

// The bases a margin level report is compared with (compare_with).
const (
	compareWithPlan         = "plan"
	compareWithPreviousYear = "previous_year"
)

// levelComparison is the comparison asked for, resolved: what the API
// shows of it and what the ledger reads.
type levelComparison struct {
	shown  gen.MarginLevelComparison
	ledger ledger.Comparison
}

// levelCompareParams are the parameters that ask for a comparison, and
// the kind of plan line plan_centers names once check has read it.
type levelCompareParams struct {
	with, centers gen.OptString
	category      gen.OptUUID
	kind          pcKind
}

// check refuses a comparison the parameters cannot ask for, naming every
// field refused, in the parameters' order: an unknown basis or kind of plan
// line, and a plan category or kind of plan line missing with a plan or
// given without one. With a plan it keeps the kind of line asked for.
func (p *levelCompareParams) check() error {
	plan := p.with.Set && p.with.Value == compareWithPlan
	var refused []problem.FieldError
	if p.with.Set && !plan && p.with.Value != compareWithPreviousYear {
		refused = append(refused, problem.FieldError{Field: "compare_with", Code: "unknown", Message: "plan or previous_year"})
	}
	for _, f := range []struct {
		field string
		set   bool
	}{{"plan_category_id", p.category.Set}, {"plan_centers", p.centers.Set}} {
		switch {
		case f.set && !plan:
			refused = append(refused, problem.FieldError{Field: f.field, Code: "invalid", Message: "only with compare_with=plan"})
		case !f.set && plan:
			refused = append(refused, problem.FieldError{Field: f.field, Code: "required", Message: "required with compare_with=plan"})
		}
	}
	if plan && p.centers.Set {
		var err error
		if p.kind, err = linesOfKind(p.centers.Value); err != nil {
			refused = append(refused, problem.FieldError{Field: "plan_centers", Code: "unknown", Message: "cost, profit or account"})
		}
	}
	if len(refused) > 0 {
		return problem.BadRequest("request.invalid_parameter", "The comparison asked for is not one the report can make.", refused...)
	}
	return nil
}

// comparison resolves the comparison asked for, nil without one: the year
// before's, or the plan's amounts per account, which reading needs
// controlling.plan.read besides the report's permissions.
func (b marginBasis) comparison(ctx context.Context, p levelCompareParams, year int32) (*levelComparison, error) {
	switch {
	case !p.with.Set:
		return nil, nil
	case p.with.Value == compareWithPreviousYear:
		return &levelComparison{shown: gen.MarginLevelComparison{Basis: compareWithPreviousYear, FiscalYear: year - 1},
			ledger: ledger.Comparison{PreviousYear: true}}, nil
	}
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	if err := authz.Require(ctx, "controlling.plan.read"); err != nil {
		return nil, err
	}
	c := levelComparison{shown: gen.MarginLevelComparison{Basis: compareWithPlan, FiscalYear: year}}
	var code, name string
	err = tx.QueryRow(ctx, `SELECT code, name FROM controlling.plan_category WHERE id = $1`, p.category.Value).Scan(&code, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, problem.ReferenceNotFound("plan_category_id", "plan category", "a plan category of the tenant")
	}
	if err != nil {
		return nil, fmt.Errorf("controlling: plan category %s: %w", p.category.Value, err)
	}
	c.shown.PlanCategoryID.SetTo(p.category.Value)
	c.shown.PlanCategoryCode.SetTo(code)
	c.shown.PlanCategoryName.SetTo(name)
	c.shown.PlanCenters.SetTo(p.centers.Value)
	if c.ledger.Plan, err = planAmounts(ctx, tx, p.category.Value, b.le.ID, year, b.from, b.to, p.kind); err != nil {
		return nil, err
	}
	return &c, nil
}

// compareLines sets each line's amount in the comparison, its variance and
// the variance in percent of the comparison's absolute value (none on a
// zero comparison), computed exactly (ADR-0005) and rounded to two places
// half away from zero, and the comparison's figures that are no line.
func (b marginBasis) compareLines(lines []gen.MarginLevelLine, c *levelComparison, actual, compared ledger.Groups) error {
	now, was := b.levelEntries(actual), b.levelEntries(compared)
	for i := range lines {
		variance, err := money.Diff(now[i].value, was[i].value)
		if err != nil {
			return fmt.Errorf("controlling: variance of %s: %w", lines[i].Code, err)
		}
		lines[i].ComparisonAmount.SetTo(b.amount(was[i].value))
		lines[i].Variance.SetTo(b.amount(variance))
		if was[i].value != 0 {
			lines[i].VariancePercent.SetTo(gen.Decimal(money.PercentOfMagnitude(variance, was[i].value)))
		}
	}
	c.shown.NotGrouped, c.shown.PeriodResult = b.amount(compared.NotGrouped), b.amount(compared.Result)
	return nil
}
