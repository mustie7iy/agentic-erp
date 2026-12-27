package db

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// listening returns a second connection to conn's database that hands
// the server's notices and warnings to on, closed with the test.
func listening(t *testing.T, conn *pgx.Conn, on func(*pgconn.Notice)) *pgx.Conn {
	t.Helper()
	ctx := context.Background()
	cfg := conn.Config().Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { on(n) }
	heard, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = heard.Close(ctx) }) // the database's drop forces it off anyway
	return heard
}

// Centimetres and millimetres as standard units of length (V329,
// migration 000665_standard_units_of_length; ADR-0082 As built V329):
// both are on the list every tenant names, of dimension length; the down
// refuses while a row names either rather than leave it naming a unit the
// list no longer has (06 §6.4), reading every tenant's rows, and reverts
// on a database naming neither; the up adopts a tenant's own unit under
// either code that is as the standard one (dimension length, six
// decimals) and refuses one that differs (product owner, 2026-12-25).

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
// down, which is rolled back after them: nothing is kept. Row-level
// security, which the down sets aside for its transaction, is back on
// for the checks, as in the transactions after a migration's.
func revertedUnitsOfLength(t *testing.T, check func(t *testing.T, tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // the test reads what the down leaves; nothing is kept
	if err := all(tx, step(migrationNamed(t, "000665_standard_units_of_length").Down), rowSecurityOn); err != nil {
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

// rowSecurityOn puts row-level security back on in a transaction that ran
// a migration of 000665, which sets it aside for its own transaction.
var rowSecurityOn = step(`SET LOCAL row_security = on`)

// lengthUnit is the insert of a tenant's own unit under code as the
// standard unit of length is (dimension length, six decimals), named and
// coded outside as the tenant chose.
func lengthUnit(tenant uuid.UUID, code string) stmt {
	return step(unitSQL, tenant, id(), code, "Zentimeter", "length", 6, "CMT")
}

// removed marks the tenant's units removed, in its session: the removal
// reads what names a unit for the session's tenant alone.
func removed(tenant uuid.UUID) []stmt {
	return []stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()),
		step(`UPDATE materials.unit_of_measure SET removed_at = now(), removed_by = tenant_id WHERE tenant_id = $1`, tenant),
		step(`SELECT set_config('app.tenant_id', '', true)`)}
}

// ownUnits counts the tenants' own units of the code, removed ones too.
func ownUnits(t *testing.T, tx pgx.Tx, code string) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM materials.unit_of_measure WHERE code = $1`, code).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// standardUnits counts the standard units of the code.
func standardUnits(t *testing.T, tx pgx.Tx, code string) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM ref.unit_of_measure WHERE code = $1`, code).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// adopted asserts the up left the code as a standard unit alone.
func adopted(t *testing.T, tx pgx.Tx, code string) {
	t.Helper()
	if got := ownUnits(t, tx, code); got != 0 {
		t.Errorf("tenants' own units %s after the up: got %d, want 0", code, got)
	}
	if got := standardUnits(t, tx, code); got != 1 {
		t.Errorf("standard units %s after the up: got %d, want 1", code, got)
	}
}

// TestStandardUnitsOfLengthAdopted (000665, amended by the product
// owner's decision of 2026-12-25): after the down a tenant makes a unit
// of its own under either code; one of dimension length and six decimals
// is adopted by the up whatever its name, its external code and whether
// it is retired, and a removed one is deleted whatever it was.
func TestStandardUnitsOfLengthAdopted(t *testing.T) {
	need(t)
	up := migrationNamed(t, "000665_standard_units_of_length").Up
	tenant := id()
	for name, c := range map[string]struct {
		code string
		rows []stmt
	}{
		"CM under another name and external code": {"CM", []stmt{lengthUnit(tenant, "CM")}},
		"MM under another name and external code": {"MM", []stmt{lengthUnit(tenant, "MM")}},
		"CM named as the standard unit, no external code": {"CM",
			[]stmt{step(unitSQL, tenant, id(), "CM", "Centimetre", "length", 6, nil)}},
		"a retired MM": {"MM", []stmt{lengthUnit(tenant, "MM"),
			step(`UPDATE materials.unit_of_measure SET retired_at = now(), retired_by = tenant_id WHERE tenant_id = $1`, tenant)}},
		"two tenants' CM": {"CM", []stmt{lengthUnit(tenant, "CM"), lengthUnit(id(), "CM")}},
		"a removed CM of another dimension and decimals": {"CM", append([]stmt{step(unitSQL, tenant, id(), "CM", "Carton", "count", 0, nil)}, removed(tenant)...)},
		"a removed MM as the standard one":               {"MM", append([]stmt{lengthUnit(tenant, "MM")}, removed(tenant)...)},
	} {
		t.Run(name, func(t *testing.T) {
			revertedUnitsOfLength(t, func(t *testing.T, tx pgx.Tx) {
				t.Helper()
				if err := all(tx, append(c.rows, step(up))...); err != nil {
					t.Fatal(err)
				}
				adopted(t, tx, c.code)
			})
		})
	}
}

