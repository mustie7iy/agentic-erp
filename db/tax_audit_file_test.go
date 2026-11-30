package db

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestTaxAuditFileRules (T65g, migration 000525; ADR-0061 §10): an audit
// file is of a registration of the tenant, for a period of one day to 371
// days, in format FAFv1.0.0; a ready file names its object, hash, size and
// counts, and when, a failed one its code, and neither is changed again,
// by the application or the owner; what a file covers and who asked never
// change, and no file is deleted.
func TestTaxAuditFileRules(t *testing.T) {
	need(t)
	const insertReg = `INSERT INTO tax.registration (tenant_id, id, code, legal_entity_id, group_member_ids, authority, number_cipher,
		number_fingerprint, number_last4, return_type, frequency, first_period_start, created_by, updated_by)
		VALUES ($1, $2, 'FTA_VAT', $3, '{}', 'FTA', '\x01', repeat('a', 64), '0003', 'VAT201', 'quarterly', '2026-01-01', $4, $4)`
	const insert = `INSERT INTO tax.audit_file (tenant_id, id, registration_id, period_from, period_to, operation_id, requested_by)
		VALUES ($1, $2, $3, $4, $5, gen_random_uuid(), $6)`
	const ready = `UPDATE tax.audit_file SET status = 'ready', object_key = 'k', sha256 = sha256('f'), size_bytes = 10, purchase_lines = 1,
		supply_lines = 2, ledger_lines = 3, ready_at = now(), version = version + 1 WHERE id = $1`
	const fail = `UPDATE tax.audit_file SET status = 'failed', failure_code = 'tax.audit_file_tax_code_unmapped', version = version + 1 WHERE id = $1`
	type scene struct {
		f        fixture
		reg, doc any
	}
	queue := func(s scene) stmt {
		return step(insert, s.f.tenant, s.doc, s.reg, "2026-07-01", "2026-09-30", s.f.actor)
	}
	reg := func(s scene) stmt { return step(insertReg, s.f.tenant, s.reg, s.f.entity, s.f.actor) }
	set := func(columns string) func(s scene) []stmt {
		return func(s scene) []stmt {
			return []stmt{reg(s), queue(s), step(`UPDATE tax.audit_file SET `+columns+`, version = version + 1 WHERE id = $1`, s.doc)}
		}
	}
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"a file", func(s scene) []stmt { return []stmt{reg(s), queue(s)} }, ""},
		{"of no registration", func(s scene) []stmt { return []stmt{queue(s)} }, "audit_file_tenant_id_registration_id_fkey"},
		{"of one day", func(s scene) []stmt {
			return []stmt{reg(s), step(insert, s.f.tenant, s.doc, s.reg, "2026-07-01", "2026-07-01", s.f.actor)}
		}, ""},
		{"of 371 days", func(s scene) []stmt {
			return []stmt{reg(s), step(insert, s.f.tenant, s.doc, s.reg, "2026-01-01", "2027-01-06", s.f.actor)}
		}, ""},
		{"of 372 days", func(s scene) []stmt {
			return []stmt{reg(s), step(insert, s.f.tenant, s.doc, s.reg, "2026-01-01", "2027-01-07", s.f.actor)}
		}, "audit_file_period_check"},
		{"ending before it starts", func(s scene) []stmt {
			return []stmt{reg(s), step(insert, s.f.tenant, s.doc, s.reg, "2026-07-01", "2026-06-30", s.f.actor)}
		}, "audit_file_period_check"},
		{"of another format", set(`format_version = 'FAFv2.0.0'`), "permission denied"},
		{"inserted in another format", func(s scene) []stmt {
			return []stmt{reg(s), step(`INSERT INTO tax.audit_file (tenant_id, id, registration_id, period_from, period_to, operation_id, requested_by,
				format_version) VALUES ($1, $2, $3, '2026-07-01', '2026-09-30', gen_random_uuid(), $4, 'FAFv2.0.0')`, s.f.tenant, s.doc, s.reg, s.f.actor)}
		}, "audit_file_format_check"},
		{"ready", func(s scene) []stmt { return []stmt{reg(s), queue(s), step(ready, s.doc)} }, ""},
		{"ready without its counts", set(`status = 'ready', object_key = 'k', sha256 = sha256('f'), size_bytes = 10, ready_at = now()`), "audit_file_ready_check"},
		{"ready without its object", set(`status = 'ready', sha256 = sha256('f'), size_bytes = 10, purchase_lines = 1, supply_lines = 2,
			ledger_lines = 3, ready_at = now()`), "audit_file_ready_check"},
		{"queued with a hash", set(`sha256 = sha256('f')`), "audit_file_ready_check"},
		{"a hash of 16 bytes", set(`status = 'ready', object_key = 'k', sha256 = '\x00112233445566778899aabbccddeeff'::bytea, size_bytes = 10,
			purchase_lines = 1, supply_lines = 2, ledger_lines = 3, ready_at = now()`), "audit_file_figures_check"},
		{"an empty file", set(`status = 'ready', object_key = 'k', sha256 = sha256('f'), size_bytes = 0, purchase_lines = 1, supply_lines = 2,
			ledger_lines = 3, ready_at = now()`), "audit_file_figures_check"},
		{"a negative count", set(`status = 'ready', object_key = 'k', sha256 = sha256('f'), size_bytes = 10, purchase_lines = -1, supply_lines = 2,
			ledger_lines = 3, ready_at = now()`), "audit_file_figures_check"},
		{"failed", func(s scene) []stmt { return []stmt{reg(s), queue(s), step(fail, s.doc)} }, ""},
		{"failed without a code", set(`status = 'failed'`), "audit_file_failed_check"},
		{"an unknown status", set(`status = 'running'`), "audit_file_status_check"},
		{"version 0", func(s scene) []stmt {
			return []stmt{reg(s), step(`INSERT INTO tax.audit_file (tenant_id, id, registration_id, period_from, period_to, operation_id, requested_by,
				version) VALUES ($1, $2, $3, '2026-07-01', '2026-09-30', gen_random_uuid(), $4, 0)`, s.f.tenant, s.doc, s.reg, s.f.actor)}
		}, "audit_file_version_check"},
		{"a ready file failed", func(s scene) []stmt { return []stmt{reg(s), queue(s), step(ready, s.doc), step(fail, s.doc)} }, "audit_file_settled_fixed"},
		{"a failed file made ready", func(s scene) []stmt { return []stmt{reg(s), queue(s), step(fail, s.doc), step(ready, s.doc)} }, "audit_file_settled_fixed"},
		{"a ready file's object changed, by the owner", func(s scene) []stmt {
			return []stmt{reg(s), queue(s), step(ready, s.doc), step(`SET LOCAL ROLE erp_owner`),
				step(`UPDATE tax.audit_file SET object_key = 'other' WHERE id = $1`, s.doc)}
		}, "audit_file_settled_fixed"},
		{"the period changed", set(`period_to = '2026-08-31'`), "permission denied"},
		{"the requester changed", set(`requested_by = gen_random_uuid()`), "permission denied"},
		{"a file deleted", func(s scene) []stmt { return []stmt{reg(s), queue(s), step(`DELETE FROM tax.audit_file`)} }, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{f: newFixture(t), reg: id(), doc: id()}
			err := asApp(t, s.f.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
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

// TestTaxAuditFileTouched (T65g, migration 000525): settling a file moves
// its updated_at, which the application cannot set itself.
func TestTaxAuditFileTouched(t *testing.T) {
	need(t)
	f := newFixture(t)
	reg, doc := id(), id()
	var moved bool
	err := asApp(t, f.tenant, func(tx pgx.Tx) error {
		ctx := context.Background()
		if _, err := tx.Exec(ctx, `INSERT INTO tax.registration (tenant_id, id, code, legal_entity_id, group_member_ids, authority, number_cipher,
				number_fingerprint, number_last4, return_type, frequency, first_period_start, created_by, updated_by)
			VALUES ($1, $2, 'FTA_VAT', $3, '{}', 'FTA', '\x01', repeat('a', 64), '0003', 'VAT201', 'quarterly', '2026-01-01', $4, $4)`,
			f.tenant, reg, f.entity, f.actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tax.audit_file (tenant_id, id, registration_id, period_from, period_to, operation_id, requested_by,
				created_at, updated_at) VALUES ($1, $2, $3, '2026-07-01', '2026-09-30', gen_random_uuid(), $4, '2026-01-01', '2026-01-01')`,
			f.tenant, doc, reg, f.actor); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE tax.audit_file SET status = 'failed', failure_code = 'x', version = version + 1 WHERE id = $1
			RETURNING updated_at > '2026-01-01' AND created_at = '2026-01-01'`, doc).Scan(&moved)
	})
	if err != nil || !moved {
		t.Errorf("got %v and moved %v, want the change to move updated_at alone", err, moved)
	}
}

// TestTaxAuditFilePermissions (T65g, migration 000525): generating and
// reading audit files are seeded, neither an approval permission.
func TestTaxAuditFilePermissions(t *testing.T) {
	need(t)
	rows, err := testDB.Query(context.Background(), `SELECT code FROM ref.permission WHERE code LIKE 'tax.audit_file.%' AND NOT is_approval ORDER BY code`)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(codes, " "), "tax.audit_file.generate tax.audit_file.read"; got != want {
		t.Errorf("got %v, want %s", codes, want)
	}
}
