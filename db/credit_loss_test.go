package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestCreditLossMatrixRules (migration 000666; ADR-0063 As built V020):
// a matrix has one to six ascending bucket days, a rate between 0 and 100
// per bucket and one per company; it changes one version at a time and is
// never deleted; a group is written at its matrix's current version with a
// rate per bucket and, as its customers, is never changed; a customer is
// in one group a version. The triggers' rules hold for the owner too.
func TestCreditLossMatrixRules(t *testing.T) {
	need(t)
	f := newFixture(t)
	matrix := func(days, rates string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.credit_loss_matrix (tenant_id, legal_entity_id, aging_days, rates, created_by, updated_by)
				VALUES ($1, $2, $3::integer[], $4::numeric[], $5, $5)`, f.tenant, f.entity, days, rates, f.actor)
		}
	}
	group := func(version int, code, rates string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.credit_loss_group (tenant_id, legal_entity_id, matrix_version, code, name, rates)
				VALUES ($1, $2, $3, $4, 'Group', $5::numeric[])`, f.tenant, f.entity, version, code, rates)
		}
	}
	member := func(version int, code string, customer uuid.UUID) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.credit_loss_group_customer (tenant_id, legal_entity_id, matrix_version, customer_id, group_code)
				VALUES ($1, $2, $3, $4, $5)`, f.tenant, f.entity, version, customer, code)
		}
	}
	for _, c := range []struct{ name, days, rates, fails string }{
		{"no days", "{}", "{1,2}", "credit_loss_matrix_aging_days_check"},
		{"seven days", "{1,2,3,4,5,6,7}", "{1,2,3,4,5,6,7,8,9}", "credit_loss_matrix_aging_days_check"},
		{"days that do not ascend", "{30,30}", "{1,2,3,4}", "credit_loss_matrix_aging_days_check"},
		{"a day past ten years", "{3651}", "{1,2,3}", "credit_loss_matrix_aging_days_check"},
		{"a negative rate", "{30}", "{1,-2,3}", "credit_loss_matrix_rates_check"},
		{"a rate above 100", "{30}", "{1,2,100.001}", "credit_loss_matrix_rates_check"},
		{"a rate too few", "{30,60}", "{1,2,3}", "credit_loss_matrix_buckets"},
	} {
		t.Run(c.name, func(t *testing.T) {
			failsOn(t, asApp(t, f.tenant, matrix(c.days, c.rates)), c.fails)
		})
	}
	mustApp(t, f.tenant, matrix("{30,60}", "{0.5,1,5,50}"))
	customer := id()
	mustApp(t, f.tenant, group(1, "RISK", "{1,2,10,100}"))
	mustApp(t, f.tenant, member(1, "RISK", customer))
	t.Run("a second matrix of the company", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, matrix("{30}", "{1,2,3}")), "credit_loss_matrix_pkey")
	})
	update := func(set string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.credit_loss_matrix SET `+set+` WHERE tenant_id = $1 AND legal_entity_id = $2`, f.tenant, f.entity)
		}
	}
	for _, c := range []struct {
		name string
		do   func(tx pgx.Tx) error
	}{
		{"a change without a new version", update(`rates = '{1,1,1,1}'`)},
		{"two versions up", update(`version = version + 2`)},
		{"another company", update(`legal_entity_id = gen_random_uuid(), version = version + 1`)},
		{"its creator rewritten", update(`created_by = gen_random_uuid(), version = version + 1`)},
		{"deleted", func(tx pgx.Tx) error {
			return exec(tx, `DELETE FROM receivables.credit_loss_matrix WHERE tenant_id = $1 AND legal_entity_id = $2`, f.tenant, f.entity)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			failsOn(t, asApp(t, f.tenant, asOwner(c.do)), "credit_loss_matrix_versioned")
		})
	}
	for _, c := range []struct {
		name  string
		do    func(tx pgx.Tx) error
		fails string
	}{
		{"a group at an old version", group(2, "GOV", "{1,2,3,4}"), "credit_loss_group_current"},
		{"a group with a rate too few", group(1, "GOV", "{1,2,3}"), "credit_loss_group_current"},
		{"a group code in lower case", group(1, "gov", "{1,2,3,4}"), "credit_loss_group_code_check"},
		{"a customer in two groups", func(tx pgx.Tx) error {
			if err := group(1, "GOV", "{1,2,3,4}")(tx); err != nil {
				return err
			}
			return member(1, "GOV", customer)(tx)
		}, "credit_loss_group_customer_pkey"},
		{"a customer in no group", member(1, "NONE", id()), "credit_loss_group_customer_group_fkey"},
	} {
		t.Run(c.name, func(t *testing.T) {
			failsOn(t, asApp(t, f.tenant, asOwner(c.do)), c.fails)
		})
	}
	for _, sql := range []string{
		`UPDATE receivables.credit_loss_group SET name = 'Other' WHERE tenant_id = $1`,
		`DELETE FROM receivables.credit_loss_group_customer WHERE tenant_id = $1`,
	} {
		t.Run(sql[:30], func(t *testing.T) {
			failsWith(t, asApp(t, f.tenant, asOwner(func(tx pgx.Tx) error { return exec(tx, sql, f.tenant) })), "insert-only")
		})
	}
	mustApp(t, f.tenant, update(`aging_days = '{30}', rates = '{1,2,3}', version = version + 1`))
	t.Run("a group at the next version takes its buckets", func(t *testing.T) {
		mustApp(t, f.tenant, group(2, "RISK", "{5,10,100}"))
		mustApp(t, f.tenant, member(2, "RISK", customer))
	})
}

