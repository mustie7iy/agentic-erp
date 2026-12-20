package db

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

// A schedule line changed or deleted (V186, migration 000590): what the
// database keeps of a change of a line (ADR-0070 §6). A line not called
// off has its date or quantity changed, or is deleted, while its
// agreement is active and on a date within its validity; a deleted line
// is kept and fixed, a called-off line stays fixed, and a call-off takes
// the line as it stands.

// errKept rolls back a write the test only wanted to see pass.
var errKept = errors.New("rolled back")

// TestScheduleLineChangeRules: what the database refuses and allows of a
// change of a schedule line, as the application role. Each case runs in
// a transaction of its own, rolled back, on newCallOffs' agreement (line
// called off, second scheduled).
func TestScheduleLineChangeRules(t *testing.T) {
	need(t)
	f := newCallOffs(t)
	const (
		change = `UPDATE procurement.schedule_line SET delivery_date = $2, quantity = $3, version = version + 1 WHERE id = $1`
		del    = `UPDATE procurement.schedule_line SET is_deleted = true, version = version + 1 WHERE id = $1`
	)
	for name, c := range map[string]struct {
		stmts []stmt
		want  string // empty: allowed
	}{
		"a scheduled line's date and quantity changed": {[]stmt{step(change, f.second, "2026-12-31", "75.5")}, ""},
		"a scheduled line deleted":                     {[]stmt{step(del, f.second)}, ""},
		"a version alone":                              {[]stmt{step(`UPDATE procurement.schedule_line SET version = version + 1 WHERE id = $1`, f.second)}, ""},
		"a line entered deleted": {[]stmt{step(`INSERT INTO procurement.schedule_line (tenant_id, id, contract_id, line_no, contract_item_no, delivery_date,
			quantity, is_deleted, created_by, updated_by) VALUES ($1, $2, $3, 3, 1, '2026-08-15', 5, true, $4, $4)`, f.tenant, id(), f.agreement, f.actor)},
			"is entered not deleted"},
		"a called-off line changed":    {[]stmt{step(change, f.line, "2026-07-01", "40")}, "was called off: it is fixed"},
		"a called-off line deleted":    {[]stmt{step(del, f.line)}, "was called off: it is fixed"},
		"a deleted line changed":       {[]stmt{step(del, f.second), step(change, f.second, "2026-07-01", "40")}, "was deleted: it is fixed"},
		"a deleted line deleted again": {[]stmt{step(del, f.second), step(del, f.second)}, "was deleted: it is fixed"},
		"a deleted line restored":      {[]stmt{step(del, f.second), step(`UPDATE procurement.schedule_line SET is_deleted = false WHERE id = $1`, f.second)}, "was deleted: it is fixed"},
		"a deleted line called off":    {[]stmt{step(del, f.second), step(callOffSQL, f.second, f.spare)}, "was deleted: it is fixed"},
		"a line called off and changed at once": {[]stmt{step(`UPDATE procurement.schedule_line SET purchase_order_id = $2, quantity = 1 WHERE id = $1`, f.second, f.spare)},
			"is called off as it stands"},
		"a line called off and deleted at once": {[]stmt{step(`UPDATE procurement.schedule_line SET purchase_order_id = $2, is_deleted = true WHERE id = $1`, f.second, f.spare)},
			"is called off as it stands"},
		"a date before the agreement's validity": {[]stmt{step(change, f.second, "2025-12-31", "60")}, "is valid from 2026-01-01 to 2026-12-31"},
		"a date after the agreement's validity":  {[]stmt{step(change, f.second, "2027-01-01", "60")}, "is valid from 2026-01-01 to 2026-12-31"},
		"a quantity of zero":                     {[]stmt{step(change, f.second, "2026-07-15", "0")}, "schedule_line_quantity_check"},
		"a change of an agreement expired": {[]stmt{step(`UPDATE procurement.contract SET status = 'expired', version = version + 1 WHERE id = $1`, f.agreement),
			step(change, f.second, "2026-07-20", "60")}, "only an active one has its schedule changed"},
		"a deletion of an agreement expired": {[]stmt{step(`UPDATE procurement.contract SET status = 'expired', version = version + 1 WHERE id = $1`, f.agreement),
			step(del, f.second)}, "only an active one has its schedule changed"},
		"the item asked for changed": {[]stmt{step(`UPDATE procurement.schedule_line SET contract_item_no = 2 WHERE id = $1`, f.second)}, "permission denied"},
		"the line's number changed":  {[]stmt{step(`UPDATE procurement.schedule_line SET line_no = 9 WHERE id = $1`, f.second)}, "permission denied"},
		"a line deleted for good":    {[]stmt{step(`DELETE FROM procurement.schedule_line WHERE id = $1`, f.second)}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			err := asApp(t, f.tenant, func(tx pgx.Tx) error {
				if err := all(tx, c.stmts...); err != nil {
					return err
				}
				return errKept
			})
			if c.want == "" {
				if !errors.Is(err, errKept) {
					t.Fatalf("got %v, want the write allowed", err)
				}
				return
			}
			failsWith(t, err, c.want)
		})
	}
}

// TestScheduleLineDeletionsDownRefused (migration 000590): the down
// refuses, rather than brings back as scheduled, a line deleted (06 §6.4).
func TestScheduleLineDeletionsDownRefused(t *testing.T) {
	need(t)
	f := newCallOffs(t)
	downRefused(t, migrationNamed(t, "000590_schedule_line_change").Down, f.tenant, []stmt{
		step(`UPDATE procurement.schedule_line SET is_deleted = true, version = version + 1 WHERE id = $1`, f.second)},
		"schedule_line_deletions_kept")
}
