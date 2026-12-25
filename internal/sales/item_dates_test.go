package sales_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
)

// Requested delivery dates per order item (V253; ADR-0067 As built V253).

// dated is the item's JSON asking for its own delivery date.
func dated(item, day string) string {
	return strings.TrimSuffix(item, "}") + fmt.Sprintf(`, "requested_delivery_date": %q}`, day)
}

// daysAfter is the day n days after the date (YYYY-MM-DD).
func daysAfter(t *testing.T, date string, n int) string {
	t.Helper()
	return instant(t, date+"T00:00:00Z").AddDate(0, 0, n).Format(time.DateOnly)
}

// itemDatesOf are the items' own requested delivery dates, "-" for an
// item without one, by item.
func itemDatesOf(t *testing.T, o map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range items(t, o) {
		d, ok := it["requested_delivery_date"]
		if !ok {
			d = "-"
		}
		out = append(out, fmt.Sprint(d))
	}
	return strings.Join(out, " ")
}

// TestItemRequestedDates: an order's item asks for its own delivery date,
// the order's date or later, and an item without one has none of its own;
// a change sets, changes and clears it, alone (redated, the item not
// priced again, a billed item too) or with the item's quantity (changed),
// each kept with the date before and after; an item added asks for its
// own; a date the item has already changes nothing (V253 acceptance).
func TestItemRequestedDates(t *testing.T) {
	e := setup(t)
	probe, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{})), "")
	today := probe["order_date"].(string)
	soon, later, latest := daysAfter(t, today, 3), daysAfter(t, today, 10), daysAfter(t, today, 20)
	got, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, fmt.Sprintf(`, "requested_delivery_date": %q`, later),
		dated(e.item(line{quantity: "3"}), soon), e.item(line{quantity: "2"})), "")
	id := got["id"].(string)
	if d := itemDatesOf(t, got); d != soon+" -" {
		t.Errorf("the items' own dates: got %s, want %s for the first alone", d, soon)
	}
	fields(t, got, map[string]any{"requested_delivery_date": later})
	e.Must(200, "POST", "/v1/sales-orders/"+id+":confirm", "", `"1"`)
	o, _ := e.Must(200, "POST", changing(id), `{"reason": "Wanted later", "items": [{"item_no": 2, "requested_delivery_date": "`+latest+`"}]}`, e.version(t, id))
	if d := itemDatesOf(t, o); d != soon+" "+latest {
		t.Errorf("after a change of the second's date: got %s, want %s %s", d, soon, latest)
	}
	if got := amount(t, o, "net_amount"); got != "50.00 EUR" {
		t.Errorf("the net value after a date alone: got %s, want 50.00 EUR, the items not priced again", got)
	}
	o, _ = e.Must(200, "POST", changing(id), changeBody("", `{"item_no": 1, "quantity": {"value": "4", "unit": "EA"}, "requested_delivery_date": null}`),
		e.version(t, id))
	if d := itemDatesOf(t, o); d != "- "+latest {
		t.Errorf("after the first's date cleared: got %s, want - %s", d, latest)
	}
	e.Problem(422, "sales.nothing_changed", "POST", changing(id), `{"items": [{"item_no": 2, "requested_delivery_date": "`+latest+`"}]}`, e.version(t, id))
	page, _ := e.Must(200, "GET", "/v1/sales-orders/"+id+"/changes", "", "")
	changes := items(t, page)
	first, second := items(t, changes[0])[0], items(t, changes[1])[0]
	fields(t, first, map[string]any{"item_no": float64(2), "change": "redated", "requested_delivery_date_changed": true,
		"requested_delivery_date_after": latest})
	if got := fmt.Sprint(first["quantity_before"], first["quantity_after"]); got != "map[unit:EA value:2] map[unit:EA value:2]" {
		t.Errorf("a date alone's quantities: got %s, want 2 EA before and after", got)
	}
	fields(t, second, map[string]any{"item_no": float64(1), "change": "changed", "requested_delivery_date_changed": true,
		"requested_delivery_date_before": soon})
	if got := fmt.Sprint(second["quantity_after"]); got != "map[unit:EA value:4]" {
		t.Errorf("the quantity changed with the date: got %s, want 4 EA", got)
	}
	for name, m := range map[string]map[string]any{"the first change's before": first, "the second change's after": second} {
		key := map[string]string{"the first change's before": "requested_delivery_date_before", "the second change's after": "requested_delivery_date_after"}[name]
		if v, ok := m[key]; ok {
			t.Errorf("%s: got %v, want none", name, v)
		}
	}
	added, _ := e.Must(200, "POST", changing(id), fmt.Sprintf(`{"new_items": [%s]}`, dated(e.item(line{}), soon)), e.version(t, id))
	if d := itemDatesOf(t, added); d != "- "+latest+" "+soon {
		t.Errorf("an item added with its own date: got %s, want - %s %s", d, latest, soon)
	}
	t.Run("a billed item takes a date alone", func(t *testing.T) {
		order, _, today := e.billedOrder(t, []string{e.item(line{quantity: "3"})}, "1 1 EA")
		o, _ := e.Must(200, "POST", changing(order), `{"items": [{"item_no": 1, "requested_delivery_date": "`+daysAfter(t, today, 5)+`"}]}`,
			e.version(t, order))
		if d := itemDatesOf(t, o); d != daysAfter(t, today, 5) {
			t.Errorf("got %s, want the date set", d)
		}
	})
}

