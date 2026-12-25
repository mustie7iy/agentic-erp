package web

import (
	"maps"
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The employee's own expense pages (lane scrpur; ADR-0074 As built
// V111a, ADR-0052 §2, ADR-0085): my expense reports
// (listMyExpenseReports) and the form that submits one
// (submitExpenseReport, human-only), which is the accountant's form
// without the employee, who is always the person's own; and who is an
// employee (listExpenseEmployees), the form that names one
// (createExpenseEmployee) and an assignment's removal at its version
// (removeExpenseEmployee), both human-only. Every amount shown is the
// API's.

// expOwnRoutes routes the lane's pages; scrpur.go lists it.
func (s *Server) expOwnRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.MyExpensesPath, s.signedIn(s.myExpenses))
	route("GET "+ui.NewMyExpensePath, s.signedIn(s.newMyExpense))
	route("POST "+ui.NewMyExpensePath, s.signedIn(s.csrf(s.submitMyExpense)))
	route("GET "+ui.ExpEmployeesPath, s.signedIn(s.expEmployees))
	route("GET "+ui.NewExpEmployeePath, s.signedIn(s.newExpEmployee))
	route("POST "+ui.NewExpEmployeePath, s.signedIn(s.csrf(s.createExpEmployee)))
	route("POST "+ui.ExpEmployeesPath+"/{id}/"+ui.ExpEmployeeRemove, s.signedIn(s.csrf(s.removeExpEmployee)))
}

// The operations' x-permissions.
const (
	permSubmitExpenses  = "payables.expense.submit"
	permAssignEmployees = "payables.expense.employee.assign"
)

// The pages' reads.
var (
	opMyExpenses     = []Operation{opMe, opCompanies, {ID: "listMyExpenseReports", HiddenBy: permSubmitExpenses}}
	opMyExpenseNew   = []Operation{opMe, opCompanies}
	opExpEmployees   = []Operation{opMe, opCompanies, {ID: "listExpenseEmployees", HiddenBy: permReadExpenses}}
	opExpEmployeeNew = []Operation{opMe, opCompanies, {ID: "listPrincipals", HiddenBy: permReadAccess}, opNames, opSupplier}
)

// expOwnScreens are the operations each route calls.
var expOwnScreens = map[string][]Operation{
	"GET /my-expense-reports":     opMyExpenses,
	"GET /my-expense-reports/new": opMyExpenseNew,
	"POST /my-expense-reports/new": append([]Operation{{ID: "submitExpenseReport", HiddenBy: permSubmitExpenses, HumanOnly: true},
		{ID: "listCostCenters", Lookup: true}}, opMyExpenseNew...),
	"GET /expense-employees":     opExpEmployees,
	"GET /expense-employees/new": opExpEmployeeNew,
	"POST /expense-employees/new": append([]Operation{{ID: "createExpenseEmployee", HiddenBy: permAssignEmployees, HumanOnly: true},
		{ID: "listBusinessPartners", Lookup: true}}, opExpEmployeeNew...),
	"POST /expense-employees/{id}/remove": append([]Operation{{ID: "removeExpenseEmployee", HiddenBy: permAssignEmployees, HumanOnly: true}},
		opExpEmployees...),
}

// expOwnProblems are the payables' problems with the employees' own.
var expOwnProblems = func() map[string]i18n.Key {
	out := maps.Clone(payablesProblems)
	maps.Copy(out, i18n.ExpOwnProblems)
	return out
}()

// The assignments' statuses and the list's tabs (every status first).
var (
	expEmployeeStatuses = map[string]i18n.Key{"active": i18n.ExpEmployeeActive, "removed": i18n.ExpEmployeeRemoved}
	expEmployeeTabs     = []string{"", "active", "removed"}
)

