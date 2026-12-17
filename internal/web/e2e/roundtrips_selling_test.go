package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of sales's selling forms (PO 2026-12-16, ADR-0052 As
// built 2026-12-16): a quotation made, revised, accepted, declined and
// made into an order; a sales order entered and changed, and a sales
// price; an order confirmed, delivered, released from its credit block,
// rejected for credit and cancelled. Each form a person types into is
// sent wrong once and then right; a decision with nothing to type (a
// button) has no wrong input, and its ledger row waives the refusal.

// soNumber is the number fixture.SalesOrder gives the order of the id.
func soNumber(id uuid.UUID) string { return "SO" + id.String()[24:] }

// quotationHeld is the quotation as the API holds it: its number, status
// and revision, its customer, currency and last day, its items "key description quantity unit at price".
func quotationHeld(t *testing.T, s quoteDesk, id string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/quotations/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	raw, _ := body["items"].([]any) // a quotation without items holds none
	var items []string
	for _, it := range raw {
		m, _ := it.(map[string]any) // an item is an object
		q, _ := m["quantity"].(map[string]any)
		p, _ := m["unit_price"].(map[string]any)
		items = append(items, fmt.Sprintf("%v %v %v %v at %v", m["item_key"], m["description"], q["value"], q["unit"], p["amount"]))
	}
	return fmt.Sprintf("%v %v r%v %v %v until %v: %s", body["document_number"], body["status"], body["revision"], body["customer_number"], body["currency"],
		body["valid_until"], strings.Join(items, ", "))
}

// brackets are the fixture's open quotation's items, qty brackets.
func brackets(qty string) string {
	return "BRACKET-M8 Machined bracket M8 " + qty + " EA at 12.50, <nil> Installation on site 2.5 H at 95.01"
}

