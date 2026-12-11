package web

import (
	"net/http"
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// spendData is what spendStack's tenant holds.
type spendData struct {
	f        fixture.Env
	plant    string // company 2000's plant P100
	material string // the number of the material kept there
	outsider pgtest.Actor
}

// spendStack is the workspace in front of a configured tenant whose
// approver reads the spend: company 2000 has forty invoices of 2026 from
// five suppliers, each of EUR 3.00 net, of which the 1.00 on a
// purchase order's item is under contract for every other order; and a
// plant with a material no supplier has delivered yet. Another person
// may list companies and materials, and neither run the analytics nor
// read orders.
func spendStack(t *testing.T) (*stack, *spendData) {
	t.Helper()
	d := &spendData{}
	perms := slices.Concat([]string{permSpendAnalytics, permReadInvoices, permReadOrders, "procurement.contract.read", permReadCenters,
		permReadAccounts}, fixture.InventoryPermissions)
	s := newStack(t, stackOptions{permissions: perms, extend: fixture.Inventory, seed: func(f fixture.Env) {
		d.f = f
		f.SpendVolume(t, f.DE, 5, 40)
		plant, location := f.Plant(t, f.DE, "P100")
		d.plant = plant.String()
		_, d.material = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: "10"})
		d.outsider = roleHolder(t, f, "outsider", permReadCompanies, permReadMaterials)
	}})
	return s, d
}

// TestSpendPages: against the real API, the dashboard shows company
// 2000's spend of 2026 in euros as the analytics answer it, under and
// off contract, its suppliers and its months, and says where the answer
// came from and what the figures cover; the delivery performance finds
// the plant's material by its number and says that no supplier delivered
// it; each page calls only the operations its inventory lists and stays
// far below a page's weight; a person without the permissions is refused
// on each page, by the API.
func TestSpendPages(t *testing.T) {
	t.Parallel()
	s, d := spendStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()

	spend := b.get("/purchasing/spend?fiscal_year=2026&legal_entity_id=" + d.f.DE.String())
	status(t, "the spend", spend, http.StatusOK)
	holds(t, "the spend", spend.page(t).mainText(), "Period Fiscal year 2026", "Answered from Database", "Spend 120.00 EUR", "Under contract 20.00 EUR",
		"Off contract 100.00 EUR", "Supplier 1 24.00 EUR 4.00 EUR 20.00 EUR", "Spend by supplier in EUR", "Spend by fiscal month in EUR", "What the figures cover",
		"Net amount of the items of posted supplier invoices")
	inventoried(t, "GET /purchasing/spend", rec.take())
	if len(spend.body) > 100_000 {
		t.Errorf("the spend: got a page of %d bytes, want at most 100,000", len(spend.body))
	}

	all := b.get("/purchasing/spend")
	status(t, "the spend of every year", all, http.StatusOK)
	holds(t, "the spend of every year", all.page(t).mainText(), "Period Every fiscal year", "Spend 120.00 EUR", "2026-2 30.00")
	rec.take()

	delivery := b.get("/purchasing/delivery-performance?material=" + d.material + "&plant_id=" + d.plant)
	status(t, "the delivery performance", delivery, http.StatusOK)
	holds(t, "the delivery performance", delivery.page(t).mainText(), "Plant P100 Unit P100", "Material "+d.material+" Bracket",
		"No supplier delivered this material to the plant in the window")
	inventoried(t, "GET /purchasing/delivery-performance", rec.take())

	outsider := s.as(d.outsider)
	r := outsider.get("/purchasing/spend")
	status(t, "the outsider's spend", r, http.StatusForbidden)
	holds(t, "the outsider's spend", r.page(t).mainText(), "The spend could not be shown", "You lack a permission one of these needs.")
	r = outsider.get("/purchasing/delivery-performance?material=" + d.material + "&plant_id=" + d.plant)
	status(t, "the outsider's delivery performance", r, http.StatusForbidden)
	holds(t, "the outsider's delivery performance", r.page(t).mainText(), "You do not have the permission this needs.")
}
