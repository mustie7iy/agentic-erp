package db

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// expenseScene is a tenant's expense report ER1 of an employee in a
// company, entered.
type expenseScene struct{ tenant, actor, company, employee, report uuid.UUID }

const (
	expenseHeader = `INSERT INTO payables.expense_report (tenant_id, id, document_number, legal_entity_id, employee_id, report_date, currency,
		description, status, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, '2026-03-20', 'EUR', $6, $7, $8, $8)`
	expenseLineSQL = `INSERT INTO payables.expense_report_line (tenant_id, expense_report_id, line_no, expense_date, expense_type, account_id,
		amount, tax_code, tax_amount, description) VALUES ($1, $2, $3, '2026-03-18', $4, gen_random_uuid(), $5, $6, $7, $8)`
	postExpense = `UPDATE payables.expense_report SET status = 'posted', posting_date = '2026-03-21', journal_entry_year = 2026,
		journal_entry_id = gen_random_uuid(), payment_term_code = 'NT30', net_due_date = '2026-04-19', version = version + 1 WHERE id = $1`
)

func (s expenseScene) header(number string, description any, status string) stmt {
	return step(expenseHeader, s.tenant, s.report, number, s.company, s.employee, description, status, s.actor)
}

func (s expenseScene) entered() stmt { return s.header("ER1", "Trip", "entered") }

// submitted is ER1 submitted, marked as its employee's own or not.
func (s expenseScene) submitted(byEmployee bool) stmt {
	return step(`INSERT INTO payables.expense_report (tenant_id, id, document_number, legal_entity_id, employee_id, report_date, currency, status,
		submitted_by_employee, created_by, updated_by) VALUES ($1, $2, 'ER1', $3, $4, '2026-03-20', 'EUR', 'submitted', $5, $6, $6)`,
		s.tenant, s.report, s.company, s.employee, byEmployee, s.actor)
}

func (s expenseScene) line(no int, expenseType string, amount int, code any, tax int, text any) stmt {
	return step(expenseLineSQL, s.tenant, s.report, no, expenseType, amount, code, tax, text)
}

