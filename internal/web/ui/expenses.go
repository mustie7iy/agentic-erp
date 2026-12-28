package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Employees' expense reports (ADR-0074; lane scrpay): their list by
// status and company, a report's page with its lines, totals and posting,
// and the form that enters one with its lines. Every figure is the API's:
// a line's tax and net, a report's totals.

// The reports' addresses, the verb of a posting, and the form's fields:
// its header's, and each line's, one of each per line in the lines'
// order.
const (
	ExpensesPath       = "/expense-reports"
	NewExpensePath     = ExpensesPath + "/new"
	ExpensePost        = "post"
	FieldExpEmployee   = "employee"
	FieldExpCurrency   = "currency"
	FieldExpText       = "description"
	FieldExpLineDate   = "exp_date"
	FieldExpLineType   = "exp_type"
	FieldExpLineAmount = "exp_amount"
	FieldExpLineTax    = "exp_tax"
	FieldExpLineCenter = "exp_center"
	FieldExpLineText   = "exp_text"
	FieldExpLineRemove = "exp_remove"
	expenseFilter      = "expenses-company"
	expenseFormID      = "expense"
	expensePostID      = "expense-post"
	expenseEmployees   = "expense-employees"
	expenseCurrencies  = "expense-currencies"
)

// ExpenseLineFields are a line's fields in the form, in its columns'
// order.
var ExpenseLineFields = []string{FieldExpLineDate, FieldExpLineType, FieldExpLineAmount, FieldExpLineCurrency, FieldExpLineTax, FieldExpLineCenter, FieldExpLineText}

// ExpensePath is a report's page.
func ExpensePath(id string) string { return ExpensesPath + "/" + id }

// ExpensesFor is the list's address with its query.
func ExpensesFor(q url.Values) string { return listPath(ExpensesPath, q) }

// ExpenseList is the reports' list: its status tabs, the company filter,
// a page of reports, the way to a new one, and a filter that is not
// valid or the API's refusal.
type ExpenseList struct {
	Tabs      []StatusTab
	Status    string
	Companies []Option
	New       string
	Rows      []ExpenseRow
	More      string
	Invalid   bool
	Refusal   *Refusal
	Employees string // the way to who is an employee (expenses_own.go)
}

// ExpenseRow is one report in the list.
type ExpenseRow struct {
	Path, Number, Company, Description string
	Employee                           PartyName
	Date                               time.Time
	Status                             Label
	Gross, Tax                         Money
}

// Expenses is the list on the list template.
func Expenses(s Shell, l ExpenseList) templ.Component {
	page := statusList{Title: i18n.ExpTitle, Lead: i18n.ExpLead, TabsLabel: i18n.ExpTabs, NewLabel: i18n.ExpNew,
		RefusedTitle: i18n.ExpRefused, Path: ExpensesPath, FilterID: expenseFilter, New: l.New, Status: l.Status, Tabs: l.Tabs,
		Companies: l.Companies, Invalid: l.Invalid, Refusal: l.Refusal}.page(func() ds.Table { return expensesTable(l) })
	if l.Employees != "" {
		employees := ds.Button{Label: ds.M(i18n.ExpEmployeesTitle), Href: l.Employees}
		if page.Header.Actions == nil {
			page.Header.Actions = employees
		} else {
			page.Header.Actions = ds.Group(page.Header.Actions, employees)
		}
	}
	return Screen(s, page)
}

// expensesTable is a page of reports, the latest first.
func expensesTable(l ExpenseList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ExpTitle),
		Columns: columns([]i18n.Key{i18n.ExpNumber, i18n.ExpStatus, i18n.ExpDate, i18n.InvoiceCompany, i18n.ExpEmployee, i18n.ExpText, i18n.ExpGross,
			i18n.ExpTax}, i18n.ExpGross, i18n.ExpTax),
		Empty: ds.Empty{Icon: "receipt", Title: ds.M(i18n.ExpEmpty)}, Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), expStatus(r.Status), ds.Date(r.Date), party(r.Company),
			partyCell(r.Employee), ds.Data(r.Description), money(r.Gross), money(r.Tax)}})
	}
	return t
}

// expTones are the tones of the statuses the catalog names: waiting for
// its approval a warning, refused by it a danger, withdrawn neutral.
var expTones = map[string]string{"entered": ds.Info, "submitted": ds.Warning, "approved": ds.Info, "rejected": ds.Danger, "posted": ds.Success}

