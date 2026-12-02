package sales_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// withdrawing is the path of the withdrawal of an order item's rejection.
func withdrawing(order string) string { return "/v1/sales-orders/" + order + ":withdrawItemRejection" }

// withdrawal is the JSON of a withdrawal of item n's rejection, with a
// reason.
func withdrawal(n int, reason string) string {
	return fmt.Sprintf(`{"item_no": %d, "reason": %q}`, n, reason)
}

// rejectedOrder is a confirmed order of 10 EA at 10.00 and 3 KG at 5.00,
// 4 EA and the 3 KG delivered and billed, then item 1's rest rejected for
// PRICE in change 1: the order stands at 55.00 and is complete.
func (e env) rejectedOrder(t *testing.T) (id, today string) {
	t.Helper()
	id, today = e.confirmed(t, e.item(line{quantity: "10"}), e.item(line{quantity: "3", unit: "KG", price: "5.00"}))
	e.Must(201, "POST", deliveries(id), delivered(today, "1 4 EA", "2 3 KG"), "")
	e.Must(201, "POST", billings, bill(id, ""), "")
	e.Must(200, "POST", changing(id), rejecting(`"reason": "The customer will not wait", `, "1 PRICE"), e.version(t, id))
	return id, today
}

// TestOrderItemRejectionWithdrawn: the rejection of an item's rest, the
// item delivered and billed in part, is withdrawn with a reason: the item
// has its 10 EA at 100.00 again, computed from the rejection's change, the
// order its 115.00, and it is no longer complete; the rejection stays on
// the item, marked with the change, who, when and why; the change is
// kept as rejection_withdrawn with the values before and after, audited
// and published with the raised value; the customer's exposure and the
// liquidity forecast count the rest again; the rest is delivered and
// billed again, the billed part keeping its value; a second withdrawal
// and a second rejection are refused (T78g acceptance).
func TestOrderItemRejectionWithdrawn(t *testing.T) {
	e := setupRejecting(t)
	id, today := e.rejectedOrder(t)
	if x := e.exposed(t, e.customer); !strings.Contains(x, "1 order(s) 55.00 EUR") {
		t.Errorf("exposure with the rest rejected: got %s, want 55.00 EUR open", x)
	}
	before := time.Now().Truncate(time.Second)
	got, tag := e.Must(200, "POST", withdrawing(id), withdrawal(1, "The customer takes the rest after all"), e.version(t, id))
	after := time.Now()
	fields(t, got, map[string]any{"changes": float64(2), "complete": false, "status": "confirmed", "credit_block": "none"})
	if n := amount(t, got, "net_amount"); n != "115.00 EUR" {
		t.Errorf("net value: got %s, want 115.00 EUR, the 6 EA back", n)
	}
	it := items(t, got)[0]
	fields(t, it, map[string]any{"rejected_in_change": float64(1), "rejection_reason_code": "PRICE", "rejection_reason": "Price too high",
		"rejection_withdrawn_in_change": float64(2), "rejection_withdrawn_by": e.Tenant.Human.ID.String(),
		"rejection_withdrawal_reason": "The customer takes the rest after all"})
	if q := fmt.Sprintf("%s %s %s", quantity(t, it, "quantity"), quantity(t, it, "rejected_quantity"), amount(t, it, "net_amount")); q != "10 EA 6 EA 100.00 EUR" {
		t.Errorf("the item: got %s, want 10 EA back, the 6 EA rejection kept, 100.00 EUR", q)
	}
	if name, _ := it["rejection_withdrawn_by_name"].(string); name == "" {
		t.Errorf("rejection_withdrawn_by_name: got %v, want the withdrawing person's name", it["rejection_withdrawn_by_name"])
	}
	at, err := time.Parse(time.RFC3339, fmt.Sprint(it["rejection_withdrawn_at"]))
	if err != nil {
		t.Fatalf("rejection_withdrawn_at: got %v, want a time: %v", it["rejection_withdrawn_at"], err)
	}
	if at.Before(before) || at.After(after) {
		t.Errorf("rejection_withdrawn_at: got %s, want the request's time, between %s and %s", at, before, after)
	}
	page, _ := e.Must(200, "GET", "/v1/sales-orders/"+id+"/changes", "", "")
	kept := items(t, page)[1]
	change := items(t, kept)
	if len(change) != 1 || fmt.Sprintf("%v %v %s>%s %s>%s %v", change[0]["item_no"], change[0]["change"], quantity(t, change[0], "quantity_before"),
		quantity(t, change[0], "quantity_after"), amount(t, change[0], "net_amount_before"), amount(t, change[0], "net_amount_after"),
		kept["reason"]) != "1 rejection_withdrawn 4 EA>10 EA 40.00 EUR>100.00 EUR The customer takes the rest after all" {
		t.Errorf("the change: got %v %v, want item 1 rejection_withdrawn 4 EA>10 EA 40.00>100.00 with the reason", kept["reason"], change)
	}
	if x := e.exposed(t, e.customer); !strings.Contains(x, "1 order(s) 115.00 EUR") {
		t.Errorf("exposure after: got %s, want 115.00 EUR open again", x)
	}
	if gross := e.cashGross(t, id); gross != 11500 {
		t.Errorf("the liquidity forecast's order: got %d, want 11500, the rest open again", gross)
	}
	var detail string
	pgtest.Scan(t, `SELECT detail->>'rejections_withdrawn' FROM audit.audit_event WHERE tenant_id = $1 AND action = 'sales.sales_order.withdraw_item_rejection'
		AND object_id = $2 AND outcome <> 'refused'`, []any{e.Tenant.ID, id}, &detail)
	if want := `[{"unit": "EA", "item_no": 1, "reason_code": "PRICE", "rejected_quantity": "6", "rejected_in_change": 1}]`; detail != want {
		t.Errorf("the withdrawal's audit: got %s, want %s", detail, want)
	}
	published := e.events(t, "sales_order_changed", "sales_order_id", id)
	if len(published) != 4 {
		t.Fatalf("SalesOrderChanged events: got %d, want 4, created, confirmed, rejected and withdrawn", len(published))
	}
	if last := fmt.Sprint(published[3]["changes"], " ", published[3]["net_amount"]); last != "2 map[amount:115.00 currency:EUR]" {
		t.Errorf("the withdrawal's SalesOrderChanged: got %s, want change 2 and 115.00 EUR", last)
	}
	for _, c := range []struct{ name, path, body, code, field string }{
		{"withdrawn again", withdrawing(id), withdrawal(1, "Again"), "sales.order_item_rejection_withdrawn", "item_no"},
		{"rejected again", changing(id), rejecting("", "1 LATE"), "sales.order_item_rejection_withdrawn", "rejected_items[0].item_no"},
	} {
		t.Run(c.name, func(t *testing.T) {
			refused := e.In(t).Problem(422, c.code, "POST", c.path, c.body, tag)
			if f := field(refused); f != c.field {
				t.Errorf("field: got %v, want %s", f, c.field)
			}
		})
	}
	e.Must(201, "POST", deliveries(id), delivered(today, "1 6 EA"), "")
	doc, _ := e.Must(201, "POST", billings, bill(id, ""), "")
	if n := amount(t, doc, "net_amount"); n != "60.00 EUR" {
		t.Errorf("the rest billed: got %s, want 60.00 EUR, 100.00 less the 40.00 billed", n)
	}
}

