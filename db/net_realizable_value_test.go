package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// nrvScene is a valuation of inventoryScene's material with a value for
// a key date and a run of the company with a line.
type nrvScene struct {
	inventoryScene
	value, run string
}

func newNRVScene() nrvScene {
	return nrvScene{inventoryScene: inventoryScene{tenant: id(), company: id(), stock: id(), material: id(), plant: id()}, value: id().String(), run: id().String()}
}

// nrvValue enters the scene's value for 2026-12-31 at the price.
func (s nrvScene) nrvValue(price int64) stmt {
	return step(`INSERT INTO inventory.net_realizable_value (tenant_id, id, valuation_id, key_date, price, created_by, updated_by)
		VALUES ($1, $2, $3, '2026-12-31', $4, $1, $1)`, s.tenant, s.value, s.stock, price)
}

// nrvRun keeps a run of the scene's company with the totals.
func (s nrvScene) nrvRun(carrying, down int64, lines, without, writtenDown int) stmt {
	return step(`INSERT INTO inventory.nrv_run (tenant_id, id, legal_entity_id, key_date, currency, carrying_value, write_down, line_count,
			without_value, written_down, negative_value, created_by) VALUES ($1, $2, $3, '2026-12-31', 'EUR', $4, $5, $6, $7, $8, 0, $1)`,
		s.tenant, s.run, s.company, carrying, down, lines, without, writtenDown)
}

// nrvLine keeps a line of the scene's run: quantity, carrying value, the
// value's price and net realisable value (none when price is nil) and
// write-down, at a price unit of 1.
func (s nrvScene) nrvLine(qty string, carrying int64, price, value *int64, down int64) stmt {
	var valueID any
	if price != nil {
		valueID = s.value
	}
	return step(`INSERT INTO inventory.nrv_run_line (tenant_id, run_id, line_no, valuation_id, material_id, plant_id, valuation_class, price_unit,
			quantity, carrying_value, net_realizable_value_id, price, net_realizable_value, write_down)
		VALUES ($1, $2, 1, $3, $4, $5, '3000', 1, $6::numeric, $7, $8, $9, $10, $11)`,
		s.tenant, s.run, s.stock, s.material, s.plant, qty, carrying, valueID, price, value, down)
}

