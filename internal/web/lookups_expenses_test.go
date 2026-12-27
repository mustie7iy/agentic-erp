package web

import (
	"net/http"
	"net/url"
	"slices"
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

// TestExpenseFormPickLists: on the accountant's form no code is typed:
// the employee and a line's cost center are searches of their lookups,
// the currency a drop-down of the API's currencies with the company's
// chosen, a line's currency from that list drawn once, and a line's
// expense type and tax code drop-downs of the company's expense types
// and input tax codes, read from the API's pick lists under the
// lookup's permissions alone. A person who may fill the form and not
// read a list types that field, which says so: never an empty drop-down
// on a field that must be filled. The employee's own form holds the
// same lists.
func TestExpenseFormPickLists(t *testing.T) {
	t.Parallel()
	c := newPayablesStub(permWriteExpenses, permSubmitExpenses, permReadCompanies, permLookupCodes, permLookupParties)
	lists := newLookupStub(t)
	c.st.routes["GET /v1/lookups/"] = func(w http.ResponseWriter, r *http.Request) {
		lists.st.mu.Lock()
		lists.st.queries = append(lists.st.queries, url.Values{"kind": {r.URL.Path}, "company": {r.URL.Query().Get("legal_entity_id")}})
		lists.st.mu.Unlock()
		lists.serve(t)(w, r)
	}
	_, b, _ := stubStack(t, c.st)
	var partners atomic.Int32
	c.st.routes["GET /v1/business-partners"] = func(w http.ResponseWriter, r *http.Request) {
		partners.Add(1)
		answer(200, c.partners)(w, r)
	}
	r := b.get(ui.NewExpensePath + "?" + ui.FieldCompany + "=" + c.company.String())
	status(t, "the form", r, http.StatusOK)
	if n := partners.Load(); n != 0 {
		t.Errorf("the form: got the partners read %d times, want none: the employees are asked for as the person types", n)
	}
	lists.st.mu.Lock()
	var read []string
	for _, q := range lists.st.queries {
		read = append(read, strings.TrimPrefix(q.Get("kind"), "/v1/lookups/")+"|"+q.Get("company"))
	}
	lists.st.mu.Unlock()
	slices.Sort(read)
	if want := []string{"currency|", "expense_type|" + c.company.String(), "input_tax_code|" + c.company.String()}; !slices.Equal(read, want) {
		t.Errorf("the form: got the lists %q read, want %q", read, want)
	}
	for id, wants := range map[string][]string{
		"expense-employee":            {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/employee"`, `name="employee"`},
		"expense-currency":            {`<select`, `data-erp-pick="list"`, `name="currency"`},
		"expense-line-1-exp_center":   {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/cost-center"`, `hx-include="#expense-company"`},
		"expense-line-1-exp_currency": {`<input`, `data-erp-pick="search"`, `list="expense-currencies"`},
		"expense-line-1-exp_type":     {`<select`, `data-erp-pick="list"`, `hx-get="/lookups/expense-type"`, `hx-include="#expense-company"`},
		"expense-line-1-exp_tax":      {`<select`, `data-erp-pick="list"`, `hx-get="/lookups/input-tax-code"`, `hx-include="#expense-company"`},
	} {
		got := controlOf(t, r.body, id)
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s: got %s, want %s in it", id, got, want)
			}
		}
	}
	holds(t, "the lists", r.body, `<option selected value="CAD">CAD Canadian Dollar</option>`, `<option value="AED">AED UAE Dirham</option>`,
		`<datalist translate="no" id="expense-currencies"><option value="AED">AED UAE Dirham</option>`,
		`<option value="MEALS">MEALS Meals</option>`, `<option value="TRAVEL">TRAVEL Travel</option>`, `<option value="P1">P1 Input tax</option>`)
	if strings.Contains(r.body, "A1 Output tax") {
		t.Error("the tax codes: got an output tax code offered, want the input tax codes alone")
	}
	if v := formValues(r.page(t).form(ui.NewExpensePath)); v.Get(ui.FieldExpCurrency) != "CAD" {
		t.Errorf("the currency: got %q chosen, want the company's", v.Get(ui.FieldExpCurrency))
	}

	const hint = "You may not see this list: type the code."
	c.st.routes["GET /v1/me"] = answer(200, meJSON(permWriteExpenses, permSubmitExpenses, permReadCompanies, permLookupCodes))
	employee := controlOf(t, b.get(ui.NewExpensePath).body, "expense-employee")
	if !strings.Contains(employee, `<input`) || !strings.Contains(employee, `data-erp-pick="typed"`) || !strings.Contains(employee, `aria-required="true"`) ||
		!strings.Contains(employee, `expense-employee-unread`) {
		t.Errorf("employees not readable: got %s, want a required typed field described by the hint", employee)
	}
	if got := controlOf(t, b.get(ui.NewExpensePath).body, "expense-currency"); !strings.Contains(got, "<select") {
		t.Errorf("the lookup's permission for codes alone: got the currency %s, want the drop-down", got)
	}
	// The records' own reads stand in for nothing: without the lookup's
	// permission every list is typed.
	c.st.routes["GET /v1/me"] = answer(200, meJSON(permWriteExpenses, permSubmitExpenses, permReadCompanies, permReadCenters, permReadSuppliers))
	for name, path := range map[string]string{"the accountant's": ui.NewExpensePath, "the employee's own": ui.NewMyExpensePath} {
		r := b.get(path + "?" + ui.FieldCompany + "=" + c.company.String())
		status(t, name, r, http.StatusOK)
		center := controlOf(t, r.body, "expense-line-1-exp_center")
		if !strings.Contains(center, `<input`) || !strings.Contains(center, `data-erp-pick="typed"`) || strings.Contains(center, "hx-get") ||
			!strings.Contains(center, `aria-describedby="expense-lines-help expense-lines-unread"`) {
			t.Errorf("%s form, lists not readable: got %s, want a typed field described by the hint", name, center)
		}
		holds(t, name, r.page(t).mainText(), hint)
		for _, id := range []string{"expense-currency", "expense-line-1-exp_type", "expense-line-1-exp_tax", "expense-line-1-exp_currency"} {
			if got := controlOf(t, r.body, id); !strings.Contains(got, "<input") || !strings.Contains(got, `data-erp-pick="typed"`) {
				t.Errorf("%s form, lists not readable: got %s %s, want a typed field, never an empty drop-down", name, id, got)
			}
		}
	}
	if own := b.get(ui.NewMyExpensePath).body; strings.Contains(own, `id="expense-employee"`) {
		t.Error("the employee's own form: got an employee asked, want none")
	}
}
