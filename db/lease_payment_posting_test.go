package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// payScene is leaseRunScene's contract, three monthly lines in advance,
// with its payments posted by the run (or by the invoice when invoice is
// set), and a run of January.
type payScene struct {
	leaseRunScene
	invoice bool
}

func (s payScene) setup() []stmt {
	posting := "run"
	if s.invoice {
		posting = "invoice"
	}
	return append(s.leaseRunScene.setup(), step(`UPDATE leases.contract SET payment_posting = $2, version = version + 1 WHERE id = $1`, s.contract, posting),
		leaseRun(s.leaseRunScene, s.run, 1, "2026-01-31", 1, 0, 0, 0))
}

// payColumns are a payment posting's columns, each with the value of a
// valid posting of the scene's payment 1 by its run.
var payColumns = [][2]string{{"tenant_id", "$1"}, {"run_id", "$2"}, {"contract_id", "$3"}, {"id", "gen_random_uuid()"}, {"schedule_version", "1"},
	{"first_payment_no", "1"}, {"last_payment_no", "1"}, {"payment_amount", "100"}, {"posting_date", "'2026-01-01'"}, {"lessor_id", "$1"},
	{"journal_entry_id", "gen_random_uuid()"}, {"journal_entry_year", "2026"}, {"journal_entry_number", "'100001'"}}

// payPosting is a payment posting of the scene's contract by the run, with
// the columns given set to the SQL literals given instead.
func payPosting(s payScene, run uuid.UUID, set map[string]string) stmt {
	var columns, values []string
	for _, c := range payColumns {
		value := c[1]
		if v, ok := set[c[0]]; ok {
			value = v
		}
		columns, values = append(columns, c[0]), append(values, value)
	}
	return step(`INSERT INTO leases.payment_posting (`+strings.Join(columns, ", ")+`) VALUES (`+strings.Join(values, ", ")+`)`, s.tenant, run, s.contract)
}

// payRun is a run with the payment count and amount given.
func payRun(s payScene, payments, amount int) stmt {
	return step(`INSERT INTO leases.run (tenant_id, id, legal_entity_id, fiscal_year, fiscal_period, posting_date, currency, contract_count,
			posting_count, interest_amount, depreciation_amount, payment_count, payment_amount, created_by)
		VALUES ($1, gen_random_uuid(), $1, 2026, 2, '2026-02-28', 'EUR', 1, 0, 0, 0, $2, $3, $1)`, s.tenant, payments, amount)
}

