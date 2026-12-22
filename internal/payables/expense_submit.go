package payables

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// SubmitInput is an employee's own expense report as the employee sends
// it: its employee is the caller's in the company.
type SubmitInput struct {
	LegalEntityID uuid.UUID
	Description   *string
	Lines         []ExpenseLineInput
}

// SubmitExpense has an employee submit their own expense report (ADR-0074
// As built V111a and V111b): the caller's assignment in force in the
// company names the employee (callerEmployee); the report is checked and
// numbered as an accountant's entry is (numberExpense), an employee who
// cannot be paid refused on legal_entity_id, the one field the submitter
// names; its approval is opened (requestExpenseApproval), and it is
// written marked SubmittedByEmployee, submitted or approved at once.
// Nothing is posted.
func (e *Endpoints) SubmitExpense(ctx context.Context, in SubmitInput) (ExpenseReport, error) {
	employee, err := callerEmployee(ctx, in.LegalEntityID)
	if err != nil {
		return ExpenseReport{}, err
	}
	report := ExpenseInput{LegalEntityID: in.LegalEntityID, EmployeeID: employee, Description: in.Description, Lines: in.Lines}
	n, err := e.numberExpense(ctx, report, "legal_entity_id")
	if err != nil {
		return ExpenseReport{}, err
	}
	w, err := e.requestExpenseApproval(ctx, n)
	if err != nil {
		return ExpenseReport{}, err
	}
	return e.writeExpense(ctx, report, n, w, "payables.expense_report.submit")
}

// callerEmployee is the employee the caller submits as in the company:
// their assignment in force, read FOR SHARE so that its removal waits for
// the submission, or runs first and the submission is refused (ADR-0008).
// A company the caller may not act in reads as one without an assignment
// (422 payables.not_an_employee), so companies cannot be probed.
func callerEmployee(ctx context.Context, legalEntity uuid.UUID) (uuid.UUID, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("payables: company access for submitting: %w", err)
	}
	var employee uuid.UUID
	err = tx.QueryRow(ctx, `SELECT employee_id FROM payables.expense_employee
		WHERE legal_entity_id = $1 AND principal_id = $2 AND removed_at IS NULL AND ($3 OR legal_entity_id = ANY($4)) FOR SHARE`,
		legalEntity, p.ID, access.All, access.IDs).Scan(&employee)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, problem.Invalid("payables.not_an_employee", "legal_entity_id", "You are not an employee of this company for expense reports: "+
			"an administrator names you one first (createExpenseEmployee).")
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("payables: employee of %s in company %s: %w", p.ID, legalEntity, err)
	}
	return employee, nil
}

// SubmitExpenseReport implements POST /v1/me/expense-reports.
func (e *Endpoints) SubmitExpenseReport(ctx context.Context, req *gen.ExpenseReportSubmit, _ gen.SubmitExpenseReportParams) (gen.SubmitExpenseReportRes, error) {
	in := SubmitInput{LegalEntityID: req.LegalEntityID, Description: apitypes.Ptr[string](req.Description), Lines: expenseLinesIn(req.Lines)}
	r, err := e.SubmitExpense(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := e.expenseAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.PostExpenseReportOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}

// ListMyExpenseReports implements GET /v1/me/expense-reports: the reports
// of the employees the caller is in force as, in the companies the caller
// may act in, whoever entered them.
func (e *Endpoints) ListMyExpenseReports(ctx context.Context, params gen.ListMyExpenseReportsParams) (gen.ListMyExpenseReportsRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le := apitypes.Ptr[uuid.UUID](params.LegalEntityID)
	scope := fmt.Sprintf("listMyExpenseReports|%s|%s|%s|%s", p.ID, le, params.Status.Value, params.DocumentNumber.Value)
	ks, err := e.Pages.Keyset(expenseSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("payables: page of my expense reports: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("payables: company access for my expense reports: %w", err)
	}
	query, args := ks.SQL(expenseSelect+` WHERE ($1 OR r.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR r.legal_entity_id = $3)
		AND EXISTS (SELECT FROM payables.expense_employee a WHERE a.tenant_id = r.tenant_id AND a.legal_entity_id = r.legal_entity_id
			AND a.employee_id = r.employee_id AND a.principal_id = $4 AND a.removed_at IS NULL)
		AND ($5 = '' OR r.status = $5) AND ($6 = '' OR r.document_number = $6)`,
		[]any{access.All, access.IDs, le, p.ID, params.Status.Value, params.DocumentNumber.Value})
	rows, _ := tx.Query(ctx, query, args...)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ExpenseReport, error) { return scanExpense(row) })
	if err != nil {
		return nil, fmt.Errorf("payables: list my expense reports: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, found, expenseKey(ks), func(page []ExpenseReport) (expenseRefs, error) {
		return e.expenseReferences(ctx, page)
	}, expenseAPI)
	if err != nil {
		return nil, err
	}
	return &gen.ExpenseReportPage{Items: items, NextPageToken: next}, nil
}

// expenseKey is a report's key in the page's order: its document number,
// or its report date.
func expenseKey(ks interface{ Field() string }) func(ExpenseReport) (string, uuid.UUID) {
	return func(r ExpenseReport) (string, uuid.UUID) {
		if ks.Field() == "document_number" {
			return r.DocumentNumber, r.ID
		}
		return r.ReportDate.Format(time.DateOnly), r.ID
	}
}
