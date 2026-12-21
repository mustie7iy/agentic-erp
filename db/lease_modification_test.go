package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// modScene is an active contract of 12 monthly payments with its first
// schedule version's line 1 and 2 stored, in a tenant.
type modScene struct{ tenant, contract uuid.UUID }

func (s modScene) setup() []stmt {
	return []stmt{step(`INSERT INTO leases.contract (tenant_id, id, document_number, legal_entity_id, lessor_id, commencement_date, term_months,
			payment_amount, currency, payment_frequency, payment_timing, annual_rate, cost_center_id, status, created_by, updated_by)
		VALUES ($1, $2, 'LC1', $1, $1, '2026-01-01', 12, 100, 'EUR', 'monthly', 'advance', 5, $1, 'draft', $1, $1)`, s.tenant, s.contract),
		modLine(s, 1, 1), modLine(s, 1, 2), activate(s.contract, 900, 1000)}
}

// modLine is a schedule line of the version, of zero amounts.
func modLine(s modScene, version, no int) stmt {
	return step(`INSERT INTO leases.schedule_line (tenant_id, contract_id, schedule_version, line_no, period_start, period_end, opening_liability,
			payment, interest, closing_liability, depreciation, right_of_use_closing)
		VALUES ($1, $2, $3, $4, make_date(2026, $4, 1), (make_date(2026, $4, 1) + interval '1 month' - interval '1 day')::date, 0, 0, 0, 0, 0, 0)`,
		s.tenant, s.contract, version, no)
}

// remeasured moves the contract to its next schedule version and payments'
// revision with a new payment, as a modification does.
func remeasured(s modScene) stmt {
	return step(`UPDATE leases.contract SET payment_amount = 110, payments_revision = payments_revision + 1, schedule_version = schedule_version + 1,
		version = version + 1 WHERE id = $1`, s.contract)
}

// modColumns are a modification's columns, each with the value of a valid
// rent change of the scene's contract making version $3.
var modColumns = [][2]string{{"tenant_id", "$1"}, {"contract_id", "$2"}, {"id", "gen_random_uuid()"}, {"schedule_version", "$3"},
	{"contract_version", "3"}, {"kind", "'reassessment'"}, {"effective_date", "'2026-01-20'"}, {"changes_from", "'2026-02-01'"},
	{"first_line_no", "2"}, {"term_months_before", "12"}, {"term_months_after", "12"}, {"payment_before", "100"}, {"payment_after", "110"},
	{"rate_before", "5"}, {"rate_after", "5"}, {"liability_before", "1000"}, {"liability_after", "1100"}, {"right_of_use_before", "950"},
	{"right_of_use_after", "1050"}, {"profit_or_loss", "0"}, {"reason", "'Indexed.'"}, {"journal_entry_id", "gen_random_uuid()"},
	{"journal_entry_year", "2026"}, {"journal_entry_number", "'100002'"}, {"created_by", "$1"}}

// modification is a modification of the scene's contract making the
// version, with the columns given set to the SQL literals given instead.
func modification(s modScene, version int, set map[string]string) stmt {
	var columns, values []string
	for _, c := range modColumns {
		value := c[1]
		if v, ok := set[c[0]]; ok {
			value = v
		}
		columns, values = append(columns, c[0]), append(values, value)
	}
	return step(`INSERT INTO leases.modification (`+strings.Join(columns, ", ")+`) VALUES (`+strings.Join(values, ", ")+`)`,
		s.tenant, s.contract, version)
}