// expStatus is a report's status in its words.
func expStatus(l Label) ds.Tag { return labelTag(l, expTones[l.Raw]) }

// ExpenseDoc is a report's page: its facts and lines, whether its
// employee submitted it and the approval request it waits for or waited
// for (the request's page where the person may open it), what it
// posted, the notice of what was just done, the API's refusal and its
// posting while it may be posted (entered, or approved).
type ExpenseDoc struct {
	Number, Company, Description, Term string
	Employee                           PartyName
	EmployeePath, Entry, EntryPath     string
	Submitted                          bool
	Request, RequestPath               string
	Status                             Label
	Date                               time.Time
	Posted, NetDue                     *time.Time
	Gross, Tax, Net                    Money
	Lines                              []ExpenseLineView
	Done                               i18n.Key
	Refusal                            *Refusal
	Post                               *ExpensePostForm
}

// ExpenseLineView is one line of a report as the API gives it.
type ExpenseLineView struct {
	No                                       int
	Date                                     time.Time
	Type, TypeName, Account, TaxCode, Center string
	Description                              string
	Amount, Tax, Net                         Money
	Paid                                     *Money // what was paid in another currency, and the rate it was converted at (V115)
	Rate                                     string
}

// ExpensePostForm is a posting on an optional date, sent at the document's
// version with the form's own key: the date typed and what is wrong
// with it.
type ExpensePostForm struct {
	Action, CSRF, ETag, Key, Date string
	DateError                     i18n.Key
}

// Expense is a report's page on the document template.
func Expense(s Shell, d ExpenseDoc) templ.Component {
	var notices []templ.Component
	if d.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "expense-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)})
	}
	if d.Refusal != nil {
		notices = append(notices, RefusalMessage(*d.Refusal))
	}
	if d.Status.Raw == "submitted" {
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "expense-waiting", Title: ds.M(i18n.ExpPendingTitle), Body: ds.M(i18n.ExpPending)})
	}
	origin := i18n.ExpOriginEntered
	if d.Submitted {
		origin = i18n.ExpOriginEmployee
	}
	facts := []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: party(d.Company)}, {Label: ds.M(i18n.ExpEmployee), Value: supplierLink(d.Employee, d.EmployeePath)},
		{Label: ds.M(i18n.ExpOrigin), Value: ds.M(origin)}, {Label: ds.M(i18n.ExpText), Value: ds.Data(d.Description)},
		{Label: ds.M(i18n.ExpTax), Value: money(d.Tax)}, {Label: ds.M(i18n.ExpNet), Value: money(d.Net)}}
	if d.Request != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ExpRequest), Value: codeLinkOrNone(d.Request, d.RequestPath)})
	}
	if d.Posted != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ExpPostedOn), Value: ds.Date(*d.Posted)},
			ds.Fact{Label: ds.M(i18n.ExpEntry), Value: codeLinkOrNone(d.Entry, d.EntryPath)}, ds.Fact{Label: ds.M(i18n.ExpTerm), Value: codeOrNone(d.Term)})
	}
	if d.NetDue != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ExpNetDue), Value: ds.Date(*d.NetDue)})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.ExpFacts), Body: ds.Facts{Items: facts}}}
	if f := d.Post; f != nil {
		body = append(body, ds.Card{Body: ds.ActionForm{ID: expensePostID, Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
			Title: ds.M(i18n.ExpPostTitle), Help: ds.M(i18n.ExpPostHint),
			Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: expensePostID + "-date", Name: FieldPostingDate, Label: ds.M(i18n.ExpPostingDate),
				Help: ds.M(i18n.ExpPostingDateHint), Value: f.Date, Optional: true}, f.DateError)},
			Submit: ds.Button{Label: ds.M(i18n.ExpPostButton), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": expensePostID + "-button"}}}})
	}
	return Screen(s, ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ExpTitle), Href: ExpensesPath}, {Label: ds.Raw(d.Number)}},
			Title: ds.M(i18n.ExpDocTitle), Code: d.Number, Status: expStatus(d.Status),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ExpGross), Value: ds.Amount{Value: d.Gross.Amount, Currency: d.Gross.Currency, Large: true}},
				{Label: ds.M(i18n.ExpDate), Value: ds.Date(d.Date)}}}},
		Notice: ds.Group(notices...), Body: ds.Group(body...), Lines: expenseLines(d)})
}

