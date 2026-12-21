package db

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// TestMovementTypesOfCountAndShipping (S2d's migrations 000407 and 000408,
// S2b1's 000410 and 000411, which run after them; batch 83): after the last
// migration a material document takes the goods issue's 601 and its
// reversal 602 beside the count's 701 and 702, and the account
// determination both the inventory_difference and the
// inventory_cost_of_goods_sold keys, S2h's 351 (000418 and 000419) and
// S2i1's 643 (000443 and 000444), S1e2's 122 and 123 (000502 and 000503)
// and S2b4's 653 (000504 and 000505), which runs after S1e2's and keeps
// its types, and V432's 654 (000624 and 000625), reverted first, which
// restores 000591's checks, validated, 654 refused, then S1c3's 321 to
// 350 (000513 and 000514), which restores 000505's checks, validated, 321
// and 322 refused.
// Reverting 000508 next (S2b5, which names no movement type)
// gives sales.delivery back the rule 000410's down drops; 000507 (S1c2's
// inventory.movement.reason_code) and 000506 (mrp's period lots) stay
// applied, since nothing the older downs restore depends on them.
// Reverting 000623 (V433, whose table refers to 000504's costs), 000505
// and 000504 restores 000503's checks, validated, 653
// refused and 122 and 123 still taken; reverting 000503 and 000502
// restores 000444's checks, validated, 122 and 123 refused too; reverting
// 000444 and 000443 restores 000419's checks, validated, 643 refused;
// reverting 000419 and 000418 restores 000411's checks, validated, 351
// refused; reverting 000411 and 000410 then restores 000408's checks,
// validated: 701, 702 and inventory_difference:<class> still taken, 601,
// 602 and inventory_cost_of_goods_sold:<class> refused.
func TestMovementTypesOfCountAndShipping(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	// clear takes the goods issues and the stock transport orders with
	// their stock in transit (this test's and those other tests committed)
	// out of the way of 000418's and 000410's downs, which refuse to revert
	// while any exists; rolled back with the rest.
	clear := func(t *testing.T, transport bool) {
		t.Helper()
		var steps []stmt
		if transport {
			steps = []stmt{step("DELETE FROM inventory.movement WHERE in_transit OR material_document_id IN (SELECT id FROM inventory.material_document WHERE movement_type = '351')"),
				step("DELETE FROM inventory.material_document WHERE movement_type = '351'"), step("DELETE FROM inventory.transit_stock"),
				step("DELETE FROM procurement.stock_transport_order_item"), step("DELETE FROM procurement.stock_transport_order")}
		}
		if err := all(tx, append(steps, step("DELETE FROM inventory.material_document WHERE movement_type IN ('601', '602')"),
			step("DELETE FROM ledger.account_determination WHERE key LIKE 'inventory_cost_of_goods_sold:%' OR key = 'customer_down_payment'"))...); err != nil {
			t.Fatal(err)
		}
	}
	// validated says each check is validated after the stage.
	validated := func(t *testing.T, stage string, checks ...string) {
		t.Helper()
		for _, c := range checks {
			var valid bool
			if err := tx.QueryRow(ctx, `SELECT convalidated FROM pg_constraint WHERE conname = $1`, c).Scan(&valid); err != nil || !valid {
				t.Errorf("after reverting %s, %s: got validated %v (%v), want validated", stage, c, valid, err)
			}
		}
	}
	// Foreign keys and triggers aside: the checks are what is tested.
	if err := exec(tx, "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	tenant := id()
	check := func(t *testing.T, stage string, want map[string]string) {
		t.Helper()
		issue, ret, back := id(), id(), id()
		for _, c := range []struct {
			name, sql string
			args      []any
		}{
			{"122", movementTypeDoc, []any{tenant, ret, "122", nil, "GR1"}},
			{"123", movementTypeDoc, []any{tenant, id(), "123", ret, "GR2"}},
			{"351", movementTypeDoc, []any{tenant, id(), "351", nil, "TO1"}},
			{"643", movementTypeDoc, []any{tenant, id(), "643", nil, "PO1"}},
			{"653", movementTypeDoc, []any{tenant, back, "653", nil, "RO1"}},
			{"654", movementTypeDoc, []any{tenant, id(), "654", back, "RO1"}},
			{"321", movementTypeDoc, []any{tenant, id(), "321", nil, nil}},
			{"322", movementTypeDoc, []any{tenant, id(), "322", nil, nil}},
			{"601", movementTypeDoc, []any{tenant, issue, "601", nil, "OD1"}},
			{"602", movementTypeDoc, []any{tenant, id(), "602", issue, "OD1"}},
			{"701", movementTypeDoc, []any{tenant, id(), "701", nil, nil}},
			{"702", movementTypeDoc, []any{tenant, id(), "702", nil, nil}},
			{"inventory_difference:3000", movementTypeKey, []any{id(), "inventory_difference:3000"}},
			{"inventory_cost_of_goods_sold:3000", movementTypeKey, []any{id(), "inventory_cost_of_goods_sold:3000"}},
		} {
			err := savepoint(tx, c.sql, c.args...)
			if w := want[c.name]; w == "" {
				if err != nil {
					t.Errorf("%s, %s: got %v, want it taken", stage, c.name, err)
				}
			} else if !violates(err, w) {
				t.Errorf("%s, %s: got %v, want a violation of %s", stage, c.name, err, w)
			}
		}
	}
	check(t, "after the last migration", nil)
	// 000624's down (V432) goes first: it refuses while a return receipt's
	// reversal or a 654 exists (those other tests committed).
	if err := all(tx, step("DELETE FROM sales.return_receipt_reversal"), step("DELETE FROM inventory.material_document WHERE movement_type = '654'"),
		step(migrationNamed(t, "000625_validate_return_receipt_reversal").Down), step(migrationNamed(t, "000624_return_receipt_reversal").Down)); err != nil {
		t.Fatalf("000625 and 000624's downs: %v", err)
	}
	reversals := refusedWith(nil, "654")
	check(t, "after reverting 000625 and 000624", reversals)
	validated(t, "000625 and 000624", "material_document_movement_type_check", "material_document_reversal_check", "material_document_reference")
	// 000513's down (S1c3) goes first: it refuses while a transfer between
	// stock types or a line of another stock type exists (those other
	// tests committed), and its check takes no scrapping out of those
	// stock types (553 to 556, V354) either.
	if err := all(tx, step("DELETE FROM inventory.movement WHERE stock_type <> 'unrestricted'"),
		step("DELETE FROM inventory.material_document WHERE movement_type IN ('321', '322', '343', '344', '349', '350', '553', '554', '555', '556')"),
		step(migrationNamed(t, "000514_validate_stock_types").Down), step(migrationNamed(t, "000513_stock_types").Down)); err != nil {
		t.Fatalf("000514 and 000513's downs: %v", err)
	}
	stockTypes := refusedWith(reversals, "321", "322")
	check(t, "after reverting 000514 and 000513", stockTypes)
	validated(t, "000514 and 000513", "material_document_movement_type_check", "material_document_reversal_check")
	down := func(t *testing.T, transport bool, names ...string) {
		t.Helper()
		clear(t, transport)
		for _, name := range names {
			if err := exec(tx, migrationNamed(t, name).Down); err != nil {
				t.Fatalf("%s's down: %v", name, err)
			}
		}
	}
	// 000508's down (S2b5) goes first: it gives sales.delivery back the
	// rule 000410's down drops, and refuses while a partial goods issue
	// exists, and so do sales deliveries of one outbound delivery by two
	// documents (those other tests committed; the triggers are off here).
	if err := all(tx, step("DELETE FROM shipping.outbound_delivery_partial_issue_line"), step("DELETE FROM shipping.outbound_delivery_partial_issue_item"),
		step("DELETE FROM shipping.outbound_delivery_partial_issue"),
		step(`DELETE FROM sales.delivery d WHERE EXISTS (SELECT FROM sales.delivery o WHERE o.tenant_id = d.tenant_id
			AND o.outbound_delivery_id = d.outbound_delivery_id AND o.id <> d.id)`),
		step(migrationNamed(t, "000508_partial_goods_issue").Down)); err != nil {
		t.Fatalf("000508_partial_goods_issue's down: %v", err)
	}
	// 000504's down refuses to revert while a customer's return into stock
	// exists (this test's and those other tests committed), 000623's while
	// a receipt names its delivery (V433), whose table goes first.
	if err := all(tx, step("DELETE FROM sales.return_receipt_item_delivery"), step("DELETE FROM sales.return_receipt_item_cost"),
		step("DELETE FROM sales.return_receipt_posting"),
		step("DELETE FROM inventory.material_document WHERE movement_type = '653'")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"000623_return_receipt_names_delivery", "000505_validate_customer_return_stock", "000504_customer_return_stock"} {
		if err := exec(tx, migrationNamed(t, name).Down); err != nil {
			t.Fatalf("%s's down: %v", name, err)
		}
	}
	customerReturns := refusedWith(stockTypes, "653")
	check(t, "after reverting 000505 and 000504", customerReturns)
	// 000503's state is validated checks.
	validated(t, "000505 and 000504", "material_document_movement_type_check", "material_document_reversal_check", "material_document_reference")
	// 000502's down refuses to revert while a return to the supplier or its
	// reversal exists (this test's and those other tests committed).
	if err := exec(tx, "DELETE FROM inventory.material_document WHERE movement_type IN ('122', '123')"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"000503_validate_supplier_returns", "000502_supplier_returns"} {
		if err := exec(tx, migrationNamed(t, name).Down); err != nil {
			t.Fatalf("%s's down: %v", name, err)
		}
	}
	returns := refusedWith(customerReturns, "122", "123")
	check(t, "after reverting 000503 and 000502", returns)
	// 000444's state is validated checks.
	validated(t, "000503 and 000502", "material_document_movement_type_check", "material_document_reversal_check", "material_document_reference")
	if err := exec(tx, "DELETE FROM inventory.material_document WHERE movement_type IN ('122', '123')"); err != nil {
		t.Fatal(err)
	}
	// 000443's down refuses to revert while an intercompany order or a 643
	// exists (this test's and those other tests committed).
	if err := all(tx, step("DELETE FROM inventory.material_document WHERE movement_type = '643'"),
		step("DELETE FROM procurement.purchase_order WHERE supplying_plant_id IS NOT NULL")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"000444_validate_intercompany_transport", "000443_intercompany_transport"} {
		if err := exec(tx, migrationNamed(t, name).Down); err != nil {
			t.Fatalf("%s's down: %v", name, err)
		}
	}
	check(t, "after reverting 000444 and 000443", refusedWith(returns, "643"))
	// 000419's state is validated checks.
	validated(t, "000444 and 000443", "material_document_movement_type_check", "material_document_reference")
	down(t, true, "000419_validate_stock_transport", "000418_stock_transport")
	check(t, "after reverting 000419 and 000418", refusedWith(returns, "643", "351"))
	// 000411's state is validated checks.
	validated(t, "000419 and 000418", "material_document_movement_type_check", "material_document_reference")
	// 000410's down restores a key check that knows no key of a later
	// migration; tests of other packages commit a lease modification's
	// gain and loss accounts (000632).
	if err := exec(tx, "DELETE FROM ledger.account_determination WHERE key IN ('lease_modification_gain', 'lease_modification_loss')"); err != nil {
		t.Fatal(err)
	}
	down(t, false, "000411_validate_goods_issue", "000410_goods_issue")
	gone := refusedWith(returns, "643", "351", "601", "602")
	gone["inventory_cost_of_goods_sold:3000"] = "account_determination_key_check"
	check(t, "after reverting 000411 and 000410", gone)
	// 000408's state is validated checks, as 000391 left the reversal and
	// reference checks.
	validated(t, "000411 and 000410", "material_document_movement_type_check", "material_document_reversal_check", "material_document_reference",
		"account_determination_key_check")
}

const (
	movementTypeDoc = `INSERT INTO inventory.material_document (tenant_id, id, legal_entity_id, fiscal_year, number, movement_type, posting_date,
		reversal_of_id, reference, created_by) VALUES ($1, $2, gen_random_uuid(), 2026, gen_random_uuid()::text, $3, '2026-11-20', $4, $5, $1)`
	movementTypeKey = `INSERT INTO ledger.account_determination (tenant_id, legal_entity_id, key, account_id, updated_by) VALUES ($1, $1, $2, $1, $1)`
)

// refusedWith is the refusals want with the movement types added, each refused
// by material_document_movement_type_check.
func refusedWith(want map[string]string, types ...string) map[string]string {
	out := map[string]string{}
	for k, v := range want {
		out[k] = v
	}
	for _, mt := range types {
		out[mt] = "material_document_movement_type_check"
	}
	return out
}

// savepoint runs one statement under a savepoint, so a refused one leaves
// the transaction usable.
func savepoint(tx pgx.Tx, sql string, args ...any) error {
	if err := exec(tx, "SAVEPOINT one"); err != nil {
		return err
	}
	if err := exec(tx, sql, args...); err != nil {
		if rerr := exec(tx, "ROLLBACK TO SAVEPOINT one"); rerr != nil {
			return rerr
		}
		return err
	}
	return exec(tx, "RELEASE SAVEPOINT one")
}

// violates says whether err is the database refusing a row by the
// constraint named.
func violates(err error, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.ConstraintName == constraint
}
