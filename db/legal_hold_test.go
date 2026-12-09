package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestLegalHoldRules (V494, migration 000574; ADR-0079 §13): a hold
// covers a partner, by id and number, or a company's fiscal year, never
// both and nothing else; it has a reason of more than white space; a
// release has when, by whom and why, and a released hold is not changed
// again, by the owner either; what a hold covers, its reason and who
// placed it never change, and no hold is deleted. A deletion run's
// subject may be skipped for a legal hold.
func TestLegalHoldRules(t *testing.T) {
	need(t)
	const (
		partner = `INSERT INTO records.legal_hold (tenant_id, id, scope, partner_id, partner_number, reason, created_by, updated_by)
			VALUES ($1, $2, 'business_partner', $1, 'BP1', 'Dispute', $1, $1)`
		year = `INSERT INTO records.legal_hold (tenant_id, id, scope, legal_entity_id, fiscal_year, reason, created_by, updated_by)
			VALUES ($1, $2, 'fiscal_year', $1, 2025, 'Audit', $1, $1)`
		released = `UPDATE records.legal_hold SET released_at = now(), released_by = updated_by, release_reason = 'Closed', version = version + 1 WHERE id = $1`
		hold     = `INSERT INTO records.legal_hold (tenant_id, id, scope, partner_id, partner_number, legal_entity_id, fiscal_year, reason, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $1, $1)`
	)
	type scene struct{ tenant, hold uuid.UUID }
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"a partner's hold", func(s scene) []stmt { return []stmt{step(partner, s.tenant, s.hold)} }, ""},
		{"a year's hold", func(s scene) []stmt { return []stmt{step(year, s.tenant, s.hold)} }, ""},
		{"an unknown scope", func(s scene) []stmt {
			return []stmt{step(hold, s.tenant, s.hold, "document", s.tenant, "BP1", nil, nil, "r")}
		}, "legal_hold_scope_check"},
		{"a partner's hold with a year", func(s scene) []stmt {
			return []stmt{step(hold, s.tenant, s.hold, "business_partner", s.tenant, "BP1", nil, 2025, "r")}
		}, "legal_hold_target_check"},
		{"a partner's hold without its number", func(s scene) []stmt {
			return []stmt{step(hold, s.tenant, s.hold, "business_partner", s.tenant, nil, nil, nil, "r")}
		}, "legal_hold_target_check"},
		{"a year's hold without its company", func(s scene) []stmt {
			return []stmt{step(hold, s.tenant, s.hold, "fiscal_year", nil, nil, nil, 2025, "r")}
		}, "legal_hold_target_check"},
		{"a year's hold with a partner", func(s scene) []stmt {
			return []stmt{step(hold, s.tenant, s.hold, "fiscal_year", s.tenant, "BP1", s.tenant, 2025, "r")}
		}, "legal_hold_target_check"},
		{"year 1899", func(s scene) []stmt {
			return []stmt{step(hold, s.tenant, s.hold, "fiscal_year", nil, nil, s.tenant, 1899, "r")}
		}, "legal_hold_fiscal_year_check"},
		{"a partner number of 41 characters", func(s scene) []stmt {
			return []stmt{step(hold, s.tenant, s.hold, "business_partner", s.tenant, strings.Repeat("n", 41), nil, nil, "r")}
		}, "legal_hold_partner_number_check"},
		{"a blank reason", func(s scene) []stmt {
			return []stmt{step(hold, s.tenant, s.hold, "business_partner", s.tenant, "BP1", nil, nil, " ")}
		}, "legal_hold_reason_check"},
		{"a reason of 2,001 characters", func(s scene) []stmt {
			return []stmt{step(hold, s.tenant, s.hold, "business_partner", s.tenant, "BP1", nil, nil, strings.Repeat("r", 2001))}
		}, "legal_hold_reason_check"},
		{"version 0", func(s scene) []stmt {
			return []stmt{step(`INSERT INTO records.legal_hold (tenant_id, id, scope, legal_entity_id, fiscal_year, reason, version, created_by, updated_by)
				VALUES ($1, $2, 'fiscal_year', $1, 2025, 'Audit', 0, $1, $1)`, s.tenant, s.hold)}
		}, "legal_hold_version_check"},
		{"released", func(s scene) []stmt { return []stmt{step(year, s.tenant, s.hold), step(released, s.hold)} }, ""},
		{"released without why", func(s scene) []stmt {
			return []stmt{step(year, s.tenant, s.hold),
				step(`UPDATE records.legal_hold SET released_at = now(), released_by = updated_by, version = version + 1 WHERE id = $1`, s.hold)}
		}, "legal_hold_released_check"},
		{"released with a blank reason", func(s scene) []stmt {
			return []stmt{step(year, s.tenant, s.hold),
				step(`UPDATE records.legal_hold SET released_at = now(), released_by = updated_by, release_reason = ' ', version = version + 1 WHERE id = $1`, s.hold)}
		}, "legal_hold_release_reason_check"},
		{"a release reason without the release", func(s scene) []stmt {
			return []stmt{step(year, s.tenant, s.hold), step(`UPDATE records.legal_hold SET release_reason = 'Closed', version = version + 1 WHERE id = $1`, s.hold)}
		}, "legal_hold_released_check"},
		{"a released hold changed, by the owner", func(s scene) []stmt {
			return []stmt{step(year, s.tenant, s.hold), step(released, s.hold), step(`SET LOCAL ROLE erp_owner`),
				step(`UPDATE records.legal_hold SET released_at = NULL, released_by = NULL, release_reason = NULL WHERE id = $1`, s.hold)}
		}, "legal_hold_released_once"},
		{"the year changed", func(s scene) []stmt {
			return []stmt{step(year, s.tenant, s.hold), step(`UPDATE records.legal_hold SET fiscal_year = 2024 WHERE id = $1`, s.hold)}
		}, "permission denied"},
		{"the reason changed", func(s scene) []stmt {
			return []stmt{step(year, s.tenant, s.hold), step(`UPDATE records.legal_hold SET reason = 'Other' WHERE id = $1`, s.hold)}
		}, "permission denied"},
		{"who placed it changed", func(s scene) []stmt {
			return []stmt{step(year, s.tenant, s.hold), step(`UPDATE records.legal_hold SET created_by = gen_random_uuid() WHERE id = $1`, s.hold)}
		}, "permission denied"},
		{"a hold deleted", func(s scene) []stmt {
			return []stmt{step(year, s.tenant, s.hold), step(`DELETE FROM records.legal_hold`)}
		}, "permission denied"},
		{"a subject skipped for a legal hold", func(s scene) []stmt {
			return []stmt{step(`INSERT INTO records.deletion_run (tenant_id, id, config_version, subject_count, requested_by) VALUES ($1, $2, 1, 1, $1)`, s.tenant, s.hold),
				step(`INSERT INTO records.deletion_run_subject (tenant_id, run_id, partner_id, partner_number, blocked_at, retention_years, retention_ends)
					VALUES ($1, $2, $1, 'BP1', now(), 0, current_date)`, s.tenant, s.hold),
				step(`UPDATE records.deletion_run_subject SET status = 'skipped', skip_reason = 'legal_hold', settled_at = now() WHERE run_id = $1`, s.hold)}
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), hold: id()}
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

