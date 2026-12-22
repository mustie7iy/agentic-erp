package payables_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/approvals"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/payables"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Employees submit their own expense reports (V111a, ADR-0074 As built):
// an administrator names, per company, the person who is an employee;
// the person submits reports of that employee alone and reads them, and
// an accountant posts them.

// employeeOf is the JSON of an assignment of the person as the employee
// in the company.
func employeeOf(company, person, employee uuid.UUID) string {
	return fmt.Sprintf(`{"legal_entity_id": %q, "principal_id": %q, "employee_id": %q}`, company, person, employee)
}

// name names the person employee e.Supplier in company 2000 and returns
// the assignment's id and entity tag.
func (e expenseEnv) name(t *testing.T, person uuid.UUID) (string, string) {
	t.Helper()
	got, tag := e.Must(201, "POST", "/v1/expense-employees", employeeOf(e.DE, person, e.Supplier), "")
	return id(got), tag
}

// own is a report body of the caller's own in company 2000.
func (e expenseEnv) own(lines ...string) string {
	return fmt.Sprintf(`{"legal_entity_id": %q, "description": "Trip to Hamburg", "lines": [%s]}`, e.DE, strings.Join(lines, ", "))
}

// fieldsOf are the named fields of an object as "name value", joined.
func fieldsOf(m map[string]any, names ...string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = fmt.Sprintf("%s %v", n, m[n])
	}
	return strings.Join(out, ", ")
}

// numbers are a page's document numbers, in its order.
func numbers(page map[string]any) string {
	var out []string
	for _, r := range page["items"].([]any) {
		out = append(out, r.(map[string]any)["document_number"].(string))
	}
	return strings.Join(out, " ")
}

