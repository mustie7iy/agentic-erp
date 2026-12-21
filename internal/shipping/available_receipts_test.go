package shipping_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Planned receipts in the availability check (V445; ADR-0082 As built
// V445), on the lead time tests' clock (available_lead_test.go): checks
// run on 1 January 2099, P1 holds 200 EA of the bracket, 10 of its boxes.

// countingReceipts is setup with company 2000 counting planned receipts.
func countingReceipts(t *testing.T) env {
	t.Helper()
	return setupWith(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").Availability.PlannedReceipts = true
	})
}

// onOrder writes a purchase order of company 2000 straight into
// procurement, in the status, with one item of the material for P1/S1
// of the quantity and unit, due on the delivery date (nil: none, so due
// on its order's date, 1 November 2026), and returns its id.
func (e env) onOrder(t *testing.T, number, status, material, qty, unit string, delivery any) uuid.UUID {
	t.Helper()
	return e.onOrderFrom(t, nil, number, status, material, qty, unit, delivery)
}

// onOrderFrom is onOrder of an intercompany order where supplying names
// the supplying plant (nil for a supplier's order).
func (e env) onOrderFrom(t *testing.T, supplying any, number, status, material, qty, unit string, delivery any) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO procurement.purchase_order (tenant_id, id, document_number, legal_entity_id, supplier_id, currency, order_date,
		payment_term_code, status, supplying_plant_id, created_by, updated_by)
		VALUES ($1, $2, $3, $4, gen_random_uuid(), 'EUR', '2026-11-01', 'NT30', 'draft', $5, $6, $6)`,
		e.Tenant.ID, id, number, e.DE, supplying, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO procurement.purchase_order_item (tenant_id, purchase_order_id, item_no, material_id, description, quantity, uom_code,
		unit_price, price_unit, account_id, plant_id, storage_location_id, delivery_date)
		VALUES ($1, $2, 1, $3, 'Bracket', $4::numeric, $5, 200, 1, $6, $7, $8, $9::date)`,
		e.Tenant.ID, id, material, qty, unit, e.revenue, e.p1, e.s1, delivery)
	for _, s := range map[string][]string{"released": {"released"}, "closed": {"released", "closed"}}[status] {
		pgtest.Exec(t, `UPDATE procurement.purchase_order SET status = $2, version = version + 1 WHERE id = $1`, id, s)
	}
	return id
}

// receiptsOf is the audit record of the order's confirmation's account
// of the planned receipts its first item's check counted.
func (e env) receiptsOf(t *testing.T, id uuid.UUID) string {
	t.Helper()
	a := e.audits(t, id.String(), "sales.sales_order.confirm")
	if len(a) != 1 {
		t.Fatalf("got %d audit records, want 1", len(a))
	}
	return fmt.Sprint(a[0]["availability"].(map[string]any)["items"].([]any)[0].(map[string]any)["planned_receipts"])
}

// TestConfirmationOnPlannedReceipts: where the company counts planned
// receipts, an order is confirmed on the stock and what the plant's
// purchase orders have open and due by its requested delivery date
// (today for none), overdue ones included, less what other orders
// promised; a later receipt, a closed order's and one in a unit the
// material lacks are not counted. Draft and released orders count alike,
// and so does an intercompany order the plant receives.
// The audit record says what was counted and by which day.
func TestConfirmationOnPlannedReceipts(t *testing.T) {
	e := countingReceipts(t)
	e.onOrder(t, "4500000001", "draft", e.bracket, "30", "EA", nil)
	e.onOrder(t, "4500000002", "draft", e.bracket, "100", "EA", "2099-01-10")
	e.onOrder(t, "4500000003", "released", e.bracket, "50", "EA", "2099-02-01")
	e.onOrder(t, "4500000004", "closed", e.bracket, "70", "EA", "2099-01-05")
	e.onOrder(t, "4500000005", "released", e.bracket, "9", "L", "2099-01-02")
	e.onOrderFrom(t, uuid.New(), "4500000006", "released", e.bracket, "20", "EA", "2099-02-15")
	for _, c := range []struct {
		name, date, item, want, wantCounted string
	}{
		{"asked for no date: the stock and the overdue order", "", e.ofMaterial(e.bracket, "12 BOX"), "11.5 BOX",
			"map[due_by:2099-01-01 quantity:30 unit:EA]"},
		{"asked for before the next order is due: nothing left", "2099-01-09", e.ofMaterial(e.bracket, "1 EA"), "0 EA",
			"map[due_by:2099-01-09 quantity:30 unit:EA]"},
		{"asked for the day it is due", "2099-01-10", e.ofMaterial(e.bracket, "120 EA"), "100 EA",
			"map[due_by:2099-01-10 quantity:130 unit:EA]"},
		{"asked for after the released and the intercompany order", "2099-03-01", e.ofMaterial(e.bracket, "80 EA"), "70 EA",
			"map[due_by:2099-03-01 quantity:200 unit:EA]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			id := e.askedFor(t, c.date, c.item)
			if got := confirmedOf(t, e.confirmedOn(t, id)); got != c.want {
				t.Errorf("confirmed: got %s, want %s", got, c.want)
			}
			if got := e.receiptsOf(t, id); got != c.wantCounted {
				t.Errorf("counted: got %s, want %s", got, c.wantCounted)
			}
		})
	}
	t.Run("a material with nothing on order", func(t *testing.T) {
		other := e.material(t, "Unordered bracket", "trading_good")
		id := e.askedFor(t, "2099-03-01", e.ofMaterial(other, "1 EA"))
		if got := confirmedOf(t, e.confirmedOn(t, id)); got != "0 EA" {
			t.Errorf("confirmed: got %s, want 0 EA", got)
		}
		if got := e.receiptsOf(t, id); got != "map[due_by:2099-03-01 quantity:0 unit:EA]" {
			t.Errorf("counted: got %s, want none by 1 March", got)
		}
	})
}

