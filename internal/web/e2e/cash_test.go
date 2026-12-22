package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// cash is the stack of a configured tenant whose approver reads company
// 2000's cash: house bank MAIN (EUR) without a statement, and an invoice
// of EUR 119.00 owed to a supplier and due since April, which the
// forecast expects to be paid.
type cash struct {
	stack
	f fixture.Env
}

func newCash(t *testing.T) cash {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "cash.position.read", "cash.forecast.read", "payments.statement.read", "ledger.entry.read",
		"partner.supplier.read", "payables.invoice.read", "payables.invoice.capture", "payables.invoice.post")
	f.HouseBank(t)
	f.Payable(t, f.Supplier, "INV-1", "100.00", "19.00", "119.00")
	return cash{stack: stackFor(t, f.Tenant, f.Approver), f: f}
}

// company is the query that names company 2000.
func (s cash) company() string { return "?legal_entity_id=" + s.f.DE.String() }

// checkCashPages checks the cash position, the forecast with its chart
// and the flows in euros, and the flows' page before a currency is
// chosen, in the languages at a desktop's and a phone's width, with every
// check of TestPagesInTheBrowser and axe at zero.
func checkCashPages(t *testing.T, s cash, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/cash" + s.company(), "/cash/forecast" + s.company(), "/cash/forecast/flows" + s.company() + "&currency=EUR",
		"/cash/forecast/flows" + s.company()}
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

// TestCashInTheBrowser: the cash pages in English and French.
func TestCashInTheBrowser(t *testing.T) {
	checkCashPages(t, newCash(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestCashInPseudoLocalesInTheBrowser: the cash pages in both
// pseudo-locales.
func TestCashInPseudoLocalesInTheBrowser(t *testing.T) {
	checkCashPages(t, newCash(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestCashJobsInTheBrowser: the treasurer's job as they do it, each state
// checked by axe, at a phone's and a desktop's width: from the cash
// position to the forecast by its tab, where the open invoice takes the
// balance below zero, and from the forecast's row of what no rule
// classifies to the flow behind it, which names the invoice's entry.
func TestCashJobsInTheBrowser(t *testing.T) {
	s := newCash(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	for _, width := range []int64{390, 1280} {
		ctx, errs := tab(t, browserCtx, "", width)
		if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/cash"+s.company())); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/cash?", "House bank accounts")
		audit(t, ctx, src, "en", "ltr", width)
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(`a[href^="/cash/forecast?"]`))); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/cash/forecast?", "Balance at period end in EUR")
		audit(t, ctx, src, "en", "ltr", width)
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(`a[href*="unclassified=true"]`))); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/cash/forecast/flows?", "Total of the shares counted")
		audit(t, ctx, src, "en", "ltr", width)
		for _, e := range errs.errors() {
			t.Errorf("browser at %d: %s", width, e)
		}
	}
}

// TestLiquidityInTheBrowser: the liquidity pages of company 2000 (its
// actuals and their lines, the group's forecast, the snapshots, one
// snapshot and its lines, the exports, the variance of the week from 20
// April, its comments and the memo records with their forms) in English,
// French and the right-to-left pseudo-locale, at a desktop's and a
// phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func TestLiquidityInTheBrowser(t *testing.T) {
	browserCtx := browse(t)
	l := newLiquidity(t)
	src := axe(t)
	signIn(t, browserCtx, l.stack)
	co, snapshot := l.company(), "/cash/snapshots/"+l.snapshot.String()
	paths := []string{"/cash/actuals" + co, "/cash/actuals/lines" + co, "/cash/group", "/cash/snapshots" + co, "/cash/snapshots/new",
		snapshot, snapshot + "/flows?currency=EUR", "/cash/exports" + co, "/cash/variance" + co + "&from=2026-04-20&to=2026-04-26&lag=7",
		"/cash/variance/comments" + co, "/cash/memo-records" + co, "/cash/memo-records/new" + co, "/cash/memo-records/upload" + co}
	for _, lg := range []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}} {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", lg.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, l.stack, src, lg.header, lg.lang, lg.dir, width, path)
				})
			}
		}
	}
}
