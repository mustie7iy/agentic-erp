package ledger_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestListReadsOnlyItsPage: a page of journal entries reads the entries on
// it, not every entry of the legal entity. The nightly soak's latency grew
// with the journal because the list read all of it: pgx's cached statement
// switched to a generic plan after five runs, which cannot use the filters,
// and no index matched the sort. So the list runs six times before it is
// measured, on 2,000 entries that share one posting date (the worst case
// for a sort by posting date). pgtest.RowsRead counts what the query
// fetched from the journal's entry partitions.
func TestListReadsOnlyItsPage(t *testing.T) {
	e := setup(t)
	bank, revenue := e.account(t, "2000", "100000"), e.account(t, "2000", "400000")
	je, _ := e.Must(201, "POST", "/v1/journal-entries", entry(e.de, "2026-06-15", "EUR", line{bank, "1.00", ""}, line{revenue, "-1.00", ""}), "")
	seedCopies(t, 1999, je["id"].(string))
	const size = 50
	for _, order := range []string{"posting_date", "posting_date desc", "document_number", "document_number desc"} {
		t.Run(order, func(t *testing.T) {
			if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
				params := gen.ListJournalEntriesParams{LegalEntityID: gen.NewOptUUID(e.de), FiscalYear: gen.NewOptInt32(2026),
					PageSize: gen.NewOptInt32(size), OrderBy: gen.NewOptString(order)}
				h := endpoints()
				for range 6 {
					if _, err := h.ListJournalEntries(ctx, params); err != nil {
						return err
					}
				}
				tx, _ := reqctx.TxFrom(ctx) // InRequest always puts its transaction in the context
				before := pgtest.RowsRead(t, ctx, tx, "ledger", `journal\_entry\_y%`)
				if _, err := h.ListJournalEntries(ctx, params); err != nil {
					return err
				}
				got := pgtest.RowsRead(t, ctx, tx, "ledger", `journal\_entry\_y%`) - before
				if got > size+1 {
					t.Errorf("entries read for a page of %d: got %d, want at most %d", size, got, size+1)
				}
				if got < size {
					t.Errorf("entries read for a page of %d: got %d, want at least %d (the statistics count the page)", size, got, size)
				}
				return nil
			}); err != nil {
				t.Fatalf("list: %v", err)
			}
		})
	}
}

