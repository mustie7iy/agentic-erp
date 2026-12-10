package e2e

import (
	"fmt"
	"slices"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// spend is the stack of a configured tenant whose approver reads company
// 2000's spend: forty invoices of 2026 from five suppliers, half of
// their orders made on contracts, and a plant with a material no
// supplier has delivered yet.
type spend struct {
	stack
	f               fixture.Env
	plant, material string
}

func newSpend(t *testing.T) spend {
	t.Helper()
	perms := slices.Concat([]string{"tenancy.org.read", "analytics.query.run", "payables.invoice.read", "procurement.order.read", "procurement.contract.read",
		"ledger.cost_center.read", "partner.supplier.read", "ledger.account.read"}, fixture.InventoryPermissions)
	f := fixture.NewWith(t, nil, fixture.Inventory, perms...)
	f.SpendVolume(t, f.DE, 5, 40)
	plant, location := f.Plant(t, f.DE, "P100")
	_, material := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "10"})
	return spend{stack: stackFor(t, f.Tenant, f.Approver), f: f, plant: plant.String(), material: material}
}

// paths are the lane's pages: the spend of 2026 and of every year, the
// delivery performance before a material is typed and with one.
func (s spend) paths() []string {
	return []string{"/purchasing/spend?fiscal_year=2026&legal_entity_id=" + s.f.DE.String(), "/purchasing/spend", "/purchasing/delivery-performance",
		"/purchasing/delivery-performance?material=" + s.material + "&plant_id=" + s.plant}
}

// checkSpendPages checks the spend's dashboard with its charts and the
// delivery performance, in the languages at a desktop's and a phone's
// width, with every check of TestPagesInTheBrowser and axe at zero.
func checkSpendPages(t *testing.T, s spend, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range s.paths() {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestSpendInTheBrowser: the lane's pages in English and French.
func TestSpendInTheBrowser(t *testing.T) {
	checkSpendPages(t, newSpend(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestSpendInPseudoLocalesInTheBrowser: the lane's pages in both
// pseudo-locales.
func TestSpendInPseudoLocalesInTheBrowser(t *testing.T) {
	checkSpendPages(t, newSpend(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestSpendJobsInTheBrowser: the buyer's job as they do it, each state
// checked by axe, at a phone's and a desktop's width: the spend of every
// year narrowed to 2026 by the filter, then the delivery performance,
// where the plant is chosen and the material's number typed.
func TestSpendJobsInTheBrowser(t *testing.T) {
	s := newSpend(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	for _, width := range []int64{390, 1280} {
		ctx, errs := tab(t, browserCtx, "", width)
		if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/purchasing/spend")); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/purchasing/spend", "Every fiscal year")
		audit(t, ctx, src, "en", "ltr", width)
		if err := chromedp.Do(ctx, chromedp.SetValue(chromedp.CSS("#spend-year"), "2026"), chromedp.Submit(chromedp.CSS("#spend-year"))); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/purchasing/spend?", "Fiscal year 2026")
		audit(t, ctx, src, "en", "ltr", width)
		if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/purchasing/delivery-performance")); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/purchasing/delivery-performance", "Choose a plant")
		if err := chromedp.Do(ctx, chromedp.SetValue(chromedp.CSS("#delivery-material"), s.material),
			chromedp.Submit(chromedp.CSS("#delivery-material"))); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/purchasing/delivery-performance?", "No supplier delivered this material")
		audit(t, ctx, src, "en", "ltr", width)
		for _, e := range errs.errors() {
			t.Errorf("browser at %d: %s", width, e)
		}
	}
}
