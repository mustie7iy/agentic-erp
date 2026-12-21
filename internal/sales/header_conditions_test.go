package sales_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// setupHeaders is setup with the condition types of setupPricing, a header
// percentage HA00 and a header amount HB00 (V266), and the procedure
// PR00, K007, HA00, HB00; the price of BRACKET-M8 is 10.00 EUR with a
// general 5% K007, CLIP's 20.00 EUR.
func setupHeaders(t *testing.T) env {
	t.Helper()
	return setupHeadersWith(t, func(*config.Config) {})
}

// setupHeadersWith is setupHeaders, then more changes the configuration.
func setupHeadersWith(t *testing.T, more func(*config.Config)) env {
	t.Helper()
	e := setupWith(t, func(doc *config.Config) {
		outputCodes(doc)
		doc.Pricing.ConditionTypes = append(append([]config.ConditionType(nil), conditionTypes...),
			config.ConditionType{Code: "HA00", Name: "Order discount", Kind: config.ConditionDiscountPercent, Header: true},
			config.ConditionType{Code: "HB00", Name: "Order allowance", Kind: config.ConditionDiscountAmount, Header: true})
		for _, s := range []string{"PR00", "K007", "HA00", "HB00"} {
			doc.Pricing.Procedure = append(doc.Pricing.Procedure, config.ProcedureStep{ConditionType: s})
		}
		more(doc)
	})
	e.priced(t, rec{amount: "10.00"})
	e.priced(t, rec{condition: "K007", percent: "5"})
	e.priced(t, rec{amount: "20.00", key: "CLIP"})
	return e
}

// withHeaders is a document's JSON with its header conditions added.
func withHeaders(body string, headers ...string) string {
	return strings.TrimSuffix(body, "}") + `, "header_conditions": [` + strings.Join(headers, ", ") + `]}`
}

func headerPercent(code, percent string) string {
	return fmt.Sprintf(`{"condition_type": %q, "percent": %q}`, code, percent)
}

func headerAmount(code, value, currency string) string {
	return fmt.Sprintf(`{"condition_type": %q, "amount": {"amount": %q, "currency": %q}}`, code, value, currency)
}

// headersShown are a document's header conditions as "type kind rate =
// total".
func headersShown(t *testing.T, doc map[string]any) string {
	t.Helper()
	raw, _ := doc["header_conditions"].([]any)
	out := make([]string, len(raw))
	for i, r := range raw {
		h, _ := r.(map[string]any)
		rate := fmt.Sprintf("%v%%", h["percent"])
		if h["amount"] != nil {
			rate = amount(t, h, "amount")
		}
		out[i] = fmt.Sprintf("%v %v %s = %s", h["condition_type"], h["kind"], rate, amount(t, h, "total"))
	}
	return strings.Join(out, "; ")
}

// headed is the quotation of the three items TestHeaderConditions prices:
// 3 BRACKET-M8, 1 CLIP and an item of an entered price, 9.00, with an
// order discount of 2% and an allowance of 10.00 EUR, entered allowance
// first.
func (e env) headed() string {
	return withHeaders(e.body(e.customer, far, e.unpriced(line{quantity: "3"}), e.unpriced(line{key: "CLIP"}), e.item(line{price: "9.00"})),
		headerAmount("HB00", "10.00", "EUR"), headerPercent("HA00", "2"))
}

