package sales_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// setupFixedAmounts is setup with the condition types of setupPricing, a
// fixed discount KF00 and a handling fee ZFEE (V265), and a procedure of
// the steps named, in that order.
func setupFixedAmounts(t *testing.T, steps ...string) env {
	t.Helper()
	return setupWith(t, func(doc *config.Config) {
		outputCodes(doc)
		doc.Pricing.ConditionTypes = append(append([]config.ConditionType(nil), conditionTypes...),
			config.ConditionType{Code: "KF00", Name: "Fixed discount", Kind: config.ConditionDiscountAmount},
			config.ConditionType{Code: "ZFEE", Name: "Handling fee", Kind: config.ConditionSurchargeAmount})
		for _, s := range steps {
			doc.Pricing.Procedure = append(doc.Pricing.Procedure, config.ProcedureStep{ConditionType: s})
		}
	})
}

// TestFixedAmountRecordedAndReadBack: a customer's fixed discount and a
// general handling fee are recorded with their amount and kind, read back
// and listed the same, audited and published (V265).
func TestFixedAmountRecordedAndReadBack(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "KF00", "ZFEE")
	off, tag := e.Must(201, "POST", "/v1/sales-prices", e.priceBody(rec{condition: "KF00", fixed: "5.00", customer: e.customer}), "")
	if tag != `"1"` {
		t.Errorf("ETag: got %s, want \"1\"", tag)
	}
	fields(t, off, map[string]any{"kind": "discount_amount", "condition_type": "KF00", "percent": nil, "unit": nil, "unit_price": nil,
		"price_unit": nil, "customer_number": "BP70000001", "scale_basis": nil})
	if a := amount(t, off, "amount"); a != "5.00 EUR" {
		t.Errorf("the fixed discount's amount: got %s, want 5.00 EUR", a)
	}
	fee, _ := e.Must(201, "POST", "/v1/sales-prices", e.priceBody(rec{condition: "ZFEE", fixed: "2.50"}), "")
	fields(t, fee, map[string]any{"kind": "surcharge_amount", "condition_type": "ZFEE", "customer_id": nil})
	id := off["id"].(string)
	read, _ := e.Must(200, "GET", "/v1/sales-prices/"+id, "", "")
	if a, b := mustJSON(t, read), mustJSON(t, off); a != b {
		t.Errorf("read back: got %s, want %s", a, b)
	}
	listed, _ := e.Must(200, "GET", "/v1/sales-prices?condition_type=ZFEE", "", "")
	if got := items(t, listed); len(got) != 1 || got[0]["kind"] != "surcharge_amount" || amount(t, got[0], "amount") != "2.50 EUR" {
		t.Errorf("the listed fees: got %v, want the handling fee of 2.50 EUR", got)
	}
	if n := e.audits(t, "sales.price.create", id); n != 1 {
		t.Errorf("audit records of the fixed discount: got %d, want 1", n)
	}
	want := map[string]any{"price_id": id, "legal_entity_id": e.DE.String(), "legal_entity_code": "2000", "item_key": "BRACKET-M8",
		"customer_id": e.customer.String(), "customer_number": "BP70000001", "kind": "discount_amount", "condition_type": "KF00", "unit": nil,
		"unit_price": nil, "price_unit": nil, "percent": nil, "amount": map[string]any{"amount": "5.00", "currency": "EUR"}, "valid_from": "2020-01-01",
		"valid_to": nil, "scale_basis": nil, "scale": []any{}, "price_group": nil}
	if a, b := mustJSON(t, e.events(t, "sales_price_changed", "price_id", id)), mustJSON(t, []map[string]any{want}); a != b {
		t.Errorf("SalesPriceChanged of the fixed discount: got %s, want %s", a, b)
	}
	apitest.NeverPublished(t, e.Tenant, "sales", "Northwind Traders")
}

