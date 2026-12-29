package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// searchColumns is one table whose pick list compares stored capitals:
// how a row is entered, what changes its description and where the
// capitals are read.
type searchColumns struct {
	name     string
	insert   string // $1 the tenant, $2 the row's id
	describe string // $1 the row's id, $2 the new description
	read     string // $1 the row's id: the two capitals
}

var searchColumnTables = []searchColumns{
	{"a material",
		`INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group,
			status, created_by, updated_by, updated_at) VALUES ($1, $2, 'ma-1', $1, 'Steel bracket', 'EA', 'trading_good', 'B', 'active', $1, $1, '2026-03-15T10:00:00Z')`,
		`UPDATE materials.material SET description = $2, version = version + 1 WHERE id = $1`,
		`SELECT number_norm, description_norm, version, updated_at = '2026-03-15T10:00:00Z' FROM materials.material WHERE id = $1`},
	{"an asset",
		`INSERT INTO assets.asset (tenant_id, id, legal_entity_id, asset_number, class_code, description, status, last_seq, created_by, updated_by, updated_at)
			VALUES ($1, $2, $1, 'ma-1', 'IT', 'Steel bracket', 'planned', 1, $1, $1, '2026-03-15T10:00:00Z')`,
		`UPDATE assets.asset SET description = $2, version = version + 1 WHERE id = $1`,
		`SELECT asset_number_norm, description_norm, version, updated_at = '2026-03-15T10:00:00Z' FROM assets.asset WHERE id = $1`},
}

// TestSearchColumnsKept (000696, 000697): the database stores a
// material's and an asset's number and description in capitals when the
// application enters one and when it changes the description.
func TestSearchColumnsKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	for _, c := range searchColumnTables {
		t.Run(c.name, func(t *testing.T) {
			tenant, row := id(), id()
			var number, description string
			var version int
			var untouched bool
			mustApp(t, tenant, func(tx pgx.Tx) error {
				if err := exec(tx, c.insert, tenant, row); err != nil {
					return err
				}
				return tx.QueryRow(ctx, c.read, row).Scan(&number, &description, &version, &untouched)
			})
			if number != "MA-1" || description != "STEEL BRACKET" {
				t.Errorf("entered: got %q and %q, want MA-1 and STEEL BRACKET", number, description)
			}
			mustApp(t, tenant, func(tx pgx.Tx) error {
				if err := exec(tx, c.describe, row, "Brass hinge"); err != nil {
					return err
				}
				return tx.QueryRow(ctx, c.read, row).Scan(&number, &description, &version, &untouched)
			})
			if number != "MA-1" || description != "BRASS HINGE" {
				t.Errorf("description changed: got %q and %q, want MA-1 and BRASS HINGE", number, description)
			}
		})
	}
}

// TestMaterialSearchColumnsBackfilled (000696): a material stored before
// the migration has its capitals after it, and the backfill moves neither
// its version nor its updated_at.
func TestMaterialSearchColumnsBackfilled(t *testing.T) {
	conn := emptyDatabase(t)
	migrateBefore(t, conn, "000696_material_search_columns")
	c := searchColumnTables[0]
	tenant, row := id(), id()
	inTenant(t, conn, tenant, func(tx pgx.Tx) error { return exec(tx, c.insert, tenant, row) })
	if _, err := Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	searchColumnsAre(t, conn, c, tenant, row, "MA-1", 1)
}

// TestAssetSearchColumnsBackfilled (000697): an asset stored before the
// migration, a cancelled one included (which nothing changes any more,
// asset_transition), has its capitals after it, and the backfill moves
// neither its version nor its updated_at.
func TestAssetSearchColumnsBackfilled(t *testing.T) {
	conn := emptyDatabase(t)
	migrateBefore(t, conn, "000697_asset_search_columns")
	c := searchColumnTables[1]
	tenant, row, cancelled := id(), id(), id()
	inTenant(t, conn, tenant, func(tx pgx.Tx) error {
		return all(tx, step(c.insert, tenant, row), step(`INSERT INTO assets.asset (tenant_id, id, legal_entity_id, asset_number, class_code,
			description, status, last_seq, created_by, updated_by) VALUES ($1, $2, $1, 'old-9', 'IT', 'Steel bracket', 'planned', 1, $1, $1)`, tenant, cancelled),
			// Cancelled as the application left it, its updated_at set past the touch trigger.
			step(`ALTER TABLE assets.asset DISABLE TRIGGER asset_touch`),
			step(`UPDATE assets.asset SET status = 'cancelled', version = 2, updated_at = '2026-03-15T10:00:00Z' WHERE id = $1`, cancelled),
			step(`ALTER TABLE assets.asset ENABLE TRIGGER asset_touch`))
	})
	if _, err := Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	searchColumnsAre(t, conn, c, tenant, row, "MA-1", 1)
	searchColumnsAre(t, conn, c, tenant, cancelled, "OLD-9", 2)
}

// searchColumnsAre checks a backfilled row: its number in capitals, its
// description's, and its version and updated_at as they were.
func searchColumnsAre(t *testing.T, conn *pgx.Conn, c searchColumns, tenant, row uuid.UUID, wantNumber string, wantVersion int) {
	t.Helper()
	var number, description string
	var version int
	var untouched bool
	inTenant(t, conn, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), c.read, row).Scan(&number, &description, &version, &untouched)
	})
	if number != wantNumber || description != "STEEL BRACKET" {
		t.Errorf("%s: got %q and %q, want %s and STEEL BRACKET", wantNumber, number, description, wantNumber)
	}
	if version != wantVersion {
		t.Errorf("%s: version: got %d, want %d", wantNumber, version, wantVersion)
	}
	if !untouched {
		t.Errorf("%s: updated_at: got it moved by the backfill, want it as it was", wantNumber)
	}
}

