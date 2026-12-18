package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// receivables is the stack of a configured tenant whose approver reads
// company 2000's receivables: customer BP70000001 Northwind Traders, set
// up on the customer reconciliation account 120000 with NT30, owes an
// invoice of EUR 100.00 posted on 12 March and one of EUR 50.00 posted on
// 1 December.
type receivables struct {
	stack
	f        fixture.Env
	customer uuid.UUID
}

func newReceivables(t *testing.T) receivables {
	t.Helper()
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
			CustomerReconciliation: true})
		for _, y := range fixture.Years() {
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_dr", FiscalYear: y, First: 100000, Last: 999999})
		}
	}, "tenancy.org.read", "receivables.invoice.read", "receivables.invoice.write", "receivables.invoice.post", "ledger.entry.read", "partner.supplier.read")
	customer := f.Customer(t, "BP70000001", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	for _, inv := range []struct{ amount, day string }{{"100.00", "2026-03-12"}, {"50.00", "2026-12-01"}} {
		body := fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": %q, "currency": "EUR", "items": [{"account_id": %q,
			"net_amount": {"amount": %q, "currency": "EUR"}}]}`, f.DE, customer, inv.day, f.Account(t, "2000", "400000"), inv.amount)
		got, _ := f.Must(201, "POST", "/v1/customer-invoices", body, "")
		f.Must(200, "POST", fmt.Sprintf("/v1/customer-invoices/%v:post", got["id"]), fmt.Sprintf(`{"posting_date": %q}`, inv.day), `"1"`)
	}
	return receivables{stack: stackFor(t, f.Tenant, f.Approver), f: f, customer: customer}
}

// company is the query that names company 2000.
func (s receivables) company() string { return "?legal_entity_id=" + s.f.DE.String() }

// checkReceivablesPages checks the aging with its chart, grouped by
// customer and by profit center, the customer's statement and the
// statement before a customer is chosen, in the languages at a desktop's
// and a phone's width, with every check of TestPagesInTheBrowser and axe
// at zero.
func checkReceivablesPages(t *testing.T, s receivables, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/receivables/aging" + s.company() + "&key_date=2026-12-10", "/receivables/aging" + s.company() + "&key_date=2026-12-10&group_by=segment",
		"/receivables/statement" + s.company() + "&customer=" + s.customer.String(), "/receivables/statement" + s.company()}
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

// TestReceivablesInTheBrowser: the receivables pages in English and French.
func TestReceivablesInTheBrowser(t *testing.T) {
	checkReceivablesPages(t, newReceivables(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestReceivablesInPseudoLocalesInTheBrowser: the receivables pages in both
// pseudo-locales.
func TestReceivablesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkReceivablesPages(t, newReceivables(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestReceivablesJobsInTheBrowser: the collector's job as they do it, each
// state checked by axe, at a phone's and a desktop's width: from the aging
// on a key date to the overdue customer's statement by its row, the
// statement's period chosen as the aging's year to its key date, and from
// the statement's open invoice to its entry. The statement opens on the
// year of the company's today, which holds no line from 2027 on: the
// invoices are 2026's, so the period is typed.
func TestReceivablesJobsInTheBrowser(t *testing.T) {
	s := newReceivables(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	for _, width := range []int64{390, 1280} {
		ctx, errs := tab(t, browserCtx, "", width)
		if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/receivables/aging"+s.company()+"&key_date=2026-12-10")); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/receivables/aging?", "Open amount by bucket in EUR")
		audit(t, ctx, src, "en", "ltr", width)
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(`a[href^="/receivables/statement?"]`))); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/receivables/statement?", "Open at the period's end")
		if err := chromedp.Do(ctx, chromedp.SetValue(chromedp.CSS("#statement-from"), "2026-01-01"),
			chromedp.SetValue(chromedp.CSS("#statement-to"), "2026-12-10"), chromedp.Submit(chromedp.CSS("#statement-to"))); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "&to=2026-12-10", "Open at the period's end")
		audit(t, ctx, src, "en", "ltr", width)
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(`a[href^="/journal/entries/"]`))); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/journal/entries/", "100000")
		for _, e := range errs.errors() {
			t.Errorf("browser at %d: %s", width, e)
		}
	}
}
