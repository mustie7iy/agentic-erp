package sales_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// ruled is the JSON of a customer's sales data in company 2000 with the
// partial delivery rule (V260).
func (e env) ruled(customer uuid.UUID, rule string) string {
	return fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "partial_delivery": %q}`, e.DE, customer, rule)
}

// confirmedOf creates an order of the customer with items of 5 EA and
// 3 EA, confirms it and returns it with its order date.
func (e env) confirmedOf(t *testing.T, customer uuid.UUID) (string, string) {
	t.Helper()
	got, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(customer, "", e.item(line{quantity: "5"}), e.item(line{quantity: "3"})), "")
	id := got["id"].(string)
	e.Must(200, "POST", "/v1/sales-orders/"+id+":confirm", "", `"1"`)
	return id, got["order_date"].(string)
}

// TestPartialDeliveryRule: a customer's sales data takes a partial
// delivery rule, and each order of the customer created after takes the
// rule it had then and keeps it. Under complete_item an item is
// delivered in full in one delivery, items apart, and its quantity does
// not change once something of it is delivered; an order taken after the
// rule is set back is delivered in parts as before. Each change of the rule is audited and
// published with the rule before (V260 acceptance).
func TestPartialDeliveryRule(t *testing.T) {
	e := setup(t)
	made, _ := e.Must(201, "POST", "/v1/customer-sales-data", e.ruled(e.customer, "complete_item"), "")
	fields(t, made, map[string]any{"partial_delivery": "complete_item"})
	byItem, today := e.confirmedOf(t, e.customer)
	m := e.Problem(422, "sales.partial_delivery_not_allowed", "POST", deliveries(byItem), delivered(today, "1 2 EA"), "")
	if f := field(m); f != "items[0].quantity.value" {
		t.Errorf("part of an item: got field %v, want items[0].quantity.value", f)
	}
	e.Must(201, "POST", deliveries(byItem), delivered(today, "1 5 EA"), "")
	m = e.Problem(422, "sales.partial_delivery_not_allowed", "POST", changing(byItem), changeBody("", itemChange("1 6 EA", "")), e.version(t, byItem))
	if f := field(m); f != "items[0].quantity.value" {
		t.Errorf("a delivered item's quantity changed: got field %v, want items[0].quantity.value", f)
	}
	e.Must(200, "POST", changing(byItem), changeBody("", itemChange("2 4 EA", "")), e.version(t, byItem))
	e.Must(201, "POST", deliveries(byItem), delivered(today, "2 4 EA"), "")
	if got := e.quantities(t, byItem, "delivered_quantity"); got != "5 EA, 4 EA" {
		t.Errorf("each item delivered whole: got %s, want 5 EA, 4 EA", got)
	}
	path := "/v1/customer-sales-data/" + made["id"].(string)
	changed, _ := e.Must(200, "PATCH", path, `{"partial_delivery": "allowed"}`, `"1"`)
	fields(t, changed, map[string]any{"partial_delivery": "allowed", "version": float64(2)})
	kept, _ := e.Must(200, "GET", "/v1/sales-orders/"+byItem, "", "")
	fields(t, kept, map[string]any{"partial_delivery": "complete_item"})
	later, _ := e.confirmedOf(t, e.customer)
	e.Must(201, "POST", deliveries(later), delivered(today, "1 2 EA"), "")
	if n := e.audits(t, "sales.customer_sales_data.change", made["id"].(string)); n != 1 {
		t.Errorf("audit records of the change: got %d, want 1", n)
	}
	var rules []string
	for _, ev := range e.events(t, "customer_sales_data_changed", "customer_sales_data_id", made["id"].(string)) {
		rules = append(rules, fmt.Sprintf("%v<%v", ev["partial_delivery"], ev["partial_delivery_before"]))
	}
	if got, want := strings.Join(rules, ", "), "complete_item<<nil>, allowed<complete_item"; got != want {
		t.Errorf("CustomerSalesDataChanged: got %s, want %s", got, want)
	}
}

// TestPartialDeliveryRuleRefused: a rule that is not one of the two is
// refused on set-up and on change naming partial_delivery, and a change
// that leaves the sales data as it is, the rule or nothing named, is
// refused (V260).
func TestPartialDeliveryRuleRefused(t *testing.T) {
	e := setup(t)
	made, _ := e.Must(201, "POST", "/v1/customer-sales-data", e.ruled(e.customer, "complete_item"), "")
	path := "/v1/customer-sales-data/" + made["id"].(string)
	other := e.partner(t, "BP70000002", "Contoso", "active", "customer")
	cases := []struct {
		name, method, path, body, tag string
		code, field                   string
	}{
		{"an unknown rule set up", "POST", "/v1/customer-sales-data", e.ruled(other, "complete_order"), "", "sales.unknown_partial_delivery", "partial_delivery"},
		{"a change to an unknown rule", "PATCH", path, `{"partial_delivery": "B"}`, `"1"`, "sales.unknown_partial_delivery", "partial_delivery"},
		{"a change to the rule it has", "PATCH", path, `{"partial_delivery": "complete_item"}`, `"1"`, "sales.nothing_to_change", ""},
		{"a change of nothing", "PATCH", path, `{}`, `"1"`, "sales.nothing_to_change", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.In(t).Problem(422, c.code, c.method, c.path, c.body, c.tag)
			if f := field(got); c.field != "" && f != c.field {
				t.Errorf("field: got %v, want %v", f, c.field)
			}
		})
	}
}