// TestRoundTripsOfQuotations: a new quotation (a create refused first for
// a price that is no amount), the open one revised (refused first for a
// quantity that is no number) and accepted, the new one declined, and
// the accepted one made into an order.
func TestRoundTripsOfQuotations(t *testing.T) {
	endToEnd(t)
	s := newQuoteDesk(t)
	v := visiting(t, s.stack)
	// The numbers are the API's: a quotation dated today is numbered in
	// today's fiscal year's range (documentNumber). The one the form makes
	// is read once it is made, and its list checked for it.
	openNumber := documentNumber(t, s.stack, s.ten.Human, "/v1/quotations/"+s.open.String())
	acceptedNumber := documentNumber(t, s.stack, s.ten.Human, "/v1/quotations/"+s.accepted.String())
	known := map[string]bool{s.open.String(): true, s.accepted.String(): true}
	made := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, q := range apiItems(t, s.stack, s.ten.Human, "/v1/quotations?page_size=100") {
			if id := fmt.Sprint(q["id"]); !known[id] {
				out = append(out, withoutNumber(quotationHeld(t, s, id)))
			}
		}
		return strings.Join(out, ",")
	}
	until := daysFromNow(45)
	roundTrip(t, v, trip{route: "POST /quotations/new", page: "/quotations/new?legal_entity_id=" + s.f.DE.String(), form: "quotation-form",
		press: "quotation-send-button",
		wrong: map[string]string{"customer": "BP70000001", "currency": "EUR", "valid_until": until, "item_key": "HINGE-S4", "item_description": "Steel hinge S4",
			"item_quantity": "60", "item_unit": "EA", "item_unit_price": "four", "item_account": "400000"},
		field: "item_unit_price", right: map[string]string{"item_unit_price": "4.20"},
		read: made, want: "open r1 BP70000001 EUR until " + until + ": HINGE-S4 Steel hinge S4 60 EA at 4.20", done: "The quotation was made.",
		shown: []string{"BP70000001", "HINGE-S4", "Steel hinge S4", "252.00", "400000", until}, list: "/quotations?status=open", listed: []string{until}})

	var created string
	for _, q := range apiItems(t, s.stack, s.ten.Human, "/v1/quotations?page_size=100") {
		if id := fmt.Sprint(q["id"]); !known[id] {
			created = id
		}
	}
	if created == "" {
		t.Fatal("quotations: got none made by the form")
	}
	createdNumber := documentNumber(t, s.stack, s.ten.Human, "/v1/quotations/"+created)
	shows(t, v.get("/quotations?status=open"), createdNumber)
	open, accepted := "/quotations/"+s.open.String(), "/quotations/"+s.accepted.String()
	openUntil := strings.TrimPrefix(apiFields(t, s.stack, s.ten.Human, "/v1/quotations/"+s.open.String(), "valid_until"), "valid_until=")
	held := func(id string) func(t *testing.T) string {
		return func(t *testing.T) string { t.Helper(); return quotationHeld(t, s, id) }
	}
	roundTrip(t, v, trip{route: "POST /quotations/{id}/revise", page: open + "/revise", form: "quotation-form", press: "quotation-send-button",
		wrong: map[string]string{"comment": "The customer asks for 180 brackets.", "revised_quantity_1": "lots"}, field: "revised_quantity_1",
		right: map[string]string{"revised_quantity_1": "180"},
		read:  held(s.open.String()), want: openNumber + " open r3 BP70000001 EUR until " + openUntil + ": " + brackets("180"), done: "The quotation was revised",
		detail: open, shown: []string{"The customer asks for 180 brackets.", "2,487.53"},
		list: "/quotations?status=open", listed: []string{openNumber, "2,487.53"}})
	roundTrip(t, v, trip{route: "POST /quotations/{id}/accept", page: open, form: "quotation-accept",
		read: held(s.open.String()), want: openNumber + " accepted r3 BP70000001 EUR until " + openUntil + ": " + brackets("180"),
		done: "The customer's acceptance was recorded.", shown: []string{"Accepted"}, list: "/quotations?status=accepted", listed: []string{openNumber}})
	roundTrip(t, v, trip{route: "POST /quotations/{id}/decline", page: "/quotations/" + created, form: "quotation-decline",
		read: held(created), want: createdNumber + " rejected r1 BP70000001 EUR until " + until + ": HINGE-S4 Steel hinge S4 60 EA at 4.20",
		done: "The customer's decline was recorded.", shown: []string{"Declined"}, list: "/quotations?status=rejected", listed: []string{createdNumber}})

	// The order made from the accepted quotation is the tenant's only one;
	// its number is read once it is made.
	orders := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, o := range apiItems(t, s.stack, s.ten.Human, "/v1/sales-orders?page_size=100") {
			out = append(out, fmt.Sprintf("%v %v %v %v", o["status"], o["quotation_number"], o["customer_number"], o["net_amount"]))
		}
		return strings.Join(out, ",")
	}
	// The order's number, read once it is made, is checked on the
	// quotation's page and the list below.
	roundTrip(t, v, trip{route: "POST /quotations/{id}/order", page: accepted, form: "quotation-order",
		read: orders, want: "draft " + acceptedNumber + " BP70000001 map[amount:1737.53 currency:EUR]", done: acceptedNumber, detail: accepted,
		list: "/sales-orders?status=draft"})
	ordered := apiItems(t, s.stack, s.ten.Human, "/v1/sales-orders?page_size=100")
	if len(ordered) != 1 {
		t.Fatalf("sales orders: got %d, want the one made from %s", len(ordered), acceptedNumber)
	}
	order := fmt.Sprint(ordered[0]["document_number"])
	shows(t, v.get(accepted), order)
	shows(t, v.get("/sales-orders?status=draft"), order)
}

