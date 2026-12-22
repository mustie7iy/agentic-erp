package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// consolidating is the stack of a configured tenant whose controller
// consolidates the group ACME (company 2000, in EUR, holding company
// 1000, in USD): November 2026 is computed, with an intercompany
// receivable matched within its tolerance and intercompany revenue that
// differs from the partner's expense by EUR 20.00, open. With failed, a
// second run has failed for a missing rate.
type consolidating struct {
	stack
	f      fixture.Env
	run    uuid.UUID
	failed uuid.UUID
}

// intercompany is fixture.Consolidation's group with intercompany revenue
// and expenses eliminated too, and both eliminations' accounts in both
// companies.
func intercompany(doc *config.Config) {
	fixture.Consolidation(doc)
	cs := &doc.Consolidation
	cs.Accounts = append(cs.Accounts, config.GroupAccount{Number: "G4250", Name: "Intercompany revenue", Type: config.Revenue},
		config.GroupAccount{Number: "G5250", Name: "Intercompany expenses", Type: config.Expense})
	cs.Eliminations = append(cs.Eliminations, config.Elimination{Code: "IC_RESULTS", Name: "Intercompany revenue and expenses",
		Accounts: []string{"G4250", "G5250"}, DifferenceAccount: "G6950", Tolerance: "1.00"})
	for _, code := range []string{"1000", "2000"} {
		co := doc.Company(code)
		co.ChartOfAccounts = append(co.ChartOfAccounts,
			config.Account{Number: "125000", Name: "Intercompany receivables", Type: config.Asset, GroupAccount: "G1250"},
			config.Account{Number: "225000", Name: "Intercompany payables", Type: config.Liability, GroupAccount: "G2250"},
			config.Account{Number: "425000", Name: "Intercompany revenue", Type: config.Revenue, GroupAccount: "G4250"},
			config.Account{Number: "525000", Name: "Intercompany expenses", Type: config.Expense, GroupAccount: "G5250"})
	}
}

// entry posts a manual entry of the company on 10 November 2026, the line
// of an intercompany account naming the partner.
func (s consolidating) entry(t *testing.T, company uuid.UUID, code, currency, debit, credit, amount string, partner uuid.UUID) {
	t.Helper()
	line := func(account, amount string) string {
		tp := ""
		if strings.HasSuffix(account, "25000") {
			tp = fmt.Sprintf(`, "trading_partner_id": %q`, partner)
		}
		return fmt.Sprintf(`{"account_id": %q, "amount": {"amount": %q, "currency": %q}%s}`, s.f.Account(t, code, account), amount, currency, tp)
	}
	s.f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-11-10", "posting_date": "2026-11-10",
		"currency": %q, "lines": [%s, %s]}`, company, currency, line(debit, amount), line(credit, "-"+amount)), "")
}

// start starts November's run and, with compute, carries it out as its
// workflow does.
func (s consolidating) start(t *testing.T, compute bool) uuid.UUID {
	t.Helper()
	o, _ := s.f.Must(202, "POST", "/v1/consolidation-runs", `{"group_code": "ACME", "fiscal_year": 2026, "period": 11}`, "")
	run := uuid.MustParse(strings.TrimPrefix(o["resource"].(string), "/v1/consolidation-runs/"))
	if !compute {
		return run
	}
	h := app.Consolidation(app.Config{})
	step := func(name string, fn func(ctx context.Context) error) {
		t.Helper()
		if err := apitest.Committed(t, s.f.Tenant, s.f.Tenant.Human, fn); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var companies []uuid.UUID
	step("prepare", func(ctx context.Context) error {
		var err error
		companies, err = h.PrepareConsolidationRun(ctx, run)
		return err
	})
	for _, c := range companies {
		step("translate", func(ctx context.Context) error { return h.TranslateMember(ctx, run, c) })
	}
	step("eliminate", func(ctx context.Context) error { return h.EliminateConsolidationRun(ctx, run) })
	step("complete", func(ctx context.Context) error { return h.CompleteConsolidationRun(ctx, run) })
	return run
}

func newConsolidating(t *testing.T, failed bool) consolidating {
	t.Helper()
	f := fixture.NewWith(t, nil, intercompany, "consolidation.read", "consolidation.run.manage", "consolidation.run.finalize",
		"consolidation.difference.accept", "ledger.entry.read", "ledger.entry.post", "platform.operation.read")
	s := consolidating{f: f}
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2026-10-01', 0.85, 'ECB', $2),
		       ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2026-11-30', 0.9, 'ECB', $2)`, f.Tenant.ID, f.Tenant.Human.ID)
	// Both companies on one fiscal calendar, as a group's are.
	pgtest.Exec(t, `UPDATE tenancy.legal_entity u SET fiscal_calendar_id = d.fiscal_calendar_id, version = u.version + 1
		FROM tenancy.legal_entity d WHERE u.id = $1 AND d.id = $2`, f.US, f.DE)
	pgtest.Exec(t, `UPDATE ledger.period_status u SET calendar_id = d.fiscal_calendar_id, version = u.version + 1
		FROM tenancy.legal_entity d WHERE u.legal_entity_id = $1 AND d.id = $2`, f.US, f.DE)
	s.entry(t, f.US, "1000", "USD", "125000", "100000", "1000.00", f.DE)
	s.entry(t, f.US, "1000", "USD", "100000", "425000", "200.00", f.DE)
	s.entry(t, f.DE, "2000", "EUR", "100000", "225000", "895.00", f.US)
	s.entry(t, f.DE, "2000", "EUR", "525000", "100000", "150.00", f.US)
	// A run is finalized on the periods it read, locked: November of both
	// companies and October of company 1000, where its acquisition is
	// measured.
	for _, st := range []string{"closed", "locked"} {
		pgtest.Exec(t, `UPDATE ledger.period_status SET status = $2, version = version + 1 WHERE tenant_id = $1 AND fiscal_year = 2026
			AND (period = 11 OR (period = 10 AND legal_entity_id = $3)) AND ledger_id = (SELECT id FROM ledger.ledger WHERE tenant_id = $1 AND is_leading)`,
			f.Tenant.ID, st, f.US)
	}
	if failed {
		s.failed = s.start(t, false)
		pgtest.Exec(t, `UPDATE consolidation.run SET status = 'failed', version = version + 1,
			problem = '{"code": "consolidation.rate_missing", "detail": "No average rate USD/EUR on 2026-11-30."}' WHERE id = $1`, s.failed)
	}
	s.run = s.start(t, true)
	s.stack = stackWith(t, f.Tenant, f.Person(t, "controller"), nil)
	return s
}