// seedCopies copies the entries named by ids n times, with new ids and document
// numbers, in one transaction so that each copy balances at commit. The
// k-th copies of the entries are written together, in the order given,
// with UUIDv7 ids made in that order, as a posting writes its copy in each
// ledger (entryIDs): their keys follow one another, so the page indexes
// are built as the journal builds them, the same on every run. With
// random ids each run split the index pages differently, and the ledger
// page index and the shallower one without the ledger came out up to a
// tenth larger or smaller from run to run, more than the few per cent
// their costs differ by for the leading ledger's page: one run in 16
// alone of TestListReadsOnlyItsLedgersPage took the shallower index and read
// a page of each ledger (GitHub's race run of PR #248).
func seedCopies(t *testing.T, n int, ids ...string) {
	t.Helper()
	ctx := context.Background()
	var src, copies []uuid.UUID
	var nos []int32
	for g := 1; g <= n; g++ {
		for _, id := range ids {
			src, copies, nos = append(src, uuid.MustParse(id)), append(copies, uuid.Must(uuid.NewV7())), append(nos, int32(g))
		}
	}
	tx, err := pgtest.Admin(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // a no-op after the commit; on failure the test has already failed
	for _, st := range []struct {
		sql  string
		args []any
	}{
		{`CREATE TEMP TABLE seed ON COMMIT DROP AS SELECT * FROM unnest($1::uuid[], $2::uuid[], $3::int[]) WITH ORDINALITY s(src, id, g, ord)`,
			[]any{src, copies, nos}},
		{`INSERT INTO ledger.journal_entry (tenant_id, fiscal_year, id, legal_entity_id, ledger_id, fiscal_period, document_type, document_number,
			document_date, posting_date, currency_tc, currency_lc, currency_gc, rate_tc_lc, rate_lc_gc, reference, source_context, posted_by)
		 SELECT e.tenant_id, e.fiscal_year, s.id, e.legal_entity_id, e.ledger_id, e.fiscal_period, e.document_type, 'SEED' || lpad(s.g::text, 6, '0'),
			e.document_date, e.posting_date, e.currency_tc, e.currency_lc, e.currency_gc, e.rate_tc_lc, e.rate_lc_gc, 'seed-' || s.g, e.source_context, e.posted_by
		 FROM seed s JOIN ledger.journal_entry e ON e.id = s.src ORDER BY s.ord`, nil},
		{`INSERT INTO ledger.journal_line (tenant_id, fiscal_year, journal_entry_id, line_no, legal_entity_id, ledger_id, fiscal_period, posting_date,
			account_id, amount_tc, amount_lc, amount_gc)
		 SELECT l.tenant_id, l.fiscal_year, s.id, l.line_no, l.legal_entity_id, l.ledger_id, l.fiscal_period, l.posting_date, l.account_id, l.amount_tc, l.amount_lc, l.amount_gc
		 FROM seed s JOIN ledger.journal_line l ON l.journal_entry_id = s.src ORDER BY s.ord, l.line_no`, nil},
	} {
		if _, err := tx.Exec(ctx, st.sql, st.args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
	pgtest.Exec(t, `ANALYZE ledger.journal_entry`)
}

// TestListReadsOnlyItsLedgersPage (T52): in a company keeping a second
// ledger, a page of one ledger's entries reads the entries on it, not
// their copies in the other ledger, which share their posting dates and
// document numbers and so lie among them in a page index without the
// ledger. 2,000 entries in each ledger, of one posting date; each sort,
// the leading ledger by default and 2L by its id, after six runs, as
// TestListReadsOnlyItsPage. Twice: on a journal of the company alone, and
// on one grown by 6,000 entries of the other company with the statistics
// of a journal many tenants share (tenant_id's n_distinct set to 150, as
// the package's whole run leaves it), where the ledger page indexes are a
// level deeper than those without the ledger. There a list that read the
// page in the same scan as the entries' lines took the shallower index
// (GitHub's race run of PR #147; ADR-0045 As built finfix).
func TestListReadsOnlyItsLedgersPage(t *testing.T) {
	e, entryID, copyID, local := twoLedgers(t)
	seedCopies(t, 1999, entryID, copyID)
	t.Run("company alone", func(t *testing.T) { readsLedgersPage(t, e, local) })
	usBank, usRevenue := e.account(t, "1000", "100000"), e.account(t, "1000", "400000")
	e.rate(t, "USD", "EUR", "2026-01-01", "0.9")
	us, _ := e.Must(201, "POST", "/v1/journal-entries", entry(e.us, "2026-03-10", "USD", line{usBank, "1.00", ""}, line{usRevenue, "-1.00", ""}), "")
	pgtest.Exec(t, `ALTER TABLE ledger.journal_entry_y2026 ALTER COLUMN tenant_id SET (n_distinct = 150)`)
	t.Cleanup(func() { // the package's other tests plan with the statistics its data gives
		pgtest.Exec(t, `ALTER TABLE ledger.journal_entry_y2026 ALTER COLUMN tenant_id RESET (n_distinct)`)
		pgtest.Exec(t, `ANALYZE ledger.journal_entry`)
	})
	seedCopies(t, 5999, us["id"].(string)) // its ANALYZE takes the setting
	t.Run("larger journal", func(t *testing.T) { readsLedgersPage(t, e, local) })
}

// TestListReadsOnlyItsPageInASharedJournal: in a journal many tenants
// share, the planner multiplies the frequencies of the tenant, the company
// and the ledger, which are not independent, and estimates a company's
// ledger of thousands of entries below a page. 2,000 entries in each of
// the company's two ledgers beside 26,000 of another tenant's (more, when
// the package's other tests have run first, which only lowers the
// estimate): the company's ledger is estimated at about 35 entries.
// Planned for every row it expects, the page read all 2,000 and sorted
// them, which cost the planner no more than walking the page index, as
// TestListReadsOnlyItsLedgersPage did on GitHub's race run of PR #248;
// planned for its first rows (pageIndexServes), it walks the page index
// and reads the page.
func TestListReadsOnlyItsPageInASharedJournal(t *testing.T) {
	e, entryID, copyID, local := twoLedgers(t)
	o := setup(t)
	oBank, oRevenue := o.account(t, "2000", "100000"), o.account(t, "2000", "400000")
	other, _ := o.Must(201, "POST", "/v1/journal-entries", entry(o.de, "2026-06-15", "EUR", line{oBank, "1.00", ""}, line{oRevenue, "-1.00", ""}), "")
	seedCopies(t, 25999, other["id"].(string))
	seedCopies(t, 1999, entryID, copyID) // its ANALYZE reads the other tenant's entries too
	readsLedgersPage(t, e, local)
}

// twoLedgers is a tenant whose company 2000 keeps a second ledger (2L,
// its id local) with one entry posted on 15 June: its id in the leading
// ledger and its copy's in 2L.
func twoLedgers(t *testing.T) (e env, entryID, copyID, local string) {
	t.Helper()
	e = setup(t)
	if err := e.applyTax(t, parallel(t)); err != nil {
		t.Fatal(err)
	}
	pgtest.Exec(t, `UPDATE ledger.period_status SET status = 'open', version = version + 1 WHERE tenant_id = $1 AND fiscal_year = 2026 AND period <= 12
		AND status <> 'open'`, e.ten.ID)
	bank, revenue := e.account(t, "2000", "100000"), e.account(t, "2000", "400000")
	je, _ := e.Must(201, "POST", "/v1/journal-entries", entry(e.de, "2026-06-15", "EUR", line{bank, "1.00", ""}, line{revenue, "-1.00", ""}), "")
	pgtest.Scan(t, `SELECT c.id::text, c.ledger_id::text FROM ledger.journal_entry e JOIN ledger.journal_entry c ON c.tenant_id = e.tenant_id
		AND c.posting_group_id = e.posting_group_id AND c.id <> e.id WHERE e.id = $1`, []any{je["id"]}, &copyID, &local)
	return e, je["id"].(string), copyID, local
}

// readsLedgersPage lists a page of company 2000's entries in each sort,
// of the leading ledger and of local (2L), and checks it read the page.
func readsLedgersPage(t *testing.T, e env, local string) {
	t.Helper()
	const size = 50
	for _, c := range []struct{ ledger, order string }{
		{"", "posting_date"}, {"", "document_number desc"}, {local, "posting_date desc"}, {local, "document_number"},
	} {
		t.Run(c.order+" "+map[bool]string{true: "leading", false: "2L"}[c.ledger == ""], func(t *testing.T) {
			if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
				params := gen.ListJournalEntriesParams{LegalEntityID: gen.NewOptUUID(e.de), FiscalYear: gen.NewOptInt32(2026),
					PageSize: gen.NewOptInt32(size), OrderBy: gen.NewOptString(c.order)}
				if c.ledger != "" {
					params.LedgerID = gen.NewOptUUID(uuid.MustParse(c.ledger))
				}
				h := endpoints()
				for range 6 {
					if _, err := h.ListJournalEntries(ctx, params); err != nil {
						return err
					}
				}
				tx, _ := reqctx.TxFrom(ctx) // InRequest always puts its transaction in the context
				before := pgtest.RowsRead(t, ctx, tx, "ledger", `journal\_entry\_y%`)
				page, err := h.ListJournalEntries(ctx, params)
				if err != nil {
					return err
				}
				got := pgtest.RowsRead(t, ctx, tx, "ledger", `journal\_entry\_y%`) - before
				if got > size+1 {
					t.Errorf("entries read for a page of %d: got %d, want at most %d", size, got, size+1)
				}
				if n := len(page.(*gen.JournalEntryPage).Items); n != size {
					t.Errorf("entries on the page: got %d, want %d", n, size)
				}
				return nil
			}); err != nil {
				t.Fatalf("list: %v", err)
			}
		})
	}
}
