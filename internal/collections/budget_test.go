package collections_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/nfr"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestCollectionWorklistBudget holds the collection worklist to the
// budget of a report computed on read over 100,000 open items (01 §1.3:
// p95 3 s, as the liquidity forecast's; ADR-0065 §9) at that volume:
// 2,000 customers with 50 open items each on the company's receivables
// account, all posted with payment terms, about three in four overdue on
// the key date, every item dunned once, one in ten under an open dispute
// case (T86b), one in ten promised to be paid, half of those by a date
// before the key date and half after (T76f), every customer contacted
// three times, the last of one in twenty with a resubmission date after
// the key date, which leaves 1,900 customers listed (T76g), and every
// second customer assigned to a collector (T76j). A page of 100 customers
// reads every open item of the company, its open dispute cases and its
// promises dated on or after the key date, then the names, the recorded
// dunning of the page's customers' 5,000 items, their earlier promises,
// their last contacts and their collectors.
func TestCollectionWorklistBudget(t *testing.T) {
	nfr.Measure(t)
	e := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin := pgtest.Admin(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	exec(`INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, created_by, updated_by)
		SELECT $1, md5('c' || n)::uuid, 'BP8' || lpad(n::text, 7, '0'), 'organization', 'Customer ' || n, 'DE', 'active', $2, $2
		FROM generate_series(0, 1999) n`, e.Tenant.ID, e.Tenant.Human.ID)
	// The items are written straight into the journal, balanced, without
	// the row checks a posting runs (as TestOpenItemsAgingBudget seeds
	// them); the recorded levels without their runs' proposals.
	exec(`SET session_replication_role = replica`)
	exec(`WITH s AS (
			SELECT n, gen_random_uuid() AS entry, md5('c' || (n % 2000))::uuid AS partner FROM generate_series(1, 100000) n
		), j AS (
			INSERT INTO ledger.journal_entry (tenant_id, fiscal_year, id, legal_entity_id, ledger_id, fiscal_period, document_type, document_number,
				document_date, posting_date, currency_tc, currency_lc, currency_gc, rate_tc_lc, rate_lc_gc, reference, source_context, posted_by)
			SELECT $1, 2026, entry, $2, l.id, 3, 'DR', 'B' || n, '2026-03-01', '2026-03-01', 'EUR', 'EUR', 'EUR', 1, 1, 'CI-' || n, 'receivables', $3
			FROM s, ledger.ledger l WHERE l.tenant_id = $1 AND l.is_leading RETURNING id, ledger_id
		) INSERT INTO ledger.journal_line (tenant_id, fiscal_year, journal_entry_id, line_no, legal_entity_id, ledger_id, fiscal_period, posting_date,
			account_id, amount_tc, amount_lc, amount_gc, partner_id)
		SELECT $1, 2026, s.entry, i, $2, j.ledger_id, 3, '2026-03-01', CASE WHEN i = 1 THEN $4::uuid ELSE $5::uuid END,
			CASE WHEN i = 1 THEN 100 + s.n % 900 ELSE -100 - s.n % 900 END, CASE WHEN i = 1 THEN 100 + s.n % 900 ELSE -100 - s.n % 900 END,
			CASE WHEN i = 1 THEN 100 + s.n % 900 ELSE -100 - s.n % 900 END, CASE WHEN i = 1 THEN s.partner END
		FROM s JOIN j ON j.id = s.entry, generate_series(1, 2) i`, e.Tenant.ID, e.DE, e.Tenant.Human.ID, e.receivable, e.revenue)
	// Due between 31 January and 26 November 2026: about three in four before the key date, 15 September.
	exec(`INSERT INTO ledger.open_item_terms (tenant_id, fiscal_year, journal_entry_id, line_no, payment_term_code, baseline_date, net_days)
		SELECT l.tenant_id, l.fiscal_year, l.journal_entry_id, l.line_no, 'NT30', DATE '2026-01-01' + (abs(hashtext(l.journal_entry_id::text)) % 300), 30
		FROM ledger.journal_line l WHERE l.tenant_id = $1 AND l.account_id = $2`, e.Tenant.ID, e.receivable)
	// The confirmed run the levels were recorded by: only a confirmed run's count (T76i).
	exec(`INSERT INTO collections.dunning_run (tenant_id, id, legal_entity_id, key_date, status, currency, notice_count, item_count, overdue_amount,
			created_by, updated_by) VALUES ($1, md5('run')::uuid, $2, '2026-08-31', 'confirmed', 'EUR', 0, 0, 0, $3, $3)`, e.Tenant.ID, e.DE, e.Tenant.Human.ID)
	exec(`INSERT INTO collections.dunned_item (tenant_id, fiscal_year, journal_entry_id, line_no, dunning_run_id, level, dunning_date)
		SELECT l.tenant_id, l.fiscal_year, l.journal_entry_id, l.line_no, md5('run')::uuid, 1, '2026-08-31'
		FROM ledger.journal_line l WHERE l.tenant_id = $1 AND l.account_id = $2`, e.Tenant.ID, e.receivable)
	// Each case with its one item (T86c), whose line the worklist reads.
	exec(`WITH c AS (
			INSERT INTO collections.dispute_case (tenant_id, id, legal_entity_id, customer_id, customer_number, fiscal_year, journal_entry_id, line_no,
				document_number, currency, disputed_amount, currency_lc, disputed_amount_lc, reason, status, created_by, updated_by)
			SELECT l.tenant_id, gen_random_uuid(), l.legal_entity_id, l.partner_id, 'BP', l.fiscal_year, l.journal_entry_id, l.line_no, 'B', 'EUR', 50, 'EUR',
				50, 'Price', 'open', $3, $3
			FROM ledger.journal_line l WHERE l.tenant_id = $1 AND l.account_id = $2 AND abs(hashtext(l.journal_entry_id::text)) % 10 = 0 RETURNING *
		) INSERT INTO collections.dispute_case_item (tenant_id, dispute_case_id, item_no, id, fiscal_year, journal_entry_id, line_no, account_id,
			document_number, disputed_amount, disputed_amount_lc)
		SELECT tenant_id, id, 1, gen_random_uuid(), fiscal_year, journal_entry_id, line_no, $2, document_number, disputed_amount, disputed_amount_lc FROM c`,
		e.Tenant.ID, e.receivable, e.Tenant.Human.ID)
	exec(`WITH p AS (
			INSERT INTO collections.promise_to_pay (tenant_id, id, legal_entity_id, customer_id, customer_number, currency, promised_amount, promised_date,
				created_by, updated_by)
			SELECT l.tenant_id, md5('p' || l.journal_entry_id)::uuid, l.legal_entity_id, l.partner_id, 'BP', 'EUR', l.amount_lc,
				CASE WHEN abs(hashtext(l.journal_entry_id::text)) % 20 = 1 THEN DATE '2026-09-01' ELSE DATE '2026-10-01' END, $3, $3
			FROM ledger.journal_line l WHERE l.tenant_id = $1 AND l.account_id = $2 AND abs(hashtext(l.journal_entry_id::text)) % 10 = 1 RETURNING id
		) INSERT INTO collections.promise_to_pay_item (tenant_id, promise_to_pay_id, fiscal_year, journal_entry_id, line_no, document_number, net_due_date,
			currency, amount, amount_lc)
		SELECT l.tenant_id, md5('p' || l.journal_entry_id)::uuid, l.fiscal_year, l.journal_entry_id, l.line_no, 'B', '2026-03-31', 'EUR', l.amount_lc,
			l.amount_lc
		FROM ledger.journal_line l WHERE l.tenant_id = $1 AND l.account_id = $2 AND abs(hashtext(l.journal_entry_id::text)) % 10 = 1
			AND EXISTS (SELECT FROM p)`, e.Tenant.ID, e.receivable, e.Tenant.Human.ID)
	exec(`INSERT INTO collections.customer_contact (tenant_id, id, legal_entity_id, customer_id, customer_number, contacted_at, outcome, resubmission_date,
			created_by, updated_by)
		SELECT $1, gen_random_uuid(), $2, md5('c' || n)::uuid, 'BP', TIMESTAMPTZ '2026-09-01 09:00Z' + k * INTERVAL '1 day', 'reached',
			CASE WHEN n % 20 = 0 AND k = 3 THEN DATE '2026-10-01' ELSE DATE '2026-09-10' END, $3, $3
		FROM generate_series(0, 1999) n, generate_series(1, 3) k`, e.Tenant.ID, e.DE, e.Tenant.Human.ID)
	exec(`INSERT INTO collections.collector_assignment (tenant_id, id, legal_entity_id, customer_id, customer_number, collector_id, created_by, updated_by)
		SELECT $1, gen_random_uuid(), $2, md5('c' || n)::uuid, 'BP', $3, $3, $3 FROM generate_series(0, 1999, 2) n`, e.Tenant.ID, e.DE, e.Tenant.Human.ID)
	exec(`RESET session_replication_role`)
	exec(`ANALYZE ledger.journal_entry, ledger.journal_line, ledger.open_item_terms, collections.dunned_item, collections.dunning_run, collections.dispute_case, collections.dispute_case_item,
		collections.promise_to_pay, collections.promise_to_pay_item, collections.customer_contact, collections.collector_assignment, partner.business_partner`)
	var times []time.Duration
	for range 10 {
		start := time.Now()
		page := e.worklist(t, "2026-09-15", "&page_size=100")
		times = append(times, time.Since(start))
		first := objects(t, page, "items")[0]
		if n := len(objects(t, page, "items")); n != 100 || page["customer_count"] != float64(1900) || page["resubmission_count"] != float64(100) ||
			first["dunning_level"] != float64(1) || first["last_dunning_date"] != "2026-08-31" || first["last_contact_outcome"] != "reached" {
			t.Fatalf("the page: got %d of %v customers (%v resubmitted), the first at level %v dunned %v, last contact %v; want 100 of 1900 (100), "+
				"level 1 on 2026-08-31, reached", n, page["customer_count"], page["resubmission_count"], first["dunning_level"], first["last_dunning_date"],
				first["last_contact_outcome"])
		}
		cases, open, broken, assigned := 0.0, 0.0, 0.0, 0
		for _, c := range objects(t, page, "items") {
			cases, open, broken = cases+c["open_dispute_cases"].(float64), open+c["open_promises"].(float64), broken+c["broken_promises"].(float64)
			if c["collector_active"] == true {
				assigned++
			}
		}
		if cases == 0 || open == 0 || broken == 0 || assigned == 0 {
			t.Fatalf("the page's open dispute cases, open and broken promises, customers with a collector: got %v, %v, %v and %d, want the seeded ones counted",
				cases, open, broken, assigned)
		}
	}
	slices.Sort(times)
	p95 := times[len(times)*95/100]
	t.Logf("collection worklist over 100,000 open items of 2,000 customers, a page of 100: median %v, p95 %v", times[len(times)/2], p95)
	if budget := nfr.Budget(3 * time.Second); p95 > budget {
		t.Fatalf("collection worklist p95 %v exceeds the %v budget (3 s scaled by ERP_BUDGET_SCALE)", p95, budget)
	}
}
