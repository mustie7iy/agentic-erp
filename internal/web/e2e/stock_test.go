package e2e

import (
	"fmt"
	"slices"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// stock is the stack of a configured tenant whose approver reads the
// stock of company 2000's plant P100: ten brackets, a batch L1 of four
// tubes of sealant, and a gauge by serial number, SN-1, each entered as
// opening stock.
type stock struct {
	stack
	plant, material, batch, serial string
}

func newStock(t *testing.T) stock {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.Inventory, slices.Concat([]string{"tenancy.org.read", "inventory.stock.read", "inventory.batch.write"},
		fixture.InventoryPermissions)...)
	plant, location := f.Plant(t, f.DE, "P100")
	_, material := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "10"})
	s := stock{plant: plant.String(), material: material}
	for _, kind := range []string{"batch_managed", "serial_managed"} {
		m, _ := f.Must(201, "POST", "/v1/materials", fmt.Sprintf(`{"legal_entity_id":%q,"description":"Part","base_unit":"EA","material_type":"trading_good",
			"material_group":"PARTS","confirm_duplicate":true,%q:true,"plants":[{"plant_id":%q,"storage_location_ids":[%q]}]}`, f.DE, kind, plant, location), "")
		f.Approve(t, m["pending_change_id"].(string))
		f.Must(201, "POST", "/v1/material-valuations", fmt.Sprintf(`{"material_id":%q,"plant_id":%q,"valuation_class":"3000",
			"price_control":"moving_average","price":{"amount":"2.00","currency":"EUR"}}`, m["id"], plant), "")
		item := fmt.Sprintf(`"material_id":%q,"quantity":{"value":"1","unit":"EA"},"serial_numbers":["SN-1"]`, m["id"])
		if kind == "batch_managed" {
			b, _ := f.Must(201, "POST", "/v1/batches", fmt.Sprintf(`{"material_id":%q,"number":"L1","manufacture_date":"2026-11-01"}`, m["id"]), "")
			s.batch = b["id"].(string)
			item = fmt.Sprintf(`"material_id":%q,"quantity":{"value":"4","unit":"EA"},"batch_id":%q`, m["id"], s.batch)
		}
		f.Must(201, "POST", "/v1/material-documents", fmt.Sprintf(`{"movement_type":"561","items":[{"plant_id":%q,"storage_location_id":%q,%s}]}`,
			plant, location, item), "")
	}
	sn, _ := f.Must(200, "GET", "/v1/serial-numbers?number=SN-1", "", "")
	s.serial = sn["items"].([]any)[0].(map[string]any)["id"].(string)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// paths are the lane's pages: the stock of every plant and of P100's
// material, the stock of batches, a batch, the serial numbers and one.
func (s stock) paths() []string {
	return []string{"/stock", "/stock?plant_id=" + s.plant + "&material=" + s.material, "/stock/batches", "/stock/batches/" + s.batch,
		"/stock/serial-numbers", "/stock/serial-numbers/" + s.serial}
}

// checkStockPages checks the lane's pages in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkStockPages(t *testing.T, s stock, langs []lang) {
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

// TestStockInTheBrowser: the lane's pages in English and French.
func TestStockInTheBrowser(t *testing.T) {
	checkStockPages(t, newStock(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestStockInPseudoLocalesInTheBrowser: the lane's pages in both
// pseudo-locales.
func TestStockInPseudoLocalesInTheBrowser(t *testing.T) {
	checkStockPages(t, newStock(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestStockJobsInTheBrowser: the warehouse clerk's job as they do it,
// each state checked by axe, at a phone's and a desktop's width: the
// stock of every plant narrowed to the material typed, then the stock
// of batches, where the batch is found by its number and opened, then
// the serial numbers in stock, where one is opened with its history.
func TestStockJobsInTheBrowser(t *testing.T) {
	s := newStock(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	for _, width := range []int64{390, 1280} {
		ctx, errs := tab(t, browserCtx, "", width)
		steps := []struct {
			do         []chromedp.Action[chromedp.Void]
			path, text string
		}{
			{[]chromedp.Action[chromedp.Void]{chromedp.Navigate(s.url + "/stock")}, "/stock", "Bracket"},
			{[]chromedp.Action[chromedp.Void]{chromedp.SetValue(chromedp.CSS("#stock-material"), s.material), chromedp.Submit(chromedp.CSS("#stock-material"))},
				"/stock?", "Unit P100S"},
			{[]chromedp.Action[chromedp.Void]{chromedp.Navigate(s.url + "/stock/batches")}, "/stock/batches", "L1"},
			{[]chromedp.Action[chromedp.Void]{chromedp.SetValue(chromedp.CSS("#batches-batch"), "L1"), chromedp.Submit(chromedp.CSS("#batches-batch"))},
				"/stock/batches?", "Unit P100S"},
			{[]chromedp.Action[chromedp.Void]{chromedp.Click(chromedp.CSS(`a[href="/stock/batches/` + s.batch + `"]`))}, "/stock/batches/" + s.batch,
				"Where it is in stock"},
			{[]chromedp.Action[chromedp.Void]{chromedp.Navigate(s.url + "/stock/serial-numbers?where=in_stock")}, "/stock/serial-numbers", "SN-1"},
			{[]chromedp.Action[chromedp.Void]{chromedp.Click(chromedp.CSS(`a[href="/stock/serial-numbers/` + s.serial + `"]`))},
				"/stock/serial-numbers/" + s.serial, "Its goods movements"},
		}
		for _, step := range steps {
			if err := chromedp.Do(ctx, step.do...); err != nil {
				t.Fatal(err)
			}
			waitForText(t, ctx, step.path, step.text)
			audit(t, ctx, src, "en", "ltr", width)
		}
		for _, e := range errs.errors() {
			t.Errorf("browser at %d: %s", width, e)
		}
	}
}