// myExpenses is the list of the person's own reports: a company's or
// every company's the person is an employee of, the latest first, by
// status. A report's page is linked for a person who may read reports.
func (s *Server) myExpenses(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), without(r.URL.Query(), "done") // what was just done is said once, not kept in the list's links
	l := ui.ExpenseList{Tabs: statusTabsOf(ui.MyExpensesFor, without(q, ui.FieldPage), expTabs, expStatuses, i18n.InvoicesStatusAll),
		Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	if m.may(permSubmitExpenses) {
		l.New = ui.NewMyExpensePath
	}
	params := gen.ListMyExpenseReportsParams{PageSize: gen.NewOptInt32(expensePageSize), OrderBy: gen.NewOptString("report_date desc"),
		Status: optional(l.Status)}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListMyExpenseReports(ctx, params)
		page, ok := readList[gen.ExpenseReportPage](s, w, r, p, m, "listMyExpenseReports", res, err, i18n.ExpRefused, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			l.Rows, l.More = expenseRows(page.Items), nextList(ui.MyExpensesFor, q, page.NextPageToken)
		}
	}
	for i := range l.Rows {
		if !m.may(permReadExpenses) {
			l.Rows[i].Path = ""
		}
	}
	var done i18n.Key
	if r.URL.Query().Get("done") == "submitted" {
		done = i18n.ExpOwnDone
	}
	s.render(w, r, status, ui.MyExpenses(s.page(i18n.ExpOwnTitle, ui.MyExpensesPath, p, m), l, done))
}

// newMyExpense is the form, fresh: its company the only one, in that
// company's currency, with one line.
func (s *Server) newMyExpense(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := expTyped{values: map[string]string{}, key: uuid.NewString()}
	if m.may(permSubmitExpenses) {
		ctx := r.Context()
		t.values[ui.FieldCompany] = datedCompany(r.URL.Query().Get(ui.FieldCompany), companyOptions(s.companies(ctx, m), ""))
		if e, known := s.entities(ctx, m)[uuidOr(t.values[ui.FieldCompany])]; known {
			t.values[ui.FieldExpCurrency] = e.LocalCurrency
		}
	}
	s.showMyExpenseForm(w, r, p, m, http.StatusOK, t, nil)
}

// showMyExpenseForm renders the form with status, what was typed and the
// API's refusal; to a person who may not submit reports it says so (403)
// and reads nothing more.
func (s *Server) showMyExpenseForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t expTyped, refused *ui.Refusal) {
	shell := s.page(i18n.ExpOwnNewTitle, ui.MyExpensesPath, p, m)
	if !m.may(permSubmitExpenses) {
		s.render(w, r, http.StatusForbidden, ui.NewExpense(shell, ui.ExpenseForm{Own: true, Barred: true}))
		return
	}
	f := ui.ExpenseForm{Own: true, CSRF: p.CSRF, Key: keptOrNew(t.key), Companies: companyOptions(s.companies(r.Context(), m), t.values[ui.FieldCompany]),
		Values: t.values, Errors: t.errs, LinesError: t.linesErr, CanAdd: len(t.lines) < maxExpLines, Refusal: refused}
	if len(t.lines) == 0 {
		t.lines = make([]expLine, 1)
	}
	for i, l := range t.lines {
		f.Lines = append(f.Lines, ui.ExpenseLine{No: i + 1, Values: l.values, Errors: l.errs, Refused: l.refused})
	}
	s.render(w, r, status, ui.NewExpense(shell, f))
}