// TestStandardUnitsOfLengthAdoptedInUse (000665): a material kept in the
// tenant's own centimetre, with millimetres as an alternative unit and
// its measures in both, keeps every row as it was through the adoption
// (units are named by code); the rows then name the standard units, which
// the application role reads once each, and a row written after names
// them too. The guard set aside for the delete is back on.
func TestStandardUnitsOfLengthAdoptedInUse(t *testing.T) {
	need(t)
	up := migrationNamed(t, "000665_standard_units_of_length").Up
	revertedUnitsOfLength(t, func(t *testing.T, tx pgx.Tx) {
		t.Helper()
		ctx := context.Background()
		tenant, material := id(), id()
		const named = `SELECT (SELECT count(*) FROM materials.material WHERE tenant_id = $1 AND base_uom_code = 'CM'),
			(SELECT count(*) FROM materials.unit_conversion WHERE tenant_id = $1 AND uom_code = 'MM' AND numerator = 1 AND denominator = 10),
			(SELECT count(*) FROM materials.unit_measure WHERE tenant_id = $1 AND uom_code = 'MM' AND dimension_uom = 'CM' AND length = 2)`
		// The rows are written in the tenant's session, where their triggers read its units.
		if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()),
			lengthUnit(tenant, "CM"), lengthUnit(tenant, "MM"), materialIn(tenant, material, "CM"),
			step(`INSERT INTO materials.unit_conversion (tenant_id, material_id, uom_code, numerator, denominator, created_by)
				VALUES ($1, $2, 'MM', 1, 10, $1)`, tenant, material),
			step(`INSERT INTO materials.unit_measure (tenant_id, material_id, uom_code, length, width, height, dimension_uom, created_by)
				VALUES ($1, $2, 'MM', 2, 1, 1, 'CM', $1)`, tenant, material),
			step(`SELECT set_config('app.tenant_id', '', true)`), step(up), rowSecurityOn); err != nil {
			t.Fatal(err)
		}
		adopted(t, tx, "CM")
		adopted(t, tx, "MM")
		var materials, conversions, measures int
		if err := tx.QueryRow(ctx, named, tenant).Scan(&materials, &conversions, &measures); err != nil {
			t.Fatal(err)
		}
		if materials != 1 || conversions != 1 || measures != 1 {
			t.Errorf("rows naming the units after the up (material, conversion, measures): got %d, %d, %d, want 1, 1, 1", materials, conversions, measures)
		}
		t.Run("a row written after names the standard unit", func(t *testing.T) {
			if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()), materialIn(tenant, id(), "MM")); err != nil {
				t.Errorf("a material kept in MM after the up: got %v, want it written", err)
			}
		})
		t.Run("the guard back on", func(t *testing.T) {
			if err := all(tx, unit(tenant, "CT12"), step(`SAVEPOINT guard`)); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, `UPDATE materials.unit_of_measure SET decimals = 3 WHERE tenant_id = $1`, tenant), "stay as created")
			if err := exec(tx, `ROLLBACK TO SAVEPOINT guard`); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("read once each, as standard units", func(t *testing.T) {
			if err := all(tx, step(`SET LOCAL ROLE erp_app`), step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String())); err != nil {
				t.Fatal(err)
			}
			var units, standard int
			if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE standard) FROM ref.unit_of_measure_all WHERE code IN ('CM', 'MM')`).
				Scan(&units, &standard); err != nil {
				t.Fatal(err)
			}
			if units != 2 || standard != 2 {
				t.Errorf("units CM and MM the tenant reads (all, standard): got %d, %d, want 2, 2", units, standard)
			}
		})
	})
}

// TestStandardUnitsOfLengthUpRefused (000665): a tenant's own unit under
// either code that differs from the standard one, in its dimension or its
// decimals, retired or not, refuses the up, naming the tenant, the code
// and the difference, every such unit at once, and what the operator
// does (in the message: the migrator shows no hint).
func TestStandardUnitsOfLengthUpRefused(t *testing.T) {
	need(t)
	up := migrationNamed(t, "000665_standard_units_of_length").Up
	a, b := id(), id()
	if a.String() > b.String() {
		a, b = b, a // the message lists tenants in order
	}
	own := func(tenant uuid.UUID, code string, dimension any, decimals int) stmt {
		return step(unitSQL, tenant, id(), code, "Centimetre", dimension, decimals, nil)
	}
	for name, c := range map[string]struct {
		rows []stmt
		want string
	}{
		"another dimension": {[]stmt{own(a, "CM", "count", 6)}, "tenant " + a.String() + "'s unit CM (of dimension count, not length); 000665 is not applied"},
		"no dimension":      {[]stmt{own(a, "MM", nil, 6)}, "tenant " + a.String() + "'s unit MM (of dimension none, not length); 000665 is not applied"},
		"other decimals":    {[]stmt{own(a, "CM", "length", 3)}, "tenant " + a.String() + "'s unit CM (of 3 decimals, not 6); 000665 is not applied"},
		"no decimals":       {[]stmt{own(a, "MM", "length", 0)}, "tenant " + a.String() + "'s unit MM (of 0 decimals, not 6); 000665 is not applied"},
		"a retired unit of other decimals": {[]stmt{own(a, "CM", "length", 3),
			step(`UPDATE materials.unit_of_measure SET retired_at = now(), retired_by = tenant_id WHERE tenant_id = $1`, a)},
			"tenant " + a.String() + "'s unit CM (of 3 decimals, not 6); 000665 is not applied"},
		"what the operator does, in the message": {[]stmt{own(a, "CM", "length", 3)},
			"000665 is not applied. Settle each with its tenant and migrate again: a unit no row names is removed by the tenant (removeUnitOfMeasure)"},
		"both": {[]stmt{own(a, "CM", "mass", 2)},
			"a tenant's own unit differs from the standard unit of its code and is not adopted: tenant " + a.String() +
				"'s unit CM (of dimension mass, not length and of 2 decimals, not 6); 000665 is not applied"},
		"two tenants, an identical unit beside": {[]stmt{own(b, "MM", "length", 2), lengthUnit(b, "CM"), own(a, "CM", "area", 6)},
			"tenant " + a.String() + "'s unit CM (of dimension area, not length); tenant " + b.String() + "'s unit MM (of 2 decimals, not 6); 000665 is not applied"},
	} {
		t.Run(name, func(t *testing.T) {
			revertedUnitsOfLength(t, func(t *testing.T, tx pgx.Tx) {
				t.Helper()
				if err := all(tx, c.rows...); err != nil {
					t.Fatal(err)
				}
				failsWith(t, exec(tx, up), c.want)
			})
		})
	}
}

// TestStandardUnitsOfLengthUpAsMigrator (000665): a migrating role held to
// row-level security fails on that security rather than adopt or refuse
// from the rows it sees, none (06 §6.4), and at the up's own guard, in
// its DO block, before the standard rows' trigger (standard_unit_fixed,
// which fails so too) is reached.
func TestStandardUnitsOfLengthUpAsMigrator(t *testing.T) {
	need(t)
	revertedUnitsOfLength(t, func(t *testing.T, tx pgx.Tx) {
		t.Helper()
		if err := all(tx, lengthUnit(id(), "CM")); err != nil {
			t.Fatal(err)
		}
		if err := asMigrator(tx); err != nil {
			t.Fatal(err)
		}
		err := exec(tx, migrationNamed(t, "000665_standard_units_of_length").Up)
		failsWith(t, err, "row-level security")
		var pg *pgconn.PgError
		if errors.As(err, &pg) && !strings.Contains(pg.Where, "inline_code_block") { // failsWith stopped the test on any other error
			t.Errorf("where the up failed: got %q, want its own guard (inline_code_block)", pg.Where)
		}
	})
}

// TestStandardUnitsOfLengthAdoptedByTheMigrator (000665): a database that
// stopped before 000665, holding a tenant's own centimetre, migrates to
// the end through the migrator, the unit adopted and its deletion a
// warning of the server's naming the tenant and the unit (what
// PostgreSQL's log keeps); the down reverts without making the tenant's
// unit again, and the up applies again.
func TestStandardUnitsOfLengthAdoptedByTheMigrator(t *testing.T) {
	ctx := context.Background()
	var warnings []string
	conn := listening(t, emptyDatabase(t), func(n *pgconn.Notice) {
		if n.Severity == "WARNING" {
			warnings = append(warnings, n.Message)
		}
	})
	target := migrateBefore(t, conn, "000665_standard_units_of_length")
	tenant := id()
	inTenant(t, conn, tenant, func(tx pgx.Tx) error { return all(tx, lengthUnit(tenant, "CM")) })
	if _, err := Migrate(ctx, conn); err != nil {
		t.Fatalf("migrating a database holding a tenant's own CM: got %v, want it adopted", err)
	}
	counts := func(want [2]int, when string) {
		t.Helper()
		var own, standard int
		if err := conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM materials.unit_of_measure WHERE code = 'CM'),
			(SELECT count(*) FROM ref.unit_of_measure WHERE code = 'CM')`).Scan(&own, &standard); err != nil {
			t.Fatal(err)
		}
		if got := [2]int{own, standard}; got != want {
			t.Errorf("units CM %s (tenants' own, standard): got %v, want %v", when, got, want)
		}
	}
	counts([2]int{0, 1}, "after the migration")
	if want := []string{"000665: tenant " + tenant.String() + "'s own unit CM (identical, adopted) gives way to the standard unit"}; !slices.Equal(warnings, want) {
		t.Errorf("the server's warnings of the migration: got %q, want %q", warnings, want)
	}
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error { return exec(tx, target.Down) }); err != nil {
		t.Fatalf("the down with no row naming CM: got %v, want it reverted", err)
	}
	counts([2]int{0, 0}, "after the down")
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error { return exec(tx, target.Up) }); err != nil {
		t.Fatalf("the up after its down: got %v, want it applied", err)
	}
	counts([2]int{0, 1}, "after the up again")
}