// TestCreditLossRunRules (migration 000666, V020): a run's amounts hold
// together (base is open less credit, the allowance at most the base) and
// are its lines' sums when it commits, whether the line is written with
// the run or later; a line's allowance is its base times its rate rounded
// half away from zero; what a run computed and its lines never change and
// are never deleted, its status alone moving.
func TestCreditLossRunRules(t *testing.T) {
	need(t)
	f := newFixture(t)
	type totals struct{ customers, items, open, credit, base, allowance int }
	run := func(run uuid.UUID, s totals) stmt {
		return step(`INSERT INTO receivables.credit_loss_run (tenant_id, id, legal_entity_id, key_date, status, matrix_version, aging_days, currency,
			customer_count, item_count, open_amount, credit_applied, base_amount, allowance, created_by, updated_by)
			VALUES ($1, $2, $3, '2026-06-30', 'computed', 1, '{30}', 'USD', $4, $5, $6, $7, $8, $9, $10, $10)`,
			f.tenant, run, f.entity, s.customers, s.items, s.open, s.credit, s.base, s.allowance, f.actor)
	}
	line := func(run, customer uuid.UUID, bucket int, open, credit, base int, rate string, allowance int) stmt {
		return step(`INSERT INTO receivables.credit_loss_run_line (tenant_id, run_id, customer_id, bucket, item_count, open_amount, credit_applied,
			base_amount, rate_percent, allowance) VALUES ($1, $2, $3, $4, 1, $5, $6, $7, $8::numeric, $9)`,
			f.tenant, run, customer, bucket, open, credit, base, rate, allowance)
	}
	good, customer, past, large := id(), id(), id(), id()
	// 33.33 at 0.5% is 0.16665, 17 minor units half away from zero; 100.00
	// less 30.00 at 20% is 14.00.
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, run(good, totals{1, 2, 13333, 3000, 10333, 1417}), line(good, customer, 0, 3333, 0, 3333, "0.5", 17),
			line(good, customer, 2, 10000, 3000, 7000, "20", 1400))
	})
	// 9,000,000,000,000,049,995 minor units at 0.001% is 90,000,000,000,000.49995:
	// rounded once, exactly, 90,000,000,000,000.
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, run(large, totals{1, 1, 9000000000000049995, 0, 9000000000000049995, 90000000000000}),
			line(large, customer, 0, 9000000000000049995, 0, 9000000000000049995, "0.001", 90000000000000))
	})
	for _, c := range []struct {
		name  string
		stmts []stmt
		fails string
	}{
		{"a base that is not open less credit", []stmt{run(id(), totals{0, 0, 100, 0, 90, 0})}, "credit_loss_run_amounts"},
		{"an allowance above the base", []stmt{run(id(), totals{0, 0, 100, 0, 100, 101})}, "credit_loss_run_amounts"},
		{"totals that are not the lines' sums", []stmt{run(id(), totals{1, 1, 100, 0, 100, 1})}, "credit_loss_run_totals"},
		{"a line rounded down", []stmt{line(good, id(), 0, 3333, 0, 3333, "0.5", 16)}, "credit_loss_run_line_amounts"},
		{"a line rounded up past the fifth place", []stmt{line(good, id(), 0, 9000000000000049995, 0, 9000000000000049995, "0.001", 90000000000001)},
			"credit_loss_run_line_amounts"},
		{"a line in a bucket past the run's", []stmt{run(past, totals{1, 1, 100, 0, 100, 1}), line(past, id(), 3, 100, 0, 100, "1", 1)},
			"credit_loss_run_totals"},
		{"a line crediting more than open", []stmt{line(good, id(), 0, 100, 101, -1, "1", 0)}, "credit_loss_run_line_amounts"},
		{"a line of no amount", []stmt{line(good, id(), 0, 0, 0, 0, "1", 0)}, "credit_loss_run_line_open_amount_check"},
		{"a line in no bucket", []stmt{line(good, id(), 8, 100, 0, 100, "1", 1)}, "credit_loss_run_line_bucket_check"},
		{"a line added later", []stmt{line(good, id(), 1, 100, 0, 100, "1", 1)}, "credit_loss_run_totals"},
	} {
		t.Run(c.name, func(t *testing.T) {
			failsOn(t, asApp(t, f.tenant, asOwner(func(tx pgx.Tx) error { return all(tx, c.stmts...) })), c.fails)
		})
	}
	for _, c := range []struct{ name, sql, fails string }{
		{"its figures changed", `UPDATE receivables.credit_loss_run SET allowance = 0, version = version + 1 WHERE tenant_id = $1 AND id = $2`,
			"credit_loss_run_fixed"},
		{"deleted", `DELETE FROM receivables.credit_loss_run WHERE tenant_id = $1 AND id = $2`, "credit_loss_run_fixed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			failsOn(t, asApp(t, f.tenant, asOwner(func(tx pgx.Tx) error { return exec(tx, c.sql, f.tenant, good) })), c.fails)
		})
	}
	t.Run("a line changed", func(t *testing.T) {
		failsWith(t, asApp(t, f.tenant, asOwner(func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.credit_loss_run_line SET allowance = allowance WHERE tenant_id = $1 AND run_id = $2`, f.tenant, good)
		})), "insert-only")
	})
	t.Run("its status moves", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.credit_loss_run SET status = 'computed', version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, good)
		})
	})
}