// submitMyExpense submits the report as typed, the person's own: a line
// added draws the form again; wrong, each field says why and nothing is
// sent; done, the list says so and shows it, waiting for its approval;
// refused (the person no employee of the company among the reasons), the
// form says why with what was typed, the API's words on a line under it.
func (s *Server) submitMyExpense(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewMyExpensePath, i18n.ExpOwnBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := expRead(r.PostForm)
	t.key = key
	if !m.may(permSubmitExpenses) || r.PostForm.Get(ui.FieldOp) == ui.OpAdd {
		if len(t.lines) < maxExpLines {
			t.lines = append(t.lines, expLine{})
		}
		s.showMyExpenseForm(w, r, p, m, http.StatusOK, t, nil)
		return
	}
	body := &gen.ExpenseReportSubmit{}
	var valid bool
	if body.LegalEntityID, body.Description, body.Lines, valid = s.expParts(r.Context(), &t); !valid {
		s.showMyExpenseForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.SubmitExpenseReport(r.Context(), body, gen.SubmitExpenseReportParams{IdempotencyKey: key})
	if _, ok := res.(*gen.PostExpenseReportOKHeaders); ok {
		http.Redirect(w, r, ui.MyExpensesPath+"?done=submitted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "submitExpenseReport", res, err); show {
		t.key = "" // sent: a resubmit after the refusal is a new report
		refusedLines(prob, "lines[", func(i int, why string) {
			if i < len(t.lines) {
				t.lines[i].refused = append(t.lines[i].refused, why)
			}
		})
		s.showMyExpenseForm(w, r, p, m, int(prob.Status), t, explainIn(expOwnProblems, i18n.ExpOwnRefused, prob, m))
	}
}

// expEmployees is the list of who is, or was, an employee.
func (s *Server) expEmployees(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showExpEmployees(w, r, p, m, http.StatusOK, nil)
}

// showExpEmployees reads a page of assignments, the latest first, and
// renders the list with status: each active one with its removal at its
// version for a person who may assign employees, and the refusal of a
// removal just tried.
func (s *Server) showExpEmployees(w http.ResponseWriter, r *http.Request, p *person, m me, status int, acted *ui.Refusal) {
	ctx, q := r.Context(), without(r.URL.Query(), "done") // what was just done is said once, not kept in the list's links
	l := ui.ExpEmployeeList{Tabs: statusTabsOf(ui.ExpEmployeesFor, without(q, ui.FieldPage), expEmployeeTabs, expEmployeeStatuses, i18n.InvoicesStatusAll),
		Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)), Acted: acted,
		Done: map[string]i18n.Key{"named": i18n.ExpEmployeeDoneNamed, "removed": i18n.ExpEmployeeDoneRemoved}[r.URL.Query().Get("done")]}
	if m.may(permAssignEmployees) {
		l.New = ui.NewExpEmployeePath
	}
	params := gen.ListExpenseEmployeesParams{PageSize: gen.NewOptInt32(expensePageSize), Status: optional(l.Status)}
	valid := false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListExpenseEmployees(ctx, params)
		page, ok := readList[gen.ExpenseEmployeePage](s, w, r, p, m, "listExpenseEmployees", res, err, i18n.ExpEmployeesRefused, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			l.Rows, l.More = expEmployeeRows(page.Items, m, p), nextList(ui.ExpEmployeesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.ExpEmployees(s.page(i18n.ExpEmployeesTitle, ui.ExpensesPath, p, m), l))
}

// expEmployeeRows are a page of assignments as the API names them.
func expEmployeeRows(items []gen.ExpenseEmployee, m me, p *person) []ui.ExpEmployeeRow {
	out := make([]ui.ExpEmployeeRow, 0, len(items))
	for _, e := range items {
		row := ui.ExpEmployeeRow{Company: joined(e.CompanyCode, e.CompanyName), Person: e.PrincipalName, Inactive: !e.PrincipalActive,
			Employee: ui.PartyName{Number: e.EmployeeNumber, Name: e.EmployeeName}, Status: labelOf(expEmployeeStatuses, e.Status), Since: e.CreatedAt,
			RemovedBy: e.RemovedByName.Or("")}
		if at, ok := e.RemovedAt.Get(); ok {
			row.Removed = &at
		}
		if e.Status == "active" && m.may(permAssignEmployees) {
			row.Remove = &ui.ExpEmployeeAction{ID: e.ID.String(), Action: ui.ExpEmployeesPath + "/" + e.ID.String() + "/" + ui.ExpEmployeeRemove, CSRF: p.CSRF,
				ETag: etag.Format(e.Version), Key: uuid.NewString()}
		}
		out = append(out, row)
	}
	return out
}

// removeExpEmployee removes the assignment at the version the list read
// it at: done, the list says so; refused, it says why.
func (s *Server) removeExpEmployee(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.ExpEmployeesPath, i18n.ExpEmployeeBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.RemoveExpenseEmployee(r.Context(), gen.RemoveExpenseEmployeeParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ExpenseEmployeeHeaders); ok {
		http.Redirect(w, r, ui.ExpEmployeesPath+"?done=removed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "removeExpenseEmployee", res, err); show {
		s.showExpEmployees(w, r, p, m, int(prob.Status), explainIn(expOwnProblems, i18n.ExpEmployeeRemoveRefused, prob, m))
	}
}

// expEmployeeFields are the naming form's fields.
var expEmployeeFields = []string{ui.FieldCompany, ui.FieldExpPerson, ui.FieldExpEmployee}

// newExpEmployee is the form that names an employee, fresh.
func (s *Server) newExpEmployee(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showExpEmployeeForm(w, r, p, m, http.StatusOK, map[string]string{}, nil, nil)
}

// showExpEmployeeForm renders the form with status: the companies, the
// people and the suppliers it suggests, what was typed, what is wrong
// with it and the API's refusal; to a person who may not assign
// employees it says so (403) and reads nothing more.
func (s *Server) showExpEmployeeForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, values map[string]string,
	errs map[string]ui.FormSaid, refused *ui.Refusal) {
	shell := s.page(i18n.ExpEmployeeNewTitle, ui.ExpensesPath, p, m)
	if !m.may(permAssignEmployees) {
		s.render(w, r, http.StatusForbidden, ui.NewExpEmployee(shell, ui.ExpEmployeeForm{Barred: true}))
		return
	}
	ctx := r.Context()
	if values[ui.FieldCompany] == "" {
		values[ui.FieldCompany] = datedCompany("", companyOptions(s.companies(ctx, m), ""))
	}
	s.render(w, r, status, ui.NewExpEmployee(shell, ui.ExpEmployeeForm{CSRF: p.CSRF, Key: uuid.NewString(),
		Companies: companyOptions(s.companies(ctx, m), values[ui.FieldCompany]), People: s.peopleChoices(ctx, p, m), Employees: s.supplierSuggestions(ctx, m),
		Values: values, Errors: errs, Refusal: refused}))
}

// createExpEmployee names the person the employee in the company: wrong,
// each field says why and nothing is sent; done, the list says so;
// refused (the person or the employee assigned already, or one of them
// not usable), the form says why with what was typed.
func (s *Server) createExpEmployee(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewExpEmployeePath, i18n.ExpEmployeeBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	values, errs := map[string]string{}, map[string]ui.FormSaid{}
	for _, name := range expEmployeeFields {
		values[name] = r.PostForm.Get(name)
	}
	if !m.may(permAssignEmployees) {
		s.showExpEmployeeForm(w, r, p, m, http.StatusForbidden, values, nil, nil)
		return
	}
	var body gen.ExpenseEmployeeCreate
	var err error
	if body.LegalEntityID, err = uuid.Parse(values[ui.FieldCompany]); err != nil {
		errs[ui.FieldCompany] = ui.FormSaid{Key: i18n.ScrCompanyNeeded}
	}
	if body.PrincipalID, err = uuid.Parse(values[ui.FieldExpPerson]); err != nil {
		errs[ui.FieldExpPerson] = ui.FormSaid{Key: i18n.ExpEmployeePersonNeeded}
	}
	if values[ui.FieldExpEmployee] == "" {
		errs[ui.FieldExpEmployee] = ui.FormSaid{Key: i18n.ExpEmployeeNeeded}
	} else if id, why := s.typedSupplier(r.Context(), values[ui.FieldExpEmployee]); why != "" {
		errs[ui.FieldExpEmployee] = ui.FormSaid{Key: why}
	} else {
		body.EmployeeID = id
	}
	if len(errs) > 0 {
		s.showExpEmployeeForm(w, r, p, m, http.StatusUnprocessableEntity, values, errs, nil)
		return
	}
	res, err := s.API.CreateExpenseEmployee(r.Context(), &body, gen.CreateExpenseEmployeeParams{IdempotencyKey: key})
	if _, ok := res.(*gen.ExpenseEmployeeHeaders); ok {
		http.Redirect(w, r, ui.ExpEmployeesPath+"?done=named", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createExpenseEmployee", res, err); show {
		s.showExpEmployeeForm(w, r, p, m, int(prob.Status), values, errs, explainIn(expOwnProblems, i18n.ExpEmployeeNameRefused, prob, m))
	}
}
