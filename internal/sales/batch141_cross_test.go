package sales_test

import (
	"testing"
)

// TestBilledPricedOrderNotChangedAsADraft (batch 141: V002 × V266, V274):
// an order in US dollars priced from the company's euro records, its
// prices converted, with a percentage and a dollar amount entered on the
// whole order, is delivered, billed and posted: its customer invoice has
// the order's items at their net values, header shares included, and the
// order's net value, in dollars. Billing posts the invoice as it enters
// it, so it is never a draft V002 changes: a change or cancellation is
// refused (receivables.invalid_status, before its source is looked at)
// and leaves it as it was.
func TestBilledPricedOrderNotChangedAsADraft(t *testing.T) {
	e := setupHeaders(t)
	e.usd(t)
	body := inCurrency(withHeaders(e.direct(e.customer, "", e.unpriced(line{quantity: "3"}), e.unpriced(line{key: "CLIP"})),
		headerAmount("HB00", "10.00", "USD"), headerPercent("HA00", "2")), "USD")
	created, _ := e.Must(201, "POST", "/v1/sales-orders", body, "")
	order := created["id"].(string)
	var nets []string
	for i, it := range items(t, created) {
		if c := conversionShown(t, it); c == "none" {
			t.Errorf("order item %d's conversion: got none, want its euro price converted", i+1)
		}
		nets = append(nets, amount(t, it, "net_amount"))
	}
	e.Must(200, "POST", "/v1/sales-orders/"+order+":confirm", "", `"1"`)
	e.Must(201, "POST", deliveries(order), delivered(created["order_date"].(string), "1 3 EA", "2 1 EA"), "")
	doc, _ := e.Must(201, "POST", billings, bill(order, ""), "")
	posted, _ := e.Must(200, "POST", posting(doc["id"].(string)), "", `"1"`)
	path := "/v1/customer-invoices/" + posted["customer_invoice_id"].(string)
	invoice, tag := e.Must(200, "GET", path, "", "")
	check := func(t *testing.T, invoice map[string]any) {
		t.Helper()
		if got, want := amount(t, invoice, "net_amount"), amount(t, created, "net_amount"); got != want {
			t.Errorf("the invoice's net amount: got %s, want the order's %s", got, want)
		}
		its := items(t, invoice)
		if len(its) != len(nets) {
			t.Fatalf("the invoice's items: got %d, want %d", len(its), len(nets))
		}
		for i, it := range its {
			if got := amount(t, it, "net_amount"); got != nets[i] {
				t.Errorf("invoice item %d: got %s, want the order item's %s", i+1, got, nets[i])
			}
		}
	}
	check(t, invoice)
	e.Tenant.Grant(t, "receivables.invoice.write", e.Tenant.Human)
	e.Problem(409, "receivables.invalid_status", "PATCH", path, `{"invoice_date": "2026-03-11"}`, tag)
	e.Problem(409, "receivables.invalid_status", "POST", path+":cancel", `{"reason": "Wrong."}`, tag)
	after, _ := e.Must(200, "GET", path, "", "")
	check(t, after)
}

// TestUploadedPriceConverted (batch 141: V276 × V274): a euro price and
// a discount uploaded from a file price an order in US dollars as a
// recorded one does: the price converted at the average rate, rounded half
// away from zero to the cent, the discount taken off the converted value,
// and the item keeps the uploaded record's price and the rate.
func TestUploadedPriceConverted(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "K007")
	e.usd(t)
	file := uploadHeader + "BRACKET-M8,,,EA,9.99,1,,,EUR,2026-01-01,\n" + "BRACKET-M8,,K007,,,,5,,,2026-01-01,\n"
	if code, batch := e.upload(t, priceUploads, "Price list 2026", file); code != 200 {
		t.Fatalf("upload: got %d %v, want 200", code, batch)
	}
	got, _ := e.Must(201, "POST", "/v1/sales-orders", inCurrency(e.direct(e.customer, "", e.unpriced(line{quantity: "3"})), "USD"), "")
	it := items(t, got)[0]
	// 9.99 EUR ÷ 0.80 = 12.4875, 12.49 USD; 3 × 12.49 = 37.47, less 5%, 1.87: 35.60.
	if p, n := amount(t, it, "unit_price"), amount(t, it, "net_amount"); p != "12.49 USD" || n != "35.60 USD" {
		t.Errorf("the converted item: got %s, net %s, want 12.49 USD, net 35.60 USD", p, n)
	}
	if c, want := conversionShown(t, it), "9.99 EUR at average EUR→USD 1.25 from 2026-01-01"; c != want {
		t.Errorf("the conversion: got %s, want %s", c, want)
	}
}
