package analytics

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// movementPages are the stock's movements of company 1000's plant P1 (V549):
// the bracket (m1, EA) received on 2 March, 10 at 25.00, issued on 5
// March, 4 at 10.00, and revalued on 6 March by 3.00; steel (m2, KG)
// received on 6 March, 0.5 at 0.05; a document of 1 March posted before
// materials were valued, its lines of no amount. Company 2000's bracket is
// received on 3 March, 2 at 9.00 EUR.
func movementPages() map[string][]string {
	pages := stockPages()
	pages["/v1/materials"] = []string{items(map[string]any{"id": "m1", "number": "MA1", "description": "Bracket", "material_group": "BRACKETS"},
		map[string]any{"id": "m2", "number": "MA2", "description": "Steel", "material_group": "STEEL"})}
	line := func(no int, material, plant, qty, unit string, value, currency string) map[string]any {
		l := map[string]any{"line_no": no, "material_id": material, "plant_code": plant, "quantity": map[string]any{"value": qty, "unit": unit}}
		if value != "" {
			l["amount"] = map[string]any{"amount": value, "currency": currency}
		}
		return l
	}
	doc := func(id, company, day string, lines ...any) map[string]any {
		return map[string]any{"id": id, "company_code": company, "posting_date": day, "lines": lines}
	}
	pages["/v1/material-documents"] = []string{items(doc("d4", "1000", "2026-03-06", line(1, "m2", "P1", "0.5", "KG", "0.05", "USD")),
		doc("d3", "1000", "2026-03-05", line(1, "m1", "P1", "-4", "EA", "-10.00", "USD")),
		doc("d2", "2000", "2026-03-03", line(1, "m1", "P1", "2", "EA", "9.00", "EUR")),
		doc("d1", "1000", "2026-03-02", line(1, "m1", "P1", "10", "EA", "25.00", "USD")),
		doc("d0", "1000", "2026-03-01", line(1, "m2", "P1", "7", "KG", "", "")))}
	pages["/v1/material-revaluations"] = []string{items(map[string]any{"id": "r1", "material_id": "m1", "plant_code": "P1", "company_code": "1000",
		"posting_date": "2026-03-06", "amount": map[string]any{"amount": "3.00", "currency": "USD"}})}
	return pages
}

// TestSourceReadsMovements: each line of a material document that moved
// value is a fact of stock_movement_values, its value, and of
// stock_movement_quantities, its quantity in millionths of its base unit;
// each revaluation a fact of the values alone; each named by company,
// plant and material, its description and group as the materials list
// them, dated its posting date. A document posted before materials were
// valued, its lines of no amount, is in neither (ADR-0044 As built V549).
func TestSourceReadsMovements(t *testing.T) {
	m, _ := DefaultModel()
	asked := map[string]bool{}
	api := fakeAPI(t, movementPages())
	api.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		asked[r.URL.Path] = true
		return http.DefaultTransport.RoundTrip(r)
	})}
	f, err := Source{API: api, Datasets: []string{movementValues, movementQuantities}}.Facts(context.Background(), m, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/legal-entities", "/v1/materials", "/v1/material-documents", "/v1/material-revaluations"} {
		if !asked[path] {
			t.Errorf("%s: not read, want it read", path)
		}
		delete(asked, path)
	}
	if len(asked) != 0 {
		t.Errorf("reads: got %v besides, want the movements' alone", asked)
	}
	var got []string
	for _, table := range []string{movementValues, movementQuantities} {
		for _, l := range f.Tables[table] {
			d := l.Dims
			got = append(got, strings.Join([]string{l.ID, d["company"], d["plant"], d["material"], d["material_description"], d["material_group"],
				d["posting_date"], d["fiscal_month"], d["currency"] + d["unit"], fmt.Sprint(int64(l.Amount))}, " "))
		}
	}
	want := []string{"d4 1000 P1 MA2 Steel STEEL 2026-03-06 3 USD 5", "d3 1000 P1 MA1 Bracket BRACKETS 2026-03-05 3 USD -1000",
		"d2 2000 P1 MA1 Bracket BRACKETS 2026-03-03 3 EUR 900", "d1 1000 P1 MA1 Bracket BRACKETS 2026-03-02 3 USD 2500",
		"r1 1000 P1 MA1 Bracket BRACKETS 2026-03-06 3 USD 300",
		"d4 1000 P1 MA2 Steel STEEL 2026-03-06 3 KG 500000", "d3 1000 P1 MA1 Bracket BRACKETS 2026-03-05 3 EA -4000000",
		"d2 2000 P1 MA1 Bracket BRACKETS 2026-03-03 3 EA 2000000", "d1 1000 P1 MA1 Bracket BRACKETS 2026-03-02 3 EA 10000000"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("movement facts:\n got %q\nwant %q", got, want)
	}
	if f.DataThrough != "2026-03-06" {
		t.Errorf("data through: got %s, want 2026-03-06, the latest posting date", f.DataThrough)
	}
	asAtAnswers(t, m, f)
}

