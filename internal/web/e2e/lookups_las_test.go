package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// The pick lists of the assets' and the leases' screens (lookup
// roll-out, wave 3, lane las; ADR-0087) in a browser against the real
// API, on the lane's two busiest forms: an asset created and capitalised
// against an account, and a lease contract entered, without typing a
// code, by a person who holds the lookup's two permissions and no read
// of the accounts', the cost centers' or the partners' own.

// TestAssetPickListsInTheBrowser: the asset accountant creates a lathe
// in company 2000, its cost center found by the start of its code among
// the company's; then capitalises it against the bank account, found by
// the start of its number among the asset's company's accounts, the
// currency taken from the drop-down of what the API's lookup answers.
// The API holds the asset on the cost center picked and the acquisition
// against the account picked. Both forms pass axe with their lists.
func TestAssetPickListsInTheBrowser(t *testing.T) {
	f := fixture.NewWith(t, nil, fixture.AssetClasses, append([]string{"tenancy.org.read", "ledger.entry.read", "assets.asset.read", "assets.asset.change",
		"assets.asset.post"}, lookupPermissions...)...)
	center := f.CostCenterFrom(t, f.DE, "CC-PLANT", "2026-01-01", nil)
	s := stackFor(t, f.Tenant, f.Tenant.Human)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	de := "legal_entity_id=" + f.DE.String()

	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/fixed-assets/new"), chromedp.WaitVisible(chromedp.CSS("#fixedasset-new-company"))); err != nil {
		t.Fatal(err)
	}
	take(t, desk, "fixedasset-new-company", f.DE.String())
	take(t, desk, "fixedasset-new-class", "MACHINES")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#fixedasset-new-description"), "Lathe")); err != nil {
		t.Fatal(err)
	}
	pick(t, desk, "fixedasset-new-center", "fixedasset-new-center-list", "cc-p", "CC-PLANT",
		wordsOf(t, s, f, "/v1/lookups/cost_center?page_size=20&q=cc-p&"+de, "CC-PLANT"))
	sameAsTheOperation(t, desk, s, f, "#fixedasset-new-center-list option", "/v1/lookups/cost_center?page_size=20&q=cc-p&"+de)
	picksOnly(t, desk, "fixedasset-new-center", "fixedasset-new-profit")
	send(t, desk, "fixedasset-new")
	waitForText(t, desk, "done=created", "The asset is created")
	at, err := chromedp.Run(desk, chromedp.Evaluate[string](`location.pathname`))
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimPrefix(at, "/fixed-assets/")
	if got := apiFields(t, s, f.Tenant.Human, "/v1/assets/"+id, "cost_center_id"); !strings.Contains(got, center.String()) {
		t.Errorf("the API holds the asset on %q, want the cost center picked, %s", got, center)
	}

	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/asset-acquisitions/new?asset="+id), chromedp.WaitVisible(chromedp.CSS("#assetpost-acq-offset"))); err != nil {
		t.Fatal(err)
	}
	sameAsTheOperation(t, desk, s, f, "#assetpost-acq-currency option", "/v1/lookups/currency?page_size=500")
	audit(t, desk, src, "en", "ltr", 1280)
	pick(t, desk, "assetpost-acq-offset", "assetpost-acq-offset-list", "1000", "100000",
		wordsOf(t, s, f, "/v1/lookups/account?page_size=20&q=1000&"+de, "100000"))
	take(t, desk, "assetpost-acq-currency", "EUR")
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#assetpost-acq-amount"), "1200.00"),
		chromedp.SetValue(chromedp.CSS(`input[name="posting_date"]`), "2026-01-10")); err != nil {
		t.Fatal(err)
	}
	picksOnly(t, desk, "assetpost-acq-offset", "assetpost-acq-currency")
	send(t, desk, "assetpost-acq-form")
	waitForText(t, desk, "done=posted", "The acquisition is posted")
	var held string
	for _, a := range apiItems(t, s, f.Tenant.Human, "/v1/asset-acquisitions?page_size=100&asset_id="+id) {
		held = fmt.Sprintf("%v %v %v", a["asset_id"], a["amount"], a["offset_account"])
	}
	for _, want := range []string{id + " map[amount:1200.00 currency:EUR]", "id:" + f.Account(t, "2000", "100000").String()} {
		if !strings.Contains(held, want) {
			t.Errorf("the API holds the acquisition %q, want %q in it", held, want)
		}
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}