// TestExpenseReportRules (T87a, migrations 000329, 000599 and 000600;
// ADR-0074): a report is numbered once per company, entered by an
// accountant or submitted marked as its employee's own (V111a), and
// posted once, naming its entry, posting date and terms then and not
// before; posting is its only change, for the tables' owner too, and
// never changes whose report it is; it is never deleted. Its lines have
// a number from 1 to 999, a type code, a gross above zero and the
// tax it holds below the gross, none without a code; they are never
// changed or deleted. Texts are not blank and at most 200 characters.
func TestExpenseReportRules(t *testing.T) {
	need(t)
	owner := step(`SET LOCAL ROLE erp_owner`)
	// The triggers off, as the database's owner: what the CHECK constraints
	// refuse on their own, behind the lifecycle trigger.
	replica := []stmt{step(`RESET ROLE`), step(`SET LOCAL session_replication_role = replica`)}
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s expenseScene) error
		want string // empty: allowed
	}{
		{"entered with its lines, then posted", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "TRAVEL", 11900, "V1", 1900, "Train"), s.line(2, "MEALS", 5000, nil, 0, nil), step(postExpense, s.report))
		}, ""},
		{"submitted by the employee with its lines, then posted", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), s.line(1, "TRAVEL", 11900, "V1", 1900, "Train"), step(postExpense, s.report))
		}, ""},
		{"submitted, not by the employee", func(tx pgx.Tx, s expenseScene) error { return all(tx, s.submitted(false)) }, "expense_report_submitted_check"},
		{"entered, as by the employee", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, step(`INSERT INTO payables.expense_report (tenant_id, id, document_number, legal_entity_id, employee_id, report_date, currency,
				status, submitted_by_employee, created_by, updated_by) VALUES ($1, $2, 'ER1', $3, $4, '2026-03-20', 'EUR', 'entered', true, $5, $5)`,
				s.tenant, s.report, s.company, s.employee, s.actor))
		}, "expense_report_submitted_check"},
		{"a submitted report entered instead", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), step(`UPDATE payables.expense_report SET status = 'entered', version = version + 1 WHERE id = $1`, s.report))
		}, "only an entered or submitted report changes"},
		{"a number issued twice in the company", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), step(expenseHeader, s.tenant, id(), "ER1", s.company, s.employee, nil, "entered", s.actor))
		}, "expense_report_number_once"},
		{"an empty number", func(tx pgx.Tx, s expenseScene) error { return all(tx, s.header("", nil, "entered")) }, "expense_report_document_number_check"},
		{"a number of 41 characters", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.header(strings.Repeat("1", 41), nil, "entered"))
		}, "expense_report_document_number_check"},
		{"a blank description", func(tx pgx.Tx, s expenseScene) error { return all(tx, s.header("ER1", " ", "entered")) }, "expense_report_description_check"},
		{"a description of 201 characters", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.header("ER1", strings.Repeat("x", 201), "entered"))
		}, "expense_report_description_check"},
		{"an unknown status", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, append(replica, s.header("ER1", nil, "paid"))...)
		},
			"expense_report_status_check"},
		{"entered as posted", func(tx pgx.Tx, s expenseScene) error { return all(tx, s.header("ER1", nil, "posted")) }, "an expense report is entered or submitted first"},
		{"posted without its entry, the triggers off", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, append(replica, s.header("ER1", nil, "posted"))...)
		}, "expense_report_posted"},
		{"entered as posted with its entry, by the tables' owner", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, owner, step(`INSERT INTO payables.expense_report (tenant_id, id, document_number, legal_entity_id, employee_id, report_date,
				currency, status, posting_date, journal_entry_year, journal_entry_id, payment_term_code, net_due_date, created_by, updated_by)
				VALUES ($1, $2, 'ER1', $3, $4, '2026-03-20', 'EUR', 'posted', '2026-03-21', 2026, gen_random_uuid(), 'NT30', '2026-04-19', $5, $5)`,
				s.tenant, s.report, s.company, s.employee, s.actor))
		}, "an expense report is entered or submitted first"},
		{"posted without its terms", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), step(`UPDATE payables.expense_report SET status = 'posted', posting_date = '2026-03-21', journal_entry_year = 2026,
				journal_entry_id = gen_random_uuid(), version = version + 1 WHERE id = $1`, s.report))
		}, "expense_report_posted"},
		{"an entry without being posted, the triggers off", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, append([]stmt{s.entered()}, append(replica,
				step(`UPDATE payables.expense_report SET journal_entry_id = gen_random_uuid(), journal_entry_year = 2026, posting_date = '2026-03-21',
					payment_term_code = 'NT30', net_due_date = '2026-04-19' WHERE id = $1`, s.report))...)...)
		}, "expense_report_posted"},
		{"posted twice", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), step(postExpense, s.report), step(postExpense, s.report))
		}, "only an entered or submitted report changes"},
		{"an entered report's version moved without posting it", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), step(`UPDATE payables.expense_report SET version = version + 1 WHERE id = $1`, s.report))
		}, "only an entered or submitted report changes"},
		{"a posted report entered again, by the tables' owner", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), step(postExpense, s.report), owner, step(`UPDATE payables.expense_report SET status = 'entered', posting_date = NULL,
				journal_entry_year = NULL, journal_entry_id = NULL, payment_term_code = NULL, net_due_date = NULL WHERE id = $1`, s.report))
		}, "only an entered or submitted report changes"},
		{"a submitted report made the accountant's", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), step(`UPDATE payables.expense_report SET submitted_by_employee = false WHERE id = $1`, s.report))
		}, "permission denied"},
		{"a submitted report posted as the accountant's, by the tables' owner", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), owner, step(`UPDATE payables.expense_report SET status = 'posted', submitted_by_employee = false,
				posting_date = '2026-03-21', journal_entry_year = 2026, journal_entry_id = gen_random_uuid(), payment_term_code = 'NT30',
				net_due_date = '2026-04-19', version = version + 1 WHERE id = $1`, s.report))
		}, "stays whose it was"},
		{"the employee changed", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), step(`UPDATE payables.expense_report SET employee_id = gen_random_uuid()`))
		}, "permission denied"},
		{"a report deleted", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), step(`DELETE FROM payables.expense_report`))
		}, "permission denied"},
		{"a line numbered zero", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(0, "TRAVEL", 100, nil, 0, nil))
		}, "expense_report_line_line_no_check"},
		{"a line numbered 1000", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1000, "TRAVEL", 100, nil, 0, nil))
		}, "expense_report_line_line_no_check"},
		{"a line numbered twice", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "TRAVEL", 100, nil, 0, nil), s.line(1, "MEALS", 100, nil, 0, nil))
		}, "expense_report_line_pkey"},
		{"a type code in lower case", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "travel", 100, nil, 0, nil))
		}, "expense_report_line_type_check"},
		{"a gross of zero", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "TRAVEL", 0, nil, 0, nil))
		}, "expense_report_line_amount_positive"},
		{"tax without a code", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "TRAVEL", 100, nil, 1, nil))
		}, "expense_report_line_tax"},
		{"tax of the whole gross", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "TRAVEL", 100, "V1", 100, nil))
		}, "expense_report_line_tax"},
		{"negative tax", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "TRAVEL", 100, "V1", -1, nil))
		}, "expense_report_line_tax"},
		{"a blank line text", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "TRAVEL", 100, nil, 0, " "))
		}, "expense_report_line_description_check"},
		{"a line text of 201 characters", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "TRAVEL", 100, nil, 0, strings.Repeat("x", 201)))
		}, "expense_report_line_description_check"},
		{"a line of no report", func(tx pgx.Tx, s expenseScene) error { return all(tx, s.line(1, "TRAVEL", 100, nil, 0, nil)) }, "expense_report_line_report_fkey"},
		{"a line changed", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "TRAVEL", 100, nil, 0, nil), step(`UPDATE payables.expense_report_line SET amount = 200`))
		}, "permission denied"},
		{"a line deleted", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.line(1, "TRAVEL", 100, nil, 0, nil), step(`DELETE FROM payables.expense_report_line`))
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := expenseScene{tenant: id(), actor: id(), company: id(), employee: id(), report: id()}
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
	t.Run("another tenant sees none", func(t *testing.T) {
		s := expenseScene{tenant: id(), actor: id(), company: id(), employee: id(), report: id()}
		err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			if err := all(tx, s.entered(), s.line(1, "TRAVEL", 100, nil, 0, nil), step(`SELECT set_config('app.tenant_id', $1, true)`, id().String())); err != nil {
				return err
			}
			var reports, lines int
			if err := tx.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM payables.expense_report), (SELECT count(*) FROM payables.expense_report_line)`).
				Scan(&reports, &lines); err != nil {
				return err
			}
			if reports != 0 || lines != 0 {
				return fmt.Errorf("another tenant reads %d reports and %d lines, want none", reports, lines)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

// expenseEmployee names person $3 employee $4 of tenant $1's company, id $2.
const expenseEmployee = `INSERT INTO payables.expense_employee (tenant_id, id, legal_entity_id, principal_id, employee_id, employee_number,
	created_by, updated_by) VALUES ($1, $2, '00000000-0000-0000-0000-000000000001', $3, $4, 'BP1', $1, $1)`

// removeEmployee removes tenant $1's assignment $2.
const removeEmployee = `UPDATE payables.expense_employee SET removed_at = now(), removed_by = $1, version = version + 1, updated_by = $1 WHERE id = $2`

// TestExpenseEmployeeRules (V111a, migration 000599; ADR-0074 As built):
// an assignment names its employee by number, at version 1 or more; in a
// company a person has one employee, and an employee one person, in
// force, each named again once that one is removed; a removed assignment
// has when and by whom; the application removes an assignment and changes
// nothing else of it, once, and deletes none; another tenant reads none.
func TestExpenseEmployeeRules(t *testing.T) {
	need(t)
	type scene struct{ tenant, id, other, person, employee uuid.UUID }
	assign := func(s scene) stmt { return step(expenseEmployee, s.tenant, s.id, s.person, s.employee) }
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"an assignment", func(s scene) []stmt { return []stmt{assign(s)} }, ""},
		{"no employee number", func(s scene) []stmt {
			return []stmt{step(strings.Replace(expenseEmployee, "'BP1'", "''", 1), s.tenant, s.id, s.person, s.employee)}
		}, "expense_employee_number_check"},
		{"an employee number of 41 characters", func(s scene) []stmt {
			return []stmt{step(strings.Replace(expenseEmployee, "'BP1'", "repeat('x', 41)", 1), s.tenant, s.id, s.person, s.employee)}
		}, "expense_employee_number_check"},
		{"version 0", func(s scene) []stmt {
			return []stmt{step(strings.Replace(strings.Replace(expenseEmployee, "employee_number,\n", "employee_number, version,\n", 1),
				"'BP1', $1, $1)", "'BP1', 0, $1, $1)", 1), s.tenant, s.id, s.person, s.employee)}
		}, "expense_employee_version_check"},
		{"a second employee of the person", func(s scene) []stmt {
			return []stmt{assign(s), step(expenseEmployee, s.tenant, s.other, s.person, id())}
		}, "expense_employee_one_per_person"},
		{"a second person of the employee", func(s scene) []stmt {
			return []stmt{assign(s), step(expenseEmployee, s.tenant, s.other, id(), s.employee)}
		}, "expense_employee_one_per_employee"},
		{"named again once removed", func(s scene) []stmt {
			return []stmt{assign(s), step(removeEmployee, s.tenant, s.id), step(expenseEmployee, s.tenant, s.other, s.person, s.employee)}
		}, ""},
		{"removed without by whom", func(s scene) []stmt {
			return []stmt{assign(s), step(`UPDATE payables.expense_employee SET removed_at = now(), version = version + 1 WHERE id = $1`, s.id)}
		}, "expense_employee_removed_check"},
		{"removed twice", func(s scene) []stmt {
			return []stmt{assign(s), step(removeEmployee, s.tenant, s.id), step(removeEmployee, s.tenant, s.id)}
		}, "a removed assignment is not changed"},
		{"the employee changed", func(s scene) []stmt {
			return []stmt{assign(s), step(`UPDATE payables.expense_employee SET employee_id = gen_random_uuid() WHERE id = $1`, s.id)}
		}, "permission denied"},
		{"an assignment deleted", func(s scene) []stmt {
			return []stmt{assign(s), step(`DELETE FROM payables.expense_employee`)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), id: id(), other: id(), person: id(), employee: id()}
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
	t.Run("another tenant sees none", func(t *testing.T) {
		s := scene{tenant: id(), id: id(), person: id(), employee: id()}
		err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			if err := all(tx, assign(s), step(`SELECT set_config('app.tenant_id', $1, true)`, id().String())); err != nil {
				return err
			}
			var n int
			if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM payables.expense_employee`).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("another tenant reads %d assignments, want none", n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

// TestExpenseEmployeeRemovedForTheOwner (V111a, migration 000599): a
// removed assignment is not changed by any role, the table's owner
// included: the trigger, not the grant, keeps it.
func TestExpenseEmployeeRemovedForTheOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	tenant, a := id(), id()
	if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()), step(expenseEmployee, tenant, a, id(), id()),
		step(removeEmployee, tenant, a)); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `UPDATE payables.expense_employee SET employee_id = gen_random_uuid() WHERE id = $1`, a)
	failsWith(t, err, "a removed assignment is not changed")
}

