package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/analytics/datasets"
)

// stockPages are the valuations of company 1000 (plant P1: the bracket in
// EA, 12.5 at 30.00 USD, and steel in KG) and 2000 (plant P1 of its own:
// the bracket, 4 at 9.00 EUR), and the materials' groups.
func stockPages() map[string][]string {
	pages := validPages()
	pages["/v1/legal-entities"] = []string{items(map[string]any{"id": "le", "code": "1000", "local_currency": "USD"},
		map[string]any{"id": "de", "code": "2000", "local_currency": "EUR"})}
	pages["/v1/materials"] = []string{items(map[string]any{"id": "m1", "material_group": "BRACKETS"}, map[string]any{"id": "m2", "material_group": "STEEL"})}
	valuation := func(id, material, number, plant, company, qty, unit, value, currency, updated string) map[string]any {
		return map[string]any{"id": id, "material_id": material, "material_number": number, "material_description": "Material " + number,
			"plant_code": plant, "company_code": company, "quantity": map[string]any{"value": qty, "unit": unit},
			"value": map[string]any{"amount": value, "currency": currency}, "updated_at": updated}
	}
	pages["/v1/material-valuations"] = []string{items(valuation("v1", "m1", "MA1", "P1", "1000", "12.5", "EA", "30.00", "USD", "2026-03-04T23:30:00-05:00"),
		valuation("v2", "m2", "MA2", "P1", "1000", "0.000001", "KG", "0.01", "USD", "2026-02-01T10:00:00Z"),
		valuation("v3", "m1", "MA1", "P1", "2000", "4", "EA", "9.00", "EUR", "2026-03-01T10:00:00Z"))}
	return pages
}

// TestSourceReadsStock: each valuation is a fact of stock_values, its value
// in its company's currency, and of stock_quantities, its quantity in
// millionths of its base unit, named by company, plant, material, its
// description and group, dated the UTC day it last changed; nothing but
// the materials and the valuations is read for them.
func TestSourceReadsStock(t *testing.T) {
	m, _ := DefaultModel()
	asked := map[string]bool{}
	api := fakeAPI(t, stockPages())
	api.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		asked[r.URL.Path] = true
		return http.DefaultTransport.RoundTrip(r)
	})}
	f, err := Source{API: api, Datasets: []string{stockValues, stockQuantities}}.Facts(context.Background(), m, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/legal-entities", "/v1/materials", "/v1/material-valuations"} {
		if !asked[path] {
			t.Errorf("%s: not read, want it read", path)
		}
		delete(asked, path)
	}
	if len(asked) != 0 {
		t.Errorf("reads: got %v besides, want the stock's alone", asked)
	}
	var got []string
	for _, table := range []string{stockValues, stockQuantities} {
		for _, l := range f.Tables[table] {
			d := l.Dims
			got = append(got, strings.Join([]string{l.ID, d["company"], d["plant"], d["material"], d["material_description"], d["material_group"],
				d["changed_on"], d["currency"] + d["unit"], fmt.Sprint(int64(l.Amount)), l.Currency + "/" + l.Unit}, " "))
		}
	}
	want := []string{"v1 1000 P1 MA1 Material MA1 BRACKETS 2026-03-05 USD 3000 USD/", "v2 1000 P1 MA2 Material MA2 STEEL 2026-02-01 USD 1 USD/",
		"v3 2000 P1 MA1 Material MA1 BRACKETS 2026-03-01 EUR 900 EUR/",
		"v1 1000 P1 MA1 Material MA1 BRACKETS 2026-03-05 EA 12500000 /EA", "v2 1000 P1 MA2 Material MA2 STEEL 2026-02-01 KG 1 /KG",
		"v3 2000 P1 MA1 Material MA1 BRACKETS 2026-03-01 EA 4000000 /EA"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("stock facts:\n got %q\nwant %q", got, want)
	}
	if f.DataThrough != "2026-03-05" {
		t.Errorf("data through: got %s, want 2026-03-05, the UTC day of the latest change", f.DataThrough)
	}
	stockAnswers(t, m, f)
}

