package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// The purchasing forms' pick lists (lookup roll-out, wave 2, lane lp;
// ADR-0087) in a browser against the real API: a purchase order and a
// requisition entered without typing a code, by a person who holds the
// lookup's two permissions and no read of the suppliers', the accounts'
// or the cost centers' own.

// pickPurchasing is the fixture's company 2000 with a cost center, for a
// buyer who orders and raises requisitions and reads the lists through
// the lookup alone.
func pickPurchasing(t *testing.T) fixture.Env {
	t.Helper()
	f := fixture.New(t, "tenancy.org.read", "procurement.order.create", "procurement.order.read", "procurement.requisition.create",
		"procurement.requisition.read", "lookup.code.read", "lookup.party.read")
	f.CostCenterFrom(t, f.DE, "CC-TRAVEL", "2026-01-01", nil)
	return f
}

// TestOrderPickListsInTheBrowser: the buyer orders for company 2000: the
// supplier found by the start of its number among the company's, the
// currency taken from its drop-down, the line's unit from the list its
// column offers, its account and cost center found by what is typed,
// each from the list its field offers, which holds what the API's lookup
// answers; the draft is saved, and the API holds it with the supplier,
// the account and the cost center picked. The form passes axe with its
// lists.
func TestOrderPickListsInTheBrowser(t *testing.T) {
	f := pickPurchasing(t)
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	de := "legal_entity_id=" + f.DE.String()
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+newOrder+"?"+de), chromedp.WaitVisible(chromedp.CSS("#poform-supplier"))); err != nil {
		t.Fatal(err)
	}
	sameAsTheOperation(t, desk, s, f, "#poform-currency option", "/v1/lookups/currency?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#poform-units option", "/v1/lookups/unit_of_measure?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#poform-tax-codes option", "/v1/lookups/input_tax_code?page_size=500&"+de)
	audit(t, desk, src, "en", "ltr", 1280)
	pick(t, desk, "poform-supplier", "poform-supplier-list", "bp9000000", "BP90000001",
		wordsOf(t, s, f, "/v1/lookups/supplier?page_size=20&q=bp9000000&"+de, "BP90000001"))
	sameAsTheOperation(t, desk, s, f, "#poform-supplier-list option", "/v1/lookups/supplier?page_size=20&q=bp9000000&"+de)
	take(t, desk, "poform-currency", "EUR")
	pick(t, desk, "line-1-item_unit", "poform-units", "ea", "EA", wordsOf(t, s, f, "/v1/lookups/unit_of_measure?page_size=500", "EA"))
	pick(t, desk, "line-1-item_tax_code", "poform-tax-codes", "v1", "V1", wordsOf(t, s, f, "/v1/lookups/input_tax_code?page_size=500&"+de, "V1"))
	pick(t, desk, "line-1-item_account", "line-1-item_account-list", "5200", "520000",
		wordsOf(t, s, f, "/v1/lookups/account?page_size=20&q=5200&"+de, "520000"))
	pick(t, desk, "line-1-item_cost_center", "line-1-item_cost_center-list", "cc-t", "CC-TRAVEL",
		wordsOf(t, s, f, "/v1/lookups/cost_center?page_size=20&q=cc-t&"+de, "CC-TRAVEL"))
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#line-1-item_description"), "Toner"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_quantity"), "3"), chromedp.SendKeys(chromedp.CSS("#line-1-item_price"), "40.00")); err != nil {
		t.Fatal(err)
	}
	picksOnly(t, desk, "poform-supplier", "poform-currency", "poform-term", "poform-org", "line-1-item_material", "line-1-item_unit", "line-1-item_tax_code",
		"line-1-item_account", "line-1-item_cost_center", "line-1-item_plant", "line-1-item_storage_location")
	if err := chromedp.Do(desk, chromedp.Evaluate[chromedp.Void](`document.querySelector('#poform-stay').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#poform-stay"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/edit?done=saved", "The draft is saved.")
	waitForText(t, desk, "/edit?done=saved", "120.00")
	holdsValue(t, desk, "line-1-item_account", "520000") // the draft's form shows the codes from the lists, never an id
	holdsValue(t, desk, "line-1-item_cost_center", "CC-TRAVEL")
	var held string
	for _, po := range apiItems(t, s, f.Tenant.Human, "/v1/purchase-orders?page_size=100") {
		item := apiFields(t, s, f.Tenant.Human, "/v1/purchase-orders/"+fmt.Sprint(po["id"]), "items")
		held = fmt.Sprintf("%v %v %v %s", po["supplier_id"], po["status"], po["currency"], item)
	}
	for _, want := range []string{f.Supplier.String() + " draft EUR", "account_id:", "cost_center_id:", "unit:EA", "tax_code:V1"} {
		if !strings.Contains(held, want) {
			t.Errorf("the API holds %q, want %q in it", held, want)
		}
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}

// TestRequisitionPickListsInTheBrowser: the same person raises a
// requisition for company 2000: the currency taken from its drop-down,
// the supplier wished for found by the start of its number, the line's
// unit from the list its column offers, its account and cost center
// found by what is typed; the requisition is saved as a draft, and the
// API holds it with the supplier, the account and the cost center
// picked. The form passes axe with its lists.
func TestRequisitionPickListsInTheBrowser(t *testing.T) {
	f := pickPurchasing(t)
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	de := "legal_entity_id=" + f.DE.String()
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/purchasing/requisitions/new?"+de), chromedp.WaitVisible(chromedp.CSS("#requisition-supplier"))); err != nil {
		t.Fatal(err)
	}
	sameAsTheOperation(t, desk, s, f, "#requisition-currency option", "/v1/lookups/currency?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#requisition-units option", "/v1/lookups/unit_of_measure?page_size=500")
	audit(t, desk, src, "en", "ltr", 1280)
	take(t, desk, "requisition-currency", "EUR")
	pick(t, desk, "requisition-supplier", "requisition-supplier-list", "bp9000000", "BP90000002",
		wordsOf(t, s, f, "/v1/lookups/supplier?page_size=20&q=bp9000000&"+de, "BP90000002"))
	pick(t, desk, "requisition-1-pr_unit", "requisition-units", "ea", "EA", wordsOf(t, s, f, "/v1/lookups/unit_of_measure?page_size=500", "EA"))
	pick(t, desk, "requisition-1-pr_account", "requisition-1-pr_account-list", "5200", "520000",
		wordsOf(t, s, f, "/v1/lookups/account?page_size=20&q=5200&"+de, "520000"))
	sameAsTheOperation(t, desk, s, f, "#requisition-1-pr_account-list option", "/v1/lookups/account?page_size=20&q=5200&"+de)
	pick(t, desk, "requisition-1-pr_cost_center", "requisition-1-pr_cost_center-list", "cc-t", "CC-TRAVEL",
		wordsOf(t, s, f, "/v1/lookups/cost_center?page_size=20&q=cc-t&"+de, "CC-TRAVEL"))
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#requisition-1-pr_description"), "Chairs"),
		chromedp.SendKeys(chromedp.CSS("#requisition-1-pr_quantity"), "12"), chromedp.SendKeys(chromedp.CSS("#requisition-1-pr_price"), "80.00")); err != nil {
		t.Fatal(err)
	}
	picksOnly(t, desk, "requisition-currency", "requisition-supplier", "requisition-1-pr_unit", "requisition-1-pr_account", "requisition-1-pr_cost_center")
	send(t, desk, "requisition-form")
	waitForText(t, desk, "?done=created", "The requisition is saved as a draft.")
	var held string
	for _, req := range apiItems(t, s, f.Tenant.Human, "/v1/requisitions?page_size=100") {
		item := apiFields(t, s, f.Tenant.Human, "/v1/requisitions/"+fmt.Sprint(req["id"]), "items")
		held = fmt.Sprintf("%v %v %v %s", req["supplier_id"], req["status"], req["currency"], item)
	}
	for _, want := range []string{f.Vendor.String() + " draft EUR", "account_id:", "cost_center_id:", "unit:EA"} {
		if !strings.Contains(held, want) {
			t.Errorf("the API holds %q, want %q in it", held, want)
		}
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
