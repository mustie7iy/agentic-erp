package sales_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// byOrder is the JSON of the item billed as ordered (V287).
func byOrder(item string) string { return basis(item, "order") }

// basis is the JSON of the item with the billing basis b.
func basis(item, b string) string {
	return strings.TrimSuffix(item, "}") + fmt.Sprintf(`, "billing_basis": %q}`, b)
}

// service is the JSON of an item of 2.5 hours of installation at 80.00
// EUR, billed as ordered: 200.00 EUR.
func (e env) service() string {
	return byOrder(e.item(line{quantity: "2.5", unit: "H", price: "80.00", key: "INSTALL"}))
}

// bases are the billing bases of the document's items, in item order.
func bases(t *testing.T, doc map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range items(t, doc) {
		out = append(out, fmt.Sprint(it["billing_basis"]))
	}
	return strings.Join(out, " ")
}

// TestBillingWithoutDelivery: an item billed as ordered (V287), a
// service or a charge, is billed once its order is confirmed, as
// ordered and with no delivery, beside an item billed as delivered,
// which waits for its delivery; nothing is billed twice; the billing
// document's item names its basis (V287 acceptance).
func TestBillingWithoutDelivery(t *testing.T) {
	e := setup(t)
	id, today := e.confirmed(t, e.item(line{quantity: "2", price: "10.00"}), e.service())
	order, _ := e.Must(200, "GET", "/v1/sales-orders/"+id, "", "")
	if b := bases(t, order); b != "delivery order" {
		t.Errorf("the order's items' billing bases: got %s, want delivery order", b)
	}
	got, _ := e.Must(201, "POST", billings, bill(id, ""), "")
	if b := billed(t, got); b != "2: 2.5 H = 200.00 EUR" {
		t.Errorf("the first document: got %s, want 2: 2.5 H = 200.00 EUR, the service alone, with nothing delivered", b)
	}
	if b := bases(t, got); b != "order" {
		t.Errorf("the document's item's billing basis: got %s, want order, its order item's", b)
	}
	if b := e.quantities(t, id, "billed_quantity") + " / " + e.quantities(t, id, "delivered_quantity"); b != "0 EA, 2.5 H / 0 EA, 0 H" {
		t.Errorf("billed / delivered: got %s, want 0 EA, 2.5 H / 0 EA, 0 H", b)
	}
	e.Problem(422, "sales.nothing_to_bill", "POST", billings, bill(id, ""), "")
	e.Must(201, "POST", deliveries(id), delivered(today, "1 2 EA", "2 1 H"), "")
	second, _ := e.Must(201, "POST", billings, bill(id, ""), "")
	if b := billed(t, second); b != "1: 2 EA = 20.00 EUR" {
		t.Errorf("the second document: got %s, want 1: 2 EA = 20.00 EUR, what is delivered of the item billed as delivered", b)
	}
}

// TestBillingWithoutDeliveryRefused: an item billed as ordered of a draft
// leaves nothing to bill; one of an order blocked for credit is refused
// as its delivery would be, and is billed once the block is released.
func TestBillingWithoutDeliveryRefused(t *testing.T) {
	e := setup(t)
	t.Run("a draft", func(t *testing.T) {
		got, _ := e.In(t).Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.service()), "")
		e.In(t).Problem(422, "sales.nothing_to_bill", "POST", billings, bill(got["id"].(string), ""), "")
	})
	t.Run("blocked for credit", func(t *testing.T) {
		buyer := e.buyer(t, "BP70000287", "100.00")
		order := e.placed(t, buyer, e.service())
		if order["credit_block"] != "blocked" {
			t.Fatalf("credit_block: got %v, want blocked: 200.00 against 100.00", order["credit_block"])
		}
		id := order["id"].(string)
		e.In(t).Problem(409, "sales.order_credit_blocked", "POST", billings, bill(id, ""), "")
		e.In(t).Must(200, "POST", "/v1/sales-orders/"+id+":releaseCreditBlock", "", e.version(t, id))
		got, _ := e.In(t).Must(201, "POST", billings, bill(id, ""), "")
		if b := billed(t, got); b != "1: 2.5 H = 200.00 EUR" {
			t.Errorf("billed once released: got %s, want 1: 2.5 H = 200.00 EUR", b)
		}
	})
}