// TestPlannedReceiptsOff: a company that does not count planned receipts
// confirms on the stock alone, whatever is on order, and its audit
// record names no receipts.
func TestPlannedReceiptsOff(t *testing.T) {
	e := setup(t)
	e.onOrder(t, "4500000001", "released", e.bracket, "100", "EA", nil)
	id := e.askedFor(t, "2099-03-01", e.ofMaterial(e.bracket, "250 EA"))
	if got := confirmedOf(t, e.confirmedOn(t, id)); got != "200 EA" {
		t.Errorf("confirmed: got %s, want the 200 EA in stock", got)
	}
	if got := e.receiptsOf(t, id); got != "<nil>" {
		t.Errorf("counted: got %s, want nothing", got)
	}
}

// lockItem holds the purchase order's item as a goods receipt's
// lockItems does (FOR UPDATE), in a transaction of its own, until the
// test ends.
func lockItem(t *testing.T, po uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	conn := pgtest.Admin(t)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tx.Rollback(ctx); err != nil {
			t.Errorf("roll back the lock: %v", err)
		}
	})
	if _, err := tx.Exec(ctx, `SELECT FROM procurement.purchase_order_item WHERE purchase_order_id = $1 FOR UPDATE`, po); err != nil {
		t.Fatal(err)
	}
}

// TestPlannedReceiptsHeld: the check holds the items it counts, so a
// goods receipt of one waits for the check's transaction and its stock
// cannot be counted as well; an item a goods receipt holds at that moment
// is not counted, and the check does not wait for it.
func TestPlannedReceiptsHeld(t *testing.T) {
	e := countingReceipts(t)
	held := e.onOrder(t, "4500000001", "released", e.bracket, "40", "EA", nil)
	t.Run("a goods receipt waits for the check", func(t *testing.T) {
		id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "300 EA"))
		var confirmed string
		errA, errB := apitest.Serialized(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			o, err := clocked(t).ConfirmOrder(ctx, id, etag.IfMatch(`"1"`))
			if err == nil {
				confirmed = *o.Items[0].Confirmed
			}
			return err
		}, func(ctx context.Context) error {
			tx, _, err := reqctx.Request(ctx)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `SELECT FROM procurement.purchase_order_item WHERE purchase_order_id = $1 FOR UPDATE`, held)
			return err
		})
		if errA != nil || errB != nil {
			t.Fatalf("got %v and %v, want the check and then the receipt's lock", errA, errB)
		}
		if confirmed != "240" {
			t.Errorf("confirmed: got %s EA, want the 200 in stock and the 40 on order", confirmed)
		}
	})
	t.Run("an item a goods receipt holds is not counted", func(t *testing.T) {
		e.receive(t, "100")
		lockItem(t, held)
		id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "200 EA"))
		if got := confirmedOf(t, e.confirmedOn(t, id)); got != "60 EA" {
			t.Errorf("confirmed: got %s, want the 300 in stock less the 240 promised, the 40 held not counted", got)
		}
	})
}

// TestPlannedReceiptsDatabaseFailures: a confirmation that counts
// planned receipts reports each of its statements' failures, with an
// order due by the day, without one and for no date.
func TestPlannedReceiptsDatabaseFailures(t *testing.T) {
	e := countingReceipts(t)
	e.onOrder(t, "4500000001", "released", e.bracket, "40", "EA", "2099-01-10")
	h := clocked(t)
	for _, date := range []string{"", "2099-01-05", "2099-01-10"} {
		id := e.askedFor(t, date, e.ofMaterial(e.bracket, "1 EA"))
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "confirm on planned receipts by "+date, func(ctx context.Context) error {
			_, err := h.ConfirmOrder(ctx, id, etag.IfMatch(`"1"`))
			return err
		})
	}
}

// TestRaiseCountsPlannedReceipts: a confirmed order raised (S2j5) has
// the quantity it adds checked on the stock and the receipts due by its
// date as a confirmation is, a purchase order in another unit of the
// material counted in the base unit, and the change's audit record says
// what was counted.
func TestRaiseCountsPlannedReceipts(t *testing.T) {
	e := countingReceipts(t)
	e.onOrder(t, "4500000001", "released", e.bracket, "2", "BOX", "2099-01-10")
	id := e.askedFor(t, "2099-01-10", e.ofMaterial(e.bracket, "10 BOX"))
	if got := confirmedOf(t, e.confirmedOn(t, id)); got != "10 BOX" {
		t.Fatalf("confirmed: got %s, want 10 BOX", got)
	}
	o := e.changedOn(t, id, sales.OrderChangeInput{Items: boxes("13")})
	if got := confirmedOf(t, o); got != "12 BOX" {
		t.Errorf("raised to 13 BOX: got %s, want the stock and the 2 BOX on order", got)
	}
	if got := fmt.Sprint(e.checkedItem(t, id)["planned_receipts"]); got != "map[due_by:2099-01-10 quantity:40 unit:EA]" {
		t.Errorf("the change's check counted: got %s, want 40 EA due by 10 January", got)
	}
}