// itemKeyTables are the two tables whose item key's capitals the pick
// list of item keys compares a typed prefix with: how a row is entered
// ($1 the tenant, $2 the row's id) and where its key, capitals, version
// and updated_at are read.
var itemKeyTables = map[string]struct{ insert, read string }{
	"a price record": {`INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, uom_code, currency, unit_price, price_unit, valid_from, created_by)
			VALUES ($1, $2, $1, 'Widget-x 10%', 'EA', 'EUR', 100, 1, '2026-01-01', $1)`,
		`SELECT item_key, item_key_norm, 1, true FROM sales.price WHERE id = $1`},
	"a catalog item": {`INSERT INTO procurement.catalog_item (tenant_id, id, legal_entity_id, supplier_id, item_key, description, uom_code, currency, unit_price,
			created_by, updated_by, updated_at) VALUES ($1, $2, $1, $1, 'Widget-x 10%', 'Widget', 'EA', 'EUR', 100, $1, $1, '2026-03-15T10:00:00Z')`,
		`SELECT item_key, item_key_norm, version, updated_at = '2026-03-15T10:00:00Z' FROM procurement.catalog_item WHERE id = $1`},
}

// TestItemKeyCapitalsKept (000704): the database stores the capitals of a
// price record's and of a catalog item's key when the application enters
// one.
func TestItemKeyCapitalsKept(t *testing.T) {
	need(t)
	for name, c := range itemKeyTables {
		t.Run(name, func(t *testing.T) {
			tenant, row := id(), id()
			var key, capitals string
			var version int
			var untouched bool
			mustApp(t, tenant, func(tx pgx.Tx) error {
				if err := exec(tx, c.insert, tenant, row); err != nil {
					return err
				}
				return tx.QueryRow(context.Background(), c.read, row).Scan(&key, &capitals, &version, &untouched)
			})
			if key != "Widget-x 10%" || capitals != "WIDGET-X 10%" {
				t.Errorf("entered: got the key %q and its capitals %q, want Widget-x 10%% and WIDGET-X 10%%", key, capitals)
			}
			if version != 1 || !untouched {
				t.Errorf("entered: got version %d and updated_at as entered %t, want 1 and true", version, untouched)
			}
		})
	}
}

// TestCatalogItemKeyCapitalsFollowTheKey (000704): a catalog item's
// capitals are the database's on every write, whatever the statement
// sets them to. The application changes no item's key (column
// privileges), so the owner writes here.
func TestCatalogItemKeyCapitalsFollowTheKey(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := itemKeyTables["a catalog item"]
	tenant, row := id(), id()
	mustApp(t, tenant, func(tx pgx.Tx) error { return exec(tx, c.insert, tenant, row) })
	for name, update := range map[string]string{
		"the capitals set to another text": `UPDATE procurement.catalog_item SET item_key_norm = 'OTHER', version = version + 1 WHERE id = $1`,
		"the key changed":                  `UPDATE procurement.catalog_item SET item_key = 'Hinge-b', version = version + 1 WHERE id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := testDB.Exec(ctx, update, row); err != nil {
				t.Fatal(err)
			}
			var key, capitals string
			if err := testDB.QueryRow(ctx, `SELECT item_key, item_key_norm FROM procurement.catalog_item WHERE id = $1`, row).Scan(&key, &capitals); err != nil {
				t.Fatal(err)
			}
			if capitals != strings.ToUpper(key) {
				t.Errorf("got the capitals %q of the key %q, want %q", capitals, key, strings.ToUpper(key))
			}
		})
	}
}

// TestItemKeyCapitalsBackfilled (000704, 000711): a price record, which nothing
// changes any more (price_immutable), and a catalog item stored before
// the migration have their key's capitals after it; the key is as it was
// entered, the price record is still fixed, and the backfill moves
// neither the catalog item's version nor its updated_at.
func TestItemKeyCapitalsBackfilled(t *testing.T) {
	conn := emptyDatabase(t)
	migrateBefore(t, conn, "000704_item_key_search_columns")
	tenant := id()
	rows := map[string]uuid.UUID{}
	for name, c := range itemKeyTables {
		rows[name] = id()
		inTenant(t, conn, tenant, func(tx pgx.Tx) error { return exec(tx, c.insert, tenant, rows[name]) })
	}
	if _, err := Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	for name, c := range itemKeyTables {
		t.Run(name, func(t *testing.T) {
			var key, capitals string
			var version int
			var untouched bool
			inTenant(t, conn, tenant, func(tx pgx.Tx) error {
				return tx.QueryRow(context.Background(), c.read, rows[name]).Scan(&key, &capitals, &version, &untouched)
			})
			if key != "Widget-x 10%" || capitals != "WIDGET-X 10%" {
				t.Errorf("got the key %q and its capitals %q, want Widget-x 10%% and WIDGET-X 10%%", key, capitals)
			}
			if version != 1 {
				t.Errorf("version: got %d, want 1", version)
			}
			if !untouched {
				t.Error("updated_at: got it moved by the backfill, want it as it was")
			}
		})
	}
	t.Run("a price record is still fixed", func(t *testing.T) {
		_, err := conn.Exec(context.Background(), `UPDATE sales.price SET item_key = 'OTHER' WHERE id = $1`, rows["a price record"])
		if err == nil || !strings.Contains(err.Error(), "sales.price is insert-only") {
			t.Errorf("a price record's key changed after the migration: got %v, want it refused as insert-only (price_immutable)", err)
		}
	})
}
