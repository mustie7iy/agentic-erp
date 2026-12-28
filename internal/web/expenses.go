package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Employees' expense reports (ADR-0074; lane scrpay): their list, linked
// from the supplier invoices' list, a report's page and its posting, and
// the form that enters one. Entering and posting are human-only
// (x-agent: false), each under its own permission; the tax a line holds
// and the report's totals are the API's.

// The reports' permissions (the operations' x-permission); the read is
// operations.go's permReadExpenses, which an approval links by too.
const (
	permWriteExpenses = "payables.expense.write"
	permPostExpenses  = "payables.expense.post"
)

// expensePageSize is how many reports a list page shows; maxExpLines the
// most lines the form holds (the API takes 999); maxExpText the longest
// description the screen sends.
const (
	expensePageSize = 25
	maxExpLines     = 50
	maxExpText      = 200
)

// The reports' statuses the catalog names (ADR-0074 As built V111a/b: a
// report its employee submits waits for its approval request, and is
// approved, rejected or withdrawn by it), the list's tabs, and the
// notices of what was just done to one.
var (
	expStatuses = map[string]i18n.Key{"entered": i18n.ExpStatusEntered, "submitted": i18n.ExpStatusSubmitted, "approved": i18n.ExpStatusApproved,
		"rejected": i18n.ExpStatusRejected, "withdrawn": i18n.ExpStatusWithdrawn, "posted": i18n.ExpStatusPosted}
	expTabs = []string{"", "entered", "submitted", "approved", "posted", "rejected", "withdrawn"}
	expDone = map[string]i18n.Key{"created": i18n.ExpDoneCreated, "posted": i18n.ExpDonePosted}
)

// expPostable are the statuses postExpenseReport takes: an entered report,
// and a submitted one once its approval approved it (409
// payables.invalid_status for one still submitted).
var expPostable = []string{"entered", "approved"}

// expenseRoutes routes the reports' pages.
func (s *Server) expenseRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ExpensesPath, s.signedIn(s.expenses))
	route("GET "+ui.NewExpensePath, s.signedIn(s.newExpense))
	route("POST "+ui.NewExpensePath, s.signedIn(s.csrf(s.createExpense)))
	route("GET "+ui.ExpensesPath+"/{id}", s.signedIn(s.expense))
	route("POST "+ui.ExpensesPath+"/{id}/"+ui.ExpensePost, s.signedIn(s.csrf(s.postExpense)))
}

// The pages' reads.
var (
	opExpList = []Operation{opMe, opCompanies, {ID: "listExpenseReports", HiddenBy: permReadExpenses}}
	opExpDoc  = []Operation{opMe, {ID: "getExpenseReport", HiddenBy: permReadExpenses}}
	opExpNew  = []Operation{opMe, opCompanies, opPickList}
)

// expenseScreens are the operations each route calls.
var expenseScreens = map[string][]Operation{
	"GET /expense-reports":     opExpList,
	"GET /expense-reports/new": opExpNew,
	"POST /expense-reports/new": append(append([]Operation{{ID: "createExpenseReport", HiddenBy: permWriteExpenses, HumanOnly: true}}, opExpNew...),
		Operation{ID: "listBusinessPartners", Lookup: true}, Operation{ID: "listCostCenters", Lookup: true}),
	"GET /expense-reports/{id}":       opExpDoc,
	"POST /expense-reports/{id}/post": append([]Operation{{ID: "postExpenseReport", HiddenBy: permPostExpenses, HumanOnly: true}}, opExpDoc...),
}