// TestLeaseModificationRules (V093, V105, migration 000590; ADR-0073 §12):
// an active contract moves to its next schedule version only with its
// next payments' revision, which takes payments until the version's lines
// are written; lines and a modification are of the version the contract
// reads; a modification changes the rent or the term, applies from its
// agreement on, balances, names an entry exactly when something moved,
// is one per version and insert-only; a run posts the current version's
// lines alone.
func TestLeaseModificationRules(t *testing.T) {
	need(t)
	pay := func(s modScene, revision int) stmt {
		return step(`INSERT INTO leases.payment (tenant_id, contract_id, revision, payment_no, due_date, amount) VALUES ($1, $2, $3, 1, '2026-01-01', 100)`,
			s.tenant, s.contract, revision)
	}
	done := func(s modScene, set map[string]string) []stmt {
		return append(s.setup(), remeasured(s), pay(s, 2), modLine(s, 2, 1), modLine(s, 2, 2), modification(s, 2, set))
	}
	cases := []struct {
		name string
		run  func(s modScene) []stmt
		want string // empty: allowed
	}{
		{"a remeasurement", func(s modScene) []stmt { return done(s, nil) }, ""},
		{"the version moved alone", func(s modScene) []stmt {
			return append(s.setup(), step(`UPDATE leases.contract SET schedule_version = 2, version = version + 1 WHERE id = $1`, s.contract))
		}, "lease_contract_fixed_once_active"},
		{"the version skipped", func(s modScene) []stmt {
			return append(s.setup(), step(`UPDATE leases.contract SET payment_amount = 110, payments_revision = 2, schedule_version = 3,
				version = version + 1 WHERE id = $1`, s.contract))
		}, "lease_contract_fixed_once_active"},
		{"a draft's version", func(s modScene) []stmt {
			return []stmt{s.setup()[0], step(`UPDATE leases.contract SET schedule_version = 2, version = version + 1 WHERE id = $1`, s.contract)}
		}, "lease_contract_fixed_once_active"},
		{"a remeasured contract's frequency", func(s modScene) []stmt {
			return append(s.setup(), step(`UPDATE leases.contract SET payment_frequency = 'quarterly', payments_revision = 2, schedule_version = 2,
				version = version + 1 WHERE id = $1`, s.contract))
		}, "lease_contract_fixed_once_active"},
		{"a version 0", func(s modScene) []stmt { return []stmt{modLine(s, 0, 1)} }, "schedule_line_version_check"},
		{"a line of a superseded version", func(s modScene) []stmt { return append(s.setup(), remeasured(s), modLine(s, 1, 3)) },
			"lease_schedule_of_current_version"},
		{"payments of an active contract before a remeasurement", func(s modScene) []stmt {
			return append(s.setup(), step(`UPDATE leases.contract SET payments_revision = 2, version = version + 1 WHERE id = $1`, s.contract), pay(s, 2))
		}, "lease_contract_fixed_once_active"},
		{"payments after the version's lines", func(s modScene) []stmt {
			return append(s.setup(), remeasured(s), modLine(s, 2, 1), pay(s, 2))
		}, "lease_payment_of_current_draft"},
		{"a modification of a superseded version", func(s modScene) []stmt {
			return append(done(s, nil), modification(s, 1, nil))
		}, "lease_schedule_of_current_version"},
		{"a modification of the first version", func(s modScene) []stmt { return append(s.setup(), modification(s, 1, nil)) },
			"modification_version_check"},
		{"a modification of a version not read", func(s modScene) []stmt {
			return append(s.setup(), modification(s, 2, nil))
		}, "lease_schedule_of_current_version"},
		{"two modifications of a version", func(s modScene) []stmt { return append(done(s, nil), modification(s, 2, nil)) }, "modification_pkey"},
		{"a modification changing nothing", func(s modScene) []stmt {
			return done(s, map[string]string{"payment_after": "100", "liability_after": "1000", "right_of_use_after": "950", "journal_entry_id": "NULL",
				"journal_entry_year": "NULL", "journal_entry_number": "NULL"})
		}, "modification_changes_check"},
		{"changes before the agreement", func(s modScene) []stmt {
			return done(s, map[string]string{"effective_date": "'2026-02-02'"})
		}, "modification_dates_check"},
		{"an entry that does not balance", func(s modScene) []stmt {
			return done(s, map[string]string{"right_of_use_after": "1040"})
		}, "modification_balance_check"},
		{"no entry for what moved", func(s modScene) []stmt {
			return done(s, map[string]string{"journal_entry_id": "NULL", "journal_entry_year": "NULL", "journal_entry_number": "NULL"})
		}, "modification_entry_check"},
		{"an unknown kind", func(s modScene) []stmt {
			return done(s, map[string]string{"kind": "'rebate'"})
		}, "modification_kind_check"},
		{"a reason of white space", func(s modScene) []stmt {
			return done(s, map[string]string{"reason": "' '"})
		}, "modification_reason_check"},
		{"a modification from line 1", func(s modScene) []stmt {
			return done(s, map[string]string{"first_line_no": "1"})
		}, "modification_first_line_check"},
		{"a negative asset", func(s modScene) []stmt {
			return done(s, map[string]string{"payment_after": "1", "liability_after": "0", "right_of_use_after": "-50"})
		}, "modification_right_of_use_after_check"},
		{"a contract version 0", func(s modScene) []stmt {
			return []stmt{step(`INSERT INTO leases.contract (tenant_id, id, document_number, legal_entity_id, lessor_id, commencement_date, term_months,
				payment_amount, currency, payment_frequency, payment_timing, annual_rate, cost_center_id, status, schedule_version, created_by, updated_by)
				VALUES ($1, $2, 'LC1', $1, $1, '2026-01-01', 12, 100, 'EUR', 'monthly', 'advance', 5, $1, 'draft', 0, $1, $1)`, s.tenant, s.contract)}
		}, "contract_schedule_version_check"},
		{"a contract version before 2", func(s modScene) []stmt { return done(s, map[string]string{"contract_version": "1"}) },
			"modification_contract_version_check"},
		{"a term before of 0", func(s modScene) []stmt { return done(s, map[string]string{"term_months_before": "0"}) }, "modification_term_before_check"},
		{"a term after of 601", func(s modScene) []stmt { return done(s, map[string]string{"term_months_after": "601"}) }, "modification_term_after_check"},
		{"a payment before of 0", func(s modScene) []stmt { return done(s, map[string]string{"payment_before": "0"}) }, "modification_payment_before_check"},
		{"a payment after of 0", func(s modScene) []stmt { return done(s, map[string]string{"payment_after": "0"}) }, "modification_payment_after_check"},
		{"a rate before of 0", func(s modScene) []stmt { return done(s, map[string]string{"rate_before": "0"}) }, "modification_rate_before_check"},
		{"a rate after above 100", func(s modScene) []stmt { return done(s, map[string]string{"rate_after": "100.5"}) }, "modification_rate_after_check"},
		{"a negative liability before", func(s modScene) []stmt {
			return done(s, map[string]string{"liability_before": "-1", "liability_after": "99"})
		}, "modification_liability_before_check"},
		{"a negative liability after", func(s modScene) []stmt {
			return done(s, map[string]string{"liability_before": "0", "liability_after": "-1", "right_of_use_before": "951", "right_of_use_after": "950"})
		}, "modification_liability_after_check"},
		{"a negative asset before", func(s modScene) []stmt {
			return done(s, map[string]string{"right_of_use_before": "-1", "right_of_use_after": "99"})
		}, "modification_right_of_use_before_check"},
		{"an empty entry number", func(s modScene) []stmt { return done(s, map[string]string{"journal_entry_number": "''"}) },
			"modification_journal_entry_number_check"},
		{"an id twice", func(s modScene) []stmt {
			same := map[string]string{"id": "'01a29770-0000-7000-8000-000000000001'"}
			return append(done(s, same), remeasured(s), pay(s, 3), modLine(s, 3, 1), modification(s, 3, same))
		}, "modification_id_once"},
		{"a posting of a line of another version", func(s modScene) []stmt {
			r := leaseRunScene{tenant: s.tenant, contract: s.contract, run: id()}
			return append(s.setup(), remeasured(s), leaseRun(r, r.run, 1, "2026-01-31", 1, 1, 5, 90),
				step(`INSERT INTO leases.run_posting (tenant_id, run_id, contract_id, id, schedule_version, first_line_no, last_line_no, interest_amount,
					depreciation_amount, journal_entry_id, journal_entry_year, journal_entry_number)
					VALUES ($1, $2, $3, gen_random_uuid(), 2, 1, 1, 5, 90, gen_random_uuid(), 2026, '1')`, s.tenant, r.run, s.contract))
		}, "run_posting_first_line_fkey"},
		{"a modification of no contract", func(s modScene) []stmt {
			return []stmt{modification(modScene{tenant: s.tenant, contract: id()}, 2, nil)}
		}, "modification_contract_fkey"},
		{"a modification changed", func(s modScene) []stmt {
			return append(done(s, nil), step(`UPDATE leases.modification SET reason = 'x'`))
		}, "permission denied"},
		{"a modification deleted", func(s modScene) []stmt {
			return append(done(s, nil), step(`DELETE FROM leases.modification`))
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := modScene{tenant: id(), contract: id()}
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

// TestLeaseModificationForTheOwner (V093, V105, migration 000590): the
// owner, whom no grant holds back, writes no line of a superseded version
// and posts no run of one either.
func TestLeaseModificationForTheOwner(t *testing.T) {
	need(t)
	for name, run := range map[string]func(s modScene) []stmt{
		"a line of a superseded version": func(s modScene) []stmt { return append(s.setup(), remeasured(s), modLine(s, 1, 3)) },
		"a run posting a superseded version": func(s modScene) []stmt {
			r := leaseRunScene{tenant: s.tenant, contract: s.contract, run: id()}
			return append(s.setup(), remeasured(s), modLine(s, 2, 1), leaseRun(r, r.run, 1, "2026-01-31", 1, 1, 5, 90),
				leaseRunPosting(r, r.run, 1, 1, 5, 90, "100001"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			failsWith(t, all(tx, run(modScene{tenant: id(), contract: id()})...), "lease_schedule_of_current_version")
		})
	}
}

// TestLeaseModificationRevert (V093, V105, migration 000590's down): the
// revert is refused while a contract was remeasured, a modification is
// kept, or a company names or named a gain or loss account, each alone;
// the previous version would not tell superseded schedule lines from
// current ones, and its key check cannot hold the accounts.
func TestLeaseModificationRevert(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000590_lease_modification").Down
	for name, scene := range map[string]func(s modScene) []stmt{
		"a contract remeasured": func(s modScene) []stmt { return append(s.setup(), remeasured(s)) },
		"a modification kept":   func(s modScene) []stmt { return []stmt{modification(s, 2, nil)} },
		"a gain account": func(s modScene) []stmt {
			return []stmt{step(`INSERT INTO ledger.account_determination (tenant_id, legal_entity_id, key, account_id, updated_by)
				VALUES ($1, $1, 'lease_modification_gain', $1, $1)`, s.tenant)}
		},
		"a loss account removed": func(s modScene) []stmt {
			return []stmt{step(`INSERT INTO ledger.account_determination_removal (tenant_id, legal_entity_id, key, account_id, removed_by)
				VALUES ($1, $1, 'lease_modification_loss', $1, $1)`, s.tenant)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			s := modScene{tenant: id(), contract: id()}
			// Other tests' committed rows would answer the guard for this
			// scene; the scene alone is read, and replica skips the foreign
			// keys and triggers its rows would need. Its row locks last until
			// the rollback, a moment.
			if err := all(tx, append([]stmt{step(`SET LOCAL session_replication_role = replica`),
				step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String()),
				step(`DELETE FROM leases.modification`), step(`UPDATE leases.contract SET schedule_version = 1 WHERE schedule_version > 1`),
				step(`DELETE FROM ledger.account_determination WHERE key IN ('lease_modification_gain', 'lease_modification_loss')`),
				step(`DELETE FROM ledger.account_determination_removal WHERE key IN ('lease_modification_gain', 'lease_modification_loss')`)},
				scene(s)...)...); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "reverting would read superseded schedules as current")
		})
	}
}
