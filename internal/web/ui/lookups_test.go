package ui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// TestLookupPicks: a kind the workspace does not list leaves its field
// as it was (no pick list); one the person may not read is typed and
// says so; a listed one is a search of the kind's lookup with the
// company's field, a search of a list drawn once, or a drop-down of the
// entries read, asked for again when the company changes.
func TestLookupPicks(t *testing.T) {
	entries := []ds.Entry{{Code: "CAD"}, {Code: "EUR"}}
	listed := Lookup{Kind: LookupCostCenter, Listed: true, Entries: entries}
	unread := Lookup{Kind: LookupCostCenter, Listed: true, Unread: true}
	for name, pick := range map[string]*ds.Pick{"search": Lookup{}.Search("#c"), "shared": Lookup{}.Shared("l"), "choose": Lookup{}.Choose("", true, "#c")} {
		if pick != nil {
			t.Errorf("a kind not listed, %s: got %+v, want no pick list", name, pick)
		}
	}
	for name, pick := range map[string]*ds.Pick{"search": unread.Search("#c"), "shared": unread.Shared("l"), "choose": unread.Choose("", true, "#c")} {
		if pick == nil || !pick.Unread || pick.Search != "" || pick.List != "" || len(pick.Options) != 0 {
			t.Errorf("a list the person may not read, %s: got %+v, want a typed field that says so", name, pick)
		}
	}
	if got := listed.Search("#c"); got.Search != "/lookups/cost-center" || got.With != "#c" || got.Listed || got.Unread {
		t.Errorf("search: got %+v, want the kind's lookup with the company's field", got)
	}
	if got := listed.Shared("currencies"); got.List != "currencies" || got.Search != "" || got.Unread {
		t.Errorf("shared: got %+v, want the list drawn once", got)
	}
	got := listed.Choose("EUR", true, "#c")
	if !got.Listed || !got.Optional || got.Search != "/lookups/cost-center" || got.With != "#c" || len(got.Options) != 3 || !got.Options[2].Selected {
		t.Errorf("choose: got %+v, want the entries after the empty choice, EUR chosen, asked for again with the company", got)
	}
	var out bytes.Buffer
	if err := listed.SharedList("currencies").Render(locale(t), &out); err != nil {
		t.Fatal(err)
	}
	if want := `<datalist translate="no" id="currencies"><option value="CAD">CAD</option><option value="EUR">EUR</option></datalist>`; !strings.Contains(out.String(), want) {
		t.Errorf("the shared list: got %s, want %s", out.String(), want)
	}
}

// field is the markup of the control with the id in a rendered page: its
// opening tag.
func field(t *testing.T, page, id string) string {
	t.Helper()
	at := strings.Index(page, ` id="`+id+`"`)
	if at < 0 {
		t.Fatalf("no control %s in the page", id)
	}
	start := strings.LastIndex(page[:at], "<")
	return page[start : at+strings.Index(page[at:], ">")+1]
}

// TestExpenseFormPicks: the expense report's form draws its employee
// and each line's cost center as searches of their lookups (the cost
// center's with the company chosen), its currency as a drop-down that
// keeps the one held, a line's currency as a search of the list drawn
// once, and its expense type and tax code typed while the workspace
// does not list those kinds, drop-downs once it does; a person who may
// not read the cost centers types them, with the hint said once.
func TestExpenseFormPicks(t *testing.T) {
	currencies := Lookup{Kind: LookupCurrency, Listed: true, Entries: []ds.Entry{{Code: "CAD"}, {Code: "EUR"}}}
	f := ExpenseForm{CSRF: "c", Key: "k", Values: map[string]string{FieldExpCurrency: "EUR"}, Employee: Lookup{Kind: LookupEmployee, Listed: true},
		Currency: currencies, Centers: Lookup{Kind: LookupCostCenter, Listed: true}, Types: Lookup{Kind: LookupExpenseType},
		TaxCodes: Lookup{Kind: LookupTaxCode}, Lines: []ExpenseLine{{No: 1, Values: map[string]string{FieldExpLineTax: "P1"}}, {No: 2}}}
	render := func(f ExpenseForm) string {
		var out bytes.Buffer
		if err := NewExpense(signedIn(), f).Render(locale(t), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	page := render(f)
	for id, wants := range map[string][]string{
		"expense-employee":               {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/employee"`, `list="expense-employee-list"`, `aria-required="true"`},
		"expense-currency":               {`<select`, `data-erp-pick="list"`},
		"expense-line-1-exp_center":      {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/cost-center"`, `hx-include="#expense-company"`},
		"expense-line-2-exp_center":      {`list="expense-line-2-exp_center-list"`},
		"expense-line-1-exp_currency":    {`<input`, `data-erp-pick="search"`, `list="expense-currencies"`, `maxlength="3"`},
		"expense-line-1-exp_type":        {`<input`, `type="text"`},
		"expense-line-1-exp_tax":         {`<input`, `value="P1"`},
		"expense-line-1-exp_date":        {`type="date"`},
		"expense-currencies":             {`<datalist`},
		"expense-line-1-exp_center-list": {`<datalist`},
	} {
		got := field(t, page, id)
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s: got %s, want %s in it", id, got, want)
			}
		}
	}
	for _, id := range []string{"expense-line-1-exp_type", "expense-line-1-exp_tax", "expense-line-1-exp_date", "expense-text"} {
		if got := field(t, page, id); strings.Contains(got, ds.PickAttr) {
			t.Errorf("%s: got %s, want no pick list", id, got)
		}
	}
	if !strings.Contains(page, `<option selected value="EUR">EUR</option>`) {
		t.Error("the currency: got no EUR chosen in the drop-down")
	}
	f.Types = Lookup{Kind: LookupExpenseType, Listed: true, Entries: []ds.Entry{{Code: "TRAVEL", Name: "Travel"}, {Code: "MEALS", Name: "Meals"}}}
	f.TaxCodes = Lookup{Kind: LookupInputTaxCode, Listed: true, Entries: []ds.Entry{{Code: "P1", Name: "Input tax"}}}
	f.Centers.Unread = true
	page = render(f)
	for id, wants := range map[string][]string{
		"expense-line-1-exp_type":   {`<select`, `data-erp-pick="list"`, `hx-get="/lookups/expense-type"`, `hx-trigger="change from:#expense-company"`, `&#34;choose&#34;:&#34;required&#34;`},
		"expense-line-1-exp_tax":    {`<select`, `hx-get="/lookups/input-tax-code"`, `&#34;choose&#34;:&#34;optional&#34;`},
		"expense-line-1-exp_center": {`<input`, `data-erp-pick="typed"`, `aria-describedby="expense-lines-help expense-lines-unread"`},
	} {
		got := field(t, page, id)
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("listed kinds, %s: got %s, want %s in it", id, got, want)
			}
		}
	}
	if !strings.Contains(page, `<option selected value="P1">P1 Input tax</option>`) || strings.Count(page, `id="expense-lines-unread"`) != 1 {
		t.Error("listed kinds: got no tax code P1 chosen, or the hint of the cost centers not once")
	}
	f.Own = true
	if own := render(f); strings.Contains(own, `id="expense-employee"`) || !strings.Contains(own, `id="expense-currency"`) {
		t.Error("the employee's own form: got an employee asked or no currency, want the same lists without the employee")
	}
}
