package analytics

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// movementPages are the stock's movements of company 1000's plant P1 (V549,
// V552, V550), each line at the plant's storage location SL1 (P2's at
// SL2), unrestricted: the bracket (m1, EA) received from a purchase order
// (101) on 2 March, 10 at 25.00, issued to a cost center (201) on 5
// March, 4 at 10.00, and revalued on 6 March by 3.00; one of the four
// issued is reversed (202) on 2 April, at 2.50; three are issued from
// plant P2 to P1 by a stock transport order (351) on 1 April, into
// transit, and received (101 in transit) on 3 April, nothing in all; two
// are moved into quality inspection (322) on 3 April; steel (m2, KG) of
// batch B1 received without an order (501) on 6 March, 0.5 at 0.05; a
// document of 1 March posted before materials were valued, its lines of
// no amount. Company 2000's bracket is received on 3 March, 2 at 9.00
// EUR.
func movementPages() map[string][]string {
	pages := stockPages()
	pages["/v1/materials"] = []string{items(map[string]any{"id": "m1", "number": "MA1", "description": "Bracket", "material_group": "BRACKETS"},
		map[string]any{"id": "m2", "number": "MA2", "description": "Steel", "material_group": "STEEL"})}
	line := func(no int, material, plant, qty, unit string, value, currency string) map[string]any {
		l := map[string]any{"line_no": no, "material_id": material, "plant_code": plant, "quantity": map[string]any{"value": qty, "unit": unit},
			"in_transit": false, "storage_location_code": "SL" + plant[1:], "stock_type": "unrestricted"}
		if value != "" {
			l["amount"] = map[string]any{"amount": value, "currency": currency}
		}
		return l
	}
	doc := func(id, company, movementType, day string, lines ...any) map[string]any {
		return map[string]any{"id": id, "company_code": company, "movement_type": movementType, "posting_date": day, "lines": lines}
	}
	transit := line(1, "m1", "P1", "-3", "EA", "-7.50", "USD")
	transit["in_transit"] = true
	intoTransit := line(2, "m1", "P1", "3", "EA", "7.50", "USD")
	intoTransit["in_transit"] = true
	inspected := line(2, "m1", "P1", "2", "EA", "0.00", "USD")
	inspected["stock_type"] = "quality_inspection"
	steel := line(1, "m2", "P1", "0.5", "KG", "0.05", "USD")
	steel["batch_number"] = "B1"
	pages["/v1/material-documents"] = []string{items(doc("d7", "1000", "322", "2026-04-03", line(1, "m1", "P1", "-2", "EA", "0.00", "USD"), inspected),
		doc("d6", "1000", "101", "2026-04-03", transit, line(2, "m1", "P1", "3", "EA", "7.50", "USD")),
		doc("d5", "1000", "202", "2026-04-02", line(1, "m1", "P1", "1", "EA", "2.50", "USD")),
		doc("d8", "1000", "351", "2026-04-01", line(1, "m1", "P2", "-3", "EA", "-7.50", "USD"), intoTransit),
		doc("d4", "1000", "501", "2026-03-06", steel),
		doc("d3", "1000", "201", "2026-03-05", line(1, "m1", "P1", "-4", "EA", "-10.00", "USD")),
		doc("d2", "2000", "101", "2026-03-03", line(1, "m1", "P1", "2", "EA", "9.00", "EUR")),
		doc("d1", "1000", "101", "2026-03-02", line(1, "m1", "P1", "10", "EA", "25.00", "USD")),
		doc("d0", "1000", "561", "2026-03-01", line(1, "m2", "P1", "7", "KG", "", "")))}
	pages["/v1/material-revaluations"] = []string{items(map[string]any{"id": "r1", "kind": "price_change", "material_id": "m1", "plant_code": "P1",
		"company_code": "1000", "posting_date": "2026-03-06", "amount": map[string]any{"amount": "3.00", "currency": "USD"}})}
	return pages
}

