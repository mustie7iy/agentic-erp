package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// deliveryPickSerials writes a line of a pick of the scene's delivery's
// item 1 naming serial numbers.
const deliveryPickSerials = `INSERT INTO shipping.outbound_delivery_pick_line (tenant_id, outbound_delivery_id, item_no, pick_no, line_no, quantity,
	batch_id, batch_number, serial_numbers) VALUES ($1, $2, 1, 1, $3, $4::numeric, $5, $6, $7)`

// TestDeliveryPickSerials (V415; migrations 000640, 000641): a pick line
// names its batch by id and number together or neither, one to 1000
// serial numbers or none, and at least one of the two.
func TestDeliveryPickSerials(t *testing.T) {
	need(t)
	b1 := uuid.New()
	many := make([]string, 1001)
	for i := range many {
		many[i] = "S"
	}
	for _, c := range []struct {
		name   string
		batch  *uuid.UUID
		number any
		serial any
		want   string // empty: allowed
	}{
		{"serial numbers alone", nil, nil, []string{"G1", "G2"}, ""},
		{"a batch and serial numbers", &b1, "B1", []string{"V-1"}, ""},
		{"a batch id alone", &b1, nil, []string{"V-1"}, "outbound_delivery_pick_line_batch_pair"},
		{"a batch number alone", nil, "B1", []string{"V-1"}, "outbound_delivery_pick_line_batch_pair"},
		{"no serial numbers in the array", nil, nil, []string{}, "outbound_delivery_pick_line_serial_numbers"},
		{"1001 serial numbers", nil, nil, many, "outbound_delivery_pick_line_serial_numbers"},
		{"neither", nil, nil, nil, "outbound_delivery_pick_line_tracked"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error {
				return all(tx, append(s.made(), step(deliveryPickSerials, s.tenant, s.delivery, 1, "2", c.batch, c.number, c.serial))...)
			})
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestDeliveryPickSerialsDownRefused: 000640's down migration refuses to
// drop the serial numbers pick lines name (06 §6.4: a down migration
// loses no data), reading every tenant's rows.
func TestDeliveryPickSerialsDownRefused(t *testing.T) {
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
		step(deliveryPickSerials, id(), id(), 1, "1", nil, nil, []string{"G1"}),
		step(`SET LOCAL session_replication_role = origin`), step(`SAVEPOINT migrator`)); err != nil {
		t.Fatal(err)
	}
	down := migrationNamed(t, "000640_delivery_pick_serials").Down
	// A migrating role held to row-level security fails the guard rather
	// than finding no rows (row_security = off).
	if err := asMigrator(tx); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "row-level security")
	if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "picks name serial numbers")
}