// expenses is the list: a company's or every company's the person may
// see, the latest first, by status.
func (s *Server) expenses(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.ExpenseList{Tabs: statusTabsOf(ui.ExpensesFor, without(q, ui.FieldPage), expTabs, expStatuses, i18n.InvoicesStatusAll),
		Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	if m.may(permWriteExpenses) {
		l.New = ui.NewExpensePath
	}
	if m.may(permReadExpenses) {
		l.Employees = ui.ExpEmployeesPath // who is an employee (expenses_own.go)
	}
	params := gen.ListExpenseReportsParams{PageSize: gen.NewOptInt32(expensePageSize), OrderBy: gen.NewOptString("report_date desc")}
	if l.Status != "" {
		params.Status = gen.NewOptString(l.Status)
	}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListExpenseReports(ctx, params)
		page, isPage := res.(*gen.ExpenseReportPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listExpenseReports", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(payablesProblems, i18n.ExpRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = expenseRows(page.Items), nextList(ui.ExpensesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.Expenses(s.page(i18n.ExpTitle, ui.ExpensesPath, p, m), l))
}

// expenseRows are a page of reports; each names its company and employee
// itself.
func expenseRows(items []gen.ExpenseReport) []ui.ExpenseRow {
	out := make([]ui.ExpenseRow, 0, len(items))
	for _, e := range items {
		out = append(out, ui.ExpenseRow{Path: ui.ExpensePath(e.ID.String()), Number: e.DocumentNumber, Company: codeName(e.CompanyCode, e.CompanyName),
			Employee: ui.PartyName{Number: e.EmployeeNumber, Name: e.EmployeeName}, Date: e.ReportDate, Status: labelOf(expStatuses, e.Status),
			Gross: moneyOf(e.GrossAmount), Tax: moneyOf(e.TaxAmount), Description: e.Description.Or("")})
	}
	return out
}

// expense is a report's page.
func (s *Server) expense(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showExpense(w, r, p, m, id, http.StatusOK, ui.ExpensePostForm{}, nil)
}

// showExpense reads the report and renders its page with status, the
// posting holding what was typed and the API's refusal.
func (s *Server) showExpense(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, typed ui.ExpensePostForm, refused *ui.Refusal) {
	res, err := s.API.GetExpenseReport(r.Context(), gen.GetExpenseReportParams{ID: id})
	got, ok := res.(*gen.GetExpenseReportOKHeaders)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.InvoiceProblems, docRead{op: "getExpenseReport", list: ui.ExpensesPath, title: i18n.ExpDocTitle,
			heading: i18n.ExpDocRefused, back: i18n.ExpBack}, res, err)
		return
	}
	e := got.Response
	d := ui.ExpenseDoc{Number: e.DocumentNumber, Company: codeName(e.CompanyCode, e.CompanyName), Description: e.Description.Or(""),
		Employee: ui.PartyName{Number: e.EmployeeNumber, Name: e.EmployeeName}, Status: labelOf(expStatuses, e.Status), Date: e.ReportDate,
		Gross: moneyOf(e.GrossAmount), Tax: moneyOf(e.TaxAmount), Net: moneyOf(e.NetAmount), Term: e.PaymentTermCode.Or(""),
		Done: expDone[r.URL.Query().Get("done")], Refusal: refused, Lines: expenseLineViews(e.Lines), Submitted: e.SubmittedByEmployee}
	if req, routed := e.WorkflowRequestID.Get(); routed {
		d.Request = req.String()
		if m.may(permReadApprovals) {
			d.RequestPath = ui.ApprovalsPath + "/" + d.Request
		}
	}
	if m.may(permReadSuppliers) {
		d.EmployeePath = ui.SuppliersPath + "/" + e.EmployeeID.String()
	}
	if day, posted := e.PostingDate.Get(); posted {
		d.Posted = &day
	}
	if day, due := e.NetDueDate.Get(); due {
		d.NetDue = &day
	}
	if entry, posted := e.JournalEntryID.Get(); posted {
		d.Entry = entry.String()
		if m.may(permReadEntries) {
			d.EntryPath = entryPath(entry)
		}
	}
	if slices.Contains(expPostable, e.Status) && m.may(permPostExpenses) {
		f := typed
		f.Action, f.CSRF, f.ETag, f.Key = ui.ExpensePath(id.String())+"/"+ui.ExpensePost, p.CSRF, got.ETag.Or(etag.Format(e.Version)), uuid.NewString()
		d.Post = &f
	}
	s.render(w, r, status, ui.Expense(s.page(i18n.ExpDocTitle, ui.ExpensesPath, p, m), d))
}

// expenseLineViews are a report's lines as the API gives them.
func expenseLineViews(lines []gen.ExpenseReportLine) []ui.ExpenseLineView {
	out := make([]ui.ExpenseLineView, 0, len(lines))
	for _, l := range lines {
		v := ui.ExpenseLineView{No: int(l.LineNo), Date: l.ExpenseDate, Type: l.ExpenseType, TypeName: l.ExpenseTypeName.Or(""),
			Account: l.AccountNumber + " " + l.AccountName, TaxCode: l.TaxCode.Or(""), Description: l.Description.Or(""), Amount: moneyOf(l.Amount),
			Tax: moneyOf(l.TaxAmount), Net: moneyOf(l.NetAmount)}
		v.Paid, v.Rate = expPaid(l)
		if code, set := l.CostCenterCode.Get(); set {
			v.Center = codeName(code, l.CostCenterName.Or(""))
		}
		out = append(out, v)
	}
	return out
}

