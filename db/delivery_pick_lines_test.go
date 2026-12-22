package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// deliveryPickLine writes a line of a pick of the scene's delivery's item.
const deliveryPickLine = `INSERT INTO shipping.outbound_delivery_pick_line (tenant_id, outbound_delivery_id, item_no, pick_no, line_no, quantity, batch_id,
	batch_number) VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8)`

// TestDeliveryPickLines (V400; migration 000639): a pick line names an
// item of its delivery, a pick number from 1, a line number from 1 to 100
// once per pick, a quantity above zero and a batch by id and number, each
// batch once per pick of the item. It is insert-only, only its delivery's
// tenant writes it, and the application moves an item's pick number.
func TestDeliveryPickLines(t *testing.T) {
	need(t)
	b1, b2 := uuid.New(), uuid.New()
	type line struct {
		item, pick, no int
		qty            string
		batch          uuid.UUID
		number         any
	}
	write := func(s shippingScene, l line) stmt {
		return step(deliveryPickLine, s.tenant, s.delivery, l.item, l.pick, l.no, l.qty, l.batch, l.number)
	}
	for _, c := range []struct {
		name string
		run  func(s shippingScene) []stmt
		want string // empty: allowed
	}{
		{"a line", func(s shippingScene) []stmt { return append(s.made(), write(s, line{1, 1, 1, "2", b1, "B1"})) }, ""},
		{"two batches, and a batch again in a later pick", func(s shippingScene) []stmt {
			return append(s.made(), write(s, line{1, 1, 1, "2", b1, "B1"}), write(s, line{1, 1, 100, "3", b2, "B2"}),
				write(s, line{1, 2, 1, "5", b1, "B1"}))
		}, ""},
		{"the item's pick number moved", func(s shippingScene) []stmt {
			return append(s.made(), step(`UPDATE shipping.outbound_delivery_item SET pick_no = pick_no + 1 WHERE outbound_delivery_id = $1`, s.delivery))
		}, ""},
		{"a line twice", func(s shippingScene) []stmt {
			return append(s.made(), write(s, line{1, 1, 1, "2", b1, "B1"}), write(s, line{1, 1, 1, "3", b2, "B2"}))
		}, "outbound_delivery_pick_line_pkey"},
		{"a batch twice in a pick", func(s shippingScene) []stmt {
			return append(s.made(), write(s, line{1, 1, 1, "2", b1, "B1"}), write(s, line{1, 1, 2, "3", b1, "B1"}))
		}, "outbound_delivery_pick_line_batch_once"},
		{"pick 0", func(s shippingScene) []stmt { return append(s.made(), write(s, line{1, 0, 1, "2", b1, "B1"})) },
			"outbound_delivery_pick_line_pick_no_check"},
		{"line 0", func(s shippingScene) []stmt { return append(s.made(), write(s, line{1, 1, 0, "2", b1, "B1"})) },
			"outbound_delivery_pick_line_no_check"},
		{"line 101", func(s shippingScene) []stmt { return append(s.made(), write(s, line{1, 1, 101, "2", b1, "B1"})) },
			"outbound_delivery_pick_line_no_check"},
		{"no quantity", func(s shippingScene) []stmt { return append(s.made(), write(s, line{1, 1, 1, "0", b1, "B1"})) },
			"outbound_delivery_pick_line_quantity_check"},
		{"an item the delivery lacks", func(s shippingScene) []stmt { return append(s.made(), write(s, line{2, 1, 1, "2", b1, "B1"})) },
			"outbound_delivery_pick_line_item_fkey"},
		{"no batch number", func(s shippingScene) []stmt { return append(s.made(), write(s, line{1, 1, 1, "2", b1, nil})) }, "outbound_delivery_pick_line_batch_pair"},
		{"a line changed", func(s shippingScene) []stmt {
			return append(s.made(), write(s, line{1, 1, 1, "2", b1, "B1"}), step(`UPDATE shipping.outbound_delivery_pick_line SET quantity = 1`))
		}, "permission denied"},
		{"a line deleted", func(s shippingScene) []stmt {
			return append(s.made(), write(s, line{1, 1, 1, "2", b1, "B1"}), step(`DELETE FROM shipping.outbound_delivery_pick_line`))
		}, "permission denied"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
	t.Run("another tenant's line", func(t *testing.T) {
		s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
		err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			return all(tx, append(s.made(), step(deliveryPickLine, id(), s.delivery, 1, 1, 1, "2", b1, "B1"))...)
		})
		failsWith(t, err, "row-level security")
	})
}

// TestDeliveryPickLinesAsOwner: past the grants, as the owner, a pick line
// is neither changed nor deleted.
func TestDeliveryPickLinesAsOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	for name, change := range map[string]string{
		"changed": `UPDATE shipping.outbound_delivery_pick_line SET quantity = 1 WHERE outbound_delivery_id = $1`,
		"deleted": `DELETE FROM shipping.outbound_delivery_pick_line WHERE outbound_delivery_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", s.tenant.String()); err != nil {
				t.Fatal(err)
			}
			if err := all(tx, append(s.made(), step(deliveryPickLine, s.tenant, s.delivery, 1, 1, 1, "2", uuid.New(), "B1"))...); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, change, s.delivery), "insert-only")
		})
	}
}

// TestDeliveryPickLinesDownRefused: 000639's down migration refuses to
// drop pick lines (06 §6.4: a down migration loses no data), reading
// every tenant's rows.
func TestDeliveryPickLinesDownRefused(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	// The line is written with the triggers and foreign keys off (its item
	// would be a fixture's), as the guard reads the table alone.
	if err := all(tx, step(`SET LOCAL session_replication_role = replica`),
		step(deliveryPickLine, id(), id(), 1, 1, 1, "1", id(), "B1"),
		step(`SET LOCAL session_replication_role = origin`), step(`SAVEPOINT migrator`)); err != nil {
		t.Fatal(err)
	}
	down := migrationNamed(t, "000639_delivery_pick_lines").Down
	// A migrating role held to row-level security fails the guard rather
	// than finding no rows (row_security = off).
	if err := asMigrator(tx); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "row-level security")
	if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "picks name batches")
}
