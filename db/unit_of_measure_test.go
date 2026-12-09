package db

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A tenant's own units of measure (V336, migration
// 000584_tenant_units_of_measure; ADR-0082 As built V336): a unit of the
// standard list's form that no standard unit has, named, of a dimension
// or none, with its decimals and its UN/ECE code; every column that named
// a standard unit by a foreign key names one of the tenant's own too, by
// a trigger raising under the foreign key's name; a unit named anywhere is not
// removed; its code, dimension and decimals never change.

const unitSQL = `INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, dimension, decimals, external_code, created_by, updated_by)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $1, $1)`

// unit is the insert of a tenant's unit with the code, of no dimension,
// without decimals and with the external code CT.
func unit(tenant uuid.UUID, code string) stmt {
	return step(unitSQL, tenant, id(), code, "Carton of 12", nil, 0, "CT")
}

// materialIn is the insert of a material of the tenant kept in base.
func materialIn(tenant, material uuid.UUID, base string) stmt {
	return step(`INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group,
		status, created_by, updated_by) VALUES ($1, $2, $3, $1, 'Bracket', $4, 'trading_good', 'B', 'active', $1, $1)`,
		tenant, material, "MA"+material.String()[24:], base)
}

// TestTenantUnitRules: what the database refuses of a tenant's unit, as
// the application role and, for the trigger's rule, as the owner.
func TestTenantUnitRules(t *testing.T) {
	need(t)
	tenant := id()
	mustApp(t, tenant, func(tx pgx.Tx) error { return all(tx, unit(tenant, "CT12")) })
	insert := func(code, name string, dimension any, decimals int, external any) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, unitSQL, tenant, id(), code, name, dimension, decimals, external)
		}
	}
	set := func(sql string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error { return exec(tx, sql+` WHERE code = 'CT12'`) }
	}
	for name, c := range map[string]struct {
		do      func(tx pgx.Tx) error
		want    string
		trigger bool
	}{
		"a code in small letters":    {insert("ct6", "Carton", nil, 0, nil), "unit_of_measure_code_check", false},
		"a code of seven characters": {insert("CARTON6", "Carton", nil, 0, nil), "unit_of_measure_code_check", false},
		"a blank name":               {insert("CT6", "  ", nil, 0, nil), "unit_of_measure_name_check", false},
		"a name of 61 characters":    {insert("CT6", strings.Repeat("n", 61), nil, 0, nil), "unit_of_measure_name_check", false},
		"an unknown dimension":       {insert("CT6", "Carton", "weight", 0, nil), "unit_of_measure_dimension_check", false},
		"seven decimals":             {insert("CT6", "Carton", nil, 7, nil), "unit_of_measure_decimals_check", false},
		"negative decimals":          {insert("CT6", "Carton", nil, -1, nil), "unit_of_measure_decimals_check", false},
		"an external code of one":    {insert("CT6", "Carton", nil, 0, "C"), "unit_of_measure_external_code_check", false},
		"an external code in small":  {insert("CT6", "Carton", nil, 0, "ct"), "unit_of_measure_external_code_check", false},
		"a code twice":               {insert("CT12", "Carton", nil, 0, nil), "unit_of_measure_code_once", false},
		"a standard unit's code":     {insert("EA", "Each", "count", 0, nil), "is a standard unit of measure", true},
		"retired by no one":          {set(`UPDATE materials.unit_of_measure SET retired_at = now()`), "unit_of_measure_retired_check", false},
		"removed by no one":          {set(`UPDATE materials.unit_of_measure SET removed_at = now()`), "unit_of_measure_removed_check", false},
		"its code changed":           {set(`UPDATE materials.unit_of_measure SET code = 'CT13'`), "permission denied", false},
		"its dimension changed":      {set(`UPDATE materials.unit_of_measure SET dimension = 'count'`), "permission denied", false},
		"its decimals changed":       {set(`UPDATE materials.unit_of_measure SET decimals = 2`), "permission denied", false},
		"deleted":                    {set(`DELETE FROM materials.unit_of_measure`), "permission denied", false},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, asApp(t, tenant, c.do), c.want)
			if c.trigger {
				failsWith(t, asApp(t, tenant, asOwner(c.do)), c.want)
			}
		})
	}
	mustApp(t, tenant, set(`UPDATE materials.unit_of_measure SET name = 'Carton', external_code = NULL, retired_at = now(), retired_by = tenant_id,
		version = version + 1`))
}

