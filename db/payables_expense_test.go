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

// submitted is ER1 submitted, marked as its employee's own or not,
// waiting for an approval request.
func (s expenseScene) submitted(byEmployee bool) stmt {
	return s.created("submitted", byEmployee, id())
}

// created is ER1 created in the status, marked as its employee's own or
// not, naming the request (nil: none).
func (s expenseScene) created(status string, byEmployee bool, request any) stmt {
	return step(`INSERT INTO payables.expense_report (tenant_id, id, document_number, legal_entity_id, employee_id, report_date, currency, status,
		submitted_by_employee, workflow_request_id, created_by, updated_by) VALUES ($1, $2, 'ER1', $3, $4, '2026-03-20', 'EUR', $5, $6, $7, $8, $8)`,
		s.tenant, s.report, s.company, s.employee, status, byEmployee, request, s.actor)
}

// decided is ER1's request completed with the status.
func (s expenseScene) decided(status string) stmt {
	return step(`UPDATE payables.expense_report SET status = $2, version = version + 1 WHERE id = $1`, s.report, status)
}

// paid is a TRAVEL line of the gross amount, paid as paidAmount of the
// currency at the rate (nil: not named).
func (s expenseScene) paid(no, amount int, paidAmount, currency, rate any) stmt {
	return step(`INSERT INTO payables.expense_report_line (tenant_id, expense_report_id, line_no, expense_date, expense_type, account_id,
		amount, paid_amount, paid_currency, exchange_rate) VALUES ($1, $2, $3, '2026-03-18', 'TRAVEL', gen_random_uuid(), $4, $5, $6, $7::numeric)`,
		s.tenant, s.report, no, amount, paidAmount, currency, rate)
}

// supply is what a line names of its supply and its receipt's tax
// (000690); nil: not named.
type supply struct{ country, region, date, currency, components, amounts any }

// supplied is a TRAVEL line of 100.00 with the tax code (nil: none) and
// 10.00 of tax with one, naming its supply and its receipt's tax.
func (s expenseScene) supplied(no int, code any, v supply) stmt {
	return step(`INSERT INTO payables.expense_report_line (tenant_id, expense_report_id, line_no, expense_date, expense_type, account_id,
		amount, tax_code, tax_amount, supply_country, supply_region, supply_date, receipt_tax_currency, receipt_tax_components, receipt_tax_amounts)
		VALUES ($1, $2, $3, '2026-03-18', 'TRAVEL', gen_random_uuid(), 10000, $4::text, CASE WHEN $4::text IS NULL THEN 0 ELSE 1000 END, $5, $6, $7::date, $8,
			$9::text[], $10::bigint[])`,
		s.tenant, s.report, no, code, v.country, v.region, v.date, v.currency, v.components, v.amounts)
}

func (s expenseScene) line(no int, expenseType string, amount int, code any, tax int, text any) stmt {
	return step(expenseLineSQL, s.tenant, s.report, no, expenseType, amount, code, tax, text)
}

