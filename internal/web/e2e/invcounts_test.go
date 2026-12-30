package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// invCounts is the stack of a configured tenant whose approver counts
// stock in company 2000 (batch 120): plant P100's storage location P100S
// holds a bolt and a bracket, both due for a cycle count (indicator A,
// every 30 days), and a nut and a washer, counted by an open count
// document whose nut is counted and whose washer is not yet.
// Differences post to account 541000 without approval up to 1,000.00.
// more are further permissions of its people and its agent.
type invCounts struct {
	stack
	plant, location, document string
}

func newInvCounts(t *testing.T, more ...string) invCounts {
	t.Helper()
	perms := append([]string{"tenancy.org.read", "inventory.stock.read", "inventory.count.write", "inventory.count.post", "inventory.count_plan.write"},
		append(more, fixture.InventoryPermissions...)...)
	f := fixture.NewWith(t, nil, func(c *config.Config) {
		fixture.Inventory(c)
		co := c.Company("2000")
		co.InventoryDifferenceTolerance = "1000.00"
		for i := range co.AccountDetermination.Inventory {
			co.AccountDetermination.Inventory[i].Difference = "541000"
		}
	}, perms...)
	plant, location := f.Plant(t, f.DE, "P100")
	s := invCounts{plant: plant.String(), location: location.String()}
	stock := func(description, quantity string) string {
		id, _ := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: description, Unit: "EA", Group: "BOLTS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: quantity})
		return id
	}
	indicator, _ := f.Must(201, "POST", "/v1/cycle-count-indicators", `{"plant_id":"`+s.plant+`","code":"A","interval_days":30}`, "")
	for _, m := range []string{stock("Bolt M8", "10"), stock("Bracket", "5")} {
		f.Must(201, "POST", "/v1/cycle-count-materials", `{"material_id":"`+m+`","indicator_id":"`+indicator["id"].(string)+`"}`, "")
	}
	doc, tag := f.Must(201, "POST", "/v1/physical-inventory-documents", fmt.Sprintf(`{"plant_id":%q,"storage_location_id":%q,
		"items":[{"material_id":%q},{"material_id":%q}]}`, s.plant, s.location, stock("Nut M8", "20"), stock("Washer", "40")), "")
	s.document = "/counts/" + doc["id"].(string)
	f.Must(200, "POST", "/v1/physical-inventory-documents/"+doc["id"].(string)+":enterCount", `{"items":[{"item_no":1,"quantity":{"value":"19","unit":"EA"}}]}`, tag)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// due is the counts due at the storage location.
func (s invCounts) due() string {
	return "/counts/due?plant_id=" + s.plant + "&storage_location_id=" + s.location
}

// checkInvCountPages checks the count documents' list, the counts due of
// the plant and of its storage location, the new document's form and
// the open document in the languages at a desktop's and a phone's width,
// with every check of TestPagesInTheBrowser and axe at zero.
func checkInvCountPages(t *testing.T, s invCounts, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/counts", "/counts/due", s.due(), "/counts/new?storage_location_id=" + s.location, s.document}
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

// TestInvCountsInTheBrowser: the physical inventory's pages in English
// and French.
func TestInvCountsInTheBrowser(t *testing.T) {
	checkInvCountPages(t, newInvCounts(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestInvCountsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestInvCountsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkInvCountPages(t, newInvCounts(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestInvCountJobsInTheBrowser: the warehouse clerk's and the inventory
// controller's jobs as they do them, each state checked by axe. At a
// phone's width, in French, the clerk opens the counts due at the
// storage location, counts its materials by a new document, lands on its
// page and enters both counts, the bolt one short; at a desktop's the
// controller opens the decision and posts the differences, landing on
// the page that says so with the posting offered no more.
func TestInvCountJobsInTheBrowser(t *testing.T) {
	s := newInvCounts(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+s.due()), chromedp.WaitVisible(chromedp.CSS(`a[href^="/counts/new?"]`)),
		chromedp.Click(chromedp.CSS(`a[href^="/counts/new?"]`)), chromedp.WaitVisible(chromedp.CSS("#invcount-new-materials")),
		chromedp.Click(chromedp.CSS(`form[action="/counts/new"] button[type="submit"]`))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "Le document d'inventaire est créé")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "invcount-created-390")
	if err := chromedp.Do(phone, chromedp.SetValue(chromedp.CSS("#invcount-quantity-1"), "9"), chromedp.SetValue(chromedp.CSS("#invcount-quantity-2"), "5"),
		chromedp.Click(chromedp.CSS(`#invcount-enter button[type="submit"]`))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=counted", "Les comptages sont entrés.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "invcount-counted-390")
	at, err := chromedp.Run(phone, chromedp.Location())
	if err != nil {
		t.Fatal(err)
	}

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(at), chromedp.WaitVisible(chromedp.CSS("details:has(#invcount-post-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#invcount-post-button) > summary")), chromedp.Click(chromedp.CSS("#invcount-post-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=posted", "The differences are posted.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "invcount-posted-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#invcount-post-button, #invcount-enter').length`)); err != nil || forms != 0 {
		t.Errorf("a posted document: got %d forms offered (%v), want none", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
