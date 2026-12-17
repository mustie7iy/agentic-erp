package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// outbound is the stack of a configured tenant whose approver delivers
// sales orders from stock (batch 120): plant P100 holding 100 EA of "Bolt
// M8", two confirmed orders of 5 EA of it to Northwind Traders, and a
// delivery of the first made through the API. The approver may also
// release a delivery's trade compliance block (roundtrips_shipping_test.go).
type outbound struct {
	stack
	f                fixture.Env
	delivered, fresh uuid.UUID
	doc              uuid.UUID
}

// outboundConfig gives company 2000 the customers' reconciliation account
// and the stock accounts of valuation class 3000 with cost of goods sold,
// and the tenant the shortfall reason TRUCK (roundtrips_shipping_test.go).
func outboundConfig(doc *config.Config) {
	fixture.Inventory(doc)
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
		CustomerReconciliation: true}, config.Account{Number: "519000", Name: "Cost of goods sold", Type: config.Expense})
	for i := range de.AccountDetermination.Inventory {
		de.AccountDetermination.Inventory[i].CostOfGoodsSold = "519000"
	}
	doc.Shipping.ShortfallReasons = append(doc.Shipping.ShortfallReasons, config.ShortfallReason{Code: "TRUCK", Description: "Truck full"})
}

func newOutbound(t *testing.T) outbound {
	t.Helper()
	f := fixture.NewWith(t, nil, outboundConfig, append([]string{"tenancy.org.read", "partner.supplier.read", "shipping.delivery.read",
		"shipping.delivery.write", "shipping.goods_issue.post", "shipping.trade_compliance.release", "sales.order.read", "sales.order.write", "inventory.stock.read"},
		fixture.InventoryPermissions...)...)
	plant, location := f.Plant(t, f.DE, "P100")
	material, _ := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "100"})
	customer := f.Customer(t, "BP70000001", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
		created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	order := func() uuid.UUID {
		o, _ := f.Must(201, "POST", "/v1/sales-orders", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "currency": "EUR", "items": [
			{"material_id": %q, "quantity": {"value": "5", "unit": "EA"}, "unit_price": {"amount": "4.00", "currency": "EUR"}, "account_id": %q}]}`,
			f.DE, customer, material, f.Account(t, "2000", "400000")), "")
		id := uuid.MustParse(o["id"].(string))
		// Confirmed as shipping's own tests confirm one, of no plant.
		pgtest.Exec(t, `UPDATE sales.sales_order SET status = 'confirmed', plant_id = NULL, version = version + 1 WHERE tenant_id = $1 AND id = $2`,
			f.Tenant.ID, id)
		return id
	}
	s := outbound{f: f, delivered: order(), fresh: order()}
	made, _ := f.Must(201, "POST", "/v1/outbound-deliveries", fmt.Sprintf(`{"sales_order_id": %q, "plant_id": %q, "storage_location_id": %q}`,
		s.delivered, plant, location), "")
	s.doc = uuid.MustParse(made["id"].(string))
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

func outboundPage(id uuid.UUID) string { return "/outbound-deliveries/" + id.String() }

func deliverOrder(id uuid.UUID) string { return "/outbound-deliveries/new?order=" + id.String() }

// checkOutboundPages checks the deliveries' list, a delivery not issued,
// its partial goods issue's page and the form for an order, in the
// languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkOutboundPages(t *testing.T, s outbound, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range []string{"/outbound-deliveries", outboundPage(s.doc), deliverOrder(s.fresh), "/outbound-deliveries/new"} {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestOutboundInTheBrowser: the outbound delivery pages in English and
// French.
func TestOutboundInTheBrowser(t *testing.T) {
	checkOutboundPages(t, newOutbound(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestOutboundInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestOutboundInPseudoLocalesInTheBrowser(t *testing.T) {
	checkOutboundPages(t, newOutbound(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestOutboundJobsInTheBrowser: the clerk's jobs as they do them, each
// state checked by axe. At a phone's width, in French, they deliver the
// second order from its only storage location and land on the new
// delivery, then pick more than it holds and are told why. At a
// desktop's they pick the first delivery in full and post its goods
// issue; the page says each and offers its reversal.
func TestOutboundJobsInTheBrowser(t *testing.T) {
	s := newOutbound(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+deliverOrder(s.fresh)), chromedp.WaitVisible(chromedp.CSS("#outbound-submit")),
		chromedp.Click(chromedp.CSS("#outbound-submit"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "La livraison sortante a été créée.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	if err := chromedp.Do(phone, chromedp.Click(chromedp.CSS("details:has(#outbound-pick-button) > summary")),
		chromedp.SetValue(chromedp.CSS("#outbound-pick-0"), "99"), chromedp.Click(chromedp.CSS("#outbound-pick-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/pick", "La livraison sortante n'a pas été modifiée")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "outbound-refused-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+outboundPage(s.doc)), chromedp.Click(chromedp.CSS("details:has(#outbound-pick-button) > summary")),
		chromedp.SetValue(chromedp.CSS("#outbound-pick-0"), "5"), chromedp.Click(chromedp.CSS("#outbound-pick-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=picked", "The picked quantities were recorded.")
	audit(t, desk, src, "en", "ltr", 1280)
	// The goods issue is the page's one primary action, drawn open.
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("#outbound-issue-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=issued", "The goods issue was posted.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "outbound-issued-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#outbound-reverse-button').length`)); err != nil || forms != 1 {
		t.Errorf("an issued delivery: got %d reversals offered (%v), want one", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused picking is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
