package payables

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// SubmitPermission is what an employee submits their own expense reports
// and reads them with (ADR-0074 As built V111a): a person is named an
// employee only when they may use it in the company.
const SubmitPermission = "payables.expense.submit"

// The statuses of an expense employee: EmployeeActive, the person submits
// as the employee; EmployeeRemoved, removed and kept as a record.
const (
	EmployeeActive  = "active"
	EmployeeRemoved = "removed"
)

func init() {
	// A second assignment in force of a person, or of an employee, in a
	// company, whether it comes after the first or races it (000599).
	problem.RegisterConstraint("expense_employee_one_per_person", func() *problem.Problem {
		return problem.Conflict("payables.person_assigned", "The person is an employee of the company already: a person submits as one employee "+
			"at a time, so the assignment in force (listExpenseEmployees?principal=&status=active) is removed first.")
	})
	problem.RegisterConstraint("expense_employee_one_per_employee", func() *problem.Problem {
		return problem.Conflict("payables.employee_assigned", "The employee is another person's in the company already: an employee is one "+
			"person's at a time, so the assignment in force (listExpenseEmployees?employee_id=&status=active) is removed first.")
	})
}

// People names principals (identity context): an expense employee's
// person and who removed the assignment. An id the tenant has no
// principal of is absent.
type People interface {
	PersonNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// personRef is a principal as an expense employee names it.
var personRef = idref.Kind{Name: "principal", Context: "identity"}

// ExpenseEmployee is a row of payables.expense_employee (ADR-0074 As
// built V111a): in a company, the person submits expense reports of the
// employee alone, until the assignment is removed. EmployeeNumber is the
// employee's when the person was named.
type ExpenseEmployee struct {
	ID             uuid.UUID
	LegalEntityID  uuid.UUID
	PrincipalID    uuid.UUID
	EmployeeID     uuid.UUID
	EmployeeNumber string
	RemovedAt      *time.Time
	RemovedBy      *uuid.UUID
	Version        int32
	CreatedAt      time.Time
	CreatedBy      uuid.UUID
	UpdatedAt      time.Time
	UpdatedBy      uuid.UUID
}

// Status is EmployeeRemoved for a removed assignment, EmployeeActive
// otherwise.
func (a ExpenseEmployee) Status() string {
	if a.RemovedAt != nil {
		return EmployeeRemoved
	}
	return EmployeeActive
}

const employeeSelect = `SELECT a.id, a.legal_entity_id, a.principal_id, a.employee_id, a.employee_number, a.removed_at, a.removed_by, a.version,
		a.created_at, a.created_by, a.updated_at, a.updated_by
	FROM payables.expense_employee a`

func scanEmployee(row pgx.Row) (ExpenseEmployee, error) {
	var a ExpenseEmployee
	err := row.Scan(&a.ID, &a.LegalEntityID, &a.PrincipalID, &a.EmployeeID, &a.EmployeeNumber, &a.RemovedAt, &a.RemovedBy, &a.Version,
		&a.CreatedAt, &a.CreatedBy, &a.UpdatedAt, &a.UpdatedBy)
	return a, errs.Wrapf(err, "scan expense employee")
}

// readEmployee reads an assignment of a legal entity the caller may act
// in, under its row lock when forUpdate (ADR-0008); another company's is
// not found, so ids cannot be probed (04 §4.9).
func readEmployee(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (ExpenseEmployee, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return ExpenseEmployee{}, fmt.Errorf("payables: company access for expense employee %s: %w", id, err)
	}
	q := employeeSelect + ` WHERE a.id = $1`
	if forUpdate {
		q += ` FOR UPDATE OF a`
	}
	a, err := scanEmployee(tx.QueryRow(ctx, q, id))
	if err := authz.Visible(err, access, a.LegalEntityID, problem.NotFoundOf("expense employee"), "payables: read expense employee %s", id); err != nil {
		return ExpenseEmployee{}, err
	}
	return a, nil
}

// EmployeeInput is an assignment as a client makes it.
type EmployeeInput struct {
	LegalEntityID uuid.UUID
	PrincipalID   uuid.UUID
	EmployeeID    uuid.UUID
}

// AssignEmployee names the person who is, in a company the caller may
// act in, an employee for expense reports (ADR-0074 As built V111a): the
// employee a supplier usable in the company, as an expense report's is
// checked (parties), the person an active person who may act in the
// company and use SubmitPermission (employeeAssignable). A person or an
// employee with an assignment in force is refused by the database, 409
// payables.person_assigned or payables.employee_assigned. The audit
// record is written in the request's transaction; nothing is posted and
// no event is published: the assignment changes nothing outside the
// context.
func (e *Endpoints) AssignEmployee(ctx context.Context, in EmployeeInput) (ExpenseEmployee, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return ExpenseEmployee{}, err
	}
	le, sup, err := e.parties(ctx, in.LegalEntityID, in.EmployeeID, "employee_id", "The employee cannot be paid: ")
	if err != nil {
		return ExpenseEmployee{}, err
	}
	if err := employeeAssignable(ctx, in.PrincipalID, le); err != nil {
		return ExpenseEmployee{}, err
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO payables.expense_employee (tenant_id, id, legal_entity_id, principal_id, employee_id, employee_number,
			created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7)`, p.TenantID, id, le.ID, in.PrincipalID, in.EmployeeID, sup.Number, p.ID); err != nil {
		return ExpenseEmployee{}, fmt.Errorf("payables: name person %s employee %s: %w", in.PrincipalID, in.EmployeeID, err)
	}
	a, err := readEmployee(ctx, tx, id, false)
	if err != nil {
		return ExpenseEmployee{}, err
	}
	return a, recordEmployee(ctx, "payables.expense_employee.assign", a)
}

// employeeAssignable refuses a person who is not an active person of the
// tenant who may act in the company and use SubmitPermission: someone who
// could not submit a report would be named for nothing, and an agent or a
// service never submits one.
func employeeAssignable(ctx context.Context, principal uuid.UUID, le tenancy.Entity) error {
	a, err := authz.AssignableWith(ctx, principal, le.ID, SubmitPermission)
	if err != nil {
		return fmt.Errorf("payables: person %s: %w", principal, err)
	}
	if want := a.Requirement(le.Code, SubmitPermission); want != "" {
		return problem.Unprocessable("payables.expense_employee_invalid", "An employee for expense reports is an active person of the tenant who "+
			"may act in the company and may use "+SubmitPermission+", not an agent, a service, a blocked or an unknown principal, or a person "+
			"without the company's access or the permission.", problem.FieldError{Field: "principal_id", Code: "invalid", Message: want})
	}
	return nil
}

// RemoveEmployee removes an assignment in force once, with the caller's
// version of it (ADR-0008): the assignment is read under its row lock,
// its version compared, a removed one refused (409
// payables.expense_employee_removed), and the update is guarded by its
// being in force. The person then submits as nobody in the company until
// named again; reports already submitted stay.
func (e *Endpoints) RemoveEmployee(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (ExpenseEmployee, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return ExpenseEmployee{}, err
	}
	a, err := readEmployee(ctx, tx, id, true)
	if err != nil {
		return ExpenseEmployee{}, err
	}
	if err := ifMatch(a.Version); err != nil {
		return ExpenseEmployee{}, err
	}
	if a.RemovedAt != nil {
		return ExpenseEmployee{}, problem.Conflict("payables.expense_employee_removed", "The assignment is removed already; an assignment is removed once.")
	}
	if _, err := tx.Exec(ctx, `UPDATE payables.expense_employee SET removed_at = now(), removed_by = $2, version = version + 1, updated_by = $2
		WHERE id = $1 AND removed_at IS NULL`, id, p.ID); err != nil {
		return ExpenseEmployee{}, fmt.Errorf("payables: remove expense employee %s: %w", id, err)
	}
	if a, err = readEmployee(ctx, tx, id, false); err != nil {
		return ExpenseEmployee{}, err
	}
	return a, recordEmployee(ctx, "payables.expense_employee.remove", a)
}

// recordEmployee adds the audit record of an assignment's change, with
// its company, person (by id alone: no person's name is in the record),
// employee and status (ADR-0011). An assignment publishes no event: it
// changes nothing outside the context. Without events audit.Record fails
// only outside a unit of work, which reqctx.Request refused before.
func recordEmployee(ctx context.Context, action string, a ExpenseEmployee) error {
	return audit.Record(ctx, action, "payables.expense_employee", a.ID, map[string]any{"legal_entity_id": a.LegalEntityID,
		"principal_id": a.PrincipalID, "employee_id": a.EmployeeID, "employee_number": a.EmployeeNumber, "status": a.Status()})
}

// employeeRefs is what a page of assignments is shown with: their
// companies, employees, the names of the people they name and who
// removed them, and whether each person may still submit in each company.
type employeeRefs struct {
	companies map[uuid.UUID]tenancy.Entity
	employees map[uuid.UUID]string
	people    map[uuid.UUID]string
	active    map[uuid.UUID]map[uuid.UUID]bool
}

// employeeReferences reads what the assignments name by id, once each.
func (e *Endpoints) employeeReferences(ctx context.Context, page []ExpenseEmployee) (employeeRefs, error) {
	refs := employeeRefs{companies: map[uuid.UUID]tenancy.Entity{}, active: map[uuid.UUID]map[uuid.UUID]bool{}}
	byCompany := map[uuid.UUID][]uuid.UUID{}
	var employees, people []uuid.UUID
	for _, a := range page {
		byCompany[a.LegalEntityID] = append(byCompany[a.LegalEntityID], a.PrincipalID)
		employees, people = append(employees, a.EmployeeID), append(people, a.PrincipalID)
		if a.RemovedBy != nil {
			people = append(people, *a.RemovedBy)
		}
	}
	for _, le := range slices.SortedFunc(maps.Keys(byCompany), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) {
		entity, _, err := e.LegalEntities.Entity(ctx, le) // a stored row's legal entity exists
		if err != nil {
			return employeeRefs{}, err
		}
		refs.companies[le] = entity
		if refs.active[le], err = authz.Holders(ctx, byCompany[le], le, SubmitPermission); err != nil {
			return employeeRefs{}, fmt.Errorf("payables: people of expense employees of company %s: %w", le, err)
		}
	}
	names, err := e.Partners.Names(ctx, employees)
	if err != nil {
		return employeeRefs{}, fmt.Errorf("payables: employees of %d expense employees: %w", len(page), err)
	}
	refs.employees = make(map[uuid.UUID]string, len(names))
	for id, n := range names {
		refs.employees[id] = n.Name
	}
	slices.SortFunc(people, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if refs.people, err = idref.Resolve(ctx, e.People.PersonNames, slices.Compact(people), personRef); err != nil {
		return employeeRefs{}, fmt.Errorf("payables: people of %d expense employees: %w", len(page), err)
	}
	return refs, nil
}

// employeeToAPI is an assignment as the API gives it: its company by code
// and name, its person by name and whether the person may still submit,
// its employee by number and name, who removed it by name.
func employeeToAPI(a ExpenseEmployee, r employeeRefs) gen.ExpenseEmployee {
	le := r.companies[a.LegalEntityID]
	out := gen.ExpenseEmployee{ID: a.ID, Version: a.Version, CreatedAt: a.CreatedAt, CreatedBy: a.CreatedBy, UpdatedAt: a.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(a.UpdatedBy), LegalEntityID: a.LegalEntityID, CompanyCode: le.Code, CompanyName: le.Name, PrincipalID: a.PrincipalID,
		PrincipalName: r.people[a.PrincipalID], PrincipalActive: r.active[a.LegalEntityID][a.PrincipalID], EmployeeID: a.EmployeeID,
		EmployeeNumber: a.EmployeeNumber, EmployeeName: r.employees[a.EmployeeID], Status: a.Status(), RemovedAt: apitypes.OptDateTime(a.RemovedAt),
		RemovedBy: apitypes.OptUUID(a.RemovedBy)}
	if a.RemovedBy != nil {
		out.RemovedByName.SetTo(r.people[*a.RemovedBy])
	}
	return out
}

// shownEmployee is an assignment as the API gives it, with what it names.
func (e *Endpoints) shownEmployee(ctx context.Context, a ExpenseEmployee) (gen.ExpenseEmployee, error) {
	r, err := e.employeeReferences(ctx, []ExpenseEmployee{a})
	if err != nil {
		return gen.ExpenseEmployee{}, err
	}
	return employeeToAPI(a, r), nil
}

// CreateExpenseEmployee implements POST /v1/expense-employees.
func (e *Endpoints) CreateExpenseEmployee(ctx context.Context, req *gen.ExpenseEmployeeCreate, _ gen.CreateExpenseEmployeeParams) (gen.CreateExpenseEmployeeRes, error) {
	a, err := e.AssignEmployee(ctx, EmployeeInput{LegalEntityID: req.LegalEntityID, PrincipalID: req.PrincipalID, EmployeeID: req.EmployeeID})
	if err != nil {
		return nil, err
	}
	out, err := e.shownEmployee(ctx, a)
	if err != nil {
		return nil, err
	}
	return &gen.ExpenseEmployeeHeaders{ETag: gen.NewOptString(etag.Format(a.Version)), Response: out}, nil
}

// RemoveExpenseEmployee implements POST /v1/expense-employees/{id}:remove.
func (e *Endpoints) RemoveExpenseEmployee(ctx context.Context, params gen.RemoveExpenseEmployeeParams) (gen.RemoveExpenseEmployeeRes, error) {
	a, err := e.RemoveEmployee(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	out, err := e.shownEmployee(ctx, a)
	if err != nil {
		return nil, err
	}
	return &gen.ExpenseEmployeeHeaders{ETag: gen.NewOptString(etag.Format(a.Version)), Response: out}, nil
}

var employeeSort = pagination.Sort{Default: "created_at", DefaultDesc: true, Fields: []pagination.Field{
	{Name: "created_at", Column: "a.created_at", Type: "timestamptz"},
}}

// ListExpenseEmployees implements GET /v1/expense-employees: the
// assignments of the companies the caller may act in, the latest first.
func (e *Endpoints) ListExpenseEmployees(ctx context.Context, params gen.ListExpenseEmployeesParams) (gen.ListExpenseEmployeesRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, employee := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.EmployeeID)
	person := apitypes.MeOrID(params.Principal, p.ID)
	scope := fmt.Sprintf("listExpenseEmployees|%s|%s|%s|%s", le, person, employee, params.Status.Value)
	ks, err := e.Pages.Keyset(employeeSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("payables: page of expense employees: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("payables: company access for expense employees: %w", err)
	}
	q, args := ks.SQL(employeeSelect+` WHERE ($1 OR a.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR a.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR a.principal_id = $4) AND ($5::uuid IS NULL OR a.employee_id = $5)
		AND ($6 = '' OR ($6 = 'active' AND a.removed_at IS NULL) OR ($6 = 'removed' AND a.removed_at IS NOT NULL))`,
		[]any{access.All, access.IDs, le, person, employee, params.Status.Value})
	rows, _ := tx.Query(ctx, q, args...)
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExpenseEmployee, error) { return scanEmployee(r) })
	if err != nil {
		return nil, fmt.Errorf("payables: list expense employees: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, found, func(a ExpenseEmployee) (string, uuid.UUID) { return pagination.Instant(a.CreatedAt), a.ID },
		func(page []ExpenseEmployee) (employeeRefs, error) { return e.employeeReferences(ctx, page) }, employeeToAPI)
	if err != nil {
		return nil, err
	}
	return &gen.ExpenseEmployeePage{Items: items, NextPageToken: next}, nil
}
