package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// orderForms is the stack of a configured tenant whose buyer orders for
// company 2000 (batch 118), all of it made through the API: cost center
// CC100, plant P100 with the stock material "Bolt M8" kept there, an
// approved requisition of the supplier and a draft order of two lines.
type orderForms struct {
	stack
	f                  fixture.Env
	requisition, draft string
}

func newOrderForms(t *testing.T) orderForms {
	t.Helper()
	permissions := append([]string{"tenancy.org.read", "partner.supplier.read", "procurement.order.create", "procurement.order.read", "procurement.contract.read",
		"procurement.requisition.read", "procurement.requisition.create"}, fixture.JournalPermissions...)
	f := fixture.NewWith(t, nil, fixture.Inventory, append(permissions, fixture.InventoryPermissions...)...)
	s := orderForms{f: f}
	centers := f.Centers(t)
	plant, location := f.Plant(t, f.DE, "P100")
	material, _ := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "100"})
	account := f.Account(t, "2000", "520000")
	req, _ := f.Must(201, "POST", "/v1/requisitions", fmt.Sprintf(`{"legal_entity_id": %q, "currency": "EUR", "supplier_id": %q, "items": [
		{"description": "Laptop stand", "quantity": {"value": "2", "unit": "EA"}, "unit_price": {"amount": "10.00", "currency": "EUR"},
		"account_id": %q, "cost_center_id": %q}]}`, f.DE, f.Supplier, account, centers.Cost), "")
	s.requisition = req["id"].(string)
	po, _ := f.Must(201, "POST", "/v1/purchase-orders", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "currency": "EUR", "order_date": "2026-03-10", "items": [
		{"description": "Paper", "quantity": {"value": "10", "unit": "EA"}, "unit_price": {"amount": "12.00", "currency": "EUR"}, "account_id": %q,
		"cost_center_id": %q, "tax_code": "V1", "delivery_date": "2026-04-01"},
		{"material_id": %q, "description": "Bolt M8", "quantity": {"value": "500", "unit": "EA"}, "unit_price": {"amount": "250.00", "currency": "EUR"}, "price_unit": 100,
		"account_id": %q, "plant_id": %q, "storage_location_id": %q, "delivery_date": "2026-04-15"}]}`, f.DE, f.Supplier, account, centers.Cost, material, account, plant, location), "")
	s.draft = po["id"].(string)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

const newOrder = "/purchasing/orders/new"

func (s orderForms) editPath() string { return "/purchasing/orders/" + s.draft + "/edit" }

// checkOrderForms checks the new order's form, the form from a
// requisition and a draft's form, in the languages at a desktop's and a
// phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func checkOrderForms(t *testing.T, s orderForms, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{newOrder + "?legal_entity_id=" + s.f.DE.String(), newOrder + "?requisition=" + s.requisition, s.editPath()}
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

// TestOrderFormsInTheBrowser: the order's forms in English and French.
func TestOrderFormsInTheBrowser(t *testing.T) {
	checkOrderForms(t, newOrderForms(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestOrderFormsInPseudoLocalesInTheBrowser: the same forms in both
// pseudo-locales.
func TestOrderFormsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkOrderForms(t, newOrderForms(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestOrderJobsInTheBrowser: the buyer's job as they do it, each state
// checked by axe. At a desktop's width, without the lookup's permissions (the
// lists are TestOrderPickListsInTheBrowser's), they type the
// supplier's number and a line without its price, save, and are told
// beside the price, what they typed kept; they type the price and save
// to keep editing, landing on the draft's form, which says so with the
// API's total. At a phone's width, in French, they change the draft's
// quantity and are told the same.
func TestOrderJobsInTheBrowser(t *testing.T) {
	s := newOrderForms(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+newOrder+"?legal_entity_id="+s.f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS(`#poform-supplier`)),
	); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(desk,
		chromedp.SendKeys(chromedp.CSS("#poform-supplier"), "BP90000001"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_description"), "Toner"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_quantity"), "3"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_unit"), "EA"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_account"), "520000"),
		chromedp.Click(chromedp.CSS("#poform-stay")),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, newOrder, "Enter the price.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "orderform-refused-1280")
	if kept, err := chromedp.Run(desk, chromedp.Evaluate[string](`document.querySelector('#line-1-item_description').value`)); err != nil || kept != "Toner" {
		t.Errorf("the line after the refusal: got %q (%v), want what was typed", kept, err)
	}
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#line-1-item_price"), "40.00"), chromedp.Click(chromedp.CSS("#poform-stay"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/edit?done=saved", "The draft is saved.")
	waitForText(t, desk, "/edit?done=saved", "120.00")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "orderform-saved-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+s.editPath()), chromedp.WaitVisible(chromedp.CSS("#line-1-item_quantity")),
		chromedp.SetValue(chromedp.CSS("#line-1-item_quantity"), "20"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#poform-stay').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#poform-stay")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/edit?done=saved", "Le brouillon est enregistré.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "orderform-saved-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused order is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