// expenseLines are the report's lines, with the API's totals under them.
func expenseLines(d ExpenseDoc) *ds.LineItems {
	paid := expensePaidColumns(d.Lines)
	t := ds.Table{Caption: ds.M(i18n.ExpLines),
		Columns: columns(append(append([]i18n.Key{i18n.ExpLineNo, i18n.ExpLineDate, i18n.ExpLineType, i18n.ExpLineAccount, i18n.ExpLineTaxCode, i18n.ExpLineCenter,
			i18n.ExpText}, paid...), i18n.ExpGross, i18n.ExpTax, i18n.ExpNet), append(paid, i18n.ExpGross, i18n.ExpTax, i18n.ExpNet)...)}
	for _, l := range d.Lines {
		kind := l.Type
		if l.TypeName != "" {
			kind = l.Type + " " + l.TypeName
		}
		t.Rows = append(t.Rows, ds.Row{Cells: append(append([]templ.Component{ds.Raw(strconv.Itoa(l.No)), ds.Date(l.Date), ds.Data(kind), ds.Data(l.Account),
			codeOrNone(l.TaxCode), codeOrNone(l.Center), ds.Data(l.Description)}, expensePaidCells(l, paid)...), money(l.Amount), money(l.Tax), money(l.Net))})
	}
	return &ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.ExpNet), Value: money(d.Net)}, {Label: ds.M(i18n.ExpTax), Value: money(d.Tax)},
		{Label: ds.M(i18n.ExpGross), Value: money(d.Gross), Grand: true}}}
}

// ExpenseForm is the form that enters a report: the companies, the pick
// lists of its fields (lookups.go: the employees and the cost centers
// searched, the currencies, the company's expense types and its input
// tax codes listed), what was typed in its
// header and lines, what is wrong with them, whether a line may be
// added, and the API's refusal. Barred is the page of a person who may
// not enter reports. Own is the employee's own report (expenses_own.go):
// no employee is asked, and the form submits it.
type ExpenseForm struct {
	Barred     bool
	Own        bool
	CSRF, Key  string
	Companies  []Option
	Employee   Lookup
	Currency   Lookup
	Centers    Lookup
	Types      Lookup
	TaxCodes   Lookup
	Values     map[string]string
	Errors     map[string]FormSaid
	Lines      []ExpenseLine
	LinesError i18n.Key
	CanAdd     bool
	Refusal    *Refusal
}

// ExpenseLine is one line of the form: its number, what was typed, what
// is wrong with each field, and the API's words on it.
type ExpenseLine struct {
	No      int
	Values  map[string]string
	Errors  map[string]i18n.Key
	Refused []string
	Said    map[string]string // the API's words on a field, by the field's name (expenses_currency.go)
}

// NewExpense is the form on the form template.
func NewExpense(s Shell, f ExpenseForm) templ.Component {
	if f.Own {
		return Screen(s, myExpenseForm(f))
	}
	title := ds.M(i18n.ExpNewTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ExpTitle), Href: ExpensesPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.ExpNewLead)}
	if f.Barred {
		return Screen(s, barredPage(header, i18n.ExpBarredTitle, i18n.ExpBarred))
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return Screen(s, ds.FormPage{Header: header, Notice: notice, Form: expenseForm(f)})
}

// expenseForm is the form: a real form posting the CSRF token and its
// own key. The send is its first button, so Enter presses it; the line's
// add is a submit too, and the server draws the form with one more line.
func expenseForm(f ExpenseForm) ds.Form {
	fields := []ds.Field{
		{Kind: ds.SelectField, ID: expenseFormID + "-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.ScrChooseCompany)}}, options(f.Companies)...)},
		{ID: expenseFormID + "-employee", Name: FieldExpEmployee, Label: ds.M(i18n.ExpEmployee), Help: ds.M(i18n.ExpEmployeeHint), Required: true, Code: true,
			Attrs: typed(""), Pick: f.Employee.Search("#" + expenseFormID + "-company")},
		{ID: expenseFormID + "-currency", Name: FieldExpCurrency, Label: ds.M(i18n.DPReqCurrency), Help: ds.M(i18n.ExpCurrencyHint), Required: true, Code: true,
			Pick: f.Currency.Choose(f.Values[FieldExpCurrency], false, "")},
		{ID: expenseFormID + "-text", Name: FieldExpText, Label: ds.M(i18n.ExpText), Help: ds.M(i18n.ExpTextHint), Optional: true},
	}
	send, back, list, action := i18n.ExpSubmit, i18n.ExpBack, ExpensesPath, NewExpensePath
	if f.Own {
		fields = append(fields[:1], fields[2:]...) // the employee is the person's own
		send, back, list, action = i18n.ExpOwnSubmit, i18n.ExpOwnBack, MyExpensesPath, NewMyExpensePath
	}
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	actions := []templ.Component{ds.Button{Label: ds.M(send), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": expenseFormID + "-submit"}}}
	if f.CanAdd {
		actions = append(actions, addLineButton(expenseFormID+"-add"))
	}
	actions = append(actions, ds.Button{Label: ds.M(back), Href: list, Kind: ds.Subtle})
	form := ds.Form{ID: expenseFormID, Action: action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.ExpWhat), Fields: fields}},
		Body:     ds.Group(f.Currency.SharedList(expenseCurrencies), expenseFormLines(f)),
		Actions:  ds.Group(actions...)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: expenseFormID + "-errors", Title: ds.M(i18n.ScrFormErrors), Items: wrong}
	}
	return form
}