// TestSourceReadsMovements: each line of a material document that moved
// value is a fact of stock_movement_values, its value, and of
// stock_movement_quantities, its quantity in millionths of its base unit;
// each revaluation a fact of the values alone; each named by company,
// plant and material, its description and group as the materials list
// them, its document's movement type and kind (a revaluation's own),
// dated its posting date. A document posted before materials were
// valued, its lines of no amount, is in neither (ADR-0044 As built V549,
// V552).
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
			fact := []string{l.ID, d["company"], d["plant"], d["material"], d["material_description"], d["material_group"],
				d["movement_type"], d["movement_kind"], d["posting_date"], d["fiscal_month"], d["currency"] + d["unit"], fmt.Sprint(int64(l.Amount))}
			if table == movementQuantities {
				fact = append(fact, d["storage_location"]+"/"+d["batch"]+"/"+d["stock_type"])
			}
			got = append(got, strings.Join(fact, " "))
		}
	}
	want := []string{"d7 1000 P1 MA1 Bracket BRACKETS 322 transfer 2026-04-03 4 USD 0", "d7 1000 P1 MA1 Bracket BRACKETS 322 transfer 2026-04-03 4 USD 0",
		"d6 1000 P1 MA1 Bracket BRACKETS 101 transfer 2026-04-03 4 USD -750", "d6 1000 P1 MA1 Bracket BRACKETS 101 transfer 2026-04-03 4 USD 750",
		"d5 1000 P1 MA1 Bracket BRACKETS 202 consumption 2026-04-02 4 USD 250",
		"d8 1000 P2 MA1 Bracket BRACKETS 351 transfer 2026-04-01 4 USD -750", "d8 1000 P1 MA1 Bracket BRACKETS 351 transfer 2026-04-01 4 USD 750",
		"d4 1000 P1 MA2 Steel STEEL 501 other_receipt 2026-03-06 3 USD 5",
		"d3 1000 P1 MA1 Bracket BRACKETS 201 consumption 2026-03-05 3 USD -1000", "d2 2000 P1 MA1 Bracket BRACKETS 101 purchase_receipt 2026-03-03 3 EUR 900",
		"d1 1000 P1 MA1 Bracket BRACKETS 101 purchase_receipt 2026-03-02 3 USD 2500",
		"r1 1000 P1 MA1 Bracket BRACKETS  price_change 2026-03-06 3 USD 300",
		"d7 1000 P1 MA1 Bracket BRACKETS 322 transfer 2026-04-03 4 EA -2000000 SL1//unrestricted",
		"d7 1000 P1 MA1 Bracket BRACKETS 322 transfer 2026-04-03 4 EA 2000000 SL1//quality_inspection",
		"d6 1000 P1 MA1 Bracket BRACKETS 101 transfer 2026-04-03 4 EA -3000000 //in_transit",
		"d6 1000 P1 MA1 Bracket BRACKETS 101 transfer 2026-04-03 4 EA 3000000 SL1//unrestricted",
		"d5 1000 P1 MA1 Bracket BRACKETS 202 consumption 2026-04-02 4 EA 1000000 SL1//unrestricted",
		"d8 1000 P2 MA1 Bracket BRACKETS 351 transfer 2026-04-01 4 EA -3000000 SL2//unrestricted",
		"d8 1000 P1 MA1 Bracket BRACKETS 351 transfer 2026-04-01 4 EA 3000000 //in_transit",
		"d4 1000 P1 MA2 Steel STEEL 501 other_receipt 2026-03-06 3 KG 500000 SL1/B1/unrestricted",
		"d3 1000 P1 MA1 Bracket BRACKETS 201 consumption 2026-03-05 3 EA -4000000 SL1//unrestricted",
		"d2 2000 P1 MA1 Bracket BRACKETS 101 purchase_receipt 2026-03-03 3 EA 2000000 SL1//unrestricted",
		"d1 1000 P1 MA1 Bracket BRACKETS 101 purchase_receipt 2026-03-02 3 EA 10000000 SL1//unrestricted"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("movement facts:\n got %q\nwant %q", got, want)
	}
	if f.DataThrough != "2026-04-03" {
		t.Errorf("data through: got %s, want 2026-04-03, the latest posting date", f.DataThrough)
	}
	asAtAnswers(t, m, f)
	flowAnswers(t, m, f)
	placeAnswers(t, m, f)
	turnoverAnswers(t, m, f)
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
		"now":               {"", "[[1000 MA1 7.000000 20.50] [1000 MA2 0.500000 0.05] [2000 MA1 2.000000 9.00]]"},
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
	if got := len(f.Tables[movementQuantities]); got != 11 {
		t.Errorf("quantities: got %d, want 11", got)
	}
	if got := len(f.Tables[movementValues]); got != 0 {
		t.Errorf("values: got %d, want none", got)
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

// flowAnswers: receipts, issues and consumption by period (V552): a
// purchase receipt and a receipt without an order are receipts, an issue
// to a cost center is consumption and an issue, both positive, and its
// reversal nets in the month it is posted in; a stock transport order's
// receipt and a revaluation are neither.
func flowAnswers(t *testing.T, m *Model, f *Facts) {
	t.Helper()
	pr := Principal{Companies: []string{"1000"}}
	for name, c := range map[string]struct {
		q    Query
		want string
	}{
		"values by month": {Query{Measures: []string{"goods_receipt_value", "goods_issue_value", "consumption_value"}, By: []string{"fiscal_month"}},
			"[[3 25.05 10.00 10.00] [4 <nil> -2.50 -2.50]]"},
		"quantities of the bracket by month": {Query{Measures: []string{"goods_receipt_quantity", "goods_issue_quantity", "consumption_quantity"},
			By: []string{"fiscal_month"}, Where: []Filter{{Dim: "material", Op: "in", Values: []string{"MA1"}}}},
			"[[3 10.000000 4.000000 4.000000] [4 <nil> -1.000000 -1.000000]]"},
		"receipts by kind": {Query{Measures: []string{"goods_receipt_value"}, By: []string{"movement_kind", "movement_type"}},
			"[[other_receipt 501 0.05] [purchase_receipt 101 25.00]]"},
		"issues up to a key date": {Query{Measures: []string{"goods_issue_value"}, KeyDate: "2026-03-31"}, "[[10.00]]"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Execute(m, f, pr, c.q)
			if err != nil {
				t.Fatalf("got %v, want an answer", err)
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// placeAnswers: the stock as at a key date by storage location, batch and
// stock type, stock in transit at no location (V550): the bracket's
// unrestricted stock and what is in quality inspection at SL1, the steel's
// in its batch, P2's issue into transit; what is in transit to P1 from the
// issue on 1 April to the receipt on 3 April, nothing since; no value is
// asked by where it is held.
func placeAnswers(t *testing.T, m *Model, f *Facts) {
	t.Helper()
	pr := Principal{Companies: []string{"1000"}}
	where := []string{"plant", "storage_location", "stock_type", "material", "batch"}
	for name, c := range map[string]struct {
		q    Query
		want string
	}{
		"the stock now by where it is held": {Query{Measures: []string{"stock_quantity_as_at"}, By: where},
			"[[P1  in_transit MA1  0.000000] [P1 SL1 quality_inspection MA1  2.000000] [P1 SL1 unrestricted MA1  8.000000] " +
				"[P1 SL1 unrestricted MA2 B1 0.500000] [P2 SL2 unrestricted MA1  -3.000000]]"},
		"the stock by where it is held as at 2 April": {Query{Measures: []string{"stock_quantity_as_at"}, By: where, KeyDate: "2026-04-02"},
			"[[P1  in_transit MA1  3.000000] [P1 SL1 unrestricted MA1  7.000000] [P1 SL1 unrestricted MA2 B1 0.500000] [P2 SL2 unrestricted MA1  -3.000000]]"},
		"in quality inspection alone": {Query{Measures: []string{"stock_quantity_as_at"}, By: []string{"material"},
			Where: []Filter{{Dim: "stock_type", Op: "in", Values: []string{"quality_inspection"}}}}, "[[MA1 2.000000]]"},
		"in transit as at 2 April": {Query{Measures: []string{"stock_in_transit_quantity"}, By: []string{"plant", "material"}, KeyDate: "2026-04-02"},
			"[[P1 MA1 3.000000]]"},
		"in transit now": {Query{Measures: []string{"stock_in_transit_quantity"}, By: []string{"plant"}}, "[[P1 0.000000]]"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Execute(m, f, pr, c.q)
			if err != nil {
				t.Fatalf("got %v, want an answer", err)
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	for name, q := range map[string]Query{
		"a value by storage location":       {Measures: []string{"stock_value_as_at"}, By: []string{"storage_location"}},
		"the valuations' quantity by batch": {Measures: []string{"stock_quantity"}, By: []string{"batch"}},
		"a value of one stock type":         {Measures: []string{"stock_value"}, Where: []Filter{{Dim: "stock_type", Op: "in", Values: []string{"blocked"}}}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Execute(m, f, pr, q); err == nil || !strings.Contains(err.Error(), "kept per material and plant") {
				t.Errorf("got %v, want it refused, the value kept per material and plant", err)
			}
		})
	}
}
