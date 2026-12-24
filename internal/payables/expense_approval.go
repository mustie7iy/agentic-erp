package payables

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/approvals"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// expensePath is where the API reads an expense report by its id.
const expensePath = "/v1/expense-reports/"

// ExpenseApprovals moves expense reports their employees submitted on
// when their approval requests complete (approvals.Handler,
// approvals.Locator; ADR-0074 As built V111b), in the decision's
// transaction.
type ExpenseApprovals struct{ Endpoints *Endpoints }

// Approved makes the report approved: an accountant may post it.
func (a ExpenseApprovals) Approved(ctx context.Context, report, _ uuid.UUID) error {
	return a.Endpoints.decideExpense(ctx, report, ExpenseApproved, "approve")
}

// Rejected makes the report rejected: it is never posted, and the
// employee submits a new one.
func (a ExpenseApprovals) Rejected(ctx context.Context, report, _ uuid.UUID, _ string) error {
	return a.Endpoints.decideExpense(ctx, report, ExpenseRejected, "reject")
}

// Cancelled makes the report withdrawn: its employee withdrew the request.
func (a ExpenseApprovals) Cancelled(ctx context.Context, report, _ uuid.UUID, _ string) error {
	return a.Endpoints.decideExpense(ctx, report, ExpenseWithdrawn, "withdraw")
}

// Resources is where the API reads each expense report.
func (ExpenseApprovals) Resources(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return approvals.Paths(expensePath+"%s", ids), nil
}

// decideExpense moves a submitted report to the status its request's
// outcome gives it, at its row lock (ADR-0008), audited and published
// with its status before. A report of a company the decider may not act
// in is not found, as for every other read of it: whoever approves an
// employee's report works in the employee's company.
func (e *Endpoints) decideExpense(ctx context.Context, id uuid.UUID, status, action string) error {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	r, err := expenseReport(ctx, tx, id, true)
	if err != nil {
		return err
	}
	if r.Status != ExpenseSubmitted {
		return problem.Conflict("payables.invalid_status", "Expense report "+r.DocumentNumber+" is "+r.Status+"; "+action+
			" requires status [\"submitted\"].")
	}
	if _, err := tx.Exec(ctx, `UPDATE payables.expense_report SET status = $2, version = version + 1, updated_by = $3 WHERE id = $1`,
		id, status, p.ID); err != nil {
		return fmt.Errorf("payables: %s expense report %s: %w", action, r.DocumentNumber, err)
	}
	decided, err := expenseReport(ctx, tx, id, false)
	if err != nil {
		return err
	}
	le, _, err := e.LegalEntities.Entity(ctx, r.LegalEntityID) // a report's legal entity exists
	if err != nil {
		return err
	}
	return e.recordExpense(ctx, "payables.expense_report."+action, decided, le.Code, &r.Status)
}
