package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// materialsData is the stack of a configured tenant whose approver reads
// and requests materials (batch 120), all of it made through the API: the
// stocked material Bolt M8 at plant P100 of company 2000, and the waiting
// creation of Bolt M8 zinc, similar to it, which the approver asked for.
type materialsData struct {
	stack
	bolt, zinc string
}

func newMaterials(t *testing.T) materialsData {
	t.Helper()
	permissions := append([]string{"tenancy.org.read", "inventory.stock.read", "mrp.plan.read"}, fixture.InventoryPermissions...)
	f := fixture.NewWith(t, nil, func(c *config.Config) {
		fixture.Inventory(c)
		c.Materials.DuplicateCheck.SimilarityThreshold = config.MinSimilarityThreshold
	}, permissions...)
	d := materialsData{}
	plant, location := f.Plant(t, f.DE, "P100")
	d.bolt, _ = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "100"})
	m, _ := f.Must(201, "POST", "/v1/materials", fmt.Sprintf(`{"legal_entity_id": %q, "description": "Bolt M8 zinc", "base_unit": "EA",
		"material_type": "trading_good", "material_group": "BOLTS", "plants": [{"plant_id": %q}]}`, f.DE, plant), "")
	d.zinc = m["pending_change_id"].(string)
	d.stack = stackFor(t, f.Tenant, f.Approver)
	return d
}

// checkMaterials checks the list, a material's page and two of its tabs,
// the changes' list and a change's page, in the languages at a desktop's
// and a phone's width, with every check of TestPagesInTheBrowser and axe
// at zero.
func checkMaterials(t *testing.T, s materialsData, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/materials", "/materials/" + s.bolt, "/materials/" + s.bolt + "?tab=units", "/materials/" + s.bolt + "?tab=valuation",
		"/materials/changes", "/materials/changes/" + s.zinc}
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

// TestMaterialsInTheBrowser: the materials' pages in English and French.
func TestMaterialsInTheBrowser(t *testing.T) {
	checkMaterials(t, newMaterials(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestMaterialsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestMaterialsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkMaterials(t, newMaterials(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestMaterialJobsInTheBrowser: the requester's job as they do it, each
// state checked by axe. At a desktop's width they open the material from
// the list and its stock; at a phone's width, in French, they open the
// waiting change from the changes' list and confirm it no duplicate,
// told so on the change's page.
func TestMaterialJobsInTheBrowser(t *testing.T) {
	s := newMaterials(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/materials"), chromedp.WaitReady(chromedp.CSS(`main table a[href="/materials/`+s.bolt+`"]`)),
		chromedp.Click(chromedp.CSS(`main table a[href="/materials/`+s.bolt+`"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/materials/"+s.bolt, "Bolt M8")
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS(`main a[href="/materials/`+s.bolt+`?tab=stock"]`))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "tab=stock", "P100S Unit P100S")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "materials-stock-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	change := `main a[href="/materials/changes/` + s.zinc + `"]`
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/materials/changes"), chromedp.WaitReady(chromedp.CSS(change)),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('`+change+`').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS(change)),
		chromedp.WaitVisible(chromedp.CSS("#change-confirm-button")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#change-confirm-button').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#change-confirm-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=confirmed", "Le nouvel article a été confirmé")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "materials-confirmed-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