// TestExpenseReportRules (T87a, migrations 000329, 000648 to 000651,
// 000687 and 000690; ADR-0074): a report is numbered once per company,
// entered by an accountant, or submitted marked as its employee's own (V111a) naming
// its approval request, or approved at once (V111b); a submitted one is
// approved, rejected or withdrawn once, and an entered or approved one
// posted once, naming its entry, posting date and terms then and not
// before. Nothing else changes it, for the tables' owner too: never whose
// report it is nor its request; it is never deleted. Its lines have
// a number from 1 to 999, a type code, a gross above zero and the
// tax it holds below the gross, none without a code; they are never
// changed or deleted. A line paid in another currency (V115) names what
// was paid there, above zero, a currency the platform knows and a rate
// above zero, all three or none. A line may name its supply (V115b): a
// country the platform knows, a region that is a subdivision of that
// country, a date; and its receipt's tax, for a line with a tax code: a
// currency the platform knows with one to ten named components and as
// many amounts, none below zero, all three or none. Texts are not blank
// and at most 200 characters.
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
		{"submitted by the employee with its lines, approved, then posted", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), s.line(1, "TRAVEL", 11900, "V1", 1900, "Train"), s.decided("approved"), step(postExpense, s.report))
		}, ""},
		{"approved at once by its tier, then posted", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.created("approved", true, nil), s.line(1, "TRAVEL", 100, nil, 0, nil), step(postExpense, s.report))
		}, ""},
		{"submitted, then rejected", func(tx pgx.Tx, s expenseScene) error { return all(tx, s.submitted(true), s.decided("rejected")) }, ""},
		{"submitted, then withdrawn", func(tx pgx.Tx, s expenseScene) error { return all(tx, s.submitted(true), s.decided("withdrawn")) }, ""},
		{"submitted, then posted unapproved", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), s.line(1, "TRAVEL", 100, nil, 0, nil), step(postExpense, s.report))
		}, "an entered or approved report is posted"},
		{"rejected, then posted", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), s.line(1, "TRAVEL", 100, nil, 0, nil), s.decided("rejected"), step(postExpense, s.report))
		}, "an entered or approved report is posted"},
		{"approved twice", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), s.decided("approved"), s.decided("approved"))
		}, "an entered or approved report is posted"},
		{"submitted without its request", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.created("submitted", true, nil))
		}, "expense_report_request_check"},
		{"approved, not by the employee", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.created("approved", false, nil))
		}, "expense_report_submitted_check"},
		{"created rejected", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.created("rejected", true, id()))
		}, "an expense report is entered, submitted or approved first"},
		{"its request changed", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), step(`UPDATE payables.expense_report SET workflow_request_id = gen_random_uuid() WHERE id = $1`, s.report))
		}, "permission denied"},
		{"its request changed on approval, by the tables' owner", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), owner, step(`UPDATE payables.expense_report SET status = 'approved', workflow_request_id = gen_random_uuid()
				WHERE id = $1`, s.report))
		}, "nothing else changes"},
		{"submitted, not by the employee", func(tx pgx.Tx, s expenseScene) error { return all(tx, s.submitted(false)) }, "expense_report_submitted_check"},
		{"entered, as by the employee", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, step(`INSERT INTO payables.expense_report (tenant_id, id, document_number, legal_entity_id, employee_id, report_date, currency,
				status, submitted_by_employee, created_by, updated_by) VALUES ($1, $2, 'ER1', $3, $4, '2026-03-20', 'EUR', 'entered', true, $5, $5)`,
				s.tenant, s.report, s.company, s.employee, s.actor))
		}, "expense_report_submitted_check"},
		{"a submitted report entered instead", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), step(`UPDATE payables.expense_report SET status = 'entered', version = version + 1 WHERE id = $1`, s.report))
		}, "an entered or approved report is posted"},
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
		{"entered as posted", func(tx pgx.Tx, s expenseScene) error { return all(tx, s.header("ER1", nil, "posted")) }, "an expense report is entered, submitted or approved first"},
		{"posted without its entry, the triggers off", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, append(replica, s.header("ER1", nil, "posted"))...)
		}, "expense_report_posted"},
		{"entered as posted with its entry, by the tables' owner", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, owner, step(`INSERT INTO payables.expense_report (tenant_id, id, document_number, legal_entity_id, employee_id, report_date,
				currency, status, posting_date, journal_entry_year, journal_entry_id, payment_term_code, net_due_date, created_by, updated_by)
				VALUES ($1, $2, 'ER1', $3, $4, '2026-03-20', 'EUR', 'posted', '2026-03-21', 2026, gen_random_uuid(), 'NT30', '2026-04-19', $5, $5)`,
				s.tenant, s.report, s.company, s.employee, s.actor))
		}, "an expense report is entered, submitted or approved first"},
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
		}, "an entered or approved report is posted"},
		{"an entered report's version moved without posting it", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), step(`UPDATE payables.expense_report SET version = version + 1 WHERE id = $1`, s.report))
		}, "an entered or approved report is posted"},
		{"a posted report entered again, by the tables' owner", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), step(postExpense, s.report), owner, step(`UPDATE payables.expense_report SET status = 'entered', posting_date = NULL,
				journal_entry_year = NULL, journal_entry_id = NULL, payment_term_code = NULL, net_due_date = NULL WHERE id = $1`, s.report))
		}, "an entered or approved report is posted"},
		{"a submitted report made the accountant's", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), step(`UPDATE payables.expense_report SET submitted_by_employee = false WHERE id = $1`, s.report))
		}, "permission denied"},
		{"a submitted report posted as the accountant's, by the tables' owner", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.submitted(true), s.decided("approved"), owner, step(`UPDATE payables.expense_report SET status = 'posted', submitted_by_employee = false,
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
		{"a line paid in another currency, with its amount there and its rate", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.paid(1, 9200, 10000, "USD", "0.92"))
		}, ""},
		{"paid in a currency without the amount paid", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.paid(1, 9200, nil, "USD", "0.92"))
		}, "expense_report_line_paid"},
		{"paid in a currency without its rate", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.paid(1, 9200, 10000, "USD", nil))
		}, "expense_report_line_paid"},
		{"an amount paid without its currency", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.paid(1, 9200, 10000, nil, nil))
		}, "expense_report_line_paid"},
		{"a rate without the currency paid in", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.paid(1, 9200, nil, nil, "0.92"))
		}, "expense_report_line_paid"},
		{"nothing paid in the other currency", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.paid(1, 9200, 0, "USD", "0.92"))
		}, "expense_report_line_paid"},
		{"a rate of zero", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.paid(1, 9200, 10000, "USD", "0"))
		}, "expense_report_line_paid"},
		{"paid in a currency the platform does not know", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.paid(1, 9200, 10000, "XQQ", "0.92"))
		}, "expense_report_line_paid_currency_fkey"},
		{"what was paid changed afterwards", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.paid(1, 9200, 10000, "USD", "0.92"), step(`UPDATE payables.expense_report_line SET exchange_rate = 1`))
		}, "permission denied"},
		{"a line naming its supply's country, region and date and its receipt's tax", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{"CA", "CA-QC", "2026-03-17", "EUR", "{gst,qst}", "{500,998}"}),
				s.supplied(2, nil, supply{country: "AE"}), s.supplied(3, "V1", supply{currency: "USD", components: "{vat}", amounts: "{0}"}))
		}, ""},
		{"a country of supply the platform does not know", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, nil, supply{country: "XQ"}))
		}, "expense_report_line_supply_country_fkey"},
		{"a region without its country", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, nil, supply{region: "CA-QC"}))
		}, "expense_report_line_supply_region"},
		{"a region of another country than the supply's", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, nil, supply{country: "AE", region: "CA-QC"}))
		}, "expense_report_line_supply_region"},
		{"a region that is no subdivision code", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, nil, supply{country: "CA", region: "CA-quebec"}))
		}, "expense_report_line_supply_region"},
		{"a receipt's tax in a currency the platform does not know", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "XQQ", components: "{vat}", amounts: "{500}"}))
		}, "expense_report_line_receipt_tax_currency_fkey"},
		{"a receipt's tax without a tax code", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, nil, supply{currency: "EUR", components: "{vat}", amounts: "{0}"}))
		}, "expense_report_line_receipt_tax"},
		{"a receipt's tax without its currency", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{components: "{vat}", amounts: "{500}"}))
		}, "expense_report_line_receipt_tax"},
		{"a receipt's components without their amounts", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", components: "{vat}"}))
		}, "expense_report_line_receipt_tax"},
		{"a receipt's amounts without their components", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", amounts: "{500}"}))
		}, "expense_report_line_receipt_tax"},
		{"a receipt's tax of no component", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", components: "{}", amounts: "{}"}))
		}, "expense_report_line_receipt_tax"},
		{"a receipt's tax of eleven components", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", components: "{a,b,c,d,e,f,g,h,i,j,k}", amounts: "{1,1,1,1,1,1,1,1,1,1,1}"}))
		}, "expense_report_line_receipt_tax"},
		{"more amounts than components", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", components: "{gst}", amounts: "{500,998}"}))
		}, "expense_report_line_receipt_tax"},
		{"components in two dimensions", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", components: "{{gst},{qst}}", amounts: "{500,998}"}))
		}, "expense_report_line_receipt_tax"},
		{"amounts in two dimensions", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", components: "{gst,qst}", amounts: "{{500},{998}}"}))
		}, "expense_report_line_receipt_tax"},
		{"a component that is null", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", components: "{gst,NULL}", amounts: "{500,998}"}))
		}, "expense_report_line_receipt_tax"},
		{"an amount that is null", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", components: "{gst,qst}", amounts: "{500,NULL}"}))
		}, "expense_report_line_receipt_tax"},
		{"a component without a name", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", components: `{gst,""}`, amounts: "{500,998}"}))
		}, "expense_report_line_receipt_tax"},
		{"a receipt's tax below zero", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, "V1", supply{currency: "EUR", components: "{gst,qst}", amounts: "{500,-1}"}))
		}, "expense_report_line_receipt_tax"},
		{"a line's supply changed afterwards", func(tx pgx.Tx, s expenseScene) error {
			return all(tx, s.entered(), s.supplied(1, nil, supply{country: "AE"}), step(`UPDATE payables.expense_report_line SET supply_country = 'CA'`))
		}, "permission denied"},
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

// TestExpenseEmployeeRules (V111a, migration 000648; ADR-0074 As built):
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

// TestExpenseEmployeeRemovedForTheOwner (V111a, migration 000648): a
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

// TestExpenseApprovalDownRefused (V111b, migration 000650): the down
// refuses, rather than changes, a report waiting for its approval and
// one approved, rejected or withdrawn, posted or not, reading every
// tenant's rows.
func TestExpenseApprovalDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000650_expense_approval").Down
	tenant := id()
	s := expenseScene{tenant: tenant, actor: id(), company: id(), employee: id(), report: id()}
	const refused = "expense reports approved, rejected, withdrawn or waiting for approval exist"
	for name, rows := range map[string][]stmt{
		"a submitted report":         {s.submitted(true)},
		"an approved report":         {s.submitted(true), s.decided("approved")},
		"a report approved at once":  {s.created("approved", true, nil)},
		"a rejected report":          {s.submitted(true), s.decided("rejected")},
		"a withdrawn report":         {s.submitted(true), s.decided("withdrawn")},
		"an approved report, posted": {s.submitted(true), s.line(1, "TRAVEL", 100, nil, 0, nil), s.decided("approved"), step(postExpense, s.report)},
	} {
		t.Run(name, func(t *testing.T) {
			downRefused(t, down, tenant, rows, refused)
		})
	}
}

// TestExpensePaidCurrencyDownRefused (V115, migration 000687): the down
// refuses, rather than strips, a line paid in another currency, reading
// every tenant's rows (06 §6.4: a down migration loses no data).
func TestExpensePaidCurrencyDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000687_expense_line_paid_currency").Down
	tenant := id()
	s := expenseScene{tenant: tenant, actor: id(), company: id(), employee: id(), report: id()}
	downRefused(t, down, tenant, []stmt{s.entered(), s.paid(1, 9200, 10000, "USD", "0.92")}, "expense report lines paid in another currency exist")
}

// TestExpenseSupplyDownRefused (V115b, migration 000690): the down
// refuses, rather than strips, a line naming its supply's country (with
// or without a region), its date of supply or its receipt's tax, reading
// every tenant's rows (06 §6.4: a down migration loses no data).
func TestExpenseSupplyDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000688_expense_line_supply").Down
	const refused = "expense report lines naming a country, region or date of supply or a receipt's tax exist"
	for name, c := range map[string]struct {
		code any
		v    supply
	}{
		"a country of supply":         {nil, supply{country: "AE"}},
		"a country and its region":    {nil, supply{country: "CA", region: "CA-QC"}},
		"a date of supply":            {nil, supply{date: "2026-03-17"}},
		"a receipt's tax":             {"V1", supply{currency: "EUR", components: "{vat}", amounts: "{1000}"}},
		"a receipt's tax of no value": {"V1", supply{currency: "EUR", components: "{vat}", amounts: "{0}"}},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := id()
			s := expenseScene{tenant: tenant, actor: id(), company: id(), employee: id(), report: id()}
			downRefused(t, down, tenant, []stmt{s.entered(), s.supplied(1, c.code, c.v)}, refused)
		})
	}
}

// TestExpenseApprovePermission (V111b, migration 000650): approving an
// employee's expense report is an approval permission, so the database
// refuses it to a role an agent holds (ADR-0010).
func TestExpenseApprovePermission(t *testing.T) {
	need(t)
	var approval bool
	if err := testDB.QueryRow(context.Background(), `SELECT is_approval FROM ref.permission WHERE code = 'payables.expense.approve'`).Scan(&approval); err != nil {
		t.Fatal(err)
	}
	if !approval {
		t.Errorf("payables.expense.approve: got is_approval %v, want true", approval)
	}
	f := newFixture(t)
	agent, clerk := id(), id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx,
			step("INSERT INTO identity.principal (tenant_id, id, kind, display_name, status, created_by, updated_by) VALUES ($1,$2,'agent','Expense agent','active',$3,$3)",
				f.tenant, agent, f.actor),
			step("INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1,$2,'clerk','clerk','active',$3,$3)",
				f.tenant, clerk, f.actor),
			step("INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by) VALUES ($1,gen_random_uuid(),$2,$3,'2026-01-01',$4)",
				f.tenant, agent, clerk, f.actor))
	})
	failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
		return exec(tx, "INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by) VALUES ($1,$2,$3,'payables.expense.approve',current_date,$4)",
			f.tenant, id(), clerk, f.actor)
	}), "agents may not hold approval permission")
}

// TestExpenseSubmissionDownRefused (V111a, migration 000648): the down
// refuses, rather than drops, an assignment, in force or removed, and a
// report its employee submitted, posted or not (06 §6.4: a down migration
// loses no data), reading every tenant's rows.
func TestExpenseSubmissionDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000648_expense_submission").Down
	tenant, a := id(), id()
	s := expenseScene{tenant: tenant, actor: id(), company: id(), employee: id(), report: id()}
	for name, c := range map[string]struct {
		rows []stmt
		want string
	}{
		"an assignment in force": {[]stmt{step(expenseEmployee, tenant, a, id(), id())}, "expense employees or reports submitted by employees exist"},
		"a removed assignment":   {[]stmt{step(expenseEmployee, tenant, a, id(), id()), step(removeEmployee, tenant, a)}, "expense employees or reports submitted by employees exist"},
		"a submitted report":     {[]stmt{s.submitted(true)}, "expense employees or reports submitted by employees exist"},
		"a submitted report, posted": {[]stmt{s.submitted(true), s.line(1, "TRAVEL", 100, nil, 0, nil), s.decided("approved"), step(postExpense, s.report)},
			"expense employees or reports submitted by employees exist"},
	} {
		t.Run(name, func(t *testing.T) {
			downRefused(t, down, tenant, c.rows, c.want)
		})
	}
}
