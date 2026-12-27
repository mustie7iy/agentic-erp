package web

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// controlOf is the opening tag of the control with the id in a page.
func controlOf(t *testing.T, body, id string) string {
	t.Helper()
	at := strings.Index(body, ` id="`+id+`"`)
	if at < 0 {
		t.Fatalf("no control %s in the page", id)
	}
	return body[strings.LastIndex(body[:at], "<") : at+strings.Index(body[at:], ">")+1]
}

// TestExpenseFormPickLists: the accountant's form offers its employee
// and its lines' cost centers as searches of their lookups, its currency
// as a drop-down with the company's chosen, and a line's currency from
// the list drawn once; its expense type and tax code stay typed, kinds
// the workspace does not list yet. A person who may fill the form and
// not read a list types that field, which says so: never an empty
// drop-down on a field that must be filled. The employee's own form
// holds the same lists.
func TestExpenseFormPickLists(t *testing.T) {
	t.Parallel()
	c := newPayablesStub(permWriteExpenses, permSubmitExpenses, permReadCompanies, permReadSuppliers, permReadCenters)
	_, b, _ := stubStack(t, c.st)
	var partners atomic.Int32
	c.st.routes["GET /v1/business-partners"] = func(w http.ResponseWriter, r *http.Request) {
		partners.Add(1)
		answer(200, c.partners)(w, r)
	}
	r := b.get(ui.NewExpensePath)
	status(t, "the form", r, http.StatusOK)
	if n := partners.Load(); n != 0 {
		t.Errorf("the form: got the partners read %d times, want none: the employees are asked for as the person types", n)
	}
	for id, wants := range map[string][]string{
		"expense-employee":            {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/employee"`, `name="employee"`},
		"expense-currency":            {`<select`, `data-erp-pick="list"`, `name="currency"`},
		"expense-line-1-exp_center":   {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/cost-center"`, `hx-include="#expense-company"`},
		"expense-line-1-exp_currency": {`<input`, `data-erp-pick="search"`, `list="expense-currencies"`},
		"expense-line-1-exp_type":     {`<input`, `type="text"`},
		"expense-line-1-exp_tax":      {`<input`, `type="text"`},
	} {
		got := controlOf(t, r.body, id)
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s: got %s, want %s in it", id, got, want)
			}
		}
	}
	for _, id := range []string{"expense-line-1-exp_type", "expense-line-1-exp_tax"} {
		if got := controlOf(t, r.body, id); strings.Contains(got, "data-erp-pick") {
			t.Errorf("%s: got %s, want a typed field until the workspace lists the kind", id, got)
		}
	}
	holds(t, "the lists", r.body, `<option selected value="CAD">CAD</option>`, `<option value="AED">AED</option>`,
		`<datalist translate="no" id="expense-currencies"><option value="AED">AED</option>`)
	if v := formValues(r.page(t).form(ui.NewExpensePath)); v.Get(ui.FieldExpCurrency) != "CAD" {
		t.Errorf("the currency: got %q chosen, want the company's", v.Get(ui.FieldExpCurrency))
	}

	c.st.routes["GET /v1/me"] = answer(200, meJSON(permWriteExpenses, permSubmitExpenses, permReadCompanies))
	const hint = "You may not see this list: type the code."
	for name, path := range map[string]string{"the accountant's": ui.NewExpensePath, "the employee's own": ui.NewMyExpensePath} {
		r := b.get(path)
		status(t, name, r, http.StatusOK)
		center := controlOf(t, r.body, "expense-line-1-exp_center")
		if !strings.Contains(center, `<input`) || !strings.Contains(center, `data-erp-pick="typed"`) || strings.Contains(center, "hx-get") ||
			!strings.Contains(center, `aria-describedby="expense-lines-help expense-lines-unread"`) {
			t.Errorf("%s form, cost centers not readable: got %s, want a typed field described by the hint", name, center)
		}
		holds(t, name, r.page(t).mainText(), hint)
		if got := controlOf(t, r.body, "expense-currency"); !strings.Contains(got, "<select") {
			t.Errorf("%s form: got the currency %s, want the drop-down, a list anyone may read", name, got)
		}
	}
	employee := controlOf(t, b.get(ui.NewExpensePath).body, "expense-employee")
	if !strings.Contains(employee, `<input`) || !strings.Contains(employee, `data-erp-pick="typed"`) || !strings.Contains(employee, `aria-required="true"`) ||
		!strings.Contains(employee, `expense-employee-unread`) {
		t.Errorf("employees not readable: got %s, want a required typed field described by the hint", employee)
	}
	if own := b.get(ui.NewMyExpensePath).body; strings.Contains(own, `id="expense-employee"`) {
		t.Error("the employee's own form: got an employee asked, want none")
	}
}