// TestLeasePaymentPostingRules (V102, migration 000634; ADR-0073 §13): a
// contract's payments are posted by the invoice or by the run, that way
// fixed once it is active; a run counts its payment postings within its
// contracts and posts an amount exactly when it posted payments; a payment
// posting is of a contract whose payments the run posts, of the version it
// reads, of its schedule's lines in order, each payment once, of an amount
// above zero, belongs to a run and is insert-only.
func TestLeasePaymentPostingRules(t *testing.T) {
	need(t)
	with := func(s payScene, more ...stmt) []stmt { return append(s.setup(), more...) }
	cases := []struct {
		name    string
		invoice bool
		run     func(s payScene) []stmt
		want    string // empty: allowed
	}{
		{"a payment posted", false, func(s payScene) []stmt { return with(s, payPosting(s, s.run, nil)) }, ""},
		{"payments 1 to 3 posted", false, func(s payScene) []stmt {
			return with(s, payPosting(s, s.run, map[string]string{"last_payment_no": "3", "payment_amount": "300"}))
		}, ""},
		{"an unknown way of posting", false, func(s payScene) []stmt {
			return []stmt{s.leaseRunScene.setup()[0], step(`UPDATE leases.contract SET payment_posting = 'cash', version = version + 1 WHERE id = $1`, s.contract)}
		}, "contract_payment_posting_check"},
		{"an active contract's payment_posting", false, func(s payScene) []stmt {
			return with(s, activate(s.contract, 900, 1000), step(`UPDATE leases.contract SET payment_posting = 'invoice', version = version + 1 WHERE id = $1`,
				s.contract))
		}, "lease_contract_fixed_once_active"},
		{"a payment of a contract the invoice posts", true, func(s payScene) []stmt { return with(s, payPosting(s, s.run, nil)) },
			"lease_payment_posted_by_run"},
		{"a payment posted twice", false, func(s payScene) []stmt {
			later := id()
			return with(s, payPosting(s, s.run, nil), leaseRun(s.leaseRunScene, later, 2, "2026-02-28", 1, 0, 0, 0),
				payPosting(s, later, map[string]string{"last_payment_no": "2", "payment_amount": "200"}))
		}, "lease_payment_posted_once"},
		{"the next payment by the next run", false, func(s payScene) []stmt {
			later := id()
			return with(s, payPosting(s, s.run, nil), leaseRun(s.leaseRunScene, later, 2, "2026-02-28", 1, 0, 0, 0),
				payPosting(s, later, map[string]string{"first_payment_no": "2", "last_payment_no": "2"}))
		}, ""},
		{"a payment of a superseded version", false, func(s payScene) []stmt {
			return with(s, activate(s.contract, 900, 1000), remeasured(modScene{tenant: s.tenant, contract: s.contract}), payPosting(s, s.run, nil))
		}, "lease_schedule_of_current_version"},
		{"payments in reverse order", false, func(s payScene) []stmt {
			return with(s, payPosting(s, s.run, map[string]string{"first_payment_no": "2"}))
		}, "payment_posting_payments_check"},
		{"a payment the schedule lacks", false, func(s payScene) []stmt {
			return with(s, payPosting(s, s.run, map[string]string{"last_payment_no": "4"}))
		}, "payment_posting_last_fkey"},
		{"from a payment the schedule lacks", false, func(s payScene) []stmt {
			return with(s, payPosting(s, s.run, map[string]string{"first_payment_no": "0"}))
		}, "payment_posting_first_fkey"},
		{"an amount of 0", false, func(s payScene) []stmt {
			return with(s, payPosting(s, s.run, map[string]string{"payment_amount": "0"}))
		},
			"payment_posting_amount_check"},
		{"an empty entry number", false, func(s payScene) []stmt {
			return with(s, payPosting(s, s.run, map[string]string{"journal_entry_number": "''"}))
		}, "payment_posting_journal_entry_number_check"},
		{"two postings of a contract in a run", false, func(s payScene) []stmt {
			return with(s, payPosting(s, s.run, nil), payPosting(s, s.run, map[string]string{"first_payment_no": "2", "last_payment_no": "2"}))
		}, "payment_posting_pkey"},
		{"an id twice", false, func(s payScene) []stmt {
			same := map[string]string{"id": "'01a29770-0000-7000-8000-000000000002'"}
			later := id()
			return with(s, payPosting(s, s.run, same), leaseRun(s.leaseRunScene, later, 2, "2026-02-28", 1, 0, 0, 0),
				payPosting(s, later, map[string]string{"id": same["id"], "first_payment_no": "2", "last_payment_no": "2"}))
		}, "payment_posting_id_once"},
		{"a posting of no run", false, func(s payScene) []stmt { return with(s, payPosting(s, id(), nil)) }, "payment_posting_run_fkey"},
		{"a posting of no contract", false, func(s payScene) []stmt {
			return []stmt{leaseRun(s.leaseRunScene, s.run, 1, "2026-01-31", 1, 0, 0, 0), payPosting(s, s.run, nil)}
		}, "payment_posting_contract_fkey"},
		{"a posting changed", false, func(s payScene) []stmt {
			return with(s, payPosting(s, s.run, nil), step(`UPDATE leases.payment_posting SET payment_amount = 1`))
		}, "permission denied"},
		{"a posting deleted", false, func(s payScene) []stmt {
			return with(s, payPosting(s, s.run, nil), step(`DELETE FROM leases.payment_posting`))
		}, "permission denied"},
		{"a run with its payments", false, func(s payScene) []stmt { return with(s, payRun(s, 1, 100)) }, ""},
		{"a run with payments of no amount", false, func(s payScene) []stmt { return with(s, payRun(s, 1, 0)) }, "run_payments_posted_check"},
		{"a run with an amount of no payment", false, func(s payScene) []stmt { return with(s, payRun(s, 0, 100)) }, "run_payments_posted_check"},
		{"a run with more payment postings than contracts", false, func(s payScene) []stmt { return with(s, payRun(s, 2, 100)) },
			"run_payment_count_check"},
		{"a run with a negative amount", false, func(s payScene) []stmt { return with(s, payRun(s, 1, -100)) }, "run_payment_amount_check"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := payScene{leaseRunScene: leaseRunScene{tenant: id(), contract: id(), run: id()}, invoice: c.invoice}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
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

// TestLeasePaymentPostingForTheOwner (V102, migration 000634): the owner,
// whom no grant holds back, posts no payment twice, none of a contract the
// invoice posts and none of a superseded version either.
func TestLeasePaymentPostingForTheOwner(t *testing.T) {
	need(t)
	for name, c := range map[string]struct {
		invoice bool
		run     func(s payScene) []stmt
		want    string
	}{
		"a payment posted twice": {false, func(s payScene) []stmt {
			later := id()
			return append(s.setup(), payPosting(s, s.run, nil), leaseRun(s.leaseRunScene, later, 2, "2026-02-28", 1, 0, 0, 0), payPosting(s, later, nil))
		}, "lease_payment_posted_once"},
		"a contract the invoice posts": {true, func(s payScene) []stmt { return append(s.setup(), payPosting(s, s.run, nil)) },
			"lease_payment_posted_by_run"},
		"a superseded version": {false, func(s payScene) []stmt {
			return append(s.setup(), activate(s.contract, 900, 1000), remeasured(modScene{tenant: s.tenant, contract: s.contract}), payPosting(s, s.run, nil))
		}, "lease_schedule_of_current_version"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			s := payScene{leaseRunScene: leaseRunScene{tenant: id(), contract: id(), run: id()}, invoice: c.invoice}
			failsWith(t, all(tx, c.run(s)...), c.want)
		})
	}
}

// TestLeasePaymentPostingRevert (V102, migration 000634's down): the revert
// is refused while a contract's payments are posted by the run, a payment
// posting is kept or a run counted payments, each alone: the previous
// version would read such a contract as one the invoice posts and lose
// which payments were posted.
func TestLeasePaymentPostingRevert(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000634_lease_payment_posting").Down
	for name, scene := range map[string]func(s payScene) []stmt{
		"a contract posted by the run": func(s payScene) []stmt { return s.leaseRunScene.setup()[:1] },
		"a payment posting kept":       func(s payScene) []stmt { return []stmt{payPosting(s, s.run, nil)} },
		"a run that posted payments":   func(s payScene) []stmt { return []stmt{payRun(s, 1, 100)} },
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			s := payScene{leaseRunScene: leaseRunScene{tenant: id(), contract: id(), run: id()}}
			// Other tests' committed rows would answer the guard for this
			// scene; the scene alone is read, and replica skips the foreign
			// keys and triggers its rows would need. Its row locks last until
			// the rollback, a moment.
			stmts := []stmt{step(`SET LOCAL session_replication_role = replica`), step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String()),
				step(`DELETE FROM leases.payment_posting`), step(`UPDATE leases.contract SET payment_posting = 'invoice' WHERE payment_posting <> 'invoice'`),
				step(`UPDATE leases.run SET payment_count = 0, payment_amount = 0 WHERE payment_count <> 0 OR payment_amount <> 0`)}
			stmts = append(stmts, scene(s)...)
			if name == "a contract posted by the run" {
				stmts = append(stmts, step(`UPDATE leases.contract SET payment_posting = 'run' WHERE id = $1`, s.contract))
			}
			if err := all(tx, stmts...); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "reverting would lose which payments were posted")
		})
	}
}