// TestWithdrawnItemChangesAsAnyOther: an item whose rejection is
// withdrawn, nothing of it billed, takes a new quantity as any item does,
// kept as a change of kind changed; it is not removed, something of it
// being delivered; once something of it is billed its quantity stays
// (T78g).
func TestWithdrawnItemChangesAsAnyOther(t *testing.T) {
	e := setupRejecting(t)
	id, today := e.confirmed(t, e.item(line{quantity: "10"}), e.item(line{}))
	e.Must(201, "POST", deliveries(id), delivered(today, "1 4 EA"), "")
	e.Must(200, "POST", changing(id), rejecting("", "1 PRICE"), e.version(t, id))
	e.Must(200, "POST", withdrawing(id), withdrawal(1, "Taken after all"), e.version(t, id))
	got, _ := e.Must(200, "POST", changing(id), changeBody("", itemChange("1 12 EA", "")), e.version(t, id))
	if q := fmt.Sprintf("%s %s", quantity(t, items(t, got)[0], "quantity"), amount(t, items(t, got)[0], "net_amount")); q != "12 EA 120.00 EUR" {
		t.Errorf("the withdrawn item changed: got %s, want 12 EA 120.00 EUR", q)
	}
	page, _ := e.Must(200, "GET", "/v1/sales-orders/"+id+"/changes", "", "")
	if kinds := fmt.Sprint(items(t, items(t, page)[2])[0]["change"]); kinds != "changed" {
		t.Errorf("change 3's item: got %s, want changed", kinds)
	}
	refused := e.In(t).Problem(422, "sales.order_item_delivered", "POST", changing(id), `{"removed_items": [1]}`, e.version(t, id))
	if f := field(refused); f != "removed_items[0]" {
		t.Errorf("a withdrawn item removed: field got %v, want removed_items[0]", f)
	}
	e.Must(201, "POST", billings, bill(id, ""), "")
	refused = e.In(t).Problem(422, "sales.order_item_billed", "POST", changing(id), changeBody("", itemChange("1 11 EA", "")), e.version(t, id))
	if f := field(refused); f != "items[0]" {
		t.Errorf("a billed withdrawn item changed: field got %v, want items[0]", f)
	}
}

// TestRejectionWithdrawalConstraint: the database's refusal of a
// withdrawal whose item no longer holds what its rejection left it answers
// 409 sales.order_item_changed_since_rejection; the handler reads the
// figures under the order's lock, so it is reached only should the item
// be changed outside the rules (T78g).
func TestRejectionWithdrawalConstraint(t *testing.T) {
	p := problem.From(&pgconn.PgError{Code: "23514", ConstraintName: "sales_order_item_rejection_withdrawn_figures"})
	if p.Code != "sales.order_item_changed_since_rejection" {
		t.Errorf("code: got %s, want sales.order_item_changed_since_rejection", p.Code)
	}
	if p.Status != 409 {
		t.Errorf("status: got %d, want 409", p.Status)
	}
}