// TestLegalHoldTouched (migration 000574): releasing a hold moves its
// updated_at, which the application cannot set itself.
func TestLegalHoldTouched(t *testing.T) {
	need(t)
	tenant, hold := id(), id()
	var moved bool
	err := asApp(t, tenant, func(tx pgx.Tx) error {
		ctx := context.Background()
		if _, err := tx.Exec(ctx, `INSERT INTO records.legal_hold (tenant_id, id, scope, legal_entity_id, fiscal_year, reason, created_by, updated_by,
				created_at, updated_at)
			VALUES ($1, $2, 'fiscal_year', $1, 2025, 'Audit', $1, $1, '2026-01-01', '2026-01-01')`, tenant, hold); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE records.legal_hold SET released_at = now(), released_by = updated_by, release_reason = 'Closed', version = version + 1
			WHERE id = $1 RETURNING updated_at > '2026-01-01' AND created_at = '2026-01-01'`, hold).Scan(&moved)
	})
	if err != nil || !moved {
		t.Errorf("got %v and moved %v, want the release to move updated_at alone", err, moved)
	}
}

// TestLegalHoldDownRefused (migration 000574): the down refuses, rather
// than drops, a legal hold, active or released, and a deletion run's
// subject skipped for one, which the previous version's check cannot hold
// (06 §6.4).
func TestLegalHoldDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000574_records_legal_hold").Down
	for name, release := range map[string]bool{"an active hold": false, "a released hold": true} {
		t.Run(name, func(t *testing.T) {
			tenant, hold := id(), id()
			steps := []stmt{step(`INSERT INTO records.legal_hold (tenant_id, id, scope, legal_entity_id, fiscal_year, reason, created_by, updated_by)
				VALUES ($1, $2, 'fiscal_year', $1, 2025, 'Audit', $1, $1)`, tenant, hold)}
			if release {
				steps = append(steps, step(`UPDATE records.legal_hold SET released_at = now(), released_by = updated_by, release_reason = 'Closed', version = 2 WHERE id = $1`, hold))
			}
			downRefused(t, down, tenant, steps, "legal_holds_kept")
		})
	}
	tenant, run := id(), id()
	downRefused(t, down, tenant, []stmt{
		step(`INSERT INTO records.deletion_run (tenant_id, id, config_version, subject_count, requested_by) VALUES ($1, $2, 1, 1, $1)`, tenant, run),
		step(`INSERT INTO records.deletion_run_subject (tenant_id, run_id, partner_id, partner_number, blocked_at, retention_years, retention_ends, status, skip_reason,
			settled_at) VALUES ($1, $2, $1, 'BP1', now(), 0, current_date, 'skipped', 'legal_hold', now())`, tenant, run),
	}, "legal_holds_kept")
}