// checkConsolidationPages checks the runs, the computed run with its
// companies, its balances and its entries, a failed run, the differences
// with an acceptance offered, both statements, the group chart and the
// consolidated asset history sheet, in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkConsolidationPages(t *testing.T, s consolidating, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	run := "/consolidation/" + s.run.String()
	var open uuid.UUID
	pgtest.Scan(t, `SELECT id FROM consolidation.run_difference WHERE run_id = $1 AND status = 'open'`, []any{s.run}, &open)
	paths := []string{"/consolidation", run, run + "?tab=balances", run + "?tab=entries", "/consolidation/" + s.failed.String(),
		run + "/differences", run + "/differences?accept=" + open.String(), run + "/statements/balance_sheet", run + "/statements/profit_and_loss",
		"/consolidation/accounts", "/consolidation/asset-history"}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestConsolidationInTheBrowser: the consolidation pages in English and
// French.
func TestConsolidationInTheBrowser(t *testing.T) {
	checkConsolidationPages(t, newConsolidating(t, true), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestConsolidationInPseudoLocalesInTheBrowser: the consolidation pages
// in both pseudo-locales.
func TestConsolidationInPseudoLocalesInTheBrowser(t *testing.T) {
	checkConsolidationPages(t, newConsolidating(t, true), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestConsolidationJobsInTheBrowser: the controller's job as they do it,
// each state checked by axe. At a phone's width they open the run's
// differences, accept the open one with a reason, read the balance sheet
// and finalize the run. At a desktop's they start the period's next run
// from the list, which waits for its figures.
func TestConsolidationJobsInTheBrowser(t *testing.T) {
	s := newConsolidating(t, false)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	run := "/consolidation/" + s.run.String()
	phone, pc := tab(t, browserCtx, "", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+run+"/differences?status=open"),
		chromedp.WaitVisible(chromedp.CSS(`a[href*="accept="]`)),
		chromedp.Click(chromedp.CSS(`a[href*="accept="]`)),
		chromedp.WaitVisible(chromedp.CSS("#accept-text")),
	); err != nil {
		t.Fatal(err)
	}
	// The link leads to the form (#accept-difference), so the next tab
	// stop is its reason, not the skip link audit expects first: this
	// state is checked without the fragment in checkConsolidationPages.
	if err := chromedp.Do(phone,
		chromedp.SendKeys(chromedp.CSS("#accept-text"), "Goods in transit at the period end"),
		chromedp.Click(chromedp.CSS("#accept-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=accepted", "The difference is accepted.")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+run+"/statements/balance_sheet")); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/statements/balance_sheet", "Total assets")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+run),
		chromedp.WaitVisible(chromedp.CSS("#run-finalize-button")),
		chromedp.Click(chromedp.CSS("#run-finalize-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=finalized", "The run is final")
	audit(t, phone, src, "en", "ltr", 390)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/consolidation"),
		chromedp.WaitVisible(chromedp.CSS("#start-button")),
		chromedp.SetValue(chromedp.CSS("#start-group"), "ACME"),
		chromedp.SendKeys(chromedp.CSS("#start-year"), "2026"),
		chromedp.SendKeys(chromedp.CSS("#start-period"), "11"),
		chromedp.Click(chromedp.CSS("#start-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=started", "The run is being computed")
	audit(t, desk, src, "en", "ltr", 1280)
	var status string
	pgtest.Scan(t, `SELECT status FROM consolidation.run WHERE id = $1`, []any{s.run}, &status)
	if status != "final" {
		t.Errorf("November's run after the job: got %s, want final", status)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