// TestBillingBasisChecked: the billing basis is delivery by default,
// order on request, and nothing else; an item of a material kept in
// stock is billed as its outbound deliveries deliver it, so it is not
// billed as ordered, while one of a material kept in no stock may be.
func TestBillingBasisChecked(t *testing.T) {
	e := setup(t)
	stocked := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group,
		status, created_by, updated_by) VALUES ($1, $2, '100000287', $3, 'Hinge H20', 'EA', 'trading_good', 'FASTENERS', 'active', $4, $4)`,
		e.Tenant.ID, stocked, e.DE, e.Tenant.Human.ID)
	unstocked := e.material(t, "100000288", "active")
	priced := `, "unit_price": {"amount": "5.00", "currency": "EUR"}`
	got, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{}), basis(e.item(line{}), "delivery"),
		byOrder(e.ofMaterial(unstocked, "1 EA", priced))), "")
	if b := bases(t, got); b != "delivery delivery order" {
		t.Errorf("billing bases: got %s, want delivery delivery order", b)
	}
	for name, c := range map[string]struct{ item, code string }{
		"another basis":                {basis(e.item(line{}), "milestone"), "request.validation_failed"},
		"a material kept in stock":     {byOrder(e.ofMaterial(stocked, "1 EA", priced)), "sales.billed_by_delivery"},
		"a quotation's item, likewise": {byOrder(e.ofMaterial(stocked, "1 EA", priced)), "sales.billed_by_delivery"},
	} {
		t.Run(name, func(t *testing.T) {
			path, body := "/v1/sales-orders", e.direct(e.customer, "", e.item(line{}), c.item)
			if strings.HasPrefix(name, "a quotation") {
				path, body = "/v1/quotations", e.body(e.customer, far, e.item(line{}), c.item)
			}
			p := e.In(t).Problem(422, c.code, "POST", path, body, "")
			if f := fieldOf(t, p); f != "items[1].billing_basis" {
				t.Errorf("the field refused: got %s, want items[1].billing_basis", f)
			}
		})
	}
}

// fieldOf is the field the problem's first error names.
func fieldOf(t *testing.T, p map[string]any) string {
	t.Helper()
	errs, _ := p["errors"].([]any)
	if len(errs) == 0 {
		t.Fatalf("the problem names no field: %v", p)
	}
	first, _ := errs[0].(map[string]any)
	return fmt.Sprint(first["field"])
}

// TestBillingBasisKept: an order created from a quotation takes its
// items' billing bases; an order change keeps an item's, and an item it
// adds takes its own.
func TestBillingBasisKept(t *testing.T) {
	e := setup(t)
	q := e.accepted(t, e.customer, e.item(line{}), e.service())
	got, _ := e.Must(201, "POST", "/v1/sales-orders", fromQuotation(q), "")
	if b := bases(t, got); b != "delivery order" {
		t.Errorf("the order from the quotation: got %s, want delivery order, the quotation's", b)
	}
	id := got["id"].(string)
	changed, _ := e.Must(200, "POST", changing(id), fmt.Sprintf(`{"items": [{"item_no": 2, "quantity": {"value": "3", "unit": "H"}}], "new_items": [%s]}`,
		byOrder(e.item(line{key: "FREIGHT"}))), e.version(t, id))
	if b := bases(t, changed); b != "delivery order order" {
		t.Errorf("the order changed: got %s, want delivery order order", b)
	}
}

// TestBilledAsOrderedHeld: what is billed of an item billed as ordered
// beyond what is delivered holds the item and its order as a delivery
// would: the item is not removed, its rest is not rejected, the order is
// not cancelled.
func TestBilledAsOrderedHeld(t *testing.T) {
	e := setupRejecting(t)
	id, today := e.confirmed(t, e.item(line{}), e.service())
	e.Must(201, "POST", billings, bill(id, ""), "")
	tag := e.version(t, id)
	p := e.Problem(422, "sales.order_item_delivered", "POST", changing(id), `{"removed_items": [2]}`, tag)
	if d := fmt.Sprint(p["detail"]); !strings.Contains(d, "has 2.5 H billed") {
		t.Errorf("the removal refused: got %s, want it to name 2.5 H billed", d)
	}
	e.Problem(409, "sales.order_delivered", "POST", cancelling(id), `{"reason": "Not wanted"}`, tag)
	e.Must(201, "POST", deliveries(id), delivered(today, "2 1 H"), "")
	p = e.Problem(422, "sales.order_item_not_rejectable", "POST", changing(id), rejecting("", "2 LATE"), e.version(t, id))
	if d := fmt.Sprint(p["detail"]); !strings.Contains(d, "billed as ordered and has 2.5 H billed") {
		t.Errorf("the rejection refused: got %s, want it to name 2.5 H billed as ordered", d)
	}
}

// TestBilledOrderCancelConstraint: the database's refusal to cancel an
// order with something billed (migration 000599) answers as CancelOrder's
// own, which refuses first under the order's lock.
func TestBilledOrderCancelConstraint(t *testing.T) {
	p := problem.From(&pgconn.PgError{Code: "23514", ConstraintName: "sales_order_cancelled_unbilled"})
	if p.Code != "sales.order_delivered" || p.Status != 409 {
		t.Errorf("got %d %s, want 409 sales.order_delivered", p.Status, p.Code)
	}
}
