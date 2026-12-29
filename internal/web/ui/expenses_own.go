package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The employee's own expense pages (lane scrpur; ADR-0074 As built
// V111a, ADR-0085): my expense reports, the form that submits one (the
// accountant's, expenses.go, without the employee), who is an employee
// and the form that names one.

// The pages' paths and the fields of their own.
const (
	MyExpensesPath     = "/my-expense-reports"
	NewMyExpensePath   = MyExpensesPath + "/new"
	ExpEmployeesPath   = "/expense-employees"
	NewExpEmployeePath = ExpEmployeesPath + "/new"
	ExpEmployeeRemove  = "remove"
	FieldExpPerson     = "person"
	expEmployeeFormID  = "expense-employee"
)

// MyExpensesFor and ExpEmployeesFor are the lists with the query.
func MyExpensesFor(q url.Values) string   { return listPath(MyExpensesPath, q) }
func ExpEmployeesFor(q url.Values) string { return listPath(ExpEmployeesPath, q) }

// MyExpenses is the list of the person's own reports
// (listMyExpenseReports), on the list template; done says a report was
// just submitted.
func MyExpenses(s Shell, l ExpenseList, done i18n.Key) templ.Component {
	page := statusList{Title: i18n.ExpOwnTitle, Lead: i18n.ExpOwnLead, TabsLabel: i18n.ExpTabs, NewLabel: i18n.ExpOwnNew,
		RefusedTitle: i18n.ExpRefused, Path: MyExpensesPath, FilterID: "my-expenses-company", New: l.New, Status: l.Status, Tabs: l.Tabs,
		Companies: l.Companies, Invalid: l.Invalid, Refusal: l.Refusal}.page(func() ds.Table { return expensesTable(l) })
	if page.Notice == nil {
		page.Notice = journalNotice("my-expense-done", done, nil)
	}
	return Screen(s, page)
}

// myExpenseForm is the page of the form that submits the person's own
// report (submitExpenseReport).
func myExpenseForm(f ExpenseForm) templ.Component {
	title := ds.M(i18n.ExpOwnNewTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ExpOwnTitle), Href: MyExpensesPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.ExpOwnNewLead)}
	if f.Barred {
		return barredPage(header, i18n.ExpOwnBarredTitle, i18n.ExpOwnBarred)
	}
	return ds.FormPage{Header: header, Notice: journalNotice("", "", f.Refusal), Form: expenseForm(f)}
}

// ExpEmployeeAction is the removal of an assignment at its version.
type ExpEmployeeAction struct{ ID, Action, CSRF, ETag, Key string }

// ExpEmployeeRow is an assignment in the list: the person (Inactive:
// one who may no longer submit) and the employee, a business partner.
type ExpEmployeeRow struct {
	Company, Person, RemovedBy string
	Inactive                   bool
	Employee                   PartyName
	Status                     Label
	Since                      time.Time
	Removed                    *time.Time
	Remove                     *ExpEmployeeAction
}

// ExpEmployeeList is the list of who is an employee
// (listExpenseEmployees): the statuses as tabs, the companies to filter
// by, a page of assignments, the way to name one, what was just done,
// the refusal of a removal just tried (Acted) and the list's own.
type ExpEmployeeList struct {
	Tabs      []StatusTab
	Status    string
	Companies []Option
	Rows      []ExpEmployeeRow
	More, New string
	Done      i18n.Key
	Acted     *Refusal
	Invalid   bool
	Refusal   *Refusal
}

// ExpEmployees is the list, on the list template.
func ExpEmployees(s Shell, l ExpEmployeeList) templ.Component {
	page := statusList{Title: i18n.ExpEmployeesTitle, Lead: i18n.ExpEmployeesLead, TabsLabel: i18n.ExpEmployeesTabs, NewLabel: i18n.ExpEmployeeNew,
		RefusedTitle: i18n.ExpEmployeesRefused, Path: ExpEmployeesPath, FilterID: "expense-employees-company", New: l.New, Status: l.Status, Tabs: l.Tabs,
		Companies: l.Companies, Invalid: l.Invalid, Refusal: l.Refusal}.page(func() ds.Table { return expEmployeesTable(l) })
	page.Header.Breadcrumb = ds.Breadcrumb{{Label: ds.M(i18n.ExpTitle), Href: ExpensesPath}, {Label: ds.M(i18n.ExpEmployeesTitle)}}
	if page.Notice == nil {
		page.Notice = journalNotice("expense-employee-done", l.Done, l.Acted)
	}
	return Screen(s, page)
}