// salesOrderHeld is the order as the API holds it: its number, status,
// credit block and version, its customer and currency, its items "key
// description quantity unit at price on account, delivered", its net
// value and why it was cancelled.
func salesOrderHeld(t *testing.T, s stack, id string) string {
	t.Helper()
	code, body := apiRead(t, s, s.ten.Human, "/v1/sales-orders/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	raw, _ := body["items"].([]any) // an order without items holds none
	var items []string
	for _, it := range raw {
		m, _ := it.(map[string]any) // an item is an object
		q, _ := m["quantity"].(map[string]any)
		p, _ := m["unit_price"].(map[string]any)
		d, _ := m["delivered_quantity"].(map[string]any)
		items = append(items, fmt.Sprintf("%v %v %v %v at %v on %v, delivered %v", m["item_key"], m["description"], q["value"], q["unit"], p["amount"],
			m["account_number"], d["value"]))
	}
	net, _ := body["net_amount"].(map[string]any)
	return fmt.Sprintf("%v %v %v v%v %v %v: %s net %v cancelled for %v", body["document_number"], body["status"], body["credit_block"], body["version"],
		body["customer_number"], body["currency"], strings.Join(items, ", "), net["amount"], body["cancellation_reason"])
}

// TestRoundTripsOfOrderEntry: a new order (a create refused first for a
// quantity that is no number), the draft's quantity changed (refused
// first the same way), and a new sales price (refused first for a price
// that is no amount).
func TestRoundTripsOfOrderEntry(t *testing.T) {
	endToEnd(t)
	s := newOrderEntries(t)
	v := visiting(t, s.stack)
	made := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, o := range apiItems(t, s.stack, s.ten.Human, "/v1/sales-orders?page_size=100") {
			if id := fmt.Sprint(o["id"]); id != s.order {
				out = append(out, withoutNumber(salesOrderHeld(t, s.stack, id)))
			}
		}
		return strings.Join(out, ",")
	}
	// The numbers are the API's: an order dated today is numbered in
	// today's fiscal year's range (documentNumber); the form's is read once
	// it is made, and the list checked for it.
	fixtures := documentNumber(t, s.stack, s.ten.Human, "/v1/sales-orders/"+s.order)
	roundTrip(t, v, trip{route: "POST /sales-orders/new", page: newSalesOrder + "?legal_entity_id=" + s.f.DE.String(), form: "orderentry",
		press: "orderentry-stay",
		wrong: map[string]string{"customer": "BP70000001", "item_key": "SERVICE", "item_description": "Workshop day", "item_quantity": "three",
			"item_unit": "EA", "item_account": "400000"},
		field: "item_quantity", right: map[string]string{"item_quantity": "3"},
		read: made, want: "draft none v1 BP70000001 EUR: SERVICE Workshop day 3 EA at 90.00 on 400000, delivered 0 net 270.00 cancelled for <nil>", done: "The order was saved.",
		shown: []string{"270.00"}, list: "/sales-orders?status=draft", listed: []string{"270.00"}})
	// The order's form shows what was typed in its fields; its page shows
	// it as text.
	var created []string
	for _, o := range apiItems(t, s.stack, s.ten.Human, "/v1/sales-orders?page_size=100") {
		if id := fmt.Sprint(o["id"]); id != s.order {
			created = append(created, id)
		}
	}
	if len(created) != 1 {
		t.Fatalf("sales orders made by the form: got %v, want one", created)
	}
	number := documentNumber(t, s.stack, s.ten.Human, "/v1/sales-orders/"+created[0])
	shows(t, v.get("/sales-orders/"+created[0]), number, "BP70000001", "SERVICE", "Workshop day", "270.00")
	shows(t, v.get("/sales-orders?status=draft"), number)

	page := "/sales-orders/" + s.order
	roundTrip(t, v, trip{route: "POST /sales-orders/{id}/edit", page: s.editPath(), form: "orderentry", press: "orderentry-stay",
		wrong: map[string]string{"item_quantity": "seven"}, field: "item_quantity", right: map[string]string{"item_quantity": "7"},
		read: func(t *testing.T) string { t.Helper(); return salesOrderHeld(t, s.stack, s.order) },
		want: fixtures + " draft none v2 BP70000001 EUR: SERVICE Consulting 7 EA at 90.00 on 400000, delivered 0 net 630.00 cancelled for <nil>",
		done: "The order was saved.", detail: page, shown: []string{"630.00"}, list: "/sales-orders?status=draft", listed: []string{fixtures, "630.00"}})

	prices := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, p := range apiItems(t, s.stack, s.ten.Human, "/v1/sales-prices?legal_entity_id="+s.f.DE.String()) {
			if p["item_key"] != "SERVICE" {
				u, _ := p["unit_price"].(map[string]any)
				out = append(out, fmt.Sprintf("%v %v %v per %v %v from %v to %v", p["item_key"], u["amount"], u["currency"], p["price_unit"], p["unit"],
					p["valid_from"], p["valid_to"]))
			}
		}
		return strings.Join(out, ",")
	}
	from, to := daysFromNow(0), daysFromNow(180)
	roundTrip(t, v, trip{route: "POST /sales-prices/new", page: "/sales-prices/new?legal_entity_id=" + s.f.DE.String(), form: "orderentry-price",
		press: "price-save",
		wrong: map[string]string{"item_key": "TRAINING-DAY", "item_price": "cheap", "currency": "EUR", "item_unit": "EA", "valid_from": from, "valid_to": to},
		field: "item_price", right: map[string]string{"item_price": "640.00"},
		read: prices, want: "TRAINING-DAY 640.00 EUR per 1 EA from " + from + " to " + to, done: "The price was recorded.",
		shown: []string{"TRAINING-DAY", "640.00", from, to}, list: "/sales-prices", listed: []string{"TRAINING-DAY", from, to}})
}

