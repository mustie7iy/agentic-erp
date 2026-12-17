package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// valuations is the stack of a configured tenant whose approver values
// materials: plant P100 of company 2000, the moving-priced material
// Bracket valued there with 10 EA of opening stock, and the approved
// material Hinge kept at the plant and not valued yet. The company holds
// a second valuation class, 3100, for a class changed (roundtrips_stock_test.go).
type valuations struct {
	stack
	f                       fixture.Env
	plant, valuation, hinge string
}

func newValuations(t *testing.T) valuations {
	t.Helper()
	f := fixture.NewWith(t, nil, func(c *config.Config) {
		fixture.Inventory(c)
		co := c.Company("2000")
		co.AccountDetermination.Inventory = append(co.AccountDetermination.Inventory,
			config.InventoryAccounts{ValuationClass: "3100", Stock: "150000", InitialEntry: "391000", Revaluation: "541000"})
	}, slices.Concat([]string{"tenancy.org.read", "inventory.stock.read", "ledger.entry.read"},
		fixture.InventoryPermissions)...)
	plant, location := f.Plant(t, f.DE, "P100")
	material, _ := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "10"})
	page, _ := f.Must(200, "GET", "/v1/material-valuations?material_id="+material, "", "")
	hinge, _ := f.Must(201, "POST", "/v1/materials", fmt.Sprintf(`{"legal_entity_id": %q, "description": "Hinge", "base_unit": "EA",
		"material_type": "trading_good", "material_group": "HINGES", "confirm_duplicate": true,
		"plants": [{"plant_id": %q, "storage_location_ids": [%q]}]}`, f.DE, plant, location), "")
	f.Approve(t, hinge["pending_change_id"].(string))
	return valuations{stack: stackFor(t, f.Tenant, f.Approver), f: f, plant: plant.String(),
		valuation: page["items"].([]any)[0].(map[string]any)["id"].(string), hinge: hinge["number"].(string)}
}

// checkValuationPages checks the valuations' list, a search finding
// none, a valuation's page, the form's choice of a plant and the form of
// the plant, in the languages at a desktop's and a phone's width, with
// every check of TestPagesInTheBrowser and axe at zero.
func checkValuationPages(t *testing.T, v valuations, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, v.stack)
	paths := []string{"/valuations", "/valuations?material=NOPE", "/valuations/" + v.valuation, "/valuations/new",
		"/valuations/new?material=" + v.hinge + "&plant_id=" + v.plant}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, v.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestValuationsInTheBrowser: the valuation pages in English and French.
func TestValuationsInTheBrowser(t *testing.T) {
	checkValuationPages(t, newValuations(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestValuationsInPseudoLocalesInTheBrowser: the valuation pages in both
// pseudo-locales.
func TestValuationsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkValuationPages(t, newValuations(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestValuationJobsInTheBrowser: the controller's jobs as they do them,
// each state checked by axe. At a desktop's width they value Hinge with
// a class the company does not hold, are told so with what they typed
// kept, then with class 3000, and land on its page. At a phone's width,
// in French, they open the price change of Bracket, type the new price in
// their locale and see the stock revalued.
func TestValuationJobsInTheBrowser(t *testing.T) {
	v := newValuations(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, v.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(v.url+"/valuations/new?material="+v.hinge+"&plant_id="+v.plant),
		chromedp.WaitVisible(chromedp.CSS("#valuation-form")),
		chromedp.SendKeys(chromedp.CSS("#valuation-class"), "9999"),
		chromedp.SendKeys(chromedp.CSS("#valuation-price"), "4.00"),
		chromedp.Click(chromedp.CSS("#valuation-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/valuations/new", "The material was not valued")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.SetValue(chromedp.CSS("#valuation-class"), "3000"),
		chromedp.Click(chromedp.CSS("#valuation-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=created", "The material was valued at this plant.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(v.url+"/valuations/"+v.valuation),
		chromedp.WaitVisible(chromedp.CSS("#valuation-price-open")),
		chromedp.Click(chromedp.CSS("#valuation-price-open")),
		chromedp.WaitVisible(chromedp.CSS("#valuation-price-value")),
		chromedp.SendKeys(chromedp.CSS("#valuation-price-value"), "3,25"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#valuation-price-button').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#valuation-price-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=price", "Le prix a été changé.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The form refused by the API is answered 422, the browser's to log.
		if strings.Contains(e, "status of 422") && strings.HasSuffix(e, v.url+"/valuations/new") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