// TestHeaderConditions: header conditions entered on a quotation are
// applied in the procedure's order to its items priced from the price
// records, a percentage to each, an amount shared out by their values so
// the shares add up to it exactly; an entered price takes none; the order
// made from the quotation takes them, and an order made directly takes
// its own (V266).
func TestHeaderConditions(t *testing.T) {
	e := setupHeaders(t)
	got, _ := e.Must(201, "POST", "/v1/quotations", e.headed(), "")
	// BRACKET: 30.00 less 5%, 28.50; 2% of it 0.57, 27.93. CLIP: 20.00, 2%
	// 0.40, 19.60. 10.00 by 27.93 : 19.60 is 5.876… and 4.123…: 5.88 and
	// 4.12, the larger remainder rounded up, 22.05 and 15.48.
	want := []string{
		"PR00 Price 10.00 EUR per 1 = 30.00 EUR; K007 Customer discount 5% = -1.50 EUR; HA00 Order discount 2% = -0.57 EUR; " +
			"HB00 Order allowance share = -5.88 EUR",
		"PR00 Price 20.00 EUR per 1 = 20.00 EUR; HA00 Order discount 2% = -0.40 EUR; HB00 Order allowance share = -4.12 EUR",
		"PR00 Price 9.00 EUR per 1 = 9.00 EUR",
	}
	nets := []string{"22.05 EUR", "15.48 EUR", "9.00 EUR"}
	check := func(t *testing.T, doc map[string]any) {
		t.Helper()
		for i, it := range items(t, doc) {
			if got := applied(t, it); got != want[i] {
				t.Errorf("item %d's conditions: got %s, want %s", i+1, got, want[i])
			}
			if got := amount(t, it, "net_amount"); got != nets[i] {
				t.Errorf("item %d's net value: got %s, want %s", i+1, got, nets[i])
			}
		}
		if got := amount(t, doc, "net_amount"); got != "46.53 EUR" {
			t.Errorf("net value: got %s, want 46.53 EUR, the items' sum", got)
		}
		if got, want := headersShown(t, doc), "HA00 discount_percent 2% = -0.97 EUR; HB00 discount_amount 10.00 EUR = -10.00 EUR"; got != want {
			t.Errorf("header conditions: got %s, want %s", got, want)
		}
	}
	t.Run("the quotation as created", func(t *testing.T) { check(t, got) })
	id := got["id"].(string)
	read, _ := e.Must(200, "GET", "/v1/quotations/"+id, "", "")
	t.Run("the quotation as read", func(t *testing.T) { check(t, read) })
	e.Must(200, "POST", "/v1/quotations/"+id+":accept", "", `"1"`)
	order, _ := e.Must(201, "POST", "/v1/sales-orders", fromQuotation(id), "")
	t.Run("the order from the quotation", func(t *testing.T) { check(t, order) })
	direct, _ := e.Must(201, "POST", "/v1/sales-orders", withHeaders(e.direct(e.customer, "", e.unpriced(line{key: "CLIP"})),
		headerAmount("HB00", "1.00", "EUR")), "")
	if got, want := applied(t, items(t, direct)[0]), "PR00 Price 20.00 EUR per 1 = 20.00 EUR; HB00 Order allowance share = -1.00 EUR"; got != want {
		t.Errorf("an order made directly: got %s, want %s", got, want)
	}
	if got, want := headersShown(t, direct), "HB00 discount_amount 1.00 EUR = -1.00 EUR"; got != want {
		t.Errorf("an order made directly: got %s, want %s", got, want)
	}
	// 10.00 by three items of 20.00 is 3.333… each: the remainders tie,
	// and the unit left goes to the earlier item.
	tied, _ := e.Must(201, "POST", "/v1/sales-orders", withHeaders(e.direct(e.customer, "", e.unpriced(line{key: "CLIP"}), e.unpriced(line{key: "CLIP"}),
		e.unpriced(line{key: "CLIP"})), headerAmount("HB00", "10.00", "EUR")), "")
	var shares []string
	for _, it := range items(t, tied) {
		shares = append(shares, amount(t, it, "net_amount"))
	}
	if got, want := strings.Join(shares, " "), "16.66 EUR 16.67 EUR 16.67 EUR"; got != want {
		t.Errorf("an amount whose shares tie: got nets %s, want %s, the earlier item taking the unit left", got, want)
	}
	plain, _ := e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, e.unpriced(line{})), "")
	if got := plain["header_conditions"]; fmt.Sprint(got) != "[]" {
		t.Errorf("a quotation without header conditions: got %v, want []", got)
	}
}