// postExpense posts the entered or approved report on the date typed, or
// the company's today: done, its page says so; a date that is not one is
// said beside its field, nothing sent; refused, the page says why.
func (s *Server) postExpense(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	back := ui.ExpensePath(id.String())
	ifMatch, key, ok := s.formFields(w, r, back, i18n.ExpBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := ui.ExpensePostForm{Date: strings.TrimSpace(r.PostForm.Get(ui.FieldPostingDate))}
	var day gen.OptDate
	if day, t.DateError = dateParam(t.Date); t.DateError != "" {
		s.showExpense(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.PostExpenseReport(r.Context(), gen.NewOptExpenseReportPost(gen.ExpenseReportPost{PostingDate: day}),
		gen.PostExpenseReportParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.PostExpenseReportOKHeaders); ok {
		http.Redirect(w, r, back+"?done=posted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "postExpenseReport", res, err); show {
		s.showExpense(w, r, p, m, id, int(prob.Status), t, explainIn(payablesProblems, i18n.ExpPostRefused, prob, m))
	}
}

// expTyped is the form as typed: its header, its lines, what is wrong
// with them, and its key.
type expTyped struct {
	values   map[string]string
	errs     map[string]ui.FormSaid
	lines    []expLine
	linesErr i18n.Key
	key      string
}

// expLine is one typed line: its values, what is wrong with each, and the
// API's words on it.
type expLine struct {
	values  map[string]string
	errs    map[string]i18n.Key
	refused []string
	said    map[string]string // the API's words on a field of the line (expenses_currency.go)
}

// expHeaderFields are the form's header fields.
var expHeaderFields = []string{ui.FieldCompany, ui.FieldExpEmployee, ui.FieldExpCurrency, ui.FieldExpText}

// expRead is the form as posted: its header trimmed, and its lines by
// their place, those left empty or ticked to leave out left out.
func expRead(f url.Values) expTyped {
	t := expTyped{values: map[string]string{}, errs: map[string]ui.FormSaid{}}
	for _, name := range expHeaderFields {
		t.values[name] = strings.TrimSpace(f.Get(name))
	}
	removed := f[ui.FieldExpLineRemove]
	for i := range f[ui.FieldExpLineDate] {
		l := expLine{values: map[string]string{}, errs: map[string]i18n.Key{}}
		typed := ""
		for _, name := range ui.ExpenseLineFields {
			if vs := f[name]; i < len(vs) {
				l.values[name] = strings.TrimSpace(vs[i])
				typed += l.values[name]
			}
		}
		if typed != "" && !slices.Contains(removed, strconv.Itoa(i+1)) {
			t.lines = append(t.lines, l)
		}
	}
	return t
}

// newExpense is the form, fresh: its company the only one or the list's,
// in that company's currency, with one line.
func (s *Server) newExpense(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showExpenseForm(w, r, p, m, http.StatusOK, s.expFresh(r, m, permWriteExpenses), nil)
}

// expFresh is a report's form, fresh, for a person who holds the
// permission its send needs: its company the only one or the one the
// address names, in that company's currency. Nothing is read for another
// person, whose page says they may not.
func (s *Server) expFresh(r *http.Request, m me, permission string) expTyped {
	t := expTyped{values: map[string]string{}, key: uuid.NewString()}
	if m.may(permission) {
		ctx := r.Context()
		t.values[ui.FieldCompany] = datedCompany(r.URL.Query().Get(ui.FieldCompany), companyOptions(s.companies(ctx, m), ""))
		if e, known := s.entities(ctx, m)[uuidOr(t.values[ui.FieldCompany])]; known {
			t.values[ui.FieldExpCurrency] = e.LocalCurrency
		}
	}
	return t
}

// showExpenseForm renders the form with status, what was typed and the
// API's refusal; to a person who may not enter reports it says so (403)
// and reads nothing more.
func (s *Server) showExpenseForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t expTyped, refused *ui.Refusal) {
	shell := s.page(i18n.ExpNewTitle, ui.ExpensesPath, p, m)
	if !m.may(permWriteExpenses) {
		s.render(w, r, http.StatusForbidden, ui.NewExpense(shell, ui.ExpenseForm{Barred: true}))
		return
	}
	ctx := r.Context()
	f := ui.ExpenseForm{CSRF: p.CSRF, Key: keptOrNew(t.key), Companies: companyOptions(s.companies(ctx, m), t.values[ui.FieldCompany]),
		Employee: s.lookupOf(m, ui.LookupEmployee), Values: t.values, Errors: t.errs, LinesError: t.linesErr, CanAdd: len(t.lines) < maxExpLines,
		Refusal: refused}
	s.expLookups(ctx, m, &f)
	if len(t.lines) == 0 {
		t.lines = make([]expLine, 1)
	}
	for i, l := range t.lines {
		f.Lines = append(f.Lines, ui.ExpenseLine{No: i + 1, Values: l.values, Errors: l.errs, Refused: l.refused, Said: l.said})
	}
	s.render(w, r, status, ui.NewExpense(shell, f))
}

// expLookups are the pick lists an accountant's form and an employee's
// own share: the currencies, the company's cost centers searched, and
// its expense types and input tax codes listed once a company is chosen.
func (s *Server) expLookups(ctx context.Context, m me, f *ui.ExpenseForm) {
	company := uuidOr(f.Values[ui.FieldCompany])
	f.Currency = s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil)
	f.Centers = s.lookupOf(m, ui.LookupCostCenter)
	f.Types = s.lookupList(ctx, m, ui.LookupExpenseType, company)
	f.TaxCodes = s.lookupList(ctx, m, ui.LookupInputTaxCode, company)
}

// createExpense enters the report as typed: a line added draws the form
// again; wrong, each field says why and nothing is sent; done, the new
// report's page says so; refused, the form says why with what was typed,
// the API's words on a line under it.
func (s *Server) createExpense(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewExpensePath, i18n.ExpBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := expRead(r.PostForm)
	t.key = key
	if !m.may(permWriteExpenses) {
		s.showExpenseForm(w, r, p, m, http.StatusForbidden, t, nil)
		return
	}
	if r.PostForm.Get(ui.FieldOp) == ui.OpAdd {
		if len(t.lines) < maxExpLines {
			t.lines = append(t.lines, expLine{})
		}
		s.showExpenseForm(w, r, p, m, http.StatusOK, t, nil)
		return
	}
	body := s.expBody(r.Context(), m, &t)
	if body == nil {
		s.showExpenseForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateExpenseReport(r.Context(), body, gen.CreateExpenseReportParams{IdempotencyKey: key})
	if got, ok := res.(*gen.ExpenseReportHeaders); ok {
		http.Redirect(w, r, ui.ExpensePath(got.Response.ID.String())+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createExpenseReport", res, err); show {
		t.key = "" // sent: a resubmit after the refusal is a new report
		expRefusedLines(prob, t.lines)
		s.showExpenseForm(w, r, p, m, int(prob.Status), t, explainIn(payablesProblems, i18n.ExpRefusedNew, prob, m))
	}
}

// refusedLines hands each of the API's field errors on a line (prefix
// i].field) to put, by the line's place and in the API's words.
func refusedLines(prob gen.Problem, prefix string, put func(int, string)) {
	for _, fe := range prob.Errors {
		rest, isLine := strings.CutPrefix(fe.Field, prefix)
		end := strings.IndexByte(rest, ']')
		if !isLine || end < 0 {
			continue
		}
		if i, err := strconv.Atoi(rest[:end]); err == nil && i >= 0 {
			put(i, fe.Message)
		}
	}
}

// expBody is the report the form asks for; nil when a field is wrong,
// each saying why in t.
func (s *Server) expBody(ctx context.Context, m me, t *expTyped) *gen.ExpenseReportCreate {
	body := &gen.ExpenseReportCreate{}
	var valid bool
	body.LegalEntityID, body.Description, body.Lines, valid = s.expParts(ctx, m, t)
	if v := t.values; v[ui.FieldExpEmployee] == "" {
		t.errs[ui.FieldExpEmployee] = ui.FormSaid{Key: i18n.ExpEmployeeNeeded}
	} else if id, why := s.expEmployee(ctx, m, body.LegalEntityID, v[ui.FieldExpEmployee]); why != "" {
		t.errs[ui.FieldExpEmployee] = ui.FormSaid{Key: why}
	} else {
		body.EmployeeID = id
	}
	if !valid || len(t.errs) > 0 {
		return nil
	}
	return body
}

// expEmployee is the employee the form names, or why there is none: the
// one picked from the employees' list of the form's company (uuid.Nil
// while none is chosen: the tenant's), by its number, for a person who
// reads that list, and a number that is no entry of it is refused at
// the field (product owner 2026-12-28: a partner not set up in the
// company was typed, sent and refused by the API); the supplier typed,
// by number or name, for one who does not (typedSupplier, under the
// suppliers' own read).
func (s *Server) expEmployee(ctx context.Context, m me, company uuid.UUID, typed string) (uuid.UUID, i18n.Key) {
	find, picks := s.pickedFinder(ctx, m, ui.LookupEmployee, company)
	if !picks {
		return s.typedSupplier(ctx, typed)
	}
	id, _, why := find(typed)
	return id, why
}

// expParts are what an accountant's report and an employee's own share:
// the company, the description and the lines in the currency typed;
// valid is false when one of them is wrong, each saying why in t.
func (s *Server) expParts(ctx context.Context, m me, t *expTyped) (company uuid.UUID, description gen.OptString, lines []gen.ExpenseReportLineCreate, valid bool) {
	v := t.values
	company, err := uuid.Parse(v[ui.FieldCompany])
	if err != nil {
		t.errs[ui.FieldCompany] = ui.FormSaid{Key: i18n.ScrCompanyNeeded}
	}
	currency := strings.ToUpper(v[ui.FieldExpCurrency])
	if !currencyCode.MatchString(currency) {
		t.errs[ui.FieldExpCurrency] = ui.FormSaid{Key: i18n.ScrCurrencyInvalid}
	}
	switch n := utf8.RuneCountInString(v[ui.FieldExpText]); {
	case n > maxExpText:
		t.errs[ui.FieldExpText] = ui.FormSaid{Key: i18n.ScrTooLong}
	case n > 0:
		description = gen.NewOptString(v[ui.FieldExpText])
	}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	lineWrong := false
	for i := range t.lines {
		line, ok := s.expLineOf(ctx, m, loc, company, currency, &t.lines[i])
		lineWrong = lineWrong || !ok
		lines = append(lines, line)
	}
	if len(t.lines) == 0 {
		t.linesErr = i18n.ExpLinesNeeded
	}
	return company, description, lines, len(t.errs) == 0 && t.linesErr == "" && !lineWrong
}

// expLineOf is a typed line as the API takes it; ok is false when a field
// is wrong, each saying why on the line. Its cost center is looked up by
// code once the company is known: through the pick list for a person who
// reads it there, by the cost centers' own read for one who does not.
func (s *Server) expLineOf(ctx context.Context, m me, loc i18n.Locale, company uuid.UUID, currency string, l *expLine) (gen.ExpenseReportLineCreate, bool) {
	v := l.values
	var line gen.ExpenseReportLineCreate
	var wrong i18n.Key
	var day time.Time
	if day, wrong = requiredDate(v[ui.FieldExpLineDate]); wrong != "" {
		l.errs[ui.FieldExpLineDate] = wrong
	}
	line.ExpenseDate = day
	if line.ExpenseType = v[ui.FieldExpLineType]; line.ExpenseType == "" {
		l.errs[ui.FieldExpLineType] = i18n.ExpTypeNeeded
	}
	amount, valid := loc.Amount(v[ui.FieldExpLineAmount])
	if !valid {
		l.errs[ui.FieldExpLineAmount] = i18n.ScrAmountInvalid
	}
	line.Amount = gen.Money{Amount: amount, Currency: expPaidIn(l, currency)}
	s.expPaidListed(ctx, m, l)
	if code := v[ui.FieldExpLineTax]; code != "" {
		line.TaxCode = gen.NewOptString(code)
	}
	if text := v[ui.FieldExpLineText]; utf8.RuneCountInString(text) > maxExpText {
		l.errs[ui.FieldExpLineText] = i18n.ScrTooLong
	} else if text != "" {
		line.Description = gen.NewOptString(text)
	}
	if code := v[ui.FieldExpLineCenter]; code != "" && company != uuid.Nil {
		find, picks := s.pickedFinder(ctx, m, ui.LookupCostCenter, company)
		if !picks {
			find = s.centerFinder(ctx, company)
		}
		id, known, why := find(code)
		switch {
		case why != "":
			l.errs[ui.FieldExpLineCenter] = why
		case !known:
			l.errs[ui.FieldExpLineCenter] = i18n.ExpCenterUnknown
		default:
			line.CostCenterID = gen.NewOptUUID(id)
		}
	}
	return line, len(l.errs) == 0
}
