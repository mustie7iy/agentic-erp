package sales_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// inCurrency is a document's JSON in the currency instead of EUR.
func inCurrency(body, currency string) string {
	return strings.Replace(body, `"currency": "EUR"`, fmt.Sprintf(`"currency": %q`, currency), 1)
}

// conversionShown is an item's price conversion as "record price at rate
// type from→to rate from day", "none" without one.
func conversionShown(t *testing.T, it map[string]any) string {
	t.Helper()
	c, ok := it["price_conversion"].(map[string]any)
	if !ok {
		return "none"
	}
	x, _ := c["exchange_rate"].(map[string]any)
	return fmt.Sprintf("%s at %v %v→%v %v from %v", amount(t, c, "record_unit_price"), x["rate_type"], x["from_currency"], x["to_currency"],
		strings.TrimRight(fmt.Sprint(x["rate"]), "0"), x["valid_from"])
}

// TestListPriceConverted: a document in US dollars of a company keeping
// its prices in euros, with no dollar price recorded, takes the euro
// price converted at the average rate valid on the day it is priced,
// rounded half away from zero to the cent, its discount taken off the
// converted value; the item keeps the record's price and the rate, read
// back alike, and an order made from a quotation keeps them. A dollar
// price, once recorded, wins over a conversion; a document in a currency
// with no rate is refused naming the price, and one with no price in
// either currency as before (V274).
func TestListPriceConverted(t *testing.T) {
	e := setupPricing(t, "PR00", "K007")
	e.priced(t, rec{amount: "9.99"})
	e.priced(t, rec{condition: "K007", percent: "5"})
	e.usd(t)
	got, _ := e.Must(201, "POST", "/v1/sales-orders", inCurrency(e.direct(e.customer, "", e.unpriced(line{quantity: "3"})), "USD"), "")
	it := items(t, got)[0]
	// 9.99 EUR ÷ 0.80 = 12.4875, 12.49 USD; 3 × 12.49 = 37.47, less 5%, 1.87: 35.60.
	if p, n := amount(t, it, "unit_price"), amount(t, it, "net_amount"); p != "12.49 USD" || n != "35.60 USD" {
		t.Errorf("the converted item: got %s, net %s, want 12.49 USD, net 35.60 USD", p, n)
	}
	want := "9.99 EUR at average EUR→USD 1.25 from 2026-01-01"
	if c := conversionShown(t, it); c != want {
		t.Errorf("the conversion: got %s, want %s", c, want)
	}
	if c := applied(t, it); c != "PR00 Price 12.49 USD per 1 = 37.47 USD; K007 Customer discount 5% = -1.87 USD" {
		t.Errorf("the conditions: got %s, want the price in dollars and the discount of the converted value", c)
	}
	read, _ := e.Must(200, "GET", "/v1/sales-orders/"+got["id"].(string), "", "")
	if c := conversionShown(t, items(t, read)[0]); c != want {
		t.Errorf("the conversion read back: got %s, want %s", c, want)
	}
	t.Run("an order from a quotation", func(t *testing.T) {
		quoted, _ := e.Must(201, "POST", "/v1/quotations", inCurrency(e.body(e.customer, far, e.unpriced(line{})), "USD"), "")
		id := quoted["id"].(string)
		e.Must(200, "POST", "/v1/quotations/"+id+":accept", "", `"1"`)
		order, _ := e.Must(201, "POST", "/v1/sales-orders", fromQuotation(id), "")
		if c := conversionShown(t, items(t, order)[0]); c != want {
			t.Errorf("got %s, want the quotation's, %s", c, want)
		}
	})
	t.Run("a dollar price recorded", func(t *testing.T) {
		e.priced(t, rec{amount: "11.00", currency: "USD"})
		dollars, _ := e.Must(201, "POST", "/v1/sales-orders", inCurrency(e.direct(e.customer, "", e.unpriced(line{})), "USD"), "")
		if p, c := amount(t, items(t, dollars)[0], "unit_price"), conversionShown(t, items(t, dollars)[0]); p != "11.00 USD" || c != "none" {
			t.Errorf("got %s converted %s, want the dollar record's 11.00 USD, none", p, c)
		}
	})
	t.Run("no rate", func(t *testing.T) {
		p := e.In(t).Problem(422, "sales.no_exchange_rate", "POST", "/v1/sales-orders", inCurrency(e.direct(e.customer, "", e.unpriced(line{})), "GBP"), "")
		if f := field(p); f != "items[0].unit_price" {
			t.Errorf("field: got %v, want items[0].unit_price", f)
		}
		if d, _ := p["detail"].(string); !strings.Contains(d, "EUR to GBP") {
			t.Errorf("detail: got %q, want the pair, EUR to GBP", d)
		}
	})
	t.Run("no price in either currency", func(t *testing.T) {
		e.In(t).Problem(422, "sales.no_price", "POST", "/v1/sales-orders", inCurrency(e.direct(e.customer, "", e.unpriced(line{key: "CLIP"})), "USD"), "")
	})
}