// TestExpenseSubmittedByTheEmployee (V111a and V111b acceptance): Ben is
// named the employee BP90000001 of company 2000; he submits his own
// report, which is created submitted and marked his, waiting for the
// controller's approval (a company without expense_approval_tiers),
// reads it among his reports with the one an accountant entered for him,
// never another employee's; an accountant cannot post it until an
// approver approves it, then posts it, each change audited and published
// with its status before.
// Someone who is no employee of the company is refused; once Ben's
// assignment is removed he submits nothing more and reads none.
func TestExpenseSubmittedByTheEmployee(t *testing.T) {
	e := setupExpenses(t)
	ben := e.Person(t, "Ben Buyer")
	assignment, tag := e.name(t, ben.ID)
	ownLines := []string{expenseLine(e.today, "TRAVEL", "119.00", `, "tax_code": "V1", "description": "Train ticket"`), expenseLine(e.today, "MEALS", "50.00", "")}
	r, rtag := e.As(ben).Must(201, "POST", "/v1/me/expense-reports", e.own(ownLines...), "")
	want := fmt.Sprintf("status submitted, submitted_by_employee true, employee_id %s, employee_number BP90000001, created_by %s, version 1", e.Supplier, ben.ID)
	if got := fieldsOf(r, "status", "submitted_by_employee", "employee_id", "employee_number", "created_by", "version"); got != want || rtag != `"1"` {
		t.Errorf("submitted: got %s %s, want %s \"1\"", got, rtag, want)
	}
	request := e.Pending(t, id(r))
	if got, want := fmt.Sprintf("%v %v %v", request["id"], request["title"], request["requester_id"]),
		fmt.Sprintf("%v Expense report %v of employee BP90000001: 169.00 EUR %s", r["workflow_request_id"], r["document_number"], ben.ID); got != want {
		t.Errorf("approval request: got %s, want %s", got, want)
	}
	if got := expenseLines(r); got != "1 TRAVEL Travel 520000 Office Supplies 119.00 V1 19.00 100.00 Train ticket, 2 MEALS Meals 530000 IT Services 50.00 - 0.00 50.00 -" {
		t.Errorf("lines: got %s, want the tax taken out of the gross as an entered report's", got)
	}
	entered, _ := e.Must(201, "POST", "/v1/expense-reports", e.trip(), "")
	other, _ := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Vendor, expenseLine(e.today, "TRAVEL", "1.00", "")), "")
	for _, c := range []struct{ name, query, want string }{
		{"his reports", "?order_by=document_number", r["document_number"].(string) + " " + entered["document_number"].(string)},
		{"submitted", "?status=submitted", r["document_number"].(string)},
		{"another employee's by number", "?document_number=" + other["document_number"].(string), ""},
		{"in company 1000", "?legal_entity_id=" + e.US.String(), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if page, _ := e.As(ben).In(t).Must(200, "GET", "/v1/me/expense-reports"+c.query, "", ""); numbers(page) != c.want {
				t.Errorf("got %q, want %q", numbers(page), c.want)
			}
		})
	}
	if page, _ := e.Must(200, "GET", "/v1/me/expense-reports", "", ""); numbers(page) != "" {
		t.Errorf("an accountant who is no employee: got %q, want none", numbers(page))
	}
	e.Problem(409, "payables.invalid_status", "POST", "/v1/expense-reports/"+id(r)+":post", "", rtag)
	e.As(ben).Problem(403, "workflow.own_request", "POST", "/v1/approval-requests/"+request["id"].(string)+":approve", `{"comment": "mine"}`, `"1"`)
	e.Approve(t, id(r))
	approved, atag := e.Must(200, "GET", "/v1/expense-reports/"+id(r), "", "")
	if got := fieldsOf(approved, "status", "version", "updated_by"); got != "status approved, version 2, updated_by "+e.Approver.ID.String() {
		t.Errorf("approved: got %s, want approved by the approver, version 2", got)
	}
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", atag)
	if got := fieldsOf(posted, "status", "submitted_by_employee", "version"); got != "status posted, submitted_by_employee true, version 3" {
		t.Errorf("posted: got %s, want posted, still the employee's, version 3", got)
	}
	var published []map[string]any
	for _, p := range apitest.Published(t, e.Tenant, outbox.Event{Context: "payables", Name: "expense_report_changed"}) {
		if p["expense_report_id"] == id(r) {
			published = append(published, p)
		}
	}
	changes := make([]string, len(published))
	for i, p := range published {
		changes[i] = fmt.Sprintf("%v>%v", p["status_before"], p["status"])
	}
	if got, want := strings.Join(changes, " "), "<nil>>submitted submitted>approved approved>posted"; got != want {
		t.Errorf("events: got %s, want %s", got, want)
	}
	audits, _ := e.Must(200, "GET", "/v1/audit-events?object_type=payables.expense_report&object_id="+id(r), "", "")
	if got := actions(audits); got != "payables.expense_report.approve payables.expense_report.post payables.expense_report.submit" {
		t.Errorf("audit trail: got %s, want submit, approve and post", got)
	}

	e.Problem(422, "payables.not_an_employee", "POST", "/v1/me/expense-reports", e.own(ownLines...), "")
	e.As(ben).Problem(422, "payables.not_an_employee", "POST", "/v1/me/expense-reports",
		strings.Replace(e.own(ownLines...), e.DE.String(), e.US.String(), 1), "")
	e.Must(200, "POST", "/v1/expense-employees/"+assignment+":remove", "", tag)
	e.As(ben).Problem(422, "payables.not_an_employee", "POST", "/v1/me/expense-reports", e.own(ownLines...), "")
	if page, _ := e.As(ben).Must(200, "GET", "/v1/me/expense-reports", "", ""); numbers(page) != "" {
		t.Errorf("after the removal: got %q, want none", numbers(page))
	}
}