// asAtAnswers: the stock as at the end of a key date adds up what was
// posted on or before it; without one, all of it; before the first
// movement, nothing.
func asAtAnswers(t *testing.T, m *Model, f *Facts) {
	t.Helper()
	by := []string{"company", "material"}
	for name, c := range map[string]struct {
		key, want string
	}{
		"now":               {"", "[[1000 MA1 6.000000 18.00] [1000 MA2 0.500000 0.05] [2000 MA1 2.000000 9.00]]"},
		"the day received":  {"2026-03-02", "[[1000 MA1 10.000000 25.00]]"},
		"the day issued":    {"2026-03-05", "[[1000 MA1 6.000000 15.00] [2000 MA1 2.000000 9.00]]"},
		"before any":        {"2026-03-01", "[]"},
		"the day revalued":  {"2026-03-06", "[[1000 MA1 6.000000 18.00] [1000 MA2 0.500000 0.05] [2000 MA1 2.000000 9.00]]"},
		"a year before any": {"2025-03-06", "[]"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Execute(m, f, Principal{}, Query{Measures: []string{"stock_quantity_as_at", "stock_value_as_at"}, By: by, KeyDate: c.key})
			if err != nil {
				t.Fatalf("got %v, want an answer", err)
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// TestSourceMovementQuantitiesAlone: the quantities alone read no
// revaluation, which moves no quantity, and need no
// inventory.valuation.read.
func TestSourceMovementQuantitiesAlone(t *testing.T) {
	m, _ := DefaultModel()
	pages := movementPages()
	delete(pages, "/v1/material-revaluations")
	f, err := Source{API: fakeAPI(t, pages), Datasets: []string{movementQuantities}}.Facts(context.Background(), m, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := len(f.Tables[movementQuantities]); got != 4 || len(f.Tables[movementValues]) != 0 {
		t.Errorf("facts: got %d quantities and %d values, want 4 and none", got, len(f.Tables[movementValues]))
	}
}

// TestSourceMovementErrors: a document or revaluation whose date, value
// or quantity cannot be read refuses the facts, naming it.
func TestSourceMovementErrors(t *testing.T) {
	m, _ := DefaultModel()
	for name, c := range map[string]struct{ path, from, to, want string }{
		"a document's date":       {"/v1/material-documents", `"2026-03-05"`, `"x"`, "material document d3: posting date"},
		"a line's value":          {"/v1/material-documents", `"-10.00"`, `"x"`, "material document d3: line 1"},
		"a line's quantity":       {"/v1/material-documents", `"-4"`, `"-0.0000001"`, "material document d3: line 1: quantity -0.0000001 EA"},
		"a revaluation's date":    {"/v1/material-revaluations", `"2026-03-06"`, `"x"`, "material revaluation r1: posting date"},
		"a revaluation's value":   {"/v1/material-revaluations", `"3.00"`, `"3.000"`, "material revaluation r1: amount 3.000 USD has 3 decimals"},
		"the revaluations listed": {"/v1/material-revaluations", "", "", "list /v1/material-revaluations"},
		"the documents listed":    {"/v1/material-documents", "", "", "list /v1/material-documents"},
	} {
		t.Run(name, func(t *testing.T) {
			pages := movementPages()
			for i, p := range pages[c.path] {
				pages[c.path][i] = strings.Replace(p, c.from, c.to, 1)
			}
			if c.from == "" {
				delete(pages, c.path) // refused: 403
			}
			_, err := Source{API: fakeAPI(t, pages), Datasets: []string{movementValues, movementQuantities}}.Facts(context.Background(), m, time.Now())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}
