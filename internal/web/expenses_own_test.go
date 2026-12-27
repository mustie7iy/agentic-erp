package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// expEmployeeJSON is an assignment of a person as an employee in the
// company, in the status.
func expEmployeeJSON(id, company uuid.UUID, status, extra string) string {
	return fmt.Sprintf(`{%s,"legal_entity_id":%q,"company_code":"3000","company_name":"Maple","principal_id":%q,"principal_name":"Sam Sales",
		"principal_active":%t,"employee_id":%q,"employee_number":"BP100001","employee_name":"Acme Supplies","status":%q%s}`,
		stubAudit(id, 2), company, uuid.New(), status == "active", uuid.New(), status, extra)
}

var expOwnPermissions = []string{permReadExpenses, permSubmitExpenses, permAssignEmployees, permReadCompanies, permReadSuppliers, permReadAccess}

// TestMyExpenseReportsStubbed: the person's own reports with the status
// and company asked of the API, each linked for a person who may read
// reports and not otherwise; the form that submits one without an
// employee, a line added, what is wrong said before any write, the
// report sent with the form's key, the API's refusal with what was typed
// kept; no form for a person who may not submit.
func TestMyExpenseReportsStubbed(t *testing.T) {
	t.Parallel()
	c := newPayablesStub(expOwnPermissions...)
	c.st.routes["GET /v1/me/expense-reports"] = answer(200, `{"items":[`+expenseJSON(c.report, c.company, "submitted")+`],"next_page_token":"m2"}`)
	_, b, token := stubStack(t, c.st)
	l := b.get(ui.MyExpensesPath + "?status=submitted&done=submitted")
	holds(t, "the list", l.page(t).mainText(), "My expense reports", "ER100001", "The expense report is submitted and waits for its approval.",
		"Submit an expense report")
	links := linksOf(l.page(t))
	for _, want := range []string{ui.ExpensePath(c.report.String()), ui.NewMyExpensePath, ui.MyExpensesPath + "?page=m2&status=submitted"} {
		if !links[want] {
			t.Errorf("link %q: not on the list: %v", want, links)
		}
	}
	status(t, "a company that is no id", b.get(ui.MyExpensesPath+"?legal_entity_id=x"), http.StatusBadRequest)
	v := formValues(b.get(ui.NewMyExpensePath).page(t).form(ui.NewMyExpensePath))
	if v.Get(ui.FieldCompany) != c.company.String() || v.Get(ui.FieldExpCurrency) != "CAD" || v.Has(ui.FieldExpEmployee) {
		t.Errorf("the form: got %v, want the only company, its currency and no employee asked", v)
	}
	form := func(change url.Values) url.Values {
		out := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)}, ui.FieldCompany: {c.company.String()},
			ui.FieldExpCurrency: {"CAD"}, ui.FieldExpText: {"Montreal visit"}, ui.FieldExpLineDate: {"2026-11-24"}, ui.FieldExpLineType: {"LODGING"},
			ui.FieldExpLineAmount: {"226.00"}, ui.FieldExpLineTax: {""}, ui.FieldExpLineCenter: {""}, ui.FieldExpLineText: {""}}
		for k, val := range change {
			out[k] = val
		}
		return out
	}
	add := b.do(http.MethodPost, ui.NewMyExpensePath, form(url.Values{ui.FieldOp: {ui.OpAdd}}))
	status(t, "a line added", add, http.StatusOK)
	if n := strings.Count(add.body, `name="`+ui.FieldExpLineDate+`"`); n != 2 {
		t.Errorf("a line added: got %d lines, want 2", n)
	}
	var got sentCall
	c.st.routes["POST /v1/me/expense-reports"] = receive(&got, 201, expenseJSON(c.report, c.company, "submitted"))
	wrong := b.do(http.MethodPost, ui.NewMyExpensePath, form(url.Values{ui.FieldExpLineAmount: {"lots"}}))
	status(t, "an amount that is none", wrong, http.StatusUnprocessableEntity)
	if got.key != "" || !strings.Contains(wrong.body, "lots") {
		t.Errorf("an amount that is none: got %q sent, want nothing sent and what was typed kept", got.body)
	}
	r := b.do(http.MethodPost, ui.NewMyExpensePath, form(nil))
	if r.status != http.StatusSeeOther || r.location() != ui.MyExpensesPath+"?done=submitted" {
		t.Fatalf("the report: got %d to %q, want the list saying so", r.status, r.location())
	}
	if got.key != v.Get(ui.FieldIdempotency) || strings.Contains(got.body, "employee_id") || !strings.Contains(got.body, `"description":"Montreal visit"`) ||
		!strings.Contains(got.body, `"amount":{"amount":"226.00","currency":"CAD"}`) {
		t.Errorf("the report: sent %+v, want the form's key, the lines and no employee", got)
	}
	c.st.routes["POST /v1/me/expense-reports"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"payables.not_an_employee",`+
		`"errors":[{"field":"lines[0].expense_type","code":"invalid","message":"LODGING is no expense type of the company."},`+
		`{"field":"lines[0].amount.currency","code":"invalid","message":"No average exchange rate from SEK on 2026-11-24."},`+
		`{"field":"lines[9].x","code":"invalid","message":"far"}]}`)
	r = b.do(http.MethodPost, ui.NewMyExpensePath, form(nil))
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The expense report was not submitted", "You are not named an employee of this company.",
		"LODGING is no expense type of the company.", "No average exchange rate from SEK on 2026-11-24.")
	if kept := formValues(r.page(t).form(ui.NewMyExpensePath)); kept.Get(ui.FieldExpText) != "Montreal visit" || kept.Get(ui.FieldIdempotency) == v.Get(ui.FieldIdempotency) {
		t.Errorf("refused: got %v, want what was typed kept under a new key", kept)
	}
	c.st.routes["POST /v1/me/expense-reports"] = rfqUnavailable
	status(t, "unavailable", b.do(http.MethodPost, ui.NewMyExpensePath, form(nil)), http.StatusServiceUnavailable)
	status(t, "no key", b.do(http.MethodPost, ui.NewMyExpensePath, url.Values{"csrf_token": {token}}), http.StatusBadRequest)

	c.st.routes["GET /v1/me"] = answer(200, meJSON(permSubmitExpenses))
	if linksOf(b.get(ui.MyExpensesPath).page(t))[ui.ExpensePath(c.report.String())] {
		t.Error("a person who may not read reports: got a report's page linked, want none")
	}
	status(t, "a form without the companies", b.get(ui.NewMyExpensePath), http.StatusOK)
	c.st.routes["GET /v1/me/expense-reports"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", b.get(ui.MyExpensesPath), http.StatusForbidden)
	c.st.routes["GET /v1/me/expense-reports"] = rfqUnavailable
	status(t, "the list unavailable", b.get(ui.MyExpensesPath), http.StatusServiceUnavailable)
	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadExpenses))
	if linksOf(b.get(ui.MyExpensesPath).page(t))[ui.NewMyExpensePath] {
		t.Error("a person who may not submit: got the form offered, want none")
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		barred := b.do(method, ui.NewMyExpensePath, form(nil))
		status(t, "barred "+method, barred, http.StatusForbidden)
		holds(t, "barred "+method, barred.page(t).mainText(), "You may not submit expense reports")
	}
	c.st.routes["GET /v1/me"] = rfqUnavailable
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		status(t, "who am I "+method, b.do(method, ui.NewMyExpensePath, form(nil)), http.StatusServiceUnavailable)
	}
	status(t, "who am I, the list", b.get(ui.MyExpensesPath), http.StatusServiceUnavailable)
}

// TestExpenseEmployeesStubbed: who is an employee, linked from the
// expense reports' list, with an active assignment's removal at its
// version for a person who may assign employees; the form that names
// one, what is wrong said before any write, the assignment sent with the
// form's key, and the API's refusals said with what was typed kept.
func TestExpenseEmployeesStubbed(t *testing.T) {
	t.Parallel()
	c := newPayablesStub(expOwnPermissions...)
	active, removed, person := uuid.New(), uuid.New(), uuid.New()
	c.st.routes["GET /v1/expense-employees"] = answer(200, `{"items":[`+expEmployeeJSON(active, c.company, "active", "")+`,`+
		expEmployeeJSON(removed, c.company, "removed", `,"removed_at":"2026-12-02T10:00:00Z","removed_by_name":"Avery Admin"`)+`,`+
		expEmployeeJSON(uuid.New(), c.company, "held", "")+`],"next_page_token":"e2"}`)
	c.st.routes["GET /v1/principals"] = peopleOf(t, map[string]uuid.UUID{"Sam Sales": person})
	_, b, token := stubStack(t, c.st)
	if !linksOf(b.get(ui.ExpensesPath).page(t))[ui.ExpEmployeesPath] {
		t.Error("the expense reports' list: who is an employee is not linked")
	}
	l := b.get(ui.ExpEmployeesPath + "?status=active&done=named")
	holds(t, "the list", l.page(t).mainText(), "Expense employees", "3000 Maple Sam Sales Acme Supplies BP100001 Active", "Removed", "May not submit",
		"2026-12-02 Avery Admin", "held", "The person is named the employee", "Name an employee")
	links := linksOf(l.page(t))
	for _, want := range []string{ui.NewExpEmployeePath, ui.ExpEmployeesPath + "?page=e2&status=active", ui.ExpensesPath} {
		if !links[want] {
			t.Errorf("link %q: not on the list: %v", want, links)
		}
	}
	remove := ui.ExpEmployeesPath + "/" + active.String() + "/" + ui.ExpEmployeeRemove
	v := formValues(l.page(t).form(remove))
	if v.Get("if_match") != `"2"` || v.Get("idempotency_key") == "" || strings.Contains(l.body, ui.ExpEmployeesPath+"/"+removed.String()+"/") {
		t.Errorf("the removal: got %v, want the active assignment's version and a key, and none for the removed one", v)
	}
	var got sentCall
	c.st.routes["POST /v1/expense-employees/"+active.String()+":remove"] = receive(&got, 200, expEmployeeJSON(active, c.company, "removed", ""))
	sent := url.Values{"csrf_token": {token}, "if_match": {`"2"`}, "idempotency_key": {v.Get("idempotency_key")}}
	r := b.do(http.MethodPost, remove, sent)
	if r.status != http.StatusSeeOther || r.location() != ui.ExpEmployeesPath+"?done=removed" || got.ifMatch != `"2"` || got.key != v.Get("idempotency_key") {
		t.Fatalf("a removal: got %d to %q, sent %+v", r.status, r.location(), got)
	}
	holds(t, "removed", b.get(ui.ExpEmployeesPath+"?done=removed").page(t).mainText(), "The assignment is removed.")
	c.st.routes["POST /v1/expense-employees/"+active.String()+":remove"] = answer(409, problemJSON(409, "payables.expense_employee_removed"))
	r = b.do(http.MethodPost, remove, sent)
	status(t, "a removal refused", r, http.StatusConflict)
	holds(t, "a removal refused", r.page(t).mainText(), "The assignment was not removed", "The assignment is removed already.", "Sam Sales")
	status(t, "a removal without a version", b.do(http.MethodPost, remove, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	status(t, "a removal of no id", b.do(http.MethodPost, ui.ExpEmployeesPath+"/x/"+ui.ExpEmployeeRemove, sent), http.StatusNotFound)
	status(t, "a company that is no id", b.get(ui.ExpEmployeesPath+"?legal_entity_id=x"), http.StatusBadRequest)

	p := b.get(ui.NewExpEmployeePath).page(t)
	holds(t, "the form", p.mainText(), "Name an employee", "Sam Sales", "Name the employee")
	fv := formValues(p.form(ui.NewExpEmployeePath))
	if fv.Get(ui.FieldCompany) != c.company.String() {
		t.Errorf("the form: got %v, want the only company chosen", fv)
	}
	form := func(change url.Values) url.Values {
		out := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {fv.Get(ui.FieldIdempotency)}, ui.FieldCompany: {c.company.String()},
			ui.FieldExpPerson: {person.String()}, ui.FieldExpEmployee: {"BP100001"}}
		for k, val := range change {
			out[k] = val
		}
		return out
	}
	c.st.routes["POST /v1/expense-employees"] = receive(&got, 201, expEmployeeJSON(active, c.company, "active", ""))
	for name, tc := range map[string]struct {
		change url.Values
		says   string
	}{
		"no company":  {url.Values{ui.FieldCompany: {"x"}}, "company"},
		"no person":   {url.Values{ui.FieldExpPerson: {""}}, "Choose the person."},
		"no employee": {url.Values{ui.FieldExpEmployee: {""}}, "expense-employee-errors"},
	} {
		got = sentCall{}
		r := b.do(http.MethodPost, ui.NewExpEmployeePath, form(tc.change))
		status(t, name, r, http.StatusUnprocessableEntity)
		if got.key != "" || !strings.Contains(r.body, tc.says) {
			t.Errorf("%s: got %q sent or no %q, want nothing sent and the field saying why", name, got.body, tc.says)
		}
	}
	c.st.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	status(t, "an employee unknown", b.do(http.MethodPost, ui.NewExpEmployeePath, form(nil)), http.StatusUnprocessableEntity)
	c.st.routes["GET /v1/business-partners"] = answer(200, c.partners)
	r = b.do(http.MethodPost, ui.NewExpEmployeePath, form(nil))
	if r.status != http.StatusSeeOther || r.location() != ui.ExpEmployeesPath+"?done=named" {
		t.Fatalf("an employee named: got %d to %q, want the list saying so", r.status, r.location())
	}
	want := fmt.Sprintf(`{"legal_entity_id":%q,"principal_id":%q,"employee_id":%q}`, c.company, person, c.supplier)
	if got.key != fv.Get(ui.FieldIdempotency) || got.body != want {
		t.Errorf("an employee named: sent %+v, want %s under the form's key", got, want)
	}
	c.st.routes["POST /v1/expense-employees"] = answer(409, problemJSON(409, "payables.person_assigned"))
	r = b.do(http.MethodPost, ui.NewExpEmployeePath, form(nil))
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The employee was not named", "This person is an employee already in the company.")
	if kept := formValues(r.page(t).form(ui.NewExpEmployeePath)); kept.Get(ui.FieldExpEmployee) != "BP100001" || kept.Get(ui.FieldExpPerson) != person.String() {
		t.Errorf("refused: got %v, want what was typed kept", kept)
	}
	c.st.routes["POST /v1/expense-employees"] = rfqUnavailable
	status(t, "unavailable", b.do(http.MethodPost, ui.NewExpEmployeePath, form(nil)), http.StatusServiceUnavailable)
	status(t, "no key", b.do(http.MethodPost, ui.NewExpEmployeePath, url.Values{"csrf_token": {token}}), http.StatusBadRequest)

	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadExpenses))
	reader := b.get(ui.ExpEmployeesPath)
	if strings.Contains(reader.body, remove) || linksOf(reader.page(t))[ui.NewExpEmployeePath] {
		t.Error("a reader: got a removal or the form offered, want none")
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		barred := b.do(method, ui.NewExpEmployeePath, form(nil))
		status(t, "barred "+method, barred, http.StatusForbidden)
		holds(t, "barred "+method, barred.page(t).mainText(), "You may not name expense employees")
	}
	c.st.routes["GET /v1/expense-employees"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", b.get(ui.ExpEmployeesPath), http.StatusForbidden)
	c.st.routes["GET /v1/expense-employees"] = rfqUnavailable
	status(t, "the list unavailable", b.get(ui.ExpEmployeesPath), http.StatusServiceUnavailable)
	c.st.routes["GET /v1/me"] = rfqUnavailable
	for _, path := range []string{ui.ExpEmployeesPath, ui.NewExpEmployeePath} {
		status(t, "who am I at "+path, b.get(path), http.StatusServiceUnavailable)
	}
	status(t, "who am I, naming", b.do(http.MethodPost, ui.NewExpEmployeePath, form(nil)), http.StatusServiceUnavailable)
	status(t, "who am I, removing", b.do(http.MethodPost, remove, sent), http.StatusServiceUnavailable)
}
