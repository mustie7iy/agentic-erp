package db

import (
	"context"
	"testing"
)

// Centimetres and millimetres as standard units of length (V329,
// migration 000601_standard_units_of_length; ADR-0082 As built V329):
// both are on the list every tenant names, of dimension length; the down
// refuses while a row names either rather than leave it naming a unit the
// list no longer has (06 §6.4), reading every tenant's rows, and reverts
// on a database naming neither; the up refuses a tenant's own unit under
// either code rather than give two units one code.

// TestStandardUnitsOfLength (000601): the two units as the up leaves them.
func TestStandardUnitsOfLength(t *testing.T) {
	need(t)
	for code, name := range map[string]string{"CM": "Centimetre", "MM": "Millimetre"} {
		t.Run(code, func(t *testing.T) {
			var gotName, gotDimension string
			if err := testDB.QueryRow(context.Background(), `SELECT name, dimension FROM ref.unit_of_measure WHERE code = $1`, code).
				Scan(&gotName, &gotDimension); err != nil {
				t.Fatal(err)
			}
			if gotName != name || gotDimension != "length" {
				t.Errorf("%s: got %s of %s, want %s of length", code, gotName, gotDimension, name)
			}
		})
	}
}

// TestStandardUnitsOfLengthDownRefused (000601): a material kept in
// centimetres or in millimetres refuses the down, as the owner and, on
// row-level security, as a migrating role held to it.
func TestStandardUnitsOfLengthDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000601_standard_units_of_length").Down
	for _, code := range []string{"CM", "MM"} {
		t.Run(code, func(t *testing.T) {
			tenant := id()
			downRefused(t, down, tenant, []stmt{materialIn(tenant, id(), code)}, "names a unit CM or MM; 000601 is not reverted")
		})
	}
}

// TestStandardUnitsOfLengthRevert (000601): on a database naming neither
// unit the down takes both off the list and the standard units' guard
// back on; a tenant may then make a unit of its own under either code,
// which refuses the up again. Nothing is kept.
func TestStandardUnitsOfLengthRevert(t *testing.T) {
	need(t)
	m := migrationNamed(t, "000601_standard_units_of_length")
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // the test reads what the down leaves; nothing is kept
	if err := exec(tx, m.Down); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM ref.unit_of_measure WHERE code IN ('CM', 'MM')`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("units CM and MM left: got %d, want 0", left)
	}
	if err := exec(tx, `SAVEPOINT guard`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, `DELETE FROM ref.unit_of_measure WHERE code = 'KWH'`), "is not deleted or recoded")
	if err := all(tx, step(`ROLLBACK TO SAVEPOINT guard`), unit(id(), "MM")); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, m.Up), "unit MM is a unit of a tenant's own")
}
