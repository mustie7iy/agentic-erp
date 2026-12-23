package e2e

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// arReceipts is the stack of a configured tenant whose approver applies
// incoming payments in company 2000 (batch 119), all of it made through
// the API: customer C4711's two invoices of EUR 40.00, two receipts of
// 40.00 that statement lines matched as incoming posted, the first
// applied to the first invoice and the second waiting.
type arReceipts struct {
	stack
	f        fixture.Env
	invoice  string    // the second invoice's value in the form
	receipt  uuid.UUID // the receipt waiting
	payment  uuid.UUID // the first receipt's payment
	customer uuid.UUID
}

// withReceivables gives company 2000 a customer reconciliation account,
// house bank MAIN's main and incoming payments accounts, statement lines
// of up to 50.00 posted without approval, and the numbers incoming
// payments and their clearing entries take, and the customer refunds' (withRefunds).
func withReceivables(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts,
		config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true},
		config.Account{Number: "102000", Name: "Bank - Deutsche Bank", Type: config.Asset},
		config.Account{Number: "103000", Name: "Bank incoming - Deutsche Bank", Type: config.Asset, OpenItems: true})
	for i := range de.ChartOfAccounts {
		if de.ChartOfAccounts[i].Number == "100000" {
			de.ChartOfAccounts[i].OpenItems = true
		}
	}
	de.HouseBank.MainGLAccount, de.HouseBank.IncomingGLAccount = "102000", "103000"
	de.BankStatements = config.BankStatements{ApprovalTiers: []config.ApprovalTier{{UpTo: "50.00"}, {Steps: []config.ApprovalStep{{Role: "controller", Approvals: 1}}}}}
	for _, y := range fixture.Years() {
		first := int64(100000)
		if y != 2026 {
			first = 1000000
		}
		doc.NumberRanges = append(doc.NumberRanges,
			config.NumberRange{Company: "2000", DocumentType: "journal_dz", FiscalYear: y, First: 100000, Last: 999999},
			config.NumberRange{Company: "2000", DocumentType: "incoming_payment", FiscalYear: y, Prefix: "IP", First: first, Last: first + 899999})
	}
	withRefunds(doc)
}

func newArReceipts(t *testing.T) arReceipts {
	t.Helper()
	f := fixture.NewWith(t, nil, withReceivables, append([]string{"tenancy.org.read", "partner.supplier.read", "receivables.invoice.read",
		"receivables.payment.apply", "ledger.entry.read", "ledger.entry.post"}, fixture.StatementPermissions...)...)
	objects := blobstore.Dir{Root: t.TempDir()}
	s := arReceipts{f: f, customer: f.Customer(t, "C4711", "Northwind Traders")}
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, s.customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	invoice := func(ref string) string {
		e, _ := f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-04-10", "posting_date": "2026-04-10",
			"currency": "EUR", "reference": %q, "lines": [{"account_id": %q, "partner_id": %q, "amount": {"amount": "40.00", "currency": "EUR"}},
			{"account_id": %q, "amount": {"amount": "-40.00", "currency": "EUR"}}]}`, f.DE, ref, f.Account(t, "2000", "120000"), s.customer,
			f.Account(t, "2000", "400000")), "")
		return fmt.Sprintf("2026:%s:1", apitest.String(t, e, "id"))
	}
	first := invoice("AR-2026-118")
	s.invoice = invoice("AR-2026-119")
	receipt := func(ref, seq, opening, closing string) uuid.UUID {
		statement := f.ImportStatement(t, objects, fixture.MT940(ref, seq, opening, "260416", closing, "260417",
			":61:2604170417C40,00NTRFNONREF//"+ref+"\n:86:/NAME/CUSTOMER 4711/REMI/AR-2026-118\n"))[0]
		path := "/v1/bank-statements/" + statement.String()
		_, tag := f.Must(200, "GET", path, "", "")
		_, tag = f.Must(201, "POST", path+"/lines/1:match", `{"incoming": true, "reason": "Customer 4711 paid."}`, tag)
		f.Must(200, "POST", path+"/lines/1:post", `{}`, tag)
		page, _ := f.Must(200, "GET", "/v1/unapplied-receipts?legal_entity_id="+f.DE.String(), "", "")
		for _, it := range apitest.List(t, page, "items") {
			if m := it.(map[string]any); m["bank_statement_id"] == statement.String() {
				return uuid.MustParse(m["journal_entry_id"].(string))
			}
		}
		t.Fatalf("the receipt of %s: not waiting", ref)
		return uuid.Nil
	}
	paid := receipt("R1", "1", "0,00", "40,00")
	s.receipt = receipt("R2", "2", "40,00", "80,00")
	ref := strings.Split(first, ":")
	made, _ := f.Must(201, "POST", "/v1/incoming-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "receipt_journal_entry_id": %q,
		"items": [{"fiscal_year": 2026, "journal_entry_id": %q, "line_no": 1}]}`, f.DE, s.customer, paid, ref[1]), "")
	s.payment = uuid.MustParse(apitest.String(t, made, "id"))
	s.stack = stackWith(t, f.Tenant, f.Approver, func(cfg *app.Config) { cfg.Objects = objects })
	return s
}

