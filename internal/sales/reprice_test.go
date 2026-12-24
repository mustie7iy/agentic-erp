package sales_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// setupReprice is setup with the procedure PR00 and BRACKET-M8's prices
// 10.00 EUR from 2020, 12.00 from 2026-03-15 and 15.00 from 2026-03-22,
// and CLIP's 20.00 EUR until 2026-03-15.
func setupReprice(t *testing.T) env {
	t.Helper()
	e := setupPricing(t, "PR00")
	e.priced(t, rec{amount: "10.00"})
	e.priced(t, rec{amount: "12.00", from: "2026-03-15"})
	e.priced(t, rec{amount: "15.00", from: "2026-03-22"})
	e.priced(t, rec{key: "CLIP", amount: "20.00", to: "2026-03-15"})
	return e
}

// refusedAs checks that err is the problem code naming field.
func refusedAs(t *testing.T, err error, code, field string) {
	t.Helper()
	var p *problem.Problem
	if !errors.As(err, &p) {
		t.Fatalf("got %v, want the problem %s", err, code)
	}
	if p.Code != code {
		t.Errorf("code: got %s, want %s", p.Code, code)
	}
	if len(p.Errors) > 0 && p.Errors[0].Field != field || len(p.Errors) == 0 && field != "" {
		t.Errorf("field: got %v, want %s", p.Errors, field)
	}
}

// day is a pricing date as a test shows it, "" for none.
func day(d *time.Time) string {
	if d == nil {
		return ""
	}
	return d.Format(time.DateOnly)
}