// TestRoundTripsOfSalesOrders: the draft confirmed and then cancelled
// (refused first without its reason), the service's order delivered
// (refused first for a quantity that is no number), the blocked order
// released from its credit block, and a second one rejected for credit
// (refused first without its reason).
func TestRoundTripsOfSalesOrders(t *testing.T) {
	endToEnd(t)
	var rejected uuid.UUID
	d := newSalesDeskWith(t, func(d *salesDesk) {
		customer := d.f.Customer(t, "C2", "Fabrikam")
		rejected = d.f.SalesOrder(t, d.f.DE, customer, "EUR", daysFromNow(0), "draft", fixture.SalesItem{Key: "PUMP-7", Net: 450000, Delivered: "0"})
		pgtest.Exec(t, `UPDATE sales.sales_order SET status = 'confirmed', credit_block = 'blocked', version = version + 1 WHERE tenant_id = $1 AND id = $2`, d.f.Tenant.ID, rejected)
	})
	v := visiting(t, d.stack)
	held := func(id uuid.UUID) func(t *testing.T) string {
		return func(t *testing.T) string { t.Helper(); return salesOrderHeld(t, d.stack, id.String()) }
	}
	roundTrip(t, v, trip{route: "POST /sales-orders/{id}/confirm", page: orderPage(d.draft), form: "order-confirm",
		read: held(d.draft), want: soNumber(d.draft) + " confirmed none v2 C1 EUR: <nil> Item 2 EA at 100.00 on 400000, delivered 0 net 100.00 cancelled for <nil>", done: "The order is confirmed.", shown: []string{"Confirmed"}, list: "/sales-orders?status=confirmed", listed: []string{soNumber(d.draft)}})
	roundTrip(t, v, trip{route: "POST /sales-orders/{id}/cancel", page: orderPage(d.draft), form: "order-cancel",
		wrong: map[string]string{"comment": "  "}, field: "comment", right: map[string]string{"comment": "Customer ordered twice by mistake"},
		read: held(d.draft), want: soNumber(d.draft) + " cancelled none v3 C1 EUR: <nil> Item 2 EA at 100.00 on 400000, delivered 0 net 100.00 cancelled for Customer ordered twice by mistake", done: "The order is cancelled.", shown: []string{"Customer ordered twice by mistake"},
		list: "/sales-orders?status=cancelled", listed: []string{soNumber(d.draft)}})

	day := daysFromNow(0)
	delivered := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, dl := range apiItems(t, d.stack, d.ten.Human, "/v1/sales-orders/"+d.open.String()+"/deliveries") {
			out = append(out, fmt.Sprintf("%v %v", dl["delivery_date"], dl["items"]))
		}
		return salesOrderHeld(t, d.stack, d.open.String()) + " deliveries " + strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /sales-orders/{id}/deliveries", page: orderPage(d.open), form: "/sales-orders/" + d.open.String() + "/deliveries",
		wrong: map[string]string{"date": day, "quantity": "three"}, field: "quantity", right: map[string]string{"quantity": "3"},
		read: delivered, want: soNumber(d.open) + " confirmed none v2 C1 EUR: SVC Item 4 EA at 200.00 on 400000, delivered 3 net 200.00 cancelled for <nil> deliveries " + day +
			" [map[description:Item item_key:SVC item_no:1 quantity:map[unit:EA value:3]]]", done: "The delivery is confirmed.", shown: []string{day, "3 EA"},
		// No list but the order's own names its deliveries (the orders' list
		// shows none), so the list checked is the order's deliveries table.
		list: orderPage(d.open), listed: []string{soNumber(d.open), "Deliveries", day, "3 EA"}})

	roundTrip(t, v, trip{route: "POST /sales-orders/{id}/release-credit", page: orderPage(d.blocked), form: "order-release-credit",
		read: held(d.blocked), want: soNumber(d.blocked) + " confirmed released v3 C1 EUR: <nil> Item 1 EA at 300.00 on 400000, delivered 0 net 300.00 cancelled for <nil>", done: "The credit block is released", shown: []string{"Credit released", "Released by clerk"}, list: "/sales-orders?credit_block=released", listed: []string{soNumber(d.blocked)}})
	roundTrip(t, v, trip{route: "POST /sales-orders/{id}/reject-credit", page: orderPage(rejected), form: "order-reject-credit",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Fabrikam is in insolvency proceedings"},
		read: held(rejected), want: soNumber(rejected) + " cancelled rejected v3 C2 EUR: PUMP-7 Item 1 EA at 4500.00 on 400000, delivered 0 net 4500.00 cancelled for Fabrikam is in insolvency proceedings", done: "The order is rejected and cancelled.", shown: []string{"Fabrikam is in insolvency proceedings"},
		list: "/sales-orders?status=cancelled", listed: []string{soNumber(rejected)}})
}