// TestOrderItemRejectionWithdrawalRefused: what a withdrawal cannot do is
// refused naming the field, and leaves the order as it was: an unknown
// item, a removed one, one whose rest is not rejected, a reason of white
// space, a stale version; a cancelled order is not changed (T78g).
func TestOrderItemRejectionWithdrawalRefused(t *testing.T) {
	e := setupRejecting(t)
	id, today := e.confirmed(t, e.item(line{quantity: "3"}), e.item(line{quantity: "2", unit: "KG"}), e.item(line{}))
	e.Must(201, "POST", deliveries(id), delivered(today, "1 1 EA"), "")
	e.Must(200, "POST", changing(id), rejecting(`"removed_items": [3], `, "1 PRICE"), e.version(t, id))
	tag := e.version(t, id)
	for _, c := range []struct{ name, body, code, field string }{
		{"an unknown item", withdrawal(9, "Taken"), "sales.unknown_order_item", "item_no"},
		{"a removed item", withdrawal(3, "Taken"), "sales.order_item_removed", "item_no"},
		{"an item not rejected", withdrawal(2, "Taken"), "sales.order_item_not_rejected", "item_no"},
		{"a reason of white space", withdrawal(1, "  "), "request.validation_failed", "reason"},
	} {
		t.Run(c.name, func(t *testing.T) {
			refused := e.In(t).Problem(422, c.code, "POST", withdrawing(id), c.body, tag)
			if f := field(refused); f != c.field {
				t.Errorf("field: got %v, want %s", f, c.field)
			}
		})
	}
	e.Problem(412, "request.version_mismatch", "POST", withdrawing(id), withdrawal(1, "Taken"), `"1"`)
	if v := e.version(t, id); v != tag {
		t.Errorf("version: got %s, want %s, nothing changed", v, tag)
	}
	t.Run("a cancelled order", func(t *testing.T) {
		draft, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{})), "")
		_, tag := e.Must(200, "POST", cancelling(draft["id"].(string)), `{"reason": "Withdrawn"}`, `"1"`)
		e.In(t).Problem(409, "sales.invalid_status", "POST", withdrawing(draft["id"].(string)), withdrawal(1, "Taken"), tag)
	})
}

// TestRejectionWithdrawalChecksCredit: the rest a withdrawal gives back
// is checked for credit as a raise is: a customer with a limit of 200.00
// has an order of 10 EA (119.00 gross) of which 5 are delivered and the
// rest rejected (59.50), and a second order of 10 EA (119.00); the
// withdrawal raises the first by 59.50 to 238.00 in all, over the limit,
// and blocks it again, published as SalesOrderCreditBlocked (T78g).
func TestRejectionWithdrawalChecksCredit(t *testing.T) {
	e := setupRejecting(t)
	buyer := e.buyer(t, "BP70000110", "200.00")
	order := e.placed(t, buyer, e.item(line{quantity: "10", code: "A1"}))
	id := order["id"].(string)
	e.Must(201, "POST", deliveries(id), delivered(order["order_date"].(string), "1 5 EA"), "")
	e.Must(200, "POST", changing(id), rejecting("", "1 LATE"), e.version(t, id))
	if second := e.placed(t, buyer, e.item(line{quantity: "10", code: "A1"})); second["credit_block"] != "none" {
		t.Fatalf("the second order: got credit_block %v, want none, 178.50 within 200.00", second["credit_block"])
	}
	got, _ := e.Must(200, "POST", withdrawing(id), withdrawal(1, "The customer takes the rest"), e.version(t, id))
	if s := fmt.Sprint(got["credit_block"], " ", amount(t, got, "net_amount")); s != "blocked 100.00 EUR" {
		t.Errorf("the withdrawal: got %s, want blocked 100.00 EUR", s)
	}
	if n := len(e.events(t, "sales_order_credit_blocked", "sales_order_id", id)); n != 1 {
		t.Errorf("SalesOrderCreditBlocked events: got %d, want 1, the withdrawal's", n)
	}
}

// TestOrderItemRejectionWithdrawalFailures calls a withdrawal outside a
// unit of work and with each of its database statements failing in turn
// (T78g).
func TestOrderItemRejectionWithdrawalFailures(t *testing.T) {
	e := setupRejecting(t)
	h := endpoints(t, time.Now())
	id, _ := e.rejectedOrder(t)
	tag := e.version(t, id)
	call := func(ctx context.Context) error {
		_, err := h.WithdrawSalesOrderItemRejection(ctx, &gen.SalesOrderRejectionWithdrawal{ItemNo: 1, Reason: "Taken"},
			gen.WithdrawSalesOrderItemRejectionParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	}
	if err := call(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "withdraw an item's rejection", call)
}