// expEmployeesTable is a page of assignments, the latest first.
func expEmployeesTable(l ExpEmployeeList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ExpEmployeesTitle),
		Columns: columns([]i18n.Key{i18n.InvoiceCompany, i18n.ExpEmployeePerson, i18n.ExpEmployee, i18n.ExpStatus, i18n.ExpEmployeeSince,
			i18n.ExpEmployeeRemovedAt, i18n.ExpEmployeeActions}),
		Empty: ds.Empty{Icon: "person", Title: ds.M(i18n.ExpEmployeesEmpty)}, Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		person := []templ.Component{ds.Data(r.Person)}
		if r.Inactive {
			person = append(person, ds.Tag{Label: ds.M(i18n.ExpEmployeeInactive), Tone: ds.Warning, Small: true})
		}
		tone := ds.Neutral
		if r.Status.Key == i18n.ExpEmployeeActive {
			tone = ds.Success
		}
		var removed, action templ.Component = ds.Dash, ds.Dash
		if r.Removed != nil {
			removed = ds.Group(ds.Date(*r.Removed), ds.Data(r.RemovedBy))
		}
		if a := r.Remove; a != nil {
			action = ds.ActionForm{ID: "expense-employee-" + a.ID, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
				Submit: ds.Button{Label: ds.M(i18n.ExpEmployeeRemoveButton), Kind: ds.Danger, Size: "xs",
					Attrs: templ.Attributes{"id": "expense-employee-" + a.ID + "-button"}}}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{party(r.Company), ds.Group(person...), partyCell(r.Employee), labelTag(r.Status, tone),
			ds.Date(r.Since), removed, action}})
	}
	return t
}

// ExpEmployeeForm is the form that names an employee
// (createExpenseEmployee): the companies and the people it offers, the
// employees' pick list, searched in the company chosen (ADR-0087; the
// suppliers it suggests to a person who may not read that list), what
// was typed, what is wrong with it and the API's refusal. Barred is the
// page of a person who may not assign employees.
type ExpEmployeeForm struct {
	Barred            bool
	CSRF, Key         string
	Companies, People []Option
	Employees         []Option
	Employee          Lookup
	Values            map[string]string
	Errors            map[string]FormSaid
	Refusal           *Refusal
}

// NewExpEmployee is the form, on the form template.
func NewExpEmployee(s Shell, f ExpEmployeeForm) templ.Component {
	title := ds.M(i18n.ExpEmployeeNewTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ExpTitle), Href: ExpensesPath},
		{Label: ds.M(i18n.ExpEmployeesTitle), Href: ExpEmployeesPath}, {Label: title}}, Title: title, Sub: ds.M(i18n.ExpEmployeeNewLead)}
	if f.Barred {
		return Screen(s, barredPage(header, i18n.ExpEmployeeBarredTitle, i18n.ExpEmployeeBarred))
	}
	people := []ds.Option{{Value: "", Label: ds.M(i18n.ExpEmployeeChoosePerson)}}
	for _, o := range f.People {
		people = append(people, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Value == f.Values[FieldExpPerson]})
	}
	fields := []ds.Field{
		{Kind: ds.SelectField, ID: expEmployeeFormID + "-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.ScrChooseCompany)}}, options(f.Companies)...)},
		{Kind: ds.SelectField, ID: expEmployeeFormID + "-person", Name: FieldExpPerson, Label: ds.M(i18n.ExpEmployeePerson),
			Help: ds.M(i18n.ExpEmployeePersonHint), Required: true, Options: people},
		offered(ds.Field{ID: expEmployeeFormID + "-employee", Name: FieldExpEmployee, Label: ds.M(i18n.ExpEmployee), Help: ds.M(i18n.ExpEmployeeHint),
			Required: true, Code: true, Attrs: typed(expenseEmployees)}, f.Employee.Search("#"+expEmployeeFormID+"-company")),
	}
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	form := ds.Form{ID: expEmployeeFormID, Action: NewExpEmployeePath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.ExpEmployeeWho), Fields: fields}},
		Body:     suggestionsUnless(f.Employee, ds.Suggestions{ID: expenseEmployees, Options: options(f.Employees)}),
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.ExpEmployeeNameButton), Kind: ds.Primary, Submit: true,
			Attrs: templ.Attributes{"id": expEmployeeFormID + "-submit"}}, ds.Button{Label: ds.M(i18n.ExpEmployeeBack), Href: ExpEmployeesPath, Kind: ds.Subtle})}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: expEmployeeFormID + "-errors", Title: ds.M(i18n.ScrFormErrors), Items: wrong}
	}
	return Screen(s, ds.FormPage{Header: header, Notice: journalNotice("", "", f.Refusal), Form: form})
}