// TestFixedAmountRefusals: a fixed amount gives an amount more than zero
// in a known currency and nothing of a price or a discount, and has no
// scale; a price or a discount gives no amount. Each refusal names the
// request's own field and writes nothing (V265).
func TestFixedAmountRefusals(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "KF00")
	eur := func(v string) map[string]any { return map[string]any{"amount": v, "currency": "EUR"} }
	cases := []struct {
		name  string
		more  map[string]any
		code  string
		field string
	}{
		{"a fixed amount without an amount", map[string]any{"condition_type": "KF00"}, "sales.price_or_percent", "amount"},
		{"a fixed amount with a unit", map[string]any{"condition_type": "KF00", "amount": eur("5.00"), "unit": "EA"}, "sales.price_or_percent", "unit"},
		{"a fixed amount with a price", map[string]any{"condition_type": "ZFEE", "amount": eur("5.00"), "unit_price": eur("5.00")}, "sales.price_or_percent", "unit_price"},
		{"a fixed amount with a price unit", map[string]any{"condition_type": "KF00", "amount": eur("5.00"), "price_unit": 2}, "sales.price_or_percent", "price_unit"},
		{"a fixed amount with a percent", map[string]any{"condition_type": "KF00", "amount": eur("5.00"), "percent": "5"}, "sales.price_or_percent", "percent"},
		{"a discount with an amount", map[string]any{"condition_type": "K007", "percent": "5", "amount": eur("5.00")}, "sales.price_or_percent", "amount"},
		{"a price with an amount", map[string]any{"unit": "EA", "unit_price": eur("5.00"), "amount": eur("5.00")}, "sales.price_or_percent", "amount"},
		{"an amount without a type", map[string]any{"amount": eur("5.00")}, "sales.price_or_percent", "amount"},
		{"an amount of nothing", map[string]any{"condition_type": "KF00", "amount": eur("0.00")}, "sales.amount_not_positive", "amount.amount"},
		{"a negative amount", map[string]any{"condition_type": "ZFEE", "amount": eur("-1.00")}, "sales.amount_not_positive", "amount.amount"},
		{"an unknown currency", map[string]any{"condition_type": "KF00", "amount": map[string]any{"amount": "5", "currency": "XXQ"}},
			"sales.unknown_currency", "amount.currency"},
		{"a fixed amount with a scale", map[string]any{"condition_type": "KF00", "amount": eur("5.00"), "scale_basis": "quantity",
			"scale": []any{map[string]any{"from_quantity": map[string]any{"value": "10", "unit": "EA"}, "percent": "2"}}}, "sales.invalid_scale", "scale_basis"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.In(t).Problem(422, c.code, "POST", "/v1/sales-prices", e.record(t, c.more), "")
			if f := field(got); f != c.field {
				t.Errorf("field: got %v, want %s", f, c.field)
			}
		})
	}
	t.Run("an amount with more decimals than its currency has", func(t *testing.T) {
		got := e.In(t).Problem(400, "request.invalid_amount", "POST", "/v1/sales-prices", e.record(t, map[string]any{"condition_type": "KF00",
			"amount": eur("5.001")}), "")
		if f := field(got); f != "amount.amount" {
			t.Errorf("field: got %v, want amount.amount", f)
		}
	})
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM sales.price WHERE tenant_id = $1`, []any{e.Tenant.ID}, &n)
	if n != 0 {
		t.Errorf("price records after the refusals: got %d, want none", n)
	}
}

// TestItemFixedAmounts: a fixed discount and a flat fee are taken off an
// item's value and added to it once, whatever its quantity, at their
// steps of the procedure, a percentage after them taken of the value they
// leave; the customer's record before the general one; a record in
// another currency, and a price entered, take none; a fixed discount that
// leaves an item nothing is refused (V265).
func TestItemFixedAmounts(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "KF00", "K007", "ZFEE")
	other := e.partner(t, "BP70000003", "Contoso", "active", "customer")
	e.priced(t, rec{amount: "10.01"})
	e.priced(t, rec{condition: "KF00", fixed: "5.00", customer: e.customer})
	e.priced(t, rec{condition: "KF00", fixed: "1.00"})
	e.priced(t, rec{condition: "KF00", fixed: "3.00", currency: "USD", customer: e.customer, from: "2021-01-01"}) // another currency's
	e.priced(t, rec{condition: "K007", percent: "5"})
	e.priced(t, rec{condition: "ZFEE", fixed: "2.50"})
	e.priced(t, rec{amount: "4.00", key: "CLIP"})
	e.priced(t, rec{condition: "KF00", fixed: "4.00", key: "CLIP"})
	cases := []struct {
		name                string
		customer            string
		item                string
		conditions, pricing string
	}{
		// 2.5 × 10.01 is 25.03; less 5.00, 20.03; 5% of it 1.0015: 1.00,
		// 19.03; plus 2.50, 21.53.
		{"the customer's fixed discount, the percentage of what it leaves, the fee", "own", e.unpriced(line{quantity: "2.5"}),
			"PR00 Price 10.01 EUR per 1 = 25.03 EUR; KF00 Fixed discount 5.00 EUR = -5.00 EUR; K007 Customer discount 5% = -1.00 EUR; " +
				"ZFEE Handling fee 2.50 EUR = 2.50 EUR", "10.01 EUR per 1, price_list, net 21.53 EUR"},
		// 1000 × 10.01 is 10010.00; less 5.00, 10005.00; 5% 500.25,
		// 9504.75; plus 2.50, 9507.25: the amounts are the same.
		{"the same amounts whatever the quantity", "own", e.unpriced(line{quantity: "1000"}),
			"PR00 Price 10.01 EUR per 1 = 10010.00 EUR; KF00 Fixed discount 5.00 EUR = -5.00 EUR; K007 Customer discount 5% = -500.25 EUR; " +
				"ZFEE Handling fee 2.50 EUR = 2.50 EUR", "10.01 EUR per 1, price_list, net 9507.25 EUR"},
		// 10.01 less the general 1.00, 9.01; 5% 0.4505: 0.45, 8.56; 11.06.
		{"another customer takes the general fixed discount", "other", e.unpriced(line{}),
			"PR00 Price 10.01 EUR per 1 = 10.01 EUR; KF00 Fixed discount 1.00 EUR = -1.00 EUR; K007 Customer discount 5% = -0.45 EUR; " +
				"ZFEE Handling fee 2.50 EUR = 2.50 EUR", "10.01 EUR per 1, price_list, net 11.06 EUR"},
		{"an entered price takes no fixed amount", "own", e.item(line{price: "9.00", key: "BRACKET-M8"}), "PR00 Price 9.00 EUR per 1 = 9.00 EUR",
			"9.00 EUR per 1, manual, net 9.00 EUR"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			customer := e.customer
			if c.customer == "other" {
				customer = other
			}
			it := e.quotedItem(t, customer, c.item)
			if got := applied(t, it); got != c.conditions {
				t.Errorf("conditions: got %s, want %s", got, c.conditions)
			}
			if got := pricing(t, it); got != c.pricing {
				t.Errorf("pricing: got %s, want %s", got, c.pricing)
			}
		})
	}
	t.Run("a fixed discount that leaves nothing", func(t *testing.T) {
		got := e.In(t).Problem(422, "sales.amount_not_positive", "POST", "/v1/quotations", e.body(other, far, e.unpriced(line{key: "CLIP"})), "")
		if f := field(got); f != "items[0].quantity.value" {
			t.Errorf("field: got %v, want items[0].quantity.value, the price not being the request's", f)
		}
	})
	t.Run("a fee that takes the value out of range", func(t *testing.T) {
		e.priced(t, rec{amount: "90000000000000000.00", key: "HUGE"})
		e.priced(t, rec{condition: "ZFEE", fixed: "10000000000000000.00", key: "HUGE"})
		got := e.In(t).Problem(422, "sales.amount_too_large", "POST", "/v1/quotations", e.body(other, far, e.unpriced(line{key: "HUGE"})), "")
		if f := field(got); f != "items" {
			t.Errorf("field: got %v, want items", f)
		}
	})
	t.Run("a document in another currency takes no record in euros", func(t *testing.T) {
		e.priced(t, rec{amount: "12.00", currency: "USD"})
		got, _ := e.In(t).Must(201, "POST", "/v1/quotations", strings.Replace(e.body(e.customer, far, e.unpriced(line{})), `"currency": "EUR"`, `"currency": "USD"`, 1), "")
		// 12.00 less the customer's 3.00 in dollars, 9.00; 5% 0.45: 8.55.
		if got, want := applied(t, items(t, got)[0]),
			"PR00 Price 12.00 USD per 1 = 12.00 USD; KF00 Fixed discount 3.00 USD = -3.00 USD; K007 Customer discount 5% = -0.45 USD"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})
}

// TestFixedAmountDatabaseFailures calls the handlers that record and
// apply fixed amounts outside a unit of work and with each of their
// database statements failing in turn.
func TestFixedAmountDatabaseFailures(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "KF00", "ZFEE")
	h := endpoints(t, time.Now())
	e.priced(t, rec{})
	e.priced(t, rec{condition: "KF00", fixed: "1.00", customer: e.customer})
	e.priced(t, rec{condition: "ZFEE", fixed: "2.50"})
	calls := map[string]func(ctx context.Context) error{
		"record a fixed amount": func(ctx context.Context) error {
			_, err := h.CreateSalesPrice(ctx, &gen.SalesPriceCreate{LegalEntityID: e.DE, ItemKey: "BRACKET-M8", ConditionType: gen.NewOptString("ZFEE"),
				Amount: gen.NewOptMoney(gen.Money{Amount: "2.00", Currency: "EUR"}), ValidFrom: instant(t, "2026-01-01T00:00:00Z")}, gen.CreateSalesPriceParams{})
			return err
		},
		"a quotation with fixed amounts": func(ctx context.Context) error {
			_, err := h.CreateQuotation(ctx, &gen.QuotationCreate{LegalEntityID: e.DE, CustomerID: e.customer, ValidUntil: instant(t, far+"T00:00:00Z"),
				Currency: "EUR", Items: []gen.SalesItemCreate{{ItemKey: gen.NewOptString("BRACKET-M8"), Description: gen.NewOptString("Bracket"),
					Quantity: gen.Quantity{Value: "2", Unit: "EA"}, AccountID: e.revenue}}}, gen.CreateQuotationParams{})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}