// TestOrderRepriced: a change of an order prices its items on the
// order's date until a change with Reprice prices those priced from the
// records again on the company's date today, keeping it as the order's
// pricing date, on which every later change prices them; an entered price
// stays; a repricing that changes nothing is refused; an item that has no
// price on the day is refused naming reprice (V275).
func TestOrderRepriced(t *testing.T) {
	e := setupReprice(t)
	h := endpoints(t, instant(t, "2026-03-10T15:00:00Z"))
	never := func(int32) error { return nil }
	at := func(s string) { h.Now = func() time.Time { return instant(t, s) } }
	items := []sales.ItemInput{{ItemKey: ptr("BRACKET-M8"), Description: "Bracket", Quantity: "2", Unit: "EA", AccountID: e.revenue},
		{Description: "Fitting", Quantity: "1", Unit: "H", UnitPrice: &sales.Amount{Value: "90.00", Currency: "EUR"}, AccountID: e.revenue}}
	priced := func(o sales.Order) string {
		return fmt.Sprintf("%d at %d, %d at %d, %d (%s)", o.Items[0].Net, o.Items[0].UnitPrice, o.Items[1].Net, o.Items[1].UnitPrice, o.Net, day(o.PricingDate))
	}
	err := e.inRequest(t, func(ctx context.Context) error {
		o, err := h.MakeOrder(ctx, sales.OrderInput{LegalEntityID: &e.DE, CustomerID: &e.customer, Currency: ptr("EUR"), Items: items})
		if err != nil {
			return err
		}
		_, err = h.ChangeOrder(ctx, o.ID, never, sales.OrderChangeInput{Reprice: true})
		refusedAs(t, err, "sales.nothing_changed", "") // on the order's own date, no price moves
		at("2026-03-20T15:00:00Z")
		o, err = h.ChangeOrder(ctx, o.ID, never, sales.OrderChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 1, Quantity: ptr("3"), Unit: ptr("EA")}}})
		if err != nil {
			return err
		}
		if got, want := priced(o), "3000 at 1000, 9000 at 9000, 12000 ()"; got != want {
			t.Errorf("a change: got %s, want %s, on the order's date", got, want)
		}
		if o, err = h.ChangeOrder(ctx, o.ID, never, sales.OrderChangeInput{Reprice: true}); err != nil {
			return err
		}
		if got, want := priced(o), "3600 at 1200, 9000 at 9000, 12600 (2026-03-20)"; got != want {
			t.Errorf("a repricing: got %s, want %s", got, want)
		}
		_, err = h.ChangeOrder(ctx, o.ID, never, sales.OrderChangeInput{Reprice: true})
		refusedAs(t, err, "sales.nothing_changed", "")
		at("2026-03-25T15:00:00Z")
		if o, err = h.ChangeOrder(ctx, o.ID, never, sales.OrderChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 1, Quantity: ptr("4"), Unit: ptr("EA")}}}); err != nil {
			return err
		}
		if got, want := priced(o), "4800 at 1200, 9000 at 9000, 13800 (2026-03-20)"; got != want {
			t.Errorf("a later change: got %s, want %s, on the pricing date", got, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Run("an item without a price on the day", func(t *testing.T) {
		h := endpoints(t, instant(t, "2026-03-10T15:00:00Z"))
		err := e.inRequest(t, func(ctx context.Context) error {
			o, err := h.MakeOrder(ctx, sales.OrderInput{LegalEntityID: &e.DE, CustomerID: &e.customer, Currency: ptr("EUR"),
				Items: []sales.ItemInput{items[0], {ItemKey: ptr("CLIP"), Description: "Clip", Quantity: "1", Unit: "EA", AccountID: e.revenue}}})
			if err != nil {
				return err
			}
			h.Now = func() time.Time { return instant(t, "2026-03-20T15:00:00Z") }
			_, err = h.ChangeOrder(ctx, o.ID, never, sales.OrderChangeInput{Reprice: true, Items: []sales.ItemChangeInput{{ItemNo: 1, Quantity: ptr("5"), Unit: ptr("EA")}}})
			refusedAs(t, err, "sales.no_price", "reprice")
			_, err = h.ChangeOrder(ctx, o.ID, never, sales.OrderChangeInput{Reprice: true, Items: []sales.ItemChangeInput{{ItemNo: 2, Quantity: ptr("5"), Unit: ptr("EA")}}})
			refusedAs(t, err, "sales.no_price", "items[0].unit_price")
			later := instant(t, "2026-03-30T00:00:00Z")
			_, err = h.ChangeOrder(ctx, o.ID, never, sales.OrderChangeInput{Reprice: true, Items: []sales.ItemChangeInput{{ItemNo: 2, DateSet: true, Date: &later}}})
			refusedAs(t, err, "sales.no_price", "reprice") // named for its date alone, priced again by the repricing
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("items named for their date alone", func(t *testing.T) {
		h := endpoints(t, instant(t, "2026-03-10T15:00:00Z"))
		err := e.inRequest(t, func(ctx context.Context) error {
			o, err := h.MakeOrder(ctx, sales.OrderInput{LegalEntityID: &e.DE, CustomerID: &e.customer, Currency: ptr("EUR"), Items: items})
			if err != nil {
				return err
			}
			h.Now = func() time.Time { return instant(t, "2026-03-20T15:00:00Z") }
			soon := instant(t, "2026-03-30T00:00:00Z")
			o, err = h.ChangeOrder(ctx, o.ID, never, sales.OrderChangeInput{Reprice: true, Items: []sales.ItemChangeInput{
				{ItemNo: 1, DateSet: true, Date: &soon}, {ItemNo: 2, DateSet: true, Date: &soon}}})
			if err != nil {
				return err
			}
			if got, want := priced(o), "2400 at 1200, 9000 at 9000, 11400 (2026-03-20)"; got != want {
				t.Errorf("a repricing with items' dates: got %s, want %s, the item priced from the records priced again", got, want)
			}
			if got, want := fmt.Sprintf("%s %s", day(o.Items[0].Requested), day(o.Items[1].Requested)), "2026-03-30 2026-03-30"; got != want {
				t.Errorf("items' dates: got %s, want %s", got, want)
			}
			h.Now = func() time.Time { return instant(t, "2026-03-25T15:00:00Z") }
			later := instant(t, "2026-03-31T00:00:00Z")
			o, err = h.ChangeOrder(ctx, o.ID, never, sales.OrderChangeInput{Reprice: true, Items: []sales.ItemChangeInput{
				{ItemNo: 2, Quantity: ptr("2"), Unit: ptr("H")}, {ItemNo: 1, DateSet: true, Date: &later}}})
			if err != nil {
				return err
			}
			if got, want := priced(o), "3000 at 1500, 18000 at 9000, 21000 (2026-03-25)"; got != want {
				t.Errorf("beside another item's change: got %s, want %s, the dated item priced again", got, want)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

// TestQuotationRepriced: a quotation's revision with Reprice prices its
// items from the records again on the company's date today, its pricing
// date, on which a later revision prices them; an entered price stays; a
// repricing that changes nothing is refused; an item that has no price on
// the day is refused naming reprice (V275).
func TestQuotationRepriced(t *testing.T) {
	e := setupReprice(t)
	h := endpoints(t, instant(t, "2026-03-10T15:00:00Z"))
	never := func(int32) error { return nil }
	valid := instant(t, far+"T00:00:00Z")
	priced := func(q sales.Quotation) string {
		return fmt.Sprintf("%d at %d, %d at %d, %d (%s)", q.Items[0].Net, q.Items[0].UnitPrice, q.Items[1].Net, q.Items[1].UnitPrice, q.Net, day(q.PricingDate))
	}
	err := e.inRequest(t, func(ctx context.Context) error {
		q, err := h.MakeQuotation(ctx, sales.QuotationInput{LegalEntityID: e.DE, CustomerID: e.customer, ValidUntil: valid, Currency: "EUR",
			Items: []sales.ItemInput{{ItemKey: ptr("BRACKET-M8"), Description: "Bracket", Quantity: "2", Unit: "EA", AccountID: e.revenue},
				{Description: "Fitting", Quantity: "1", Unit: "H", UnitPrice: &sales.Amount{Value: "90.00", Currency: "EUR"}, AccountID: e.revenue}}})
		if err != nil {
			return err
		}
		clip, err := h.MakeQuotation(ctx, sales.QuotationInput{LegalEntityID: e.DE, CustomerID: e.customer, ValidUntil: valid, Currency: "EUR",
			Items: []sales.ItemInput{{ItemKey: ptr("CLIP"), Description: "Clip", Quantity: "1", Unit: "EA", AccountID: e.revenue}}})
		if err != nil {
			return err
		}
		_, err = h.ReviseQuotation(ctx, q.ID, never, sales.QuotationChangeInput{Reprice: true})
		refusedAs(t, err, "sales.nothing_changed", "") // on the quotation's own date, no price moves
		h.Now = func() time.Time { return instant(t, "2026-03-20T15:00:00Z") }
		if q, err = h.ReviseQuotation(ctx, q.ID, never, sales.QuotationChangeInput{Reprice: true}); err != nil {
			return err
		}
		if got, want := priced(q), "2400 at 1200, 9000 at 9000, 11400 (2026-03-20)"; got != want {
			t.Errorf("a repricing: got %s, want %s", got, want)
		}
		_, err = h.ReviseQuotation(ctx, q.ID, never, sales.QuotationChangeInput{Reprice: true})
		refusedAs(t, err, "sales.nothing_changed", "")
		h.Now = func() time.Time { return instant(t, "2026-03-25T15:00:00Z") }
		if q, err = h.ReviseQuotation(ctx, q.ID, never, sales.QuotationChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 1, Quantity: ptr("3"), Unit: ptr("EA")}}}); err != nil {
			return err
		}
		if got, want := priced(q), "3600 at 1200, 9000 at 9000, 12600 (2026-03-20)"; got != want {
			t.Errorf("a later revision: got %s, want %s, on the pricing date", got, want)
		}
		_, err = h.ReviseQuotation(ctx, clip.ID, never, sales.QuotationChangeInput{Reprice: true})
		refusedAs(t, err, "sales.no_price", "reprice")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestRepriceAPI: reprice on a change of a quotation and of a sales
// order prices their items from the records again, on the company's date
// today, shown as the document's pricing_date, the document's own date
// before; a repricing that changes nothing is refused (V275).
func TestRepriceAPI(t *testing.T) {
	e := setupPricing(t, "PR00")
	e.priced(t, rec{amount: "10.00"})
	q, _ := e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, e.unpriced(line{quantity: "2"})), "")
	order, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.unpriced(line{quantity: "2"})), "")
	date := order["order_date"].(string)
	for name, doc := range map[string]map[string]any{"quotation": q, "order": order} {
		if got := doc["pricing_date"]; got != date {
			t.Errorf("the %s's pricing date: got %v, want %s, its own date", name, got, date)
		}
	}
	e.priced(t, rec{amount: "12.00", from: date})
	for name, path := range map[string]string{"quotation": revising(q["id"].(string)), "order": changing(order["id"].(string))} {
		t.Run(name, func(t *testing.T) {
			got, _ := e.In(t).Must(200, "POST", path, `{"reprice": true}`, `"1"`)
			if got, want := amount(t, items(t, got)[0], "net_amount"), "24.00 EUR"; got != want {
				t.Errorf("the item repriced: got %s, want %s", got, want)
			}
			if got := got["pricing_date"]; got != date {
				t.Errorf("pricing date: got %v, want %s, today", got, date)
			}
			e.In(t).Problem(422, "sales.nothing_changed", "POST", path, `{"reprice": true}`, `"2"`)
		})
	}
}

// TestRepriceLeavesNamedItems: a repricing prices again only the items
// the request does not name itself: an order's item whose rest the
// change rejects keeps its price, as do a quotation's items the revision
// changes (priced on the day all the same) or removes (V275).
func TestRepriceLeavesNamedItems(t *testing.T) {
	e := setupRejecting(t)
	e.priced(t, rec{amount: "10.00"})
	id, today := e.confirmed(t, e.unpriced(line{quantity: "10"}), e.unpriced(line{quantity: "5"}))
	e.Must(201, "POST", deliveries(id), delivered(today, "1 4 EA"), "")
	q, _ := e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, e.unpriced(line{}), e.unpriced(line{}), e.unpriced(line{})), "")
	e.priced(t, rec{amount: "11.00", from: today})
	t.Run("an order's item rejected", func(t *testing.T) {
		got, _ := e.In(t).Must(200, "POST", changing(id), rejecting(`"reprice": true, `, "1 PRICE"), e.version(t, id))
		nets := fmt.Sprintf("%s, %s", amount(t, items(t, got)[0], "net_amount"), amount(t, items(t, got)[1], "net_amount"))
		if want := "40.00 EUR, 55.00 EUR"; nets != want {
			t.Errorf("items' net values: got %s, want %s, the rejected item at its price", nets, want)
		}
	})
	t.Run("a quotation's items changed and removed", func(t *testing.T) {
		got, _ := e.In(t).Must(200, "POST", revising(q["id"].(string)),
			`{"reprice": true, "items": [{"item_no": 1, "quantity": {"value": "2", "unit": "EA"}}], "removed_items": [2]}`, `"1"`)
		var nets []string
		for _, it := range items(t, got) {
			nets = append(nets, amount(t, it, "net_amount"))
		}
		if got, want := strings.Join(nets, ", "), "22.00 EUR, 11.00 EUR"; got != want {
			t.Errorf("items' net values: got %s, want %s", got, want)
		}
	})
}
