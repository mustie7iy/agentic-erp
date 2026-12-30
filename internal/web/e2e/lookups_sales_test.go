package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The sales forms' pick lists (ADR-0087; the lookup roll-out's second
// wave, lane ls) in a browser against the real API: a sales order and a
// quotation entered by a person who holds the lookup's two permissions
// and no read of the partners, the accounts or the materials, the
// customer and the account picked from the lists their fields offer,
// which are the entries the API's lookup answers.

// pickSales is a configured tenant whose seller, holding the permissions
// and the lookup's two, sells to Northwind Traders, a customer set up in
// company 2000.
func pickSales(t *testing.T, permissions ...string) (fixture.Env, uuid.UUID) {
	t.Helper()
	f := fixture.NewWith(t, nil, withCustomers, append([]string{"tenancy.org.read", "lookup.code.read", "lookup.party.read"}, permissions...)...)
	customer := f.Customer(t, "BP70000001", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	return f, customer
}

// revenueWords is how the accounts' list shows the revenue account
// 400000 of company 2000.
func revenueWords(t *testing.T, s stack, f fixture.Env) string {
	t.Helper()
	return wordsOf(t, s, f, "/v1/lookups/account?page_size=20&q=4000&legal_entity_id="+f.DE.String(), "400000")
}

// TestSalesOrderPickListsInTheBrowser: the seller opens a new sales
// order for company 2000, whose currency the drop-down already holds;
// picks the customer by the start of its name, the payment terms from
// their drop-down, the line's item key among the keys in use, its unit
// from the units' list and its revenue account by the start of its
// number; and saves the order, which the API
// holds for that customer on those terms and that account. Each list
// offers what the API's lookup answers for it, and the form passes axe
// with its lists.
func TestSalesOrderPickListsInTheBrowser(t *testing.T) {
	f, customer := pickSales(t, "sales.order.read", "sales.order.write", "sales.price.read", "sales.price.write")
	// The item key the line names is a key in use: a price is recorded for it.
	f.Must(201, "POST", "/v1/sales-prices", fmt.Sprintf(`{"legal_entity_id": %q, "item_key": "SERVICE", "unit": "EA",
		"unit_price": {"amount": "90.00", "currency": "EUR"}, "valid_from": "2026-01-01"}`, f.DE), "")
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	de := "legal_entity_id=" + f.DE.String()
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+newSalesOrder+"?"+de), chromedp.WaitVisible(chromedp.CSS("#orderentry-customer"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	holdsValue(t, desk, "orderentry-currency", "EUR")
	sameAsTheOperation(t, desk, s, f, "#orderentry-currency option", "/v1/lookups/currency?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#orderentry-term option", "/v1/lookups/payment_term?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#orderentry-unit-list option", "/v1/lookups/unit_of_measure?page_size=500")
	sameWhereListed(t, desk, s, f, "#orderentry-plant option", "/v1/lookups/plant?page_size=500&"+de)
	pick(t, desk, "orderentry-customer", "orderentry-customer-list", "north", "BP70000001", "BP70000001 Northwind Traders")
	sameAsTheOperation(t, desk, s, f, "#orderentry-customer-list option", "/v1/lookups/customer?page_size=20&q=north&"+de)
	take(t, desk, "orderentry-term", "NT30")
	keys := "/v1/lookups/item_key?page_size=20&q=serv&" + de
	pick(t, desk, "line-1-item_key", "line-1-item_key-list", "serv", "SERVICE", wordsOf(t, s, f, keys, "SERVICE"))
	sameAsTheOperation(t, desk, s, f, "#line-1-item_key-list option", keys)
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#line-1-item_description"), "Consulting"), chromedp.SendKeys(chromedp.CSS("#line-1-item_quantity"), "3"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_unit"), "EA"), chromedp.SendKeys(chromedp.CSS("#line-1-item_price"), "90.00"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_price_unit"), "1")); err != nil {
		t.Fatal(err)
	}
	pick(t, desk, "line-1-item_account", "line-1-item_account-list", "4000", "400000", revenueWords(t, s, f))
	sameAsTheOperation(t, desk, s, f, "#line-1-item_account-list option", "/v1/lookups/account?page_size=20&q=4000&"+de)
	picksOnly(t, desk, "orderentry-customer", "orderentry-bill-to", "orderentry-payer", "orderentry-currency", "orderentry-term", "orderentry-block",
		"orderentry-plant", "orderentry-default_item_account", "orderentry-default_item_tax_code", "line-1-item_material", "line-1-item_key", "line-1-item_unit",
		"line-1-item_account", "line-1-item_tax_code")
	if err := chromedp.Do(desk, chromedp.Evaluate[chromedp.Void](`document.querySelector('#orderentry-stay').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#orderentry-stay"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/edit?done=saved", "The order was saved.")
	waitForText(t, desk, "/edit?done=saved", "270.00")
	audit(t, desk, src, "en", "ltr", 1280)
	orders := apiItems(t, s, f.Tenant.Human, "/v1/sales-orders?page_size=100")
	if len(orders) != 1 {
		t.Fatalf("the API holds %d orders, want the one entered", len(orders))
	}
	item := orders[0]["items"].([]any)[0].(map[string]any)
	if got, want := fmt.Sprintf("%v %v %v %v %v", orders[0]["customer_id"], orders[0]["currency"], orders[0]["payment_term_code"], item["account_number"],
		item["net_amount"]), customer.String()+" EUR NT30 400000 map[amount:270.00 currency:EUR]"; got != want {
		t.Errorf("the API holds %q, want %q", got, want)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}

// TestQuotationPickListsInTheBrowser: the seller opens a new quotation
// and chooses company 2000, whose tax codes and jurisdictions the item's
// drop-downs then ask the lookup for; picks the customer by the start of
// its name, the currency from its drop-down, the item's unit from the
// units' list and its revenue account by the start of its number; and
// sends the quotation, which the API holds for that customer on that
// account. Each list offers what the API's lookup answers for it, and
// the form passes axe with its lists.
func TestQuotationPickListsInTheBrowser(t *testing.T) {
	f, customer := pickSales(t, "sales.quotation.read", "sales.quotation.write")
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	de := "legal_entity_id=" + f.DE.String()
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/quotations/new?"+de), chromedp.WaitVisible(chromedp.CSS("#quotation-customer"))); err != nil {
		t.Fatal(err)
	}
	take(t, desk, "quotation-company", f.DE.String())
	audit(t, desk, src, "en", "ltr", 1280)
	sameAsTheOperation(t, desk, s, f, "#quotation-currency option", "/v1/lookups/currency?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#quotation-units option", "/v1/lookups/unit_of_measure?page_size=500")
	sameWhereListed(t, desk, s, f, "#quotation-line-1-item_tax_code option", "/v1/lookups/output_tax_code?page_size=500&"+de)
	sameWhereListed(t, desk, s, f, "#quotation-line-1-item_tax_jurisdiction option", "/v1/lookups/tax_jurisdiction?page_size=500&"+de)
	pick(t, desk, "quotation-customer", "quotation-customer-list", "north", "BP70000001", "BP70000001 Northwind Traders")
	sameAsTheOperation(t, desk, s, f, "#quotation-customer-list option", "/v1/lookups/customer?page_size=20&q=north&"+de)
	take(t, desk, "quotation-currency", "EUR")
	account := "quotation-line-1-item_account"
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#quotation-line-1-item_description"), "Machined bracket"),
		chromedp.SendKeys(chromedp.CSS("#quotation-line-1-item_quantity"), "120"), chromedp.SendKeys(chromedp.CSS("#quotation-line-1-item_unit"), "EA"),
		chromedp.SendKeys(chromedp.CSS("#quotation-line-1-item_unit_price"), "12.50")); err != nil {
		t.Fatal(err)
	}
	pick(t, desk, account, account+"-list", "4000", "400000", revenueWords(t, s, f))
	sameAsTheOperation(t, desk, s, f, "#"+account+"-list option", "/v1/lookups/account?page_size=20&q=4000&"+de)
	picksOnly(t, desk, "quotation-customer", "quotation-currency", "quotation-line-1-item_unit", account, "quotation-line-1-item_tax_code",
		"quotation-line-1-item_tax_jurisdiction")
	if err := chromedp.Do(desk, chromedp.Evaluate[chromedp.Void](`document.querySelector('#quotation-send-button').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#quotation-send-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=created", "The quotation was made.")
	audit(t, desk, src, "en", "ltr", 1280)
	quotes := apiItems(t, s, f.Tenant.Human, "/v1/quotations?page_size=100")
	if len(quotes) != 1 {
		t.Fatalf("the API holds %d quotations, want the one made", len(quotes))
	}
	item := quotes[0]["items"].([]any)[0].(map[string]any)
	if got, want := fmt.Sprintf("%v %v %v %v", quotes[0]["customer_id"], quotes[0]["currency"], item["account_number"], item["net_amount"]),
		customer.String()+" EUR 400000 map[amount:1500.00 currency:EUR]"; got != want {
		t.Errorf("the API holds %q, want %q", got, want)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
