package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The day an invoice's price difference was posted on a stock (V549,
// migrations 000578 and 000579; ADR-0044 As built V549).

// datedEntry posts a journal entry of the fixture's company on
// 2026-03-10, what an invoice difference is dated by, and returns it.
func (f fixture) datedEntry(tx pgx.Tx) (uuid.UUID, error) {
	return f.entry(tx, 3, "2026-03-10", line{account: f.expense, amount: 55}, line{account: f.bank, amount: -55})
}

// difference is an invoice's difference of 55 on the scene's valuation,
// posted by the entry, written on the day given (nil: without its date,
// as the previous version writes it).
const difference = `INSERT INTO inventory.invoice_difference (tenant_id, id, valuation_id, supplier_invoice_id, purchase_order_id, po_item_no,
	amount, journal_entry_id, journal_entry_year, journal_entry_number, posting_date, created_by)
	VALUES ($1, $2, $3, $1, $1, 1, 55, $4, 2026, 'KR1', $5::date, $1)`

// differenceDate reads an invoice difference's posting date.
func differenceDate(tx pgx.Tx, difference any) (string, error) {
	var day time.Time
	err := tx.QueryRow(context.Background(), `SELECT posting_date FROM inventory.invoice_difference WHERE id = $1`, difference).Scan(&day)
	return day.Format(time.DateOnly), err
}

// TestInvoiceDifferencePostingDate (V549, migrations 000578 and 000579):
// a difference written with its date keeps it, one written without it
// (a server of the previous version) takes its journal entry's posting
// date, and one whose entry does not date it is refused.
func TestInvoiceDifferencePostingDate(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name  string
		entry bool   // the difference's journal entry is written
		day   any    // the date it is written with, nil for none
		want  string // its date after, or the constraint refusing it
	}{
		{"with its date", true, "2026-11-20", "2026-11-20"},
		{"without it, dated by its entry", true, nil, "2026-03-10"},
		{"without it or an entry", false, nil, "invoice_difference_posting_date"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			s := inventoryScene{tenant: f.tenant, company: f.entity, doc: id(), stock: id(), material: id(), plant: id(), location: id()}
			je, diff := id(), id()
			var got string
			err := asApp(t, s.tenant, func(tx pgx.Tx) error {
				if err := all(tx, s.valuedReceipt()...); err != nil {
					return err
				}
				if c.entry {
					var err error
					if je, err = f.datedEntry(tx); err != nil {
						return err
					}
				}
				if err := exec(tx, difference, s.tenant, diff, s.stock, je, c.day); err != nil {
					return err
				}
				var err error
				got, err = differenceDate(tx, diff)
				return err
			})
			if c.entry {
				if err != nil {
					t.Fatalf("got %v, want no error", err)
				}
				if got != c.want {
					t.Errorf("posting date: got %s, want %s", got, c.want)
				}
				return
			}
			failsOn(t, err, c.want)
		})
	}
}

// TestInvoiceDifferencePostingDateBackfilled (V549, migration 000578): a
// difference written before the migration takes its journal entry's
// posting date, in every tenant.
func TestInvoiceDifferencePostingDateBackfilled(t *testing.T) {
	conn := emptyDatabase(t)
	migrateBefore(t, conn, "000578_invoice_difference_posting_date")
	var diffs []any
	var tenants []fixture
	for range 2 {
		f := fixtureIDs()
		s := inventoryScene{tenant: f.tenant, company: f.entity, doc: id(), stock: id(), material: id(), plant: id(), location: id()}
		diff := id()
		inTenant(t, conn, f.tenant, func(tx pgx.Tx) error {
			if err := f.seed(tx); err != nil {
				return err
			}
			je, err := f.datedEntry(tx)
			if err != nil {
				return err
			}
			return all(tx, append(s.valuedReceipt(), step(`INSERT INTO inventory.invoice_difference (tenant_id, id, valuation_id, supplier_invoice_id, purchase_order_id, po_item_no,
					amount, journal_entry_id, journal_entry_year, journal_entry_number, created_by) VALUES ($1, $2, $3, $1, $1, 1, 55, $4, 2026, 'KR1', $1)`,
				s.tenant, diff, s.stock, je))...)
		})
		diffs, tenants = append(diffs, diff), append(tenants, f)
	}
	if _, err := Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	for i, f := range tenants {
		var got string
		inTenant(t, conn, f.tenant, func(tx pgx.Tx) error {
			var err error
			got, err = differenceDate(tx, diffs[i])
			return err
		})
		if got != "2026-03-10" {
			t.Errorf("tenant %d's difference: got %s, want 2026-03-10, its entry's posting date", i+1, got)
		}
	}
}
