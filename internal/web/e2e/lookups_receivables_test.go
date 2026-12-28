package e2e

import (
	"context"
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The receivables' pick lists (ADR-0087; the roll-out to Finance, lane
// lf3) in a browser against the real API: a customer invoice entered by
// a person who holds the lookup's two permissions and no read of the
// partners or the accounts, the customer and the account picked from the
// lists their fields offer, which are the entries the API's lookup
// answers. A contact with a customer is in collrecords_picks_test.go.

// sameWhereListed is sameAsTheOperation for a list the fixture's company
// may hold no entry of: it is held against the API's where it has some.
func sameWhereListed(t *testing.T, ctx context.Context, s stack, f fixture.Env, selector, path string) {
	t.Helper()
	if len(apiItems(t, s, f.Tenant.Human, path)) > 0 {
		sameAsTheOperation(t, ctx, s, f, selector, path)
	}
}

// picksOnly fails for a field of the page that is no pick list: no code
// of the form is typed from memory.
func picksOnly(t *testing.T, ctx context.Context, ids ...string) {
	t.Helper()
	for _, id := range ids {
		mode, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(`document.getElementById(%q).dataset.erpPick || ""`, id)))
		if err != nil || (mode != "search" && mode != "list") {
			t.Errorf("%s: got the field's pick %q (%v), want a list or a search: no code is typed on this form", id, mode, err)
		}
	}
}

// TestArInvoicePickListsInTheBrowser: the accountant opens the customer
// invoice's form for company 2000, whose currency the drop-down already
// holds; picks the customer by the start of its name and the line's
// account by the start of its number, each from the list the field
// offers; and sends the form, which the API holds as a draft of that
// customer on that account. Each list offers what the API's lookup
// answers for it, and the form passes axe with its lists.
func TestArInvoicePickListsInTheBrowser(t *testing.T) {
	f := fixture.NewWith(t, nil, arCustomerAccounts, "tenancy.org.read", "receivables.invoice.read", "receivables.invoice.write",
		"lookup.code.read", "lookup.party.read")
	customer := f.Customer(t, "BP70000001", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/customer-invoices/new?legal_entity_id="+f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS("#arinvoice-send-form"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	de := "legal_entity_id=" + f.DE.String()
	holdsValue(t, desk, "arinvoice-currency", "EUR")
	sameAsTheOperation(t, desk, s, f, "#arinvoice-currency option", "/v1/lookups/currency?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#arinvoice-term option", "/v1/lookups/payment_term?page_size=500")
	sameWhereListed(t, desk, s, f, "#arinvoice-line-1-line_tax_code option", "/v1/lookups/output_tax_code?page_size=500&"+de)
	sameWhereListed(t, desk, s, f, "#arinvoice-line-1-line_tax_jurisdiction option", "/v1/lookups/tax_jurisdiction?page_size=500&"+de)
	pick(t, desk, "arinvoice-customer", "arinvoice-customer-list", "north", "BP70000001", "BP70000001 Northwind Traders")
	sameAsTheOperation(t, desk, s, f, "#arinvoice-customer-list option", "/v1/lookups/customer?page_size=20&q=north")
	revenue := apiItems(t, s, f.Tenant.Human, "/v1/lookups/account?page_size=20&q=400000&"+de)
	if len(revenue) != 1 {
		t.Fatalf("the accounts' list: got %d entries of 400000, want one", len(revenue))
	}
	account := "arinvoice-line-1-line_account"
	pick(t, desk, account, account+"-list", "4000", "400000", fmt.Sprintf("400000 %v", revenue[0]["name"]))
	sameAsTheOperation(t, desk, s, f, "#"+account+"-list option", "/v1/lookups/account?page_size=20&q=4000&"+de)
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#arinvoice-line-1-line_text"), "Workshop in Hamburg"),
		chromedp.SendKeys(chromedp.CSS("#arinvoice-line-1-line_amount"), "1000.00")); err != nil {
		t.Fatal(err)
	}
	picksOnly(t, desk, "arinvoice-customer", "arinvoice-currency", "arinvoice-term", account, "arinvoice-line-1-line_tax_code",
		"arinvoice-line-1-line_tax_jurisdiction")
	if err := chromedp.Do(desk, chromedp.Evaluate[chromedp.Void](`document.querySelector('#arinvoice-send-form').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#arinvoice-send-form"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "done=created", "The document is entered as a draft")
	drafts := apiItems(t, s, f.Tenant.Human, "/v1/customer-invoices?page_size=100")
	if len(drafts) != 1 {
		t.Fatalf("the API holds %d documents, want the one entered", len(drafts))
	}
	item := drafts[0]["items"].([]any)[0].(map[string]any)
	if got, want := fmt.Sprintf("%v %v %v %v", drafts[0]["customer_number"], drafts[0]["currency"], item["account_number"], item["net_amount"]),
		"BP70000001 EUR 400000 map[amount:1000.00 currency:EUR]"; got != want {
		t.Errorf("the API holds %q, want %q", got, want)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