// TestHeaderConditionsOnChange: an order item a change prices again
// takes the percentage of its new value and keeps its share of the
// amount; an item the change adds takes the percentage alone; a removed
// item's share goes with it; an item of an entered price takes none; a
// change that leaves an item's net value at nothing is refused naming the
// item. A quotation's revision does the same (V266).
func TestHeaderConditionsOnChange(t *testing.T) {
	e := setupHeaders(t)
	q, _ := e.Must(201, "POST", "/v1/quotations", e.headed(), "")
	id := q["id"].(string)
	e.Must(200, "POST", "/v1/quotations/"+id+":accept", "", `"1"`)
	order, _ := e.Must(201, "POST", "/v1/sales-orders", fromQuotation(id), "")
	oid := order["id"].(string)
	t.Run("an item left with nothing", func(t *testing.T) {
		// 0.5 BRACKET: 5.00 less 0.25, 4.75; 2% 0.10, 4.65; less its share
		// of 5.88: nothing.
		got := e.In(t).Problem(422, "sales.amount_not_positive", "POST", changing(oid), changeBody("", itemChange("1 0.5 EA", "")), `"1"`)
		if f := field(got); f != "items[0]" {
			t.Errorf("field: got %v, want items[0]", f)
		}
	})
	changed, _ := e.Must(200, "POST", changing(oid), fmt.Sprintf(`{"items": [%s], "removed_items": [2], "new_items": [%s]}`,
		itemChange("1 6 EA", "")+", "+itemChange("3 2 EA", ""), e.unpriced(line{key: "CLIP"})), `"1"`)
	// 6 BRACKET: 60.00 less 3.00, 57.00; 2% 1.14, 55.86; less 5.88, 49.98.
	// The new CLIP: 20.00 less 0.40, 19.60. The item of an entered price,
	// 2 × 9.00, takes none.
	byNo := map[float64]map[string]any{}
	for _, it := range items(t, changed) {
		byNo[it["item_no"].(float64)] = it
	}
	if got, want := applied(t, byNo[1]), "PR00 Price 10.00 EUR per 1 = 60.00 EUR; K007 Customer discount 5% = -3.00 EUR; "+
		"HA00 Order discount 2% = -1.14 EUR; HB00 Order allowance share = -5.88 EUR"; got != want {
		t.Errorf("the changed item: got %s, want %s", got, want)
	}
	if got, want := applied(t, byNo[4]), "PR00 Price 20.00 EUR per 1 = 20.00 EUR; HA00 Order discount 2% = -0.40 EUR"; got != want {
		t.Errorf("the added item: got %s, want %s", got, want)
	}
	if got, want := applied(t, byNo[3]), "PR00 Price 9.00 EUR per 1 = 18.00 EUR"; got != want {
		t.Errorf("the changed item of an entered price: got %s, want %s", got, want)
	}
	if got := amount(t, changed, "net_amount"); got != "87.58 EUR" {
		t.Errorf("net value: got %s, want 87.58 EUR (49.98 + 18.00 + 19.60)", got)
	}
	if got, want := headersShown(t, changed), "HA00 discount_percent 2% = -1.54 EUR; HB00 discount_amount 10.00 EUR = -5.88 EUR"; got != want {
		t.Errorf("header conditions after the change: got %s, want %s", got, want)
	}
	t.Run("an item given an entered price", func(t *testing.T) {
		// The changed order's item 1 (49.98, with 1.14 and 5.88 of the
		// header conditions) is given 8.00 per piece: an entered price is
		// its final net price, so it drops both, and the totals fall by them.
		got, _ := e.In(t).Must(200, "POST", changing(oid), changeBody("", itemChange("1", "8.00")), `"2"`)
		var first map[string]any
		for _, it := range items(t, got) {
			if it["item_no"].(float64) == 1 {
				first = it
			}
		}
		if got, want := applied(t, first), "PR00 Price 8.00 EUR per 1 = 48.00 EUR"; got != want {
			t.Errorf("the item given an entered price: got %s, want %s", got, want)
		}
		if got, want := headersShown(t, got), "HA00 discount_percent 2% = -0.40 EUR; HB00 discount_amount 10.00 EUR = 0.00 EUR"; got != want {
			t.Errorf("header conditions: got %s, want %s", got, want)
		}
	})
	t.Run("a header total out of range", func(t *testing.T) {
		// Two items of 40000000000000000.00 sum in range; 99% off each
		// leaves them in range too. Changed to 1.5 each, their values sum
		// out of range though their nets do not: the 99% total would be
		// -118800000000000000.00, which is refused.
		e.priced(t, rec{amount: "40000000000000000.00", key: "HUGE"})
		big, _ := e.In(t).Must(201, "POST", "/v1/sales-orders", withHeaders(e.direct(e.customer, "", e.unpriced(line{key: "HUGE"}),
			e.unpriced(line{key: "HUGE"})), headerPercent("HA00", "99")), "")
		got := e.In(t).Problem(422, "sales.amount_too_large", "POST", changing(big["id"].(string)),
			changeBody("", itemChange("1 1.5 EA", ""), itemChange("2 1.5 EA", "")), `"1"`)
		if f := field(got); f != "items" {
			t.Errorf("field: got %v, want items", f)
		}
	})
	t.Run("a quotation's revision", func(t *testing.T) {
		q, _ := e.In(t).Must(201, "POST", "/v1/quotations", e.headed(), "")
		qid := q["id"].(string)
		got := e.In(t).Problem(422, "sales.amount_not_positive", "POST", revising(qid), changeBody("", itemChange("1 0.5 EA", "")), `"1"`)
		if f := field(got); f != "items[0]" {
			t.Errorf("field: got %v, want items[0]", f)
		}
		// 2 CLIP: 40.00 less 0.80, 39.20, less its share of 4.12, 35.08.
		revised, _ := e.In(t).Must(200, "POST", revising(qid), changeBody("", itemChange("2 2 EA", "")), `"1"`)
		if got, want := applied(t, items(t, revised)[1]), "PR00 Price 20.00 EUR per 1 = 40.00 EUR; HA00 Order discount 2% = -0.80 EUR; "+
			"HB00 Order allowance share = -4.12 EUR"; got != want {
			t.Errorf("the revised item: got %s, want %s", got, want)
		}
	})
}