// TestLeasePickListsInTheBrowser: the accountant enters a lease contract
// of company 2000: the lessor found by the start of its number among the
// company's suppliers and the cost center by the start of its code, each
// from the list its field offers, which is the lookup's answer for what
// was typed; the API holds the draft with the lessor and the cost center
// picked. A run's form then offers the company's fiscal years and
// regular periods as drop-downs. Both forms pass axe with their lists.
func TestLeasePickListsInTheBrowser(t *testing.T) {
	f := fixture.NewWith(t, nil, func(doc *config.Config) { fixture.LeaseAccounts(doc, true) }, append([]string{"tenancy.org.read", "ledger.entry.read",
		"leases.contract.read", "leases.contract.write", "leases.run.post"}, lookupPermissions...)...)
	center := f.CostCenterFrom(t, f.DE, "CC-LEASE", "2026-01-01", nil)
	s := stackFor(t, f.Tenant, f.Tenant.Human)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	de := "legal_entity_id=" + f.DE.String()

	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/leases/new"), chromedp.WaitVisible(chromedp.CSS("#lease-company"))); err != nil {
		t.Fatal(err)
	}
	take(t, desk, "lease-company", f.DE.String())
	audit(t, desk, src, "en", "ltr", 1280)
	pick(t, desk, "lease-lessor", "lease-lessor-list", "bp9000000", "BP90000001",
		wordsOf(t, s, f, "/v1/lookups/supplier?page_size=20&q=bp9000000&"+de, "BP90000001"))
	sameAsTheOperation(t, desk, s, f, "#lease-lessor-list option", "/v1/lookups/supplier?page_size=20&q=bp9000000&"+de)
	pick(t, desk, "lease-center", "lease-center-list", "cc-l", "CC-LEASE",
		wordsOf(t, s, f, "/v1/lookups/cost_center?page_size=20&q=cc-l&"+de, "CC-LEASE"))
	if err := chromedp.Do(desk, chromedp.SetValue(chromedp.CSS("#lease-start"), "2026-01-01"), chromedp.SendKeys(chromedp.CSS("#lease-term"), "36"),
		chromedp.SendKeys(chromedp.CSS("#lease-amount"), "1000.00"), chromedp.SendKeys(chromedp.CSS("#lease-rate"), "6")); err != nil {
		t.Fatal(err)
	}
	picksOnly(t, desk, "lease-lessor", "lease-center")
	send(t, desk, "lease-form")
	waitForText(t, desk, "done=created", "The lease contract is entered as a draft.")
	var held string
	for _, c := range apiItems(t, s, f.Tenant.Human, "/v1/lease-contracts?page_size=100") {
		held = fmt.Sprintf("%v %v %v", c["lessor_id"], c["cost_center_id"], c["status"])
	}
	if want := f.Supplier.String() + " " + center.String() + " draft"; held != want {
		t.Errorf("the API holds the contract %q, want %q", held, want)
	}

	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/lease-runs/new?"+de), chromedp.WaitVisible(chromedp.CSS("#lease-run-year"))); err != nil {
		t.Fatal(err)
	}
	sameAsTheOperation(t, desk, s, f, "#lease-run-year option", "/v1/lookups/fiscal_year?page_size=500&"+de)
	take(t, desk, "lease-run-year", "2026")
	take(t, desk, "lease-run-period", "2")
	picksOnly(t, desk, "lease-run-year", "lease-run-period")
	audit(t, desk, src, "en", "ltr", 1280)
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