// formPath is the form applying the waiting receipt, with or without
// the customer named.
func (s arReceipts) formPath(customer bool) string {
	q := url.Values{"legal_entity_id": {s.f.DE.String()}, "receipt": {s.receipt.String()}, "receipt_date": {"2026-04-17"}}
	if customer {
		q.Set("customer", "C4711")
	}
	return "/receipts/new?" + q.Encode()
}

// checkArReceiptPages checks the payments' list, the receipts to apply,
// the form with the customer's items and a payment, in the languages at
// a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkArReceiptPages(t *testing.T, s arReceipts, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/receipts", "/receipts/unapplied?legal_entity_id=" + s.f.DE.String(), s.formPath(true), "/receipts/" + s.payment.String(),
		"/customer-refunds"}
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

// TestArReceiptsInTheBrowser: the incoming payments' pages in English
// and French.
func TestArReceiptsInTheBrowser(t *testing.T) {
	checkArReceiptPages(t, newArReceipts(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestArReceiptsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestArReceiptsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkArReceiptPages(t, newArReceipts(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestArReceiptJobsInTheBrowser: the accountant's job as they do it,
// each state checked by axe. At a phone's width, in French, they open
// the receipt to apply from its list, name the customer, tick its open
// invoice and apply it, landing on the payment's page, which says so. At
// a desktop's they reset the first payment with a reason, and its page
// says the receipt waits again.
func TestArReceiptJobsInTheBrowser(t *testing.T) {
	s := newArReceipts(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	apply := s.formPath(false)
	box := fmt.Sprintf(`input[name="item"][value="%s"]`, s.invoice)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/receipts/unapplied?legal_entity_id="+s.f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS(`a[href="`+apply+`"]`)),
		chromedp.Click(chromedp.CSS(`a[href="`+apply+`"]`)),
		chromedp.WaitVisible(chromedp.CSS("#arreceipt-customer")),
		chromedp.SetValue(chromedp.CSS("#arreceipt-customer"), "C4711"),
		chromedp.Submit(chromedp.CSS("#arreceipt-customer")),
		chromedp.WaitVisible(chromedp.CSS(box)),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('`+box+`').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS(box)),
		chromedp.Click(chromedp.CSS(`form[method="post"][action="/receipts/new"] button[type="submit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=applied", "L'encaissement est imputé.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "arreceipt-applied-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/receipts/"+s.payment.String()),
		chromedp.WaitVisible(chromedp.CSS("details:has(#arreceipt-reset-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#arreceipt-reset-button) > summary")),
		chromedp.SetValue(chromedp.CSS("#arreceipt-reset-text"), "Applied to the wrong invoice."),
		chromedp.Click(chromedp.CSS("#arreceipt-reset-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, "/receipts/"+s.payment.String()+"?done=reset", "The payment is reset")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "arreceipt-reset-1280")
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