// TestHeaderConditionRefusals: each wrong header condition is refused
// naming the request's own field, and a header condition type is not
// recorded as a price record (V266).
func TestHeaderConditionRefusals(t *testing.T) {
	e := setupHeaders(t)
	priced := e.body(e.customer, far, e.unpriced(line{}))
	cases := []struct {
		name, body, code, field string
	}{
		{"an unknown type", withHeaders(priced, headerPercent("ZZ", "2")), "sales.unknown_condition_type", "header_conditions[0].condition_type"},
		{"an item's type", withHeaders(priced, headerPercent("K007", "2")), "sales.unknown_condition_type", "header_conditions[0].condition_type"},
		{"a type twice", withHeaders(priced, headerPercent("HA00", "2"), headerPercent("HA00", "3")), "request.validation_failed",
			"header_conditions[1].condition_type"},
		{"a percentage with an amount", withHeaders(priced, headerAmount("HA00", "1.00", "EUR")), "sales.price_or_percent", "header_conditions[0].amount"},
		{"an amount with a percentage", withHeaders(priced, headerPercent("HB00", "2")), "sales.price_or_percent", "header_conditions[0].percent"},
		{"a percentage without one", withHeaders(priced, `{"condition_type": "HA00"}`), "sales.price_or_percent", "header_conditions[0].percent"},
		{"an amount without one", withHeaders(priced, `{"condition_type": "HB00"}`), "sales.price_or_percent", "header_conditions[0].amount"},
		{"a percentage of 100", withHeaders(priced, headerPercent("HA00", "100")), "sales.invalid_percent", "header_conditions[0].percent"},
		{"an amount in another currency", withHeaders(priced, headerAmount("HB00", "1.00", "USD")), "sales.currency_mismatch",
			"header_conditions[0].amount.currency"},
		{"an amount of nothing", withHeaders(priced, headerAmount("HB00", "0.00", "EUR")), "sales.amount_not_positive", "header_conditions[0].amount.amount"},
		{"an amount above the items' value", withHeaders(priced, headerPercent("HA00", "1"), headerAmount("HB00", "9.41", "EUR")),
			"sales.amount_not_positive", "header_conditions[1]"},
		{"entered prices alone", withHeaders(e.body(e.customer, far, e.item(line{})), headerPercent("HA00", "2")), "sales.header_condition_unapplied",
			"header_conditions[0]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.In(t).Problem(422, c.code, "POST", "/v1/quotations", c.body, "")
			if f := field(got); f != c.field {
				t.Errorf("field: got %v, want %s", f, c.field)
			}
		})
	}
	t.Run("an amount with more decimals than its currency has", func(t *testing.T) {
		got := e.In(t).Problem(400, "request.invalid_amount", "POST", "/v1/quotations", withHeaders(priced, headerAmount("HB00", "1.001", "EUR")), "")
		if f := field(got); f != "header_conditions[0].amount.amount" {
			t.Errorf("field: got %v, want header_conditions[0].amount.amount", f)
		}
	})
	t.Run("an order from a quotation with its own", func(t *testing.T) {
		id := e.accepted(t, e.customer, e.unpriced(line{}))
		got := e.In(t).Problem(422, "sales.quotation_or_items", "POST", "/v1/sales-orders", withHeaders(fromQuotation(id), headerPercent("HA00", "2")), "")
		if f := field(got); f != "header_conditions" {
			t.Errorf("field: got %v, want header_conditions", f)
		}
	})
	t.Run("a price record of a header type", func(t *testing.T) {
		got := e.In(t).Problem(422, "sales.header_condition_type", "POST", "/v1/sales-prices", e.record(t, map[string]any{"condition_type": "HA00",
			"percent": "2"}), "")
		if f := field(got); f != "condition_type" {
			t.Errorf("field: got %v, want condition_type", f)
		}
	})
}