// actions are an audit page's actions, sorted.
func actions(page map[string]any) string {
	var out []string
	for _, a := range page["items"].([]any) {
		out = append(out, a.(map[string]any)["action"].(string))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// TestExpenseSubmissionRefused: a submitted report's lines are checked as
// an entered one's, a refusal naming the line's field, and an employee
// no longer usable in the company is refused; nothing is submitted.
func TestExpenseSubmissionRefused(t *testing.T) {
	e := setupExpenses(t)
	ben := e.Person(t, "Ben Buyer")
	e.name(t, ben.ID)
	for name, c := range map[string]struct{ body, code, field string }{
		"an unknown expense type": {e.own(expenseLine(e.today, "GIFTS", "10.00", "")), "payables.unknown_expense_type", "lines[0].expense_type"},
		"zero":                    {e.own(expenseLine(e.today, "TRAVEL", "0.00", "")), "payables.invalid_amount", "lines[0].amount.amount"},
	} {
		t.Run(name, func(t *testing.T) {
			p := e.As(ben).In(t).Problem(422, c.code, "POST", "/v1/me/expense-reports", c.body, "")
			if errs, _ := p["errors"].([]any); len(errs) == 0 || errs[0].(map[string]any)["field"] != c.field {
				t.Errorf("refused field: got %v, want %s", p["errors"], c.field)
			}
		})
	}
	pgtest.Exec(t, `UPDATE partner.supplier_company SET is_posting_blocked = true, version = version + 1 WHERE partner_id = $1`, e.Supplier)
	p := e.As(ben).Problem(422, "payables.supplier_not_usable", "POST", "/v1/me/expense-reports", e.own(expenseLine(e.today, "TRAVEL", "1.00", "")), "")
	if p["errors"].([]any)[0].(map[string]any)["field"] != "legal_entity_id" {
		t.Errorf("an employee not usable: got %v, want the refusal on legal_entity_id, the one field naming the employee's company", p["errors"])
	}
	if page, _ := e.Must(200, "GET", "/v1/expense-reports", "", ""); len(page["items"].([]any)) != 0 {
		t.Errorf("reports submitted: got %v, want none", page["items"])
	}
}

// TestExpenseApprovalRouting (V111b): company 2000's
// expense_approval_tiers approve a report up to 100.00 at once, created
// approved without a request and posted as it is; a larger one waits for
// the controller, whose rejection makes it rejected and whose withdrawal
// by Ben makes it withdrawn, neither ever posted. A report no longer
// submitted refuses the request's outcome.
func TestExpenseApprovalRouting(t *testing.T) {
	e := setupExpensesWith(t, func(doc *config.Config) {
		expenseTypes(doc)
		doc.Company("2000").ExpenseApprovalTiers = []config.ApprovalTier{{UpTo: "100.00"},
			{Steps: []config.ApprovalStep{{Role: approvals.DefaultExpenseApprovalRole, Approvals: 1}}}}
	})
	ben := e.Person(t, "Ben Buyer")
	e.name(t, ben.ID)
	small, stag := e.As(ben).Must(201, "POST", "/v1/me/expense-reports", e.own(expenseLine(e.today, "MEALS", "100.00", "")), "")
	if got := fieldsOf(small, "status", "workflow_request_id"); got != "status approved, workflow_request_id <nil>" {
		t.Errorf("within the first tier: got %s, want approved at once, no request", got)
	}
	if posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(small)+":post", "", stag); posted["status"] != "posted" {
		t.Errorf("posting an approved report: got %v, want posted", posted["status"])
	}
	large := expenseLine(e.today, "MEALS", "100.01", "")
	rejected, _ := e.As(ben).Must(201, "POST", "/v1/me/expense-reports", e.own(large), "")
	request := e.Pending(t, id(rejected))
	e.As(e.Approver).Must(200, "POST", "/v1/approval-requests/"+request["id"].(string)+":reject", `{"comment": "No receipt"}`, `"1"`)
	withdrawn, _ := e.As(ben).Must(201, "POST", "/v1/me/expense-reports", e.own(large), "")
	request = e.Pending(t, id(withdrawn))
	e.As(ben).Must(200, "POST", "/v1/approval-requests/"+request["id"].(string)+":cancel", `{"comment": "Wrong trip"}`, `"1"`)
	for name, c := range map[string]struct {
		report map[string]any
		want   string
	}{"rejected": {rejected, "rejected"}, "withdrawn": {withdrawn, "withdrawn"}} {
		t.Run(name, func(t *testing.T) {
			got, tag := e.In(t).Must(200, "GET", "/v1/expense-reports/"+id(c.report), "", "")
			if got["status"] != c.want || got["workflow_request_id"] == nil {
				t.Errorf("status: got %v %v, want %s, naming its request", got["status"], got["workflow_request_id"], c.want)
			}
			e.In(t).Problem(409, "payables.invalid_status", "POST", "/v1/expense-reports/"+id(c.report)+":post", "", tag)
		})
	}
	err := apitest.InRequest(t, e.Tenant, e.Approver, func(ctx context.Context) error {
		return payables.ExpenseApprovals{Endpoints: endpoints(nil)}.Approved(ctx, uuid.MustParse(id(small)), uuid.New())
	})
	if p := problem.From(err); err == nil || p.Code != "payables.invalid_status" {
		t.Errorf("a posted report approved: got %v, want 409 payables.invalid_status", err)
	}
}

// TestExpenseSubmissionAfterTheCompanyAccessEnds: a person whose access
// to the company ended is no employee there although named one: they
// submit nothing more and read none of the employee's reports.
func TestExpenseSubmissionAfterTheCompanyAccessEnds(t *testing.T) {
	e := setupExpenses(t)
	reader := e.Reader(t, "A colleague of company 2000", e.DE)
	e.name(t, reader.ID)
	r, _ := e.As(reader).Must(201, "POST", "/v1/me/expense-reports", e.own(expenseLine(e.today, "TRAVEL", "1.00", "")), "")
	if page, _ := e.As(reader).Must(200, "GET", "/v1/me/expense-reports", "", ""); numbers(page) != r["document_number"] {
		t.Fatalf("with the access: got %q, want %s", numbers(page), r["document_number"])
	}
	pgtest.Exec(t, `UPDATE identity.company_access SET valid_to = current_date, ended_at = now(), ended_by = $2 WHERE tenant_id = $1 AND principal_id = $2`,
		e.Tenant.ID, reader.ID)
	e.As(reader).Problem(422, "payables.not_an_employee", "POST", "/v1/me/expense-reports", e.own(expenseLine(e.today, "TRAVEL", "1.00", "")), "")
	if page, _ := e.As(reader).Must(200, "GET", "/v1/me/expense-reports", "", ""); numbers(page) != "" {
		t.Errorf("after the access ended: got %q, want none", numbers(page))
	}
}

// TestExpenseEmployees: an assignment is read with its company, person
// and employee by name, and whether the person may still submit; a
// person is one employee, and an employee one person, at a time in a
// company; a removal is kept with who removed it, once, at the version
// read; the list filters by company, person (me or an id), employee and
// status; each change is audited with the person's id and no name.
func TestExpenseEmployees(t *testing.T) {
	e := setupExpenses(t)
	ben, ada := e.Person(t, "Ben Buyer"), e.Person(t, "Ada Admin")
	ben2000, benTag := e.name(t, ben.ID)
	got, _ := e.Must(200, "GET", "/v1/expense-employees?principal="+ben.ID.String(), "", "")
	row := got["items"].([]any)[0].(map[string]any)
	want := fmt.Sprintf("company_code 2000, company_name Acme GmbH, principal_id %s, principal_name Ben Buyer, principal_active true, employee_id %s, "+
		"employee_number BP90000001, employee_name BP90000001, status active, version 1", ben.ID, e.Supplier)
	if g := fieldsOf(row, "company_code", "company_name", "principal_id", "principal_name", "principal_active", "employee_id", "employee_number",
		"employee_name", "status", "version"); g != want {
		t.Errorf("Ben's assignment: got %s, want %s", g, want)
	}
	e.Problem(409, "payables.person_assigned", "POST", "/v1/expense-employees", employeeOf(e.DE, ben.ID, e.Vendor), "")
	e.Problem(409, "payables.employee_assigned", "POST", "/v1/expense-employees", employeeOf(e.DE, ada.ID, e.Supplier), "")
	ada2000, _ := e.Must(201, "POST", "/v1/expense-employees", employeeOf(e.DE, ada.ID, e.Vendor), "")
	e.Must(201, "POST", "/v1/expense-employees", employeeOf(e.US, ben.ID, e.Supplier), "")

	removed, removedTag := e.Must(200, "POST", "/v1/expense-employees/"+ben2000+":remove", "", benTag)
	if g, w := fieldsOf(removed, "status", "removed_by", "removed_by_name", "version"),
		"status removed, removed_by "+e.Tenant.Human.ID.String()+", removed_by_name human, version 2"; g != w {
		t.Errorf("removed: got %s, want %s", g, w)
	}
	e.Problem(409, "payables.expense_employee_removed", "POST", "/v1/expense-employees/"+ben2000+":remove", "", removedTag)
	e.Problem(412, "request.version_mismatch", "POST", "/v1/expense-employees/"+id(ada2000)+":remove", "", `"7"`)
	pgtest.Exec(t, `UPDATE identity.principal SET status = 'blocked', version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, ada.ID)

	list := func(t *testing.T, query string) string {
		t.Helper()
		page, _ := e.In(t).Must(200, "GET", "/v1/expense-employees"+query, "", "")
		var out []string
		for _, a := range page["items"].([]any) {
			m := a.(map[string]any)
			out = append(out, fmt.Sprintf("%v %v %v %v", m["company_code"], m["principal_name"], m["status"], m["principal_active"]))
		}
		return strings.Join(out, ", ")
	}
	for _, c := range []struct{ name, query, want string }{
		{"every one, the latest first", "", "1000 Ben Buyer active true, 2000 Ada Admin active false, 2000 Ben Buyer removed true"},
		{"a page of one", "?page_size=1", "1000 Ben Buyer active true"},
		{"company 2000", "?legal_entity_id=" + e.DE.String(), "2000 Ada Admin active false, 2000 Ben Buyer removed true"},
		{"Ben's", "?principal=" + ben.ID.String(), "1000 Ben Buyer active true, 2000 Ben Buyer removed true"},
		{"mine, none", "?principal=me", ""},
		{"of an employee", "?employee_id=" + e.Vendor.String(), "2000 Ada Admin active false"},
		{"active", "?status=active", "1000 Ben Buyer active true, 2000 Ada Admin active false"},
		{"removed", "?status=removed", "2000 Ben Buyer removed true"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if g := list(t, c.query); g != c.want {
				t.Errorf("got %q, want %q", g, c.want)
			}
		})
	}
	var audits int
	var named bool
	pgtest.Scan(t, `SELECT count(*), bool_or(detail::text LIKE '%Ben%' OR detail::text LIKE '%Ada%') FROM audit.audit_event
		WHERE tenant_id = $1 AND action LIKE 'payables.expense_employee.%' AND detail->>'principal_id' IS NOT NULL`, []any{e.Tenant.ID}, &audits, &named)
	if audits != 4 || named {
		t.Errorf("audit records: got %d, a name in one %v; want 4, three made and one removed, by person id alone", audits, named)
	}
}

// TestExpenseEmployeeRefusals: an agent, a service, an unknown principal,
// a blocked person, a person without the company's access and a person
// without the permission to submit are refused as the person, each with
// the rule it broke; an employee that is no business partner, one not
// usable and a company the caller may not act in are refused naming
// their fields; an unknown assignment is not found.
func TestExpenseEmployeeRefusals(t *testing.T) {
	e := setupExpenses(t)
	blocked := e.Person(t, "Blocked Person")
	pgtest.Exec(t, `UPDATE identity.principal SET status = 'blocked', version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, blocked.ID)
	elsewhere := e.Reader(t, "A colleague of company 1000", e.US)
	noRole := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, all_companies, status, created_by,
		updated_by) VALUES ($1, $2, 'human', $3, $4, 'No role', true, 'active', $2, $2)`, e.Tenant.ID, noRole, pgtest.Issuer(t), "human|"+noRole.String())
	unusable := e.NewSupplier(t, "BP90000003")
	pgtest.Exec(t, `UPDATE partner.supplier_company SET is_posting_blocked = true, version = version + 1 WHERE partner_id = $1`, unusable)
	ok := e.Tenant.Human.ID
	for _, c := range []struct{ name, body, code, field, message string }{
		{"an agent", employeeOf(e.DE, e.Tenant.Agent.ID, e.Supplier), "payables.expense_employee_invalid", "principal_id", "an active person of the tenant"},
		{"a service", employeeOf(e.DE, e.Tenant.Service.ID, e.Supplier), "payables.expense_employee_invalid", "principal_id", "an active person of the tenant"},
		{"an unknown principal", employeeOf(e.DE, uuid.New(), e.Supplier), "payables.expense_employee_invalid", "principal_id", "an active person of the tenant"},
		{"a blocked person", employeeOf(e.DE, blocked.ID, e.Supplier), "payables.expense_employee_invalid", "principal_id", "an active person of the tenant"},
		{"a person of another company", employeeOf(e.DE, elsewhere.ID, e.Supplier), "payables.expense_employee_invalid", "principal_id",
			"a person with access to company 2000"},
		{"a person without the permission", employeeOf(e.DE, noRole, e.Supplier), "payables.expense_employee_invalid", "principal_id",
			"a person who may use payables.expense.submit"},
		{"an employee that is no business partner", employeeOf(e.DE, ok, uuid.New()), "request.reference_not_found", "employee_id", ""},
		{"an employee not usable", employeeOf(e.DE, ok, unusable), "payables.supplier_not_usable", "employee_id", ""},
		{"a company the caller may not act in", employeeOf(uuid.New(), ok, e.Supplier), "request.reference_not_found", "legal_entity_id", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := e.In(t).Problem(422, c.code, "POST", "/v1/expense-employees", c.body, "")
			b, _ := json.Marshal(p["errors"])
			if errs := string(b); !strings.Contains(errs, `"field":"`+c.field+`"`) || !strings.Contains(errs, c.message) {
				t.Errorf("errors: got %v, want one naming %s: %s", errs, c.field, c.message)
			}
		})
	}
	e.Problem(404, "request.not_found", "POST", "/v1/expense-employees/"+uuid.NewString()+":remove", "", `"1"`)
}

// TestExpenseSubmissionDatabaseFailures calls every handler of employees'
// submissions outside a unit of work and with each of its database
// statements failing in turn.
func TestExpenseSubmissionDatabaseFailures(t *testing.T) {
	e := setupExpenses(t)
	h := endpoints(nil)
	ben := e.Person(t, "Ben Buyer")
	assignment, _ := e.name(t, ben.ID)
	r, _ := e.As(ben).Must(201, "POST", "/v1/me/expense-reports", e.own(expenseLine(e.today, "MEALS", "5.00", "")), "")
	lines := []gen.ExpenseReportLineCreate{{ExpenseDate: date(e.today), ExpenseType: "MEALS", Amount: gen.Money{Amount: "5.00", Currency: "EUR"}}}
	for name, c := range map[string]struct {
		as   pgtest.Actor
		call func(ctx context.Context) error
	}{
		"submit": {ben, func(ctx context.Context) error {
			_, err := h.SubmitExpenseReport(ctx, &gen.ExpenseReportSubmit{LegalEntityID: e.DE, Lines: lines}, gen.SubmitExpenseReportParams{})
			return err
		}},
		"approve": {e.Approver, func(ctx context.Context) error {
			return payables.ExpenseApprovals{Endpoints: h}.Approved(ctx, uuid.MustParse(id(r)), uuid.New())
		}},
		"list mine": {ben, func(ctx context.Context) error {
			_, err := h.ListMyExpenseReports(ctx, gen.ListMyExpenseReportsParams{})
			return err
		}},
		"assign": {e.Tenant.Human, func(ctx context.Context) error {
			_, err := h.CreateExpenseEmployee(ctx, &gen.ExpenseEmployeeCreate{LegalEntityID: e.US, PrincipalID: ben.ID, EmployeeID: e.Vendor},
				gen.CreateExpenseEmployeeParams{})
			return err
		}},
		"list": {e.Tenant.Human, func(ctx context.Context) error {
			_, err := h.ListExpenseEmployees(ctx, gen.ListExpenseEmployeesParams{})
			return err
		}},
		"remove": {e.Tenant.Human, func(ctx context.Context) error {
			_, err := h.RemoveExpenseEmployee(ctx, gen.RemoveExpenseEmployeeParams{ID: uuid.MustParse(assignment), IfMatch: "*"})
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := c.call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, c.as, name, c.call)
		})
	}
	for name, call := range map[string]func(ctx context.Context) error{
		"a page size of 0 of mine": func(ctx context.Context) error {
			_, err := h.ListMyExpenseReports(ctx, gen.ListMyExpenseReportsParams{PageSize: gen.NewOptInt32(0)})
			return err
		},
		"a page size of 0": func(ctx context.Context) error {
			_, err := h.ListExpenseEmployees(ctx, gen.ListExpenseEmployeesParams{PageSize: gen.NewOptInt32(0)})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, call); err == nil {
				t.Error("got nil error, want a refusal")
			}
		})
	}
	if r["status"] != "submitted" {
		t.Errorf("the report: got %v, want submitted", r["status"])
	}
}