// TestNetRealizableValueRules (V373, migration 000621; ADR-0082 As built
// V373): a value is not negative, once per valuation and key date, its
// valuation and key date never change (the owner too) and it is never
// deleted, while its price changes; a run's totals hold together, and a
// line's net realisable value and write-down are what its quantity, price
// and carrying value make them; runs and lines are insert-only.
func TestNetRealizableValueRules(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name  string
		steps func(s nrvScene) []stmt
		owner bool
		want  string // empty: allowed
	}{
		{"a value", func(s nrvScene) []stmt { return []stmt{s.nrvValue(150)} }, false, ""},
		{"a negative value", func(s nrvScene) []stmt { return []stmt{s.nrvValue(-1)} }, false, "net_realizable_value_price_check"},
		{"a value twice", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(1), step(`INSERT INTO inventory.net_realizable_value (tenant_id, id, valuation_id, key_date, price, created_by, updated_by)
				VALUES ($1, gen_random_uuid(), $2, '2026-12-31', 2, $1, $1)`, s.tenant, s.stock)}
		}, false, "net_realizable_value_once"},
		{"a price changed", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(1), step(`UPDATE inventory.net_realizable_value SET price = 2, version = version + 1 WHERE id = $1`, s.value)}
		}, false, ""},
		{"a key date changed", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(1), step(`UPDATE inventory.net_realizable_value SET key_date = '2027-12-31' WHERE id = $1`, s.value)}
		}, false, "permission denied"},
		{"a key date changed by the owner", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(1), step(`UPDATE inventory.net_realizable_value SET key_date = '2027-12-31' WHERE id = $1`, s.value)}
		}, true, "net realisable value's valuation and key date do not change"},
		{"a value deleted by the owner", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(1), step(`DELETE FROM inventory.net_realizable_value WHERE id = $1`, s.value)}
		}, true, "insert-only"},
		{"a run with a line written down", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(150), s.nrvRun(2000, 500, 1, 0, 1), s.nrvLine("10", 2000, ptr[int64](150), ptr[int64](1500), 500)}
		}, false, ""},
		{"a line without a value", func(s nrvScene) []stmt { return []stmt{s.nrvRun(2000, 0, 1, 1, 0), s.nrvLine("10", 2000, nil, nil, 0)} }, false, ""},
		{"a line's value rounded half away from zero", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(15), s.nrvRun(2000, 0, 1, 0, 0), s.nrvLine("0.5", 2000, ptr[int64](15), ptr[int64](8), 1992)}
		}, false, ""},
		{"a line's value miscomputed", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(150), s.nrvRun(2000, 0, 1, 0, 0), s.nrvLine("10", 2000, ptr[int64](150), ptr[int64](1400), 600)}
		}, false, "nrv_run_line_value"},
		{"a line's write-down miscomputed", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(150), s.nrvRun(2000, 0, 1, 0, 0), s.nrvLine("10", 2000, ptr[int64](150), ptr[int64](1500), 400)}
		}, false, "nrv_run_line_write_down"},
		{"a line written down without a value", func(s nrvScene) []stmt { return []stmt{s.nrvRun(2000, 0, 1, 1, 0), s.nrvLine("10", 2000, nil, nil, 1)} },
			false, "nrv_run_line_write_down"},
		{"a line's price without its value", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(150), s.nrvRun(2000, 0, 1, 0, 0), s.nrvLine("10", 2000, ptr[int64](150), nil, 0)}
		}, false, "nrv_run_line_valued"},
		{"a line of no stock", func(s nrvScene) []stmt { return []stmt{s.nrvRun(2000, 0, 1, 1, 0), s.nrvLine("0", 0, nil, nil, 0)} }, false,
			"nrv_run_line_quantity_check"},
		{"a run of stock worth nothing", func(s nrvScene) []stmt { return []stmt{s.nrvRun(0, 0, 1, 1, 0)} }, false, ""},
		{"a run worth less than nothing", func(s nrvScene) []stmt { return []stmt{s.nrvRun(-1, 0, 1, 1, 0)} }, false, ""},
		{"a line worth less than nothing", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(150), s.nrvRun(-100, 0, 1, 0, 0), s.nrvLine("10", -100, ptr[int64](150), ptr[int64](1500), 0)}
		}, false, ""},
		{"a line worth less than nothing written down", func(s nrvScene) []stmt {
			return []stmt{s.nrvValue(150), s.nrvRun(-100, 0, 1, 0, 0), s.nrvLine("10", -100, ptr[int64](150), ptr[int64](1500), 1)}
		}, false, "nrv_run_line_write_down"},
		{"more worth less than nothing than lines", func(s nrvScene) []stmt {
			return []stmt{step(`INSERT INTO inventory.nrv_run (tenant_id, id, legal_entity_id, key_date, currency, carrying_value, write_down, line_count,
				without_value, written_down, negative_value, created_by) VALUES ($1, $2, $3, '2026-12-31', 'EUR', -1, 0, 1, 0, 0, 2, $1)`, s.tenant, s.run, s.company)}
		}, false, "nrv_run_counts"},
		{"a run of no lines", func(s nrvScene) []stmt { return []stmt{s.nrvRun(100, 0, 0, 0, 0)} }, false, "nrv_run_line_count_check"},
		{"more counted than lines", func(s nrvScene) []stmt { return []stmt{s.nrvRun(100, 10, 1, 1, 1)} }, false, "nrv_run_counts"},
		{"a write-down of no line", func(s nrvScene) []stmt { return []stmt{s.nrvRun(100, 10, 1, 0, 0)} }, false, "nrv_run_written"},
		{"a run changed", func(s nrvScene) []stmt {
			return []stmt{s.nrvRun(100, 0, 1, 1, 0), step(`UPDATE inventory.nrv_run SET write_down = 0 WHERE id = $1`, s.run)}
		}, true, "insert-only"},
		{"a line changed", func(s nrvScene) []stmt {
			return []stmt{s.nrvRun(2000, 0, 1, 1, 0), s.nrvLine("10", 2000, nil, nil, 0), step(`DELETE FROM inventory.nrv_run_line WHERE run_id = $1`, s.run)}
		}, true, "insert-only"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newNRVScene()
			steps := append([]stmt{s.valuation()}, c.steps(s)...)
			do := func(tx pgx.Tx) error { return all(tx, steps...) }
			if c.owner {
				do = asOwner(do)
			}
			err := asApp(t, s.tenant, do)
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

// TestNetRealizableValueDownRefused: 000621's down refuses while a value
// or a run exists, reading every tenant's rows (06 §6.4).
func TestNetRealizableValueDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000621_net_realizable_value").Down
	for _, c := range []struct {
		name  string
		steps func(s nrvScene) []stmt
	}{
		{"a value", func(s nrvScene) []stmt { return []stmt{s.valuation(), s.nrvValue(1)} }},
		{"a run", func(s nrvScene) []stmt { return []stmt{s.nrvRun(100, 0, 1, 1, 0)} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newNRVScene()
			downRefused(t, down, s.tenant, c.steps(s), "net realisable values or write-down runs exist")
		})
	}
}