// TestItemRequestedDatesRefused: an item's own date before the order's
// date is refused naming it, on the order's creation, on an item added
// and on a change; a removed item takes no date; a quotation's item asks
// for none, created or added by a revision.
func TestItemRequestedDatesRefused(t *testing.T) {
	e := setup(t)
	probe, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{}), e.item(line{})), "")
	id, today := probe["id"].(string), probe["order_date"].(string)
	earlier := daysAfter(t, today, -1)
	e.Must(200, "POST", changing(id), `{"removed_items": [2]}`, `"1"`)
	quotation := e.quoted(t)
	for _, c := range []struct {
		name, method, path, body, ifMatch, code, field string
	}{
		{"an order's item asked for before the order's date", "POST", "/v1/sales-orders",
			e.direct(e.customer, "", e.item(line{}), dated(e.item(line{}), earlier)), "", "sales.invalid_requested_delivery_date", "items[1].requested_delivery_date"},
		{"an item added asked for before it", "POST", changing(id), fmt.Sprintf(`{"new_items": [%s]}`, dated(e.item(line{}), earlier)), `"2"`,
			"sales.invalid_requested_delivery_date", "new_items[0].requested_delivery_date"},
		{"a change asking for a day before it", "POST", changing(id), `{"items": [{"item_no": 1, "requested_delivery_date": "` + earlier + `"}]}`, `"2"`,
			"sales.invalid_requested_delivery_date", "items[0].requested_delivery_date"},
		{"a removed item's date", "POST", changing(id), `{"items": [{"item_no": 2, "requested_delivery_date": "` + today + `"}]}`, `"2"`,
			"sales.order_item_removed", "items[0].item_no"},
		{"a quotation's item with a date", "POST", "/v1/quotations", e.body(e.customer, far, dated(e.item(line{}), today)), "",
			"sales.invalid_requested_delivery_date", "items[0].requested_delivery_date"},
		{"a quotation's item added with a date", "POST", "/v1/quotations/" + quotation + ":change",
			fmt.Sprintf(`{"new_items": [%s]}`, dated(e.item(line{}), today)), `"1"`, "sales.invalid_requested_delivery_date", "new_items[0].requested_delivery_date"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := e.Problem(422, c.code, c.method, c.path, c.body, c.ifMatch)
			if f := field(m); f != c.field {
				t.Errorf("field: got %v, want %s", f, c.field)
			}
		})
	}
}

// TestItemRequestedDatesDatabaseFailures: a change of an item's date
// alone, and an order created with an item's own date, outside a unit of
// work and with each statement failing in turn.
func TestItemRequestedDatesDatabaseFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t, time.Now())
	id, today := e.confirmed(t, e.item(line{}))
	order := uuid.MustParse(id)
	day := instant(t, daysAfter(t, today, 4)+"T00:00:00Z")
	calls := map[string]func(ctx context.Context) error{
		"an item's date changed": func(ctx context.Context) error {
			_, err := h.ChangeSalesOrder(ctx, &gen.SalesOrderChangeRequest{Items: []gen.SalesOrderItemChange{
				{ItemNo: 1, RequestedDeliveryDate: gen.NewOptNilDate(day)}}}, gen.ChangeSalesOrderParams{ID: order, IfMatch: `"2"`})
			return err
		},
		"an order with an item's own date": func(ctx context.Context) error {
			_, err := h.CreateSalesOrder(ctx, &gen.SalesOrderCreate{LegalEntityID: gen.NewOptUUID(e.DE), CustomerID: gen.NewOptUUID(e.customer),
				Currency: gen.NewOptString("EUR"), Items: []gen.SalesItemCreate{{Description: gen.NewOptString("Freight"),
					Quantity: gen.Quantity{Value: "1", Unit: "EA"}, UnitPrice: gen.NewOptMoney(gen.Money{Amount: "5.00", Currency: "EUR"}),
					AccountID: e.revenue, RequestedDeliveryDate: gen.NewOptDate(day)}}}, gen.CreateSalesOrderParams{})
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