// TestConvertedPriceRepriced: repricing an order converted from euros
// converts its price again at the rate valid on the new pricing day, and
// keeps the new rate, an order's and a quotation's alike; a new rate that
// gives the same price is kept too (V274 with V275).
func TestConvertedPriceRepriced(t *testing.T) {
	e := setupPricing(t, "PR00")
	e.priced(t, rec{amount: "10.00"})
	rate := func(currency, from, rate string) {
		pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
			VALUES ($1, gen_random_uuid(), 'average', $3, 'EUR', $4, $5::numeric, 'ECB', $2)`, e.Tenant.ID, e.Tenant.Human.ID, currency, from, rate)
	}
	rate("USD", "2026-01-01", "0.8")
	rate("GBP", "2026-01-01", "0.8")
	rate("CHF", "2026-01-01", "0.8")
	order := func(currency string) (string, string) {
		got, _ := e.Must(201, "POST", "/v1/sales-orders", inCurrency(e.direct(e.customer, "", e.unpriced(line{})), currency), "")
		return got["id"].(string), got["order_date"].(string)
	}
	dollars, day := order("USD")
	pounds, _ := order("GBP")
	quoted, _ := e.Must(201, "POST", "/v1/quotations", inCurrency(e.body(e.customer, far, e.unpriced(line{})), "CHF"), "")
	rate("USD", day, "0.5")
	rate("GBP", day, "0.80000001")
	rate("CHF", day, "0.4")
	for _, c := range []struct{ name, path, price, conversion string }{
		{"a new price", changing(dollars), "20.00 USD", "10.00 EUR at average EUR→USD 2. from " + day},
		{"the same price at a new rate", changing(pounds), "12.50 GBP", "10.00 EUR at average EUR→GBP 1.249999984375 from " + day},
		{"a quotation", revising(quoted["id"].(string)), "25.00 CHF", "10.00 EUR at average EUR→CHF 2.5 from " + day},
	} {
		t.Run(c.name, func(t *testing.T) {
			repriced, _ := e.Must(200, "POST", c.path, `{"reprice": true}`, `"1"`)
			it := items(t, repriced)[0]
			if p, got := amount(t, it, "unit_price"), conversionShown(t, it); p != c.price || got != c.conversion {
				t.Errorf("got %s converted %s, want %s converted %s", p, got, c.price, c.conversion)
			}
		})
	}
}

// TestConversionRefusals: a document whose price is to be converted is
// refused, rather than priced otherwise, when the rate cannot be read
// (the ledger's error) and when the converted price is out of range
// (422 sales.amount_too_large).
func TestConversionRefusals(t *testing.T) {
	e := setupPricing(t, "PR00")
	e.priced(t, rec{amount: "90000000000000000.00"})
	create := func(h *sales.Endpoints) error {
		return e.inRequest(t, func(ctx context.Context) error {
			_, err := h.CreateSalesOrder(ctx, &gen.SalesOrderCreate{LegalEntityID: gen.NewOptUUID(e.DE), CustomerID: gen.NewOptUUID(e.customer),
				Currency: gen.NewOptString("USD"), Items: []gen.SalesItemCreate{{ItemKey: gen.NewOptString("BRACKET-M8"),
					Description: gen.NewOptString("Bracket"), Quantity: gen.Quantity{Value: "1", Unit: "EA"}, AccountID: e.revenue}}},
				gen.CreateSalesOrderParams{})
			return err
		})
	}
	t.Run("the rate not read", func(t *testing.T) {
		h := endpoints(t, time.Now())
		h.Rates = rateless{}
		if err := create(h); err == nil || !strings.Contains(err.Error(), "no rates today") {
			t.Errorf("got %v, want the ledger's error", err)
		}
	})
	t.Run("a converted price too large", func(t *testing.T) {
		h := endpoints(t, time.Now())
		h.Rates = rates("1000")
		refusal(t, create(h), 422, "sales.amount_too_large")
	})
}