// TestTenantUnitNamed: a column that named a standard unit by its foreign
// key names the tenant's own units too, retired ones included, but not
// another tenant's, a removed one or an unknown code, as the application
// role and as the owner; a unit named anywhere is not removed, an unused
// one is. Measures take a tenant's unit of their kind only.
func TestTenantUnitNamed(t *testing.T) {
	need(t)
	tenant, other := id(), id()
	mustApp(t, tenant, func(tx pgx.Tx) error {
		return all(tx, unit(tenant, "CT12"), unit(tenant, "BG"), step(unitSQL, tenant, id(), "LB", "Pound", "mass", 3, "LBR"),
			materialIn(tenant, id(), "CT12"),
			step(`UPDATE materials.unit_of_measure SET retired_at = now(), retired_by = tenant_id WHERE code = 'CT12'`))
	})
	mustApp(t, other, func(tx pgx.Tx) error { return all(tx, unit(other, "PAL")) })
	for name, c := range map[string]struct {
		tenant uuid.UUID
		unit   string
		want   string // "": accepted
	}{
		"a standard unit":         {tenant, "EA", ""},
		"the tenant's retired":    {tenant, "CT12", ""},
		"another tenant's":        {tenant, "PAL", "is not a unit of the tenant"},
		"an unknown code":         {tenant, "ZZ", "is not a unit of the tenant"},
		"the tenant's, elsewhere": {other, "CT12", "is not a unit of the tenant"},
	} {
		t.Run(name, func(t *testing.T) {
			do := func(tx pgx.Tx) error { return all(tx, materialIn(c.tenant, id(), c.unit)) }
			for _, role := range []string{"app", "owner"} {
				if role == "owner" {
					do = asOwner(do)
				}
				err := asApp(t, c.tenant, do)
				if c.want == "" && err != nil {
					t.Errorf("as %s: got %v, want it accepted", role, err)
				}
				if c.want != "" {
					failsWith(t, err, c.want)
				}
			}
		})
	}
	remove := func(code string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `UPDATE materials.unit_of_measure SET removed_at = now(), removed_by = tenant_id WHERE code = $1`, code)
		}
	}
	failsWith(t, asApp(t, tenant, remove("CT12")), "unit of measure CT12 is in use")
	// The definer function answers for the session's tenant only: asked
	// about another tenant's unit it refuses, rather than answer "not in
	// use" from rows its row-level security hides.
	failsWith(t, asApp(t, other, func(tx pgx.Tx) error { return exec(tx, `SELECT materials.unit_in_use($1, 'CT12')`, tenant) }),
		"for the session's tenant only")
	mustApp(t, tenant, remove("BG"))
	failsWith(t, asApp(t, tenant, func(tx pgx.Tx) error { return all(tx, materialIn(tenant, id(), "BG")) }), "is not a unit of the tenant")
	material := id()
	measure := func(unit string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO materials.unit_measure (tenant_id, material_id, uom_code, gross_weight, weight_uom, created_by)
				VALUES ($1, $2, 'EA', 2.5, $3, $1)`, tenant, material, unit)
		}
	}
	mustApp(t, tenant, func(tx pgx.Tx) error { return all(tx, materialIn(tenant, material, "EA")) })
	failsWith(t, asApp(t, tenant, measure("CT12")), "a weight is in a unit of mass")
	mustApp(t, tenant, measure("LB"))
}

// asAdmin runs fn in a rolled-back transaction as the connecting
// superuser, bound by no grant or row-level security, as a migration runs,
// with the tenant set when one is given.
func asAdmin(t *testing.T, tenant uuid.UUID, fn func(tx pgx.Tx) error) error {
	t.Helper()
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // the test reads only the outcome; nothing is kept
	if tenant != uuid.Nil {
		if err := exec(tx, `SELECT set_config('app.tenant_id', $1, true)`, tenant.String()); err != nil {
			t.Fatal(err)
		}
	}
	return fn(tx)
}

// TestTenantUnitReferencedSide: what a foreign key's referenced side
// refused, the triggers refuse for every role, the owner and a migration
// included: a tenant's unit named anywhere is not deleted, its code,
// tenant, dimension and decimals never change, a removed one changes no
// more; a standard unit is never deleted or recoded, and one added takes
// no tenant's code. A row naming a unit does not move to another tenant.
// The in-use check refuses without the unit's tenant in the session, and
// outside READ COMMITTED, where its snapshot could miss a new row.
func TestTenantUnitReferencedSide(t *testing.T) {
	need(t)
	tenant, material := id(), id()
	mustApp(t, tenant, func(tx pgx.Tx) error {
		return all(tx, unit(tenant, "CT12"), unit(tenant, "BG"), materialIn(tenant, material, "CT12"),
			unit(tenant, "GONE"), step(`UPDATE materials.unit_of_measure SET removed_at = now(), removed_by = tenant_id WHERE code = 'GONE'`))
	})
	sql := func(q string) func(tx pgx.Tx) error { return func(tx pgx.Tx) error { return exec(tx, q) } }
	unitSet := func(set, code string) func(tx pgx.Tx) error {
		return sql(`UPDATE materials.unit_of_measure SET ` + set + ` WHERE code = '` + code + `' AND tenant_id = '` + tenant.String() + `'`)
	}
	unitDelete := func(code string) func(tx pgx.Tx) error {
		return sql(`DELETE FROM materials.unit_of_measure WHERE code = '` + code + `' AND tenant_id = '` + tenant.String() + `'`)
	}
	for name, c := range map[string]struct {
		tenant uuid.UUID // uuid.Nil: none set
		do     func(tx pgx.Tx) error
		want   string // "": accepted
	}{
		"a unit in use deleted":        {tenant, unitDelete("CT12"), "unit of measure CT12 is in use"},
		"a unit unused deleted":        {tenant, unitDelete("BG"), ""},
		"deleted without the tenant":   {uuid.Nil, unitDelete("BG"), "for the session's tenant only"},
		"removed without the tenant":   {uuid.Nil, unitSet(`removed_at = now(), removed_by = tenant_id`, "CT12"), "for the session's tenant only"},
		"its code changed":             {tenant, unitSet(`code = 'CT13'`, "CT12"), "stay as created"},
		"its tenant changed":           {tenant, unitSet(`tenant_id = gen_random_uuid()`, "CT12"), "stay as created"},
		"its dimension changed":        {tenant, unitSet(`dimension = 'count'`, "CT12"), "stay as created"},
		"its decimals changed":         {tenant, unitSet(`decimals = 2`, "CT12"), "stay as created"},
		"a removed unit changed":       {tenant, unitSet(`name = 'Gone'`, "GONE"), "a removed unit changes no more"},
		"its name changed":             {tenant, unitSet(`name = 'Carton'`, "CT12"), ""},
		"a standard unit deleted":      {uuid.Nil, sql(`DELETE FROM ref.unit_of_measure WHERE code = 'EA'`), "is not deleted or recoded"},
		"a standard unit recoded":      {uuid.Nil, sql(`UPDATE ref.unit_of_measure SET code = 'EA2' WHERE code = 'EA'`), "is not deleted or recoded"},
		"a standard unit of BG added":  {uuid.Nil, sql(`INSERT INTO ref.unit_of_measure (code, name, dimension) VALUES ('BG', 'Bag', 'count')`), "a unit of a tenant's own"},
		"the standard units truncated": {uuid.Nil, sql(`TRUNCATE ref.unit_of_measure CASCADE`), "is not truncated"},
		"the tenants' units truncated": {uuid.Nil, sql(`TRUNCATE materials.unit_of_measure`), "is not truncated"},
		"a standard unit of ZZ9 added": {uuid.Nil, sql(`INSERT INTO ref.unit_of_measure (code, name, dimension) VALUES ('ZZ9', 'Test', 'count')`), ""},
		"a row moved to a tenant without the unit": {uuid.Nil, func(tx pgx.Tx) error {
			other := id()
			return all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, other.String()),
				step(`UPDATE materials.material SET tenant_id = $1, version = version + 1 WHERE id = $2`, other, material))
		}, "is not a unit of the tenant"},
	} {
		t.Run(name, func(t *testing.T) {
			err := asAdmin(t, c.tenant, c.do)
			if c.want == "" {
				if err != nil {
					t.Errorf("got %v, want it accepted", err)
				}
				return
			}
			failsWith(t, err, c.want)
		})
	}
	t.Run("removed at repeatable read", func(t *testing.T) {
		failsWith(t, asAdmin(t, uuid.Nil, func(tx pgx.Tx) error {
			if err := all(tx, step(`SET TRANSACTION ISOLATION LEVEL REPEATABLE READ`), step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String())); err != nil {
				return err
			}
			return unitSet(`removed_at = now(), removed_by = tenant_id`, "BG")(tx)
		}), "at READ COMMITTED only")
	})
	t.Run("the owner deletes a unit in use", func(t *testing.T) {
		failsWith(t, asApp(t, tenant, asOwner(unitDelete("CT12"))), "unit of measure CT12 is in use")
	})
}

// TestTenantUnitErased: the tenant's erasure deletes its units after the
// rows naming them, as it did a row referenced by a foreign key (the
// unit's delete raises foreign_key_violation, which erase_tenant retries).
func TestTenantUnitErased(t *testing.T) {
	need(t)
	tenant := id()
	mustApp(t, tenant, func(tx pgx.Tx) error { return all(tx, unit(tenant, "CT12"), materialIn(tenant, id(), "CT12")) })
	var counts map[string]int64
	if err := testDB.QueryRow(context.Background(), `SELECT platform.erase_tenant($1)`, tenant).Scan(&counts); err != nil {
		t.Fatal(err)
	}
	if got := counts["materials.unit_of_measure"]; got != 1 {
		t.Errorf("the tenant's units erased: got %d, want 1 (counts %v)", got, counts)
	}
}

// TestTenantUnitColumnsGuarded (the rule a future migration meets): every
// text column naming a unit of measure (named *uom*, *unit* or
// *unit_code*) in a table of a tenant carries materials.unit_known, unless
// it is listed here with what holds it instead; a column without either
// fails here, so its author adds the trigger (as 000584's loop made them).
func TestTenantUnitColumnsGuarded(t *testing.T) {
	need(t)
	heldElsewhere := map[string]string{
		"mrp.sop_plan_split.uom_code": "sop_plan_split_line_fkey to mrp.sop_plan_line, whose uom_code is guarded",
	}
	rows, _ := testDB.Query(context.Background(), `SELECT n.nspname || '.' || c.relname || '.' || a.attname
		FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition AND a.attnum > 0 AND NOT a.attisdropped AND a.atttypid = 'text'::regtype
		  AND (a.attname ~ '(^|_)uom($|_)' OR a.attname ~ '(^|_)unit(_code)?$')
		  AND EXISTS (SELECT FROM pg_attribute t WHERE t.attrelid = c.oid AND t.attname = 'tenant_id' AND NOT t.attisdropped)
		  AND c.oid <> 'materials.unit_of_measure'::regclass
		  AND NOT EXISTS (SELECT FROM pg_trigger tr WHERE tr.tgrelid = c.oid AND tr.tgfoid = 'materials.unit_known'::regproc
		    AND (string_to_array(encode(tr.tgargs, 'escape'), '\000'))[2] = a.attname)
		ORDER BY 1`)
	bare, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, col := range bare {
		if heldElsewhere[col] == "" {
			t.Errorf("%s names a unit of measure without materials.unit_known: got neither the trigger nor a listed reason, want the trigger", col)
		}
	}
}

// TestTenantUnitDownRestoresForeignKeys (000584's down): the foreign keys
// to ref.unit_of_measure come back exactly as they were before the up, by
// table, name and definition (actions, match), deferrability and
// validity, the partitions' included.
func TestTenantUnitDownRestoresForeignKeys(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := context.Background()
	ms := Migrations()
	n := slices.IndexFunc(ms, func(m Migration) bool { return m.Name == "000584_tenant_units_of_measure" })
	if _, err := migrate(ctx, conn, ms[:n]); err != nil {
		t.Fatal(err)
	}
	foreignKeys := func() []string {
		rows, _ := conn.Query(ctx, `SELECT format('%s %s %s deferrable=%s deferred=%s valid=%s', conrelid::regclass, conname, pg_get_constraintdef(oid),
			condeferrable, condeferred, convalidated) FROM pg_constraint WHERE contype = 'f' AND confrelid = 'ref.unit_of_measure'::regclass ORDER BY 1`)
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := foreignKeys()
	for _, sql := range []string{ms[n].Up, ms[n].Down} {
		if _, err := conn.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if after := foreignKeys(); !slices.Equal(after, before) {
		t.Errorf("the foreign keys to the standard units after the down: got %v, want %v", after, before)
	}
}

// TestTenantUnitTriggers: no foreign key references the standard units any
// more, every one that did is a trigger on its column named RI_ and its
// name, a partitioned table's on each of its partitions too (journal
// lines'), and the units in use are read from those triggers.
func TestTenantUnitTriggers(t *testing.T) {
	need(t)
	ctx := context.Background()
	var fks int
	if err := testDB.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE contype = 'f' AND confrelid = 'ref.unit_of_measure'::regclass`).Scan(&fks); err != nil {
		t.Fatal(err)
	}
	if fks != 0 {
		t.Errorf("foreign keys to ref.unit_of_measure: got %d, want none (a column naming a unit takes materials.unit_known)", fks)
	}
	rows, _ := testDB.Query(ctx, `SELECT tr.tgname FROM pg_trigger tr JOIN pg_class c ON c.oid = tr.tgrelid
		WHERE tr.tgfoid = 'materials.unit_known'::regproc AND NOT c.relispartition ORDER BY tr.tgname`)
	// Each trigger is RI_ and its foreign key's name.
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	var bare int
	if err := testDB.QueryRow(ctx, `SELECT count(*) FROM pg_inherits i JOIN pg_trigger p ON p.tgrelid = i.inhparent AND p.tgfoid = 'materials.unit_known'::regproc
		WHERE NOT EXISTS (SELECT FROM pg_trigger c WHERE c.tgrelid = i.inhrelid AND c.tgparentid = p.oid)`).Scan(&bare); err != nil {
		t.Fatal(err)
	}
	if bare != 0 {
		t.Errorf("partitions without their parent's unit trigger (journal lines'): got %d, want none", bare)
	}
	for _, want := range []string{"RI_journal_line_uom_code_fkey", "RI_material_base_uom_code_fkey", "RI_movement_entry_uom_code_fkey",
		"RI_purchase_order_item_uom_code_fkey", "RI_statistical_key_figure_unit", "RI_unit_measure_weight_uom_fkey"} {
		if !strings.Contains(strings.Join(names, " "), want) {
			t.Errorf("the units' triggers: got %v, want %s among them", names, want)
		}
	}
}

