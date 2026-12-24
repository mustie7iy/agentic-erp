package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// movements is the stack of a configured tenant whose approver keeps
// stock in company 2000 (batch 120): plant P100 with its storage location
// P100S, where the material "Bolt M8" holds its opening stock of 100 EA,
// entered as the document opening. An initial entry and its reversal
// name their reasons, FOUND and WRONG (roundtrips_stock_test.go).
type movements struct {
	stack
	number, opening string
}

func newMovements(t *testing.T) movements {
	t.Helper()
	f := fixture.NewWith(t, nil, func(c *config.Config) {
		fixture.Inventory(c)
		c.Inventory.MovementTypes = append(c.Inventory.MovementTypes,
			config.MovementTypeReasons{MovementType: "561", Reasons: []config.MovementReason{{Code: "FOUND", Description: "Found in stock"}}},
			config.MovementTypeReasons{MovementType: "562", Reasons: []config.MovementReason{{Code: "WRONG", Description: "Entered by mistake"}}})
	}, append([]string{"tenancy.org.read", "inventory.stock.read", "ledger.entry.read",
		"ledger.cost_center.read"}, fixture.InventoryPermissions...)...)
	plant, location := f.Plant(t, f.DE, "P100")
	var s movements
	_, s.number = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "100"})
	page, _ := f.Must(200, "GET", "/v1/material-documents", "", "")
	s.opening = page["items"].([]any)[0].(map[string]any)["id"].(string)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// checkMovementPages checks the material documents' list, a document,
// the types offered and the forms of an issue and of a transfer between
// plants in the languages at a desktop's and a phone's width, with every
// check of TestPagesInTheBrowser and axe at zero.
func checkMovementPages(t *testing.T, s movements, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/stock-movements?material=" + s.number, "/stock-movements/" + s.opening, "/stock-movements/new", "/stock-movements/new?type=201", "/stock-movements/new?type=553",
		"/stock-movements/new?type=301"}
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

// TestMovementsInTheBrowser: the stock movements' pages in English and
// French.
func TestMovementsInTheBrowser(t *testing.T) {
	checkMovementPages(t, newMovements(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestMovementsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestMovementsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkMovementPages(t, newMovements(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestMovementJobsInTheBrowser: the warehouse clerk's jobs as they do
// them, each state checked by axe. At a phone's width, in French, they
// choose the initial entry among the types, type the material, its
// plant and storage location and a quantity that is none, and are told
// so with what they typed kept; they type ten in French signs and land on
// the document's page, which says so. At a desktop's they reverse it and
// land on the reversal's page, which offers no reversal.
func TestMovementJobsInTheBrowser(t *testing.T) {
	s := newMovements(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	post := `#movement-post`
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/stock-movements/new"), chromedp.WaitVisible(chromedp.CSS(`a[href="/stock-movements/new?type=561"]`)),
		chromedp.Click(chromedp.CSS(`a[href="/stock-movements/new?type=561"]`)), chromedp.WaitVisible(chromedp.CSS("#line-1-item_material")),
		chromedp.SetValue(chromedp.CSS("#line-1-item_material"), s.number), chromedp.SetValue(chromedp.CSS("#line-1-item_plant"), "P100"),
		chromedp.SetValue(chromedp.CSS("#line-1-item_location"), "P100S"), chromedp.SetValue(chromedp.CSS("#line-1-item_quantity"), "dix"),
		chromedp.Click(chromedp.CSS(post))); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, "/stock-movements/new?type=561", "Saisissez la quantité en chiffres")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "movement-refused-390")
	if kept, err := chromedp.Run(phone, chromedp.Evaluate[string](`document.querySelector("#line-1-item_material").value`)); err != nil || kept != s.number {
		t.Errorf("the material after the refusal: got %q (%v), want it kept", kept, err)
	}
	if err := chromedp.Do(phone, chromedp.SetValue(chromedp.CSS("#line-1-item_quantity"), "10,5"), chromedp.Click(chromedp.CSS(post))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=posted", "Le mouvement est saisi.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "movement-posted-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/stock-movements/"+s.opening), chromedp.Click(chromedp.CSS("details:has(#movement-reverse-button) > summary")),
		chromedp.Click(chromedp.CSS("#movement-reverse-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=reversed", "The document is reversed: this is its reversal.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "movement-reversed-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#movement-reverse-button').length`)); err != nil || forms != 0 {
		t.Errorf("a reversal: got %d reversals offered (%v), want none", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused form is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