// TestExpenseSubmissionDownRefused (V111a, migration 000599): the down
// refuses, rather than drops, an assignment, in force or removed, and a
// report its employee submitted, posted or not (06 §6.4: a down migration
// loses no data), reading every tenant's rows.
func TestExpenseSubmissionDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000599_expense_submission").Down
	tenant, a := id(), id()
	s := expenseScene{tenant: tenant, actor: id(), company: id(), employee: id(), report: id()}
	for name, c := range map[string]struct {
		rows []stmt
		want string
	}{
		"an assignment in force": {[]stmt{step(expenseEmployee, tenant, a, id(), id())}, "expense employees or reports submitted by employees exist"},
		"a removed assignment":   {[]stmt{step(expenseEmployee, tenant, a, id(), id()), step(removeEmployee, tenant, a)}, "expense employees or reports submitted by employees exist"},
		"a submitted report":     {[]stmt{s.submitted(true)}, "expense employees or reports submitted by employees exist"},
		"a submitted report, posted": {[]stmt{s.submitted(true), s.line(1, "TRAVEL", 100, nil, 0, nil), step(postExpense, s.report)},
			"expense employees or reports submitted by employees exist"},
	} {
		t.Run(name, func(t *testing.T) {
			downRefused(t, down, tenant, c.rows, c.want)
		})
	}
}
