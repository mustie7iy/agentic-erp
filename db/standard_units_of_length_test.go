package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Centimetres and millimetres as standard units of length (V329,
// migration 000665_standard_units_of_length; ADR-0082 As built V329):
// both are on the list every tenant names, of dimension length; the down
// refuses while a row names either rather than leave it naming a unit the
// list no longer has (06 §6.4), reading every tenant's rows, and reverts
// on a database naming neither; the up refuses a tenant's own unit under
// either code rather than give two units one code.

// TestStandardUnitsOfLength (000665): the two units as the up leaves them.
func TestStandardUnitsOfLength(t *testing.T) {
	need(t)
	for code, name := range map[string]string{"CM": "Centimetre", "MM": "Millimetre"} {
		t.Run(code, func(t *testing.T) {
			var gotName, gotDimension string
			if err := testDB.QueryRow(context.Background(), `SELECT name, dimension FROM ref.unit_of_measure WHERE code = $1`, code).
				Scan(&gotName, &gotDimension); err != nil {
				t.Fatal(err)
			}
			if gotName != name {
				t.Errorf("name: got %s, want %s", gotName, name)
			}
			if gotDimension != "length" {
				t.Errorf("dimension: got %s, want length", gotDimension)
			}
		})
	}
}

// TestStandardUnitsOfLengthDownRefused (000665): a material kept in
// centimetres or in millimetres refuses the down, as the owner and, on
// row-level security, as a migrating role held to it.
func TestStandardUnitsOfLengthDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000665_standard_units_of_length").Down
	for _, code := range []string{"CM", "MM"} {
		t.Run(code, func(t *testing.T) {
			tenant := id()
			downRefused(t, down, tenant, []stmt{materialIn(tenant, id(), code)}, "names a unit CM or MM; 000665 is not reverted")
		})
	}
}

// revertedUnitsOfLength runs t's checks in a transaction holding 000665's
// down, which is rolled back after them: nothing is kept.
func revertedUnitsOfLength(t *testing.T, check func(t *testing.T, tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // the test reads what the down leaves; nothing is kept
	if err := exec(tx, migrationNamed(t, "000665_standard_units_of_length").Down); err != nil {
		t.Fatal(err)
	}
	check(t, tx)
}

// TestStandardUnitsOfLengthRevert (000665): on a database naming neither
// unit the down takes both off the list and puts the standard units'
// guard back on, which it set aside for its own delete.
func TestStandardUnitsOfLengthRevert(t *testing.T) {
	need(t)
	t.Run("both units gone", func(t *testing.T) {
		revertedUnitsOfLength(t, func(t *testing.T, tx pgx.Tx) {
			t.Helper()
			var left int
			if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM ref.unit_of_measure WHERE code IN ('CM', 'MM')`).Scan(&left); err != nil {
				t.Fatal(err)
			}
			if left != 0 {
				t.Errorf("units CM and MM left: got %d, want 0", left)
			}
		})
	})
	t.Run("the guard back on", func(t *testing.T) {
		revertedUnitsOfLength(t, func(t *testing.T, tx pgx.Tx) {
			t.Helper()
			// Any standard unit would do: KWH is one no other test deletes.
			failsWith(t, exec(tx, `DELETE FROM ref.unit_of_measure WHERE code = 'KWH'`), "is not deleted or recoded")
		})
	})
}

// TestStandardUnitsOfLengthUpRefused (000665): after the down a tenant may
// make a unit of its own under either code, which refuses the up again,
// naming the code, rather than give two units one code.
func TestStandardUnitsOfLengthUpRefused(t *testing.T) {
	need(t)
	revertedUnitsOfLength(t, func(t *testing.T, tx pgx.Tx) {
		t.Helper()
		if err := all(tx, unit(id(), "MM")); err != nil {
			t.Fatal(err)
		}
		failsWith(t, exec(tx, migrationNamed(t, "000665_standard_units_of_length").Up), "unit MM is a unit of a tenant's own")
	})
}