// expenseLineLabels are the labels of a line's columns in the form.
var expenseLineLabels = map[string]i18n.Key{FieldExpLineDate: i18n.ExpLineDate, FieldExpLineType: i18n.ExpLineType, FieldExpLineAmount: i18n.ExpGross,
	FieldExpLineCurrency: i18n.ExpLineCurrency, FieldExpLineTax: i18n.ExpLineTaxCode, FieldExpLineCenter: i18n.ExpLineCenter, FieldExpLineText: i18n.ExpText}

// expenseLinePick is the pick list of a line's field that holds value:
// the currency it was paid in from the list drawn once for the column,
// the company's cost centers searched, its expense types and tax codes
// listed; none for a field that is typed (a date, an amount, a text).
func expenseLinePick(f ExpenseForm, name, value string) *ds.Pick {
	company := "#" + expenseFormID + "-company"
	switch name {
	case FieldExpLineCurrency:
		return f.Currency.Shared(expenseCurrencies)
	case FieldExpLineCenter:
		return f.Centers.Search(company)
	case FieldExpLineType:
		return f.Types.Choose(value, false, company)
	case FieldExpLineTax:
		return f.TaxCodes.Choose(value, true, company)
	}
	return nil
}

// expenseFormLines are the form's lines: a table of inputs, a line a row,
// each field with its error, the API's words under it, and its box to
// leave it out.
func expenseFormLines(f ExpenseForm) ds.EditLines {
	cols := []ds.Column{{Label: ds.M(i18n.ExpLineNo)}}
	for _, name := range ExpenseLineFields {
		cols = append(cols, ds.Column{Label: ds.M(expenseLineLabels[name]), Numeric: name == FieldExpLineAmount})
	}
	lines := ds.EditLines{ID: expenseFormID + "-lines", Title: ds.M(i18n.ExpLines), Help: ds.M(i18n.ExpLinesHint), Error: keyMsg(f.LinesError),
		Columns: append(cols, ds.Column{Label: ds.M(i18n.ExpLineRemove)})}
	for _, l := range f.Lines {
		no := strconv.Itoa(l.No)
		line := ds.EditLine{Head: ds.M(i18n.ExpLineHeading, l.No)}
		for _, name := range ExpenseLineFields {
			cell := ds.EditCell{ID: expenseFormID + "-line-" + no + "-" + name, Name: name, Value: l.Values[name], Numeric: name == FieldExpLineAmount,
				Code:  name == FieldExpLineType || name == FieldExpLineTax || name == FieldExpLineCenter || name == FieldExpLineCurrency,
				Error: expenseCellError(l, name), Attrs: typed(""), Pick: expenseLinePick(f, name, l.Values[name])}
			switch name {
			case FieldExpLineDate:
				cell.Attrs["type"] = "date"
			case FieldExpLineAmount:
				cell.Attrs["inputmode"] = "decimal"
			case FieldExpLineCurrency:
				cell.Attrs["maxlength"] = "3"
			}
			line.Cells = append(line.Cells, cell)
		}
		line.Cells = append(line.Cells, ds.EditCell{ID: expenseFormID + "-line-" + no + "-remove", Name: FieldExpLineRemove, Value: no, Check: true})
		for _, why := range l.Refused {
			line.Notes = append(line.Notes, ds.Data(why))
		}
		lines.Lines = append(lines.Lines, line)
	}
	return lines
}