// stockAnswers: the stock metrics over stockPages' facts, each value and
// quantity in its own currency or unit; a quantity in two units refused.
func stockAnswers(t *testing.T, m *Model, f *Facts) {
	t.Helper()
	for name, c := range map[string]struct {
		q    Query
		want string
	}{
		"value by company":        {Query{Measures: []string{"stock_value"}, By: []string{"company", "material_group"}}, "[[1000 BRACKETS 30.00] [1000 STEEL 0.01] [2000 BRACKETS 9.00]]"},
		"quantity by material":    {Query{Measures: []string{"stock_quantity"}, By: []string{"company", "material"}}, "[[1000 MA1 12.500000] [1000 MA2 0.000001] [2000 MA1 4.000000]]"},
		"quantity by unit":        {Query{Measures: []string{"stock_quantity"}, By: []string{"unit"}}, "[[EA 16.500000] [KG 0.000001]]"},
		"quantity of the bracket": {Query{Measures: []string{"stock_quantity", "stock_value"}, By: []string{"company", "plant"}, Where: []Filter{{Dim: "material", Op: "in", Values: []string{"MA1"}}}}, "[[1000 P1 12.500000 30.00] [2000 P1 4.000000 9.00]]"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Execute(m, f, Principal{}, c.q)
			if err != nil {
				t.Fatalf("got %v, want an answer", err)
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	res, err := Execute(m, f, Principal{}, Query{Measures: []string{"stock_quantity"}, By: []string{"material"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%q %q %q", res.Columns[1].Unit, res.Rows[0][1].(Value).Unit, res.Rows[1][1].(Value).Unit); got != `"" "EA" "KG"` {
		t.Errorf("by material: got column, MA1 and MA2 units %s, want none on the column and each cell's own", got)
	}
	res, err = Execute(m, f, Principal{Companies: []string{"2000"}}, Query{Measures: []string{"stock_quantity"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := res.Columns[0], (Column{Name: "stock_quantity", Label: "Stock quantity", Kind: "measure", Type: Quantity, Unit: "EA"}); got != want {
		t.Errorf("2000's quantity: got column %+v, want %+v", got, want)
	}
	_, err = Execute(m, f, Principal{Companies: []string{"1000"}}, Query{Measures: []string{"stock_quantity"}})
	if want := "stock_quantity would add quantities in EA and KG together; break down by unit or material, or filter to one unit"; err == nil || err.Error() != want {
		t.Errorf("1000's quantity in total: got %v, want %q", err, want)
	}
	for _, by := range []string{"fiscal_year", "changed_on"} {
		if _, err := Execute(m, f, Principal{}, Query{Measures: []string{"stock_value"}, By: []string{by}}); err == nil {
			t.Errorf("stock value by %s: got an answer, want it refused: today's stock is no period's", by)
		}
	}
}

// TestSourceStockErrors: a valuation whose value or quantity cannot be
// read refuses the facts, naming it.
func TestSourceStockErrors(t *testing.T) {
	m, _ := DefaultModel()
	for name, c := range map[string]struct{ from, to, want string }{
		"value":    {`"30.00"`, `"x"`, "material valuation v1"},
		"quantity": {`"12.5"`, `"1.0000001"`, "material valuation v1: quantity 1.0000001 EA"},
		"date":     {`"2026-03-04T23:30:00-05:00"`, `"x"`, "parsing time"},
	} {
		t.Run(name, func(t *testing.T) {
			pages := stockPages()
			pages["/v1/material-valuations"][0] = strings.Replace(pages["/v1/material-valuations"][0], c.from, c.to, 1)
			_, err := Source{API: fakeAPI(t, pages), Datasets: []string{stockValues, stockQuantities}}.Facts(context.Background(), m, time.Now())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error naming %q", err, c.want)
			}
		})
	}
}

// TestQuantityDatasets: the datasets the semantic layer reads as
// quantities are the contract's datasets of quantities (role unit).
func TestQuantityDatasets(t *testing.T) {
	sets, err := datasets.V1()
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for name, d := range sets {
		if d.Quantities() {
			want = append(want, name)
		}
	}
	slices.Sort(want)
	if !slices.Equal(quantityDatasets, want) {
		t.Errorf("quantity datasets: got %v, want the contract's %v", quantityDatasets, want)
	}
	if QuantityScale != 6 {
		t.Errorf("quantity scale: got %d, want 6, numeric(20,6)'s", QuantityScale)
	}
}

// TestQuantityMetrics: a model holds a quantity to what it means: a sum
// over a dataset of quantities, or the difference of two; a money or
// count metric never reads one but as a ratio.
func TestQuantityMetrics(t *testing.T) {
	base := `version: 1
dimensions: [{name: company, label: Company}]
metrics:
  - {name: qty, label: Q, description: Q., type: quantity, source: stock_quantities, aggregate: sum, dimensions: [company]}
  - {name: qty2, label: Q2, description: Q2., type: quantity, source: stock_quantities, aggregate: sum, dimensions: [company]}
  - {name: val, label: V, description: V., type: money, source: stock_values, aggregate: sum, dimensions: [company]}
`
	for name, c := range map[string]struct{ metric, want string }{
		"a difference of quantities": {`{name: m, label: M, description: M., type: quantity, derived: {op: subtract, left: qty, right: qty2}}`, ""},
		"a ratio of quantities":      {`{name: m, label: M, description: M., type: ratio, derived: {op: divide, left: qty, right: qty2}}`, ""},
		"a count of valuations":      {`{name: m, label: M, description: M., type: count, source: stock_quantities, aggregate: count_distinct}`, ""},
		"money of quantities":        {`{name: m, label: M, description: M., type: money, source: stock_quantities, aggregate: sum}`, `m of type "money" is a sum over stock_quantities`},
		"a quantity of money":        {`{name: m, label: M, description: M., type: quantity, source: stock_values, aggregate: sum}`, `m of type "quantity" is a sum over stock_values`},
		"a quantity counted":         {`{name: m, label: M, description: M., type: quantity, source: stock_quantities, aggregate: count_distinct}`, "count_distinct over stock_quantities"},
		"a quotient as a quantity":   {`{name: m, label: M, description: M., type: quantity, derived: {op: divide, left: qty, right: qty2}}`, "m is a quantity: want the difference or the mean of two quantities"},
		"a quantity less money":      {`{name: m, label: M, description: M., type: quantity, derived: {op: subtract, left: qty, right: val}}`, "m is a quantity: want the difference or the mean of two quantities"},
		"money less a quantity":      {`{name: m, label: M, description: M., type: money, derived: {op: subtract, left: val, right: qty}}`, `m of type "money" derives from a quantity`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseModel([]byte(base + "  - " + c.metric + "\n"))
			switch {
			case c.want == "" && err != nil:
				t.Errorf("got %v, want the model", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

// TestQuantityAndMoneyNeverCombine: a ratio of a quantity and an amount
// is refused in the cell, as two currencies are.
func TestQuantityAndMoneyNeverCombine(t *testing.T) {
	m, err := ParseModel([]byte(`version: 1
dimensions: [{name: company, label: Company}]
metrics:
  - {name: qty, label: Q, description: Q., type: quantity, source: stock_quantities, aggregate: sum, dimensions: [company]}
  - {name: val, label: V, description: V., type: money, source: stock_values, aggregate: sum, dimensions: [company]}
  - {name: price, label: P, description: P., type: ratio, derived: {op: divide, left: val, right: qty}}
`))
	if err != nil {
		t.Fatal(err)
	}
	f := &Facts{Exponents: map[string]int{"EUR": 2}, Tables: map[string][]Fact{
		stockValues:     {{ID: "v", Amount: 900, Currency: "EUR", Dims: map[string]string{"company": "2000"}}},
		stockQuantities: {{ID: "v", Amount: 4_000_000, Unit: "EA", Dims: map[string]string{"company": "2000"}}}}}
	_, err = Execute(m, f, Principal{}, Query{Measures: []string{"price"}})
	if want := "price would combine amounts in EUR with quantities in EA"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}

// TestQuantityValues: a quantity is a kind of its own: combined only with
// a quantity of its unit, named by it, written with its unit beside it.
func TestQuantityValues(t *testing.T) {
	ea, kg := Value{Units: 1_500_000, Scale: QuantityScale, Unit: "EA"}, Value{Units: 1, Scale: QuantityScale, Unit: "KG"}
	if _, err := diff(ea, kg); err == nil || err.Error() != "cannot combine quantities in EA and quantities in KG" {
		t.Errorf("EA less KG: got %v, want them refused", err)
	}
	if got, _, err := sumValues([]Value{ea, ea}); got != (Value{Units: 3_000_000, Scale: QuantityScale, Unit: "EA"}) {
		t.Errorf("EA plus EA: got %+v (%v), want 3.000000 EA", got, err)
	}
	if got, err := diff(ea, ea); got != (Value{Scale: QuantityScale, Unit: "EA"}) {
		t.Errorf("EA less EA: got %+v (%v), want 0 EA", got, err)
	}
	r := &Result{Columns: []Column{{Name: "material", Label: "Material", Kind: "dimension"}, {Name: "stock_quantity", Label: "Stock quantity", Kind: "measure", Type: Quantity, Unit: "EA"}},
		Rows: []Row{{"MA1", ea}, {"MA2", nil}}}
	if got := fmt.Sprint(Records(r)); got != "[[material stock_quantity stock_quantity_unit] [MA1 1.500000 EA] [MA2  ]]" {
		t.Errorf("records: got %s, want each quantity followed by its unit", got)
	}
	td := &tableData{}
	td.plain(r)
	if got := strings.Join(td.Header, "|"); got != "Material|Stock quantity (EA)" {
		t.Errorf("header: got %q, want the quantity's unit beside its label", got)
	}
	v, err := cell(Column{Name: "stock_quantity", Kind: "measure"}, ptr("1.500000"), "", "EA")
	if err != nil || v != ea {
		t.Errorf("a decoded cell: got %v %v, want %v", v, err, ea)
	}
}

func ptr(s string) *string { return &s }

// TestStockIsNoPeriodsFigure: a forecast of a stock metric and a watcher's
// query of it, both by fiscal year, are refused: today's stock has no
// history by period.
func TestStockIsNoPeriodsFigure(t *testing.T) {
	m, _ := DefaultModel()
	for _, metric := range []string{"stock_value", "stock_quantity"} {
		t.Run(metric, func(t *testing.T) {
			spec := ForecastSpec{Metric: metric, Grain: "month", Ahead: 1, Method: MovingAverage, Window: 3}
			if err := Validate(m, spec.Query()); err == nil || !strings.Contains(err.Error(), "fiscal_year") {
				t.Errorf("forecast: got %v, want the fiscal year refused", err)
			}
			watcher := Query{Measures: []string{metric}, By: []string{"company", "fiscal_year"}, Where: []Filter{{Dim: "fiscal_year", Op: ">=", Values: []string{"2025"}}}}
			if err := Validate(m, watcher); err == nil {
				t.Error("a watcher's query: got nil, want the fiscal year refused")
			}
		})
	}
}

// TestTodayHasNoPeriod: a metric over today's stock, governed by a change
// request, is not broken down or filtered by a date or a fiscal period, so
// no history, forecast or watcher reads today's stock as a period's.
func TestTodayHasNoPeriod(t *testing.T) {
	base := `version: 1
dimensions: [{name: company, label: Company}, {name: fiscal_year, label: Year}, {name: changed_on, label: Changed}]
metrics:
`
	for name, metric := range map[string]string{
		"a quantity by year":  `{name: m, label: M, description: M., type: quantity, source: stock_quantities, aggregate: sum, dimensions: [company, fiscal_year]}`,
		"a value by day":      `{name: m, label: M, description: M., type: money, source: stock_values, aggregate: sum, dimensions: [changed_on]}`,
		"a value of one year": `{name: m, label: M, description: M., type: money, source: stock_values, aggregate: sum, filter: {fiscal_year: ["2026"]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseModel([]byte(base + "  - " + metric + "\n"))
			if err == nil || !strings.Contains(err.Error(), "reads today's stock") {
				t.Errorf("got %v, want the period refused", err)
			}
		})
	}
}

// TestQuantityShown: a tile, a table cell and the agent's query result
// show each quantity with its unit; the agent's catalog says so.
func TestQuantityShown(t *testing.T) {
	col := Column{Name: "stock_quantity", Kind: "measure", Type: Quantity}
	big := Value{Units: 12_345_000_000, Scale: QuantityScale, Unit: "KG"}
	if got := formatValue(big, col); got != "12,345.000000 KG" {
		t.Errorf("tile: got %q, want 12,345.000000 KG", got)
	}
	if got := formatFull(Value{Units: -1_500_000, Scale: QuantityScale, Unit: "EA"}, col); got != "−1.500000 EA" {
		t.Errorf("table cell: got %q, want −1.500000 EA", got)
	}
	if got := formatFull(usd("2.00"), Column{Type: Money}); got != "2.00" {
		t.Errorf("an amount's cell: got %q, want 2.00, its currency in the header", got)
	}
	r := &Result{Rows: []Row{{"MA1", Value{Units: 4_000_000, Scale: QuantityScale, Unit: "EA"}, usd("1.00"), nil}}}
	b, err := json.Marshal(withUnits(r).Rows)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); got != `[["MA1",{"value":4.000000,"unit":"EA"},1.00,null]]` {
		t.Errorf("run_query rows: got %s, want the quantity with its unit", got)
	}
	if got := fmt.Sprint(r.Rows); got != "[[MA1 4.000000 1.00 <nil>]]" {
		t.Errorf("the session's result: got %s, want it unchanged", got)
	}
	m, _ := DefaultModel()
	if units, _ := m.catalog()["units"].(string); !strings.Contains(units, `quantity as {"value": 4.000000, "unit": "EA"}`) {
		t.Errorf("catalog units: got %q, want the quantity's form", units)
	}
}
