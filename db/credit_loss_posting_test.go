package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestCreditLossPostingRules (V020 slice 2, migration 000667): a computed
// run is posted once, on its key date at its allowance, against its
// company's run in force at that run's allowance, the change and its
// entry consistent; a company has one run in force; a run's status moves
// only computed → posted → superseded → posted → reversed with its
// posting and reversal, and a posting or a reversal only with its run's
// move; once the company's first run is reversed the next is posted
// against none; postings and reversals are kept as written.
func TestCreditLossPostingRules(t *testing.T) {
	need(t)
	f := newFixture(t)
	// A run of one line whose allowance is the given one, or of none.
	run := func(id uuid.UUID, day string, allowance int) []stmt {
		lines := 0
		if allowance > 0 {
			lines = 1
		}
		out := []stmt{step(`INSERT INTO receivables.credit_loss_run (tenant_id, id, legal_entity_id, key_date, status, matrix_version, aging_days, currency,
			customer_count, item_count, open_amount, credit_applied, base_amount, allowance, created_by, updated_by)
			VALUES ($1, $2, $3, $4, 'computed', 1, '{30}', 'USD', $5, $5, $6, 0, $6, $7, $8, $8)`,
			f.tenant, id, f.entity, day, lines, allowance*100, allowance, f.actor)}
		if allowance > 0 {
			out = append(out, step(`INSERT INTO receivables.credit_loss_run_line (tenant_id, run_id, customer_id, bucket, item_count, open_amount,
				credit_applied, base_amount, rate_percent, allowance) VALUES ($1, $2, $3, 0, 1, $4, 0, $4, 1, $5)`,
				f.tenant, id, uuid.New(), allowance*100, allowance))
		}
		return out
	}
	posting := func(run uuid.UUID, day string, prev *uuid.UUID, before, allowance, change int, entry *uuid.UUID) stmt {
		var year *int
		var number *string
		if entry != nil {
			y, n := 2026, "SA100001"
			year, number = &y, &n
		}
		return step(`INSERT INTO receivables.credit_loss_posting (tenant_id, run_id, legal_entity_id, posting_date, previous_run_id, previous_allowance,
			allowance, change, journal_entry_id, journal_entry_year, document_number, posted_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			f.tenant, run, f.entity, day, prev, before, allowance, change, entry, year, number, f.actor)
	}
	status := func(run uuid.UUID, to string) stmt {
		return step(`UPDATE receivables.credit_loss_run SET status = $3, version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, run, to)
	}
	reversal := func(run uuid.UUID, entry *uuid.UUID, reason string) stmt {
		var year *int
		var number *string
		if entry != nil {
			y, n := 2026, "SA100002"
			year, number = &y, &n
		}
		return step(`INSERT INTO receivables.credit_loss_reversal (tenant_id, run_id, journal_entry_id, journal_entry_year, document_number, reason,
			reversed_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`, f.tenant, run, entry, year, number, reason, f.actor)
	}
	first, second, earlier, spare, same := id(), id(), id(), id(), id()
	entry := id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, append(append(append(run(first, "2026-06-30", 17), run(second, "2026-06-30", 0)...), run(earlier, "2026-05-31", 5)...),
			append(run(spare, "2026-07-31", 9), run(same, "2026-07-31", 17)...)...)...)
	})
	// The company's first run, posted.
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, posting(first, "2026-06-30", nil, 0, 17, 17, &entry), status(first, "posted"))
	})
	cases := []struct {
		name  string
		stmts []stmt
		fails string
	}{
		{"a run posted twice", []stmt{posting(first, "2026-06-30", nil, 0, 17, 17, &entry)}, "credit_loss_posting_run"},
		{"a change that is not the difference", []stmt{posting(second, "2026-06-30", &first, 17, 0, -16, &entry)}, "credit_loss_posting_amounts"},
		{"a change without its entry", []stmt{posting(second, "2026-06-30", &first, 17, 0, -17, nil)}, "credit_loss_posting_entry"},
		{"an entry for no change", []stmt{posting(same, "2026-07-31", &first, 17, 17, 0, &entry)}, "credit_loss_posting_entry"},
		{"another date than the key date", []stmt{posting(second, "2026-07-01", &first, 17, 0, -17, &entry)}, "credit_loss_posting_run"},
		{"another allowance than the run's", []stmt{posting(spare, "2026-07-31", &first, 17, 10, -7, &entry)}, "credit_loss_posting_run"},
		{"no run before while one is in force", []stmt{posting(second, "2026-06-30", nil, 0, 0, 0, nil)}, "credit_loss_posting_previous"},
		{"against another allowance than the run in force's", []stmt{posting(second, "2026-06-30", &first, 16, 0, -16, &entry)},
			"credit_loss_posting_previous"},
		{"against a run of a later key date", []stmt{posting(earlier, "2026-05-31", &first, 17, 5, -12, &entry)}, "credit_loss_posting_previous"},
		{"against a run not in force", []stmt{posting(spare, "2026-07-31", &second, 0, 9, 9, &entry)}, "credit_loss_posting_previous"},
		{"against itself", []stmt{posting(second, "2026-06-30", &second, 0, 0, 0, nil)}, "credit_loss_posting_previous"},
		{"posted without its posting", []stmt{status(second, "posted")}, "credit_loss_run_status_moves"},
		{"superseded with no run posted against it", []stmt{status(first, "superseded")}, "credit_loss_run_status_moves"},
		{"reversed without its reversal", []stmt{status(first, "reversed")}, "credit_loss_run_status_moves"},
		{"a computed run reversed", []stmt{reversal(second, nil, "Wrong")}, "credit_loss_reversal_run"},
		{"a reversal without the posting's entry", []stmt{reversal(first, nil, "Wrong")}, "credit_loss_reversal_run"},
		{"a reversal without a reason", []stmt{reversal(first, &entry, " ")}, "credit_loss_reversal_reason_check"},
		{"back to computed", []stmt{status(first, "computed")}, "credit_loss_run_status_moves"},
		{"a posting whose run stays computed", []stmt{posting(second, "2026-06-30", &first, 17, 0, -17, &entry)}, "credit_loss_run_moved"},
		{"a reversal whose run stays posted", []stmt{reversal(first, &entry, "Wrong")}, "credit_loss_run_moved"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			failsOn(t, asApp(t, f.tenant, func(tx pgx.Tx) error { return all(tx, c.stmts...) }), c.fails)
		})
	}
	// The second run posted against the first, which it supersedes.
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, posting(second, "2026-06-30", &first, 17, 0, -17, &entry), status(first, "superseded"), status(second, "posted"))
	})
	t.Run("two runs in force", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, func(tx pgx.Tx) error { return all(tx, status(first, "posted")) }), "credit_loss_run_status_moves")
	})
	t.Run("a superseded run reversed", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, func(tx pgx.Tx) error { return all(tx, reversal(first, &entry, "Wrong")) }), "credit_loss_reversal_run")
	})
	// The second reversed and the first back in force.
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, reversal(second, &entry, "A customer paid"), status(second, "reversed"), status(first, "posted"))
	})
	t.Run("a reversed run back in force", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, func(tx pgx.Tx) error { return all(tx, status(second, "posted")) }), "credit_loss_run_status_moves")
	})
	// The first, the company's first run, reversed too: none is in force,
	// and the next run is posted against none.
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, reversal(first, &entry, "Recomputed"), status(first, "reversed"))
	})
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, posting(spare, "2026-07-31", nil, 0, 9, 9, &entry), status(spare, "posted"))
	})
	for _, c := range []struct{ name, sql string }{
		{"a posting changed", `UPDATE receivables.credit_loss_posting SET change = change WHERE tenant_id = $1 AND run_id = $2`},
		{"a posting deleted", `DELETE FROM receivables.credit_loss_posting WHERE tenant_id = $1 AND run_id = $2`},
		{"a reversal changed", `UPDATE receivables.credit_loss_reversal SET reason = reason WHERE tenant_id = $1 AND run_id = $2`},
	} {
		t.Run(c.name, func(t *testing.T) {
			failsWith(t, asApp(t, f.tenant, asOwner(func(tx pgx.Tx) error { return exec(tx, c.sql, f.tenant, second) })), "insert-only")
		})
	}
}