// TestTenantUnitRevert (000584's down): the revert is refused while a
// tenant has a unit of its own, which the foreign keys it restores would
// not accept.
func TestTenantUnitRevert(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000584_tenant_units_of_measure").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // the test only reads the refusal; nothing is kept
	if err := all(tx, unit(id(), "CT12")); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "000584 is not reverted")
}

// appTx begins a transaction as the application role for the tenant on
// a connection of its own (testDB is one connection), rolled back and
// closed when the test ends unless committed.
func appTx(t *testing.T, tenant uuid.UUID) pgx.Tx {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.ConnectConfig(ctx, testDB.Config())
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = tx.Rollback(ctx) // a no-op once committed; nothing else is kept
		_ = conn.Close(ctx)  // the test is over; closing loses nothing
	})
	if err := all(tx, step(`SET LOCAL ROLE erp_app`), step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String())); err != nil {
		t.Fatal(err)
	}
	return tx
}

// waitBehind polls until a session running a statement marked with marker
// waits on a lock; done reports the waiter's end, which must not come
// first.
func waitBehind(t *testing.T, marker string, done <-chan error) {
	t.Helper()
	c := connectAdmin(t)
	deadline := time.After(30 * time.Second)
	for {
		var waiting bool
		if err := c.QueryRow(context.Background(), `SELECT EXISTS (SELECT FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%' || $1 || '%' AND pid <> pg_backend_pid())`, marker).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		select {
		case err := <-done:
			t.Fatalf("the statement marked %s ended without waiting on a lock: %v", marker, err)
		case <-deadline:
			t.Fatalf("no statement marked %s waited on a lock", marker)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// TestTenantUnitRemovalRaces: a removal and a row naming the unit written
// at once, in either order. A row written first holds the unit FOR SHARE,
// so the removal waits for it and then finds the unit in use; a removal
// first holds the unit's row, so the row naming it waits and then finds
// it removed. Either way no row names a removed unit. And a row naming a
// standard unit waits behind a transaction locking the unit, as it did
// behind the foreign key (integration's TestMaterialLoadAndRequestDoNotDeadlock
// forces its interleaving so).
func TestTenantUnitRemovalRaces(t *testing.T) {
	need(t)
	for name, c := range map[string]struct {
		removeFirst bool
		want        string
	}{
		"the row first":     {false, "unit of measure CT12 is in use"},
		"the removal first": {true, "is not a unit of the tenant"},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := id()
			mustApp(t, tenant, func(tx pgx.Tx) error { return all(tx, unit(tenant, "CT12")) })
			marker := "race_" + strings.ReplaceAll(uuid.NewString(), "-", "")
			remove := step(`UPDATE materials.unit_of_measure SET removed_at = now(), removed_by = tenant_id WHERE code = 'CT12' /* ` + marker + ` */`)
			material := materialIn(tenant, id(), "CT12")
			material.sql += ` /* ` + marker + ` */`
			first, second := material, remove
			if c.removeFirst {
				first, second = remove, material
			}
			holder := appTx(t, tenant)
			if err := all(holder, first); err != nil {
				t.Fatal(err)
			}
			waiter := appTx(t, tenant)
			done := make(chan error, 1)
			go func() {
				tx := waiter
				err := all(tx, second)
				if err == nil {
					err = tx.Commit(context.Background())
				}
				done <- err
			}()
			waitBehind(t, marker, done)
			if err := holder.Commit(context.Background()); err != nil {
				t.Fatal(err)
			}
			failsWith(t, <-done, c.want)
		})
	}
	// A standard unit is held FOR KEY SHARE, as the foreign key held it: a
	// row naming it waits behind a transaction locking the unit's row.
	t.Run("a standard unit locked", func(t *testing.T) {
		tenant := id()
		marker := "race_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		holder := appTx(t, tenant)
		if err := all(holder, step(`RESET ROLE`), step(`SELECT FROM ref.unit_of_measure WHERE code = 'EA' FOR UPDATE`)); err != nil {
			t.Fatal(err)
		}
		material := materialIn(tenant, id(), "EA")
		material.sql += ` /* ` + marker + ` */`
		waiter := appTx(t, tenant)
		done := make(chan error, 1)
		go func() {
			err := all(waiter, material)
			if err == nil {
				err = waiter.Commit(context.Background())
			}
			done <- err
		}()
		waitBehind(t, marker, done)
		if err := holder.Rollback(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Errorf("the row naming the standard unit: got %v, want it written once the lock is let go", err)
		}
	})
}
