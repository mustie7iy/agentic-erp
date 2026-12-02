package db

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// catalogPriceItem loads a catalog item of tenant, priced 450.00 per EA:
// the trigger catalog_item_first_price gives it its first period.
const catalogPriceItem = `INSERT INTO procurement.catalog_item (tenant_id, id, legal_entity_id, supplier_id, item_key, description, uom_code, currency,
	unit_price, created_by, updated_by) VALUES ($1, $2, gen_random_uuid(), gen_random_uuid(), 'CHAIR-01', 'Office chair', 'EA', 'EUR', 45000, $1, $1)`

// catalogPricePeriods is an item's periods as "from..to price", in the
// order they are valid in, "-" for an absent day.
func catalogPricePeriods(tx pgx.Tx, item uuid.UUID) (string, error) {
	rows, _ := tx.Query(context.Background(), `SELECT coalesce(valid_from::text, '-'), coalesce(valid_to::text, '-'), unit_price
		FROM procurement.catalog_item_price WHERE catalog_item_id = $1 ORDER BY valid_from NULLS FIRST`, item)
	var from, to string
	var price int64
	var got []string
	_, err := pgx.ForEachRow(rows, []any{&from, &to, &price}, func() error {
		got = append(got, fmt.Sprintf("%s..%s %d", from, to, price))
		return nil
	})
	return strings.Join(got, ", "), err
}

// TestCatalogItemPriceRules (T84e, migration 000542; ADR-0071 As built
// T84e): an item loaded has its loaded price as its first period, valid
// since it was loaded; a later period starts on a day, ends on one on or
// after it, and never overlaps another of the item; a period is ended
// once, by the application as by the owner (the trigger's rule), and its
// price, its start and its item never change; no period is deleted.
func TestCatalogItemPriceRules(t *testing.T) {
	need(t)
	const price = `INSERT INTO procurement.catalog_item_price (tenant_id, id, catalog_item_id, valid_from, valid_to, unit_price, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, $4, $5, $1)`
	const end = `UPDATE procurement.catalog_item_price SET valid_to = $2 WHERE catalog_item_id = $1 AND valid_to IS NULL`
	type scene struct{ tenant, item uuid.UUID }
	loaded := func(s scene) stmt { return step(catalogPriceItem, s.tenant, s.item) }
	later := func(s scene, from, to any, amount int) stmt { return step(price, s.tenant, s.item, from, to, amount) }
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s scene) error
		want string // empty: allowed
	}{
		{"the loaded price, then a later one from a day", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(end, s.item, "2026-11-30"), later(s, "2026-12-01", nil, 48000))
		}, ""},
		{"a later price for a few days, then another", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(end, s.item, "2026-11-30"), later(s, "2026-12-01", "2026-12-01", 48000), later(s, "2026-12-02", nil, 49000))
		}, ""},
		{"a later price while the loaded one is open", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), later(s, "2026-12-01", nil, 48000))
		}, "catalog_item_price_overlap"},
		{"a second price from the same day", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(end, s.item, "2026-11-30"), later(s, "2026-12-01", nil, 48000), later(s, "2026-12-01", "2026-12-05", 49000))
		}, "catalog_item_price_overlap"},
		{"a second loaded price", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(end, s.item, "2026-11-30"), later(s, nil, "2026-11-01", 49000))
		}, "catalog_item_price_overlap"},
		{"a period ending before it starts", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(end, s.item, "2026-11-30"), later(s, "2026-12-05", "2026-12-04", 48000))
		}, "catalog_item_price_dates"},
		{"a price of zero", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(end, s.item, "2026-11-30"), later(s, "2026-12-01", nil, 0))
		}, "catalog_item_price_unit_price_check"},
		{"a price of an item that does not exist", func(tx pgx.Tx, s scene) error {
			return all(tx, later(s, "2026-12-01", nil, 48000))
		}, "catalog_item_price_item_fkey"},
		{"a period ended twice", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(end, s.item, "2026-11-30"),
				step(`UPDATE procurement.catalog_item_price SET valid_to = '2026-11-20' WHERE catalog_item_id = $1`, s.item))
		}, "catalog_item_price_ended"},
		{"a period ended and opened again", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(end, s.item, "2026-11-30"),
				step(`UPDATE procurement.catalog_item_price SET valid_to = NULL WHERE catalog_item_id = $1`, s.item))
		}, "catalog_item_price_ended"},
		{"a period ended twice, by the owner", func(tx pgx.Tx, s scene) error {
			return asOwner(func(tx pgx.Tx) error {
				return all(tx, loaded(s), step(end, s.item, "2026-11-30"),
					step(`UPDATE procurement.catalog_item_price SET valid_to = '2026-11-20' WHERE catalog_item_id = $1`, s.item))
			})(tx)
		}, "catalog_item_price_ended"},
		{"a period's price changed", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(`UPDATE procurement.catalog_item_price SET unit_price = 1 WHERE catalog_item_id = $1`, s.item))
		}, "permission denied"},
		{"a period's start changed", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(`UPDATE procurement.catalog_item_price SET valid_from = '2026-01-01' WHERE catalog_item_id = $1`, s.item))
		}, "permission denied"},
		{"a period deleted", func(tx pgx.Tx, s scene) error {
			return all(tx, loaded(s), step(`DELETE FROM procurement.catalog_item_price WHERE catalog_item_id = $1`, s.item))
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), item: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return c.run(tx, s) })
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

// TestCatalogItemFirstPrice (T84e, migration 000542): an item loaded, by
// either release, has one period, its loaded price valid since it was
// loaded, which another tenant does not see.
func TestCatalogItemFirstPrice(t *testing.T) {
	need(t)
	tenant, item := id(), id()
	var got string
	mustApp(t, tenant, func(tx pgx.Tx) error {
		if err := exec(tx, catalogPriceItem, tenant, item); err != nil {
			return err
		}
		var err error
		got, err = catalogPricePeriods(tx, item)
		return err
	})
	if want := "-..- 45000"; got != want {
		t.Errorf("the item's periods: got %q, want %q", got, want)
	}
	mustApp(t, id(), func(tx pgx.Tx) error {
		var err error
		got, err = catalogPricePeriods(tx, item)
		return err
	})
	if got != "" {
		t.Errorf("the item's periods seen by another tenant: got %q, want none", got)
	}
}

// TestCatalogItemPriceBackfilled (T84e, migration 000542): an item loaded
// before the migration, retired or not, has its loaded price as its first
// and only period after it, in every tenant.
func TestCatalogItemPriceBackfilled(t *testing.T) {
	conn := emptyDatabase(t)
	migrateBefore(t, conn, "000542_catalog_item_price")
	tenants, items := []uuid.UUID{id(), id()}, []uuid.UUID{id(), id()}
	for i, tenant := range tenants {
		inTenant(t, conn, tenant, func(tx pgx.Tx) error { return exec(tx, catalogPriceItem, tenant, items[i]) })
	}
	inTenant(t, conn, tenants[1], func(tx pgx.Tx) error {
		return exec(tx, `UPDATE procurement.catalog_item SET status = 'retired', version = version + 1 WHERE id = $1`, items[1])
	})
	if _, err := Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	for i, tenant := range tenants {
		var got string
		inTenant(t, conn, tenant, func(tx pgx.Tx) error {
			var err error
			got, err = catalogPricePeriods(tx, items[i])
			return err
		})
		if want := "-..- 45000"; got != want {
			t.Errorf("tenant %d's item's periods: got %q, want %q", i+1, got, want)
		}
	}
}

// TestCatalogItemPriceDownRefused (migration 000542): the down refuses,
// rather than drops, an item's later price, which the previous version
// cannot hold, reading every tenant's rows.
func TestCatalogItemPriceDownRefused(t *testing.T) {
	need(t)
	tenant, item := id(), id()
	downRefused(t, migrationNamed(t, "000542_catalog_item_price").Down, tenant, []stmt{
		step(catalogPriceItem, tenant, item),
		step(`UPDATE procurement.catalog_item_price SET valid_to = '2026-11-30' WHERE catalog_item_id = $1`, item),
		step(`INSERT INTO procurement.catalog_item_price (tenant_id, id, catalog_item_id, valid_from, unit_price, created_by)
			VALUES ($1, gen_random_uuid(), $2, '2026-12-01', 48000, $1)`, tenant, item),
	}, "catalog items with a later price exist")
}
