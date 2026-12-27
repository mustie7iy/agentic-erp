package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// rescheduling is the planning stack of a plant whose run proposes
// bringing an order forward (V462; ADR-0084 As built V462): P100 holds
// 10 EA of a bracket planned by reorder point 0 with a push-out
// tolerance of 3 days; a confirmed sales order asks for 50 in a week,
// and purchase order PO-LATE brings 30 in two weeks. The run carried out
// last proposes the 40 short and proposes bringing the order forward to
// the sales order's day.
type rescheduling struct {
	planning
	order     uuid.UUID
	due, need time.Time
}

// reschedulingConfig gives the companies their stock accounts and
// company 2000 its customers' reconciliation account.
func reschedulingConfig(doc *config.Config) {
	fixture.Inventory(doc)
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
		CustomerReconciliation: true})
}

func newRescheduling(t *testing.T) rescheduling {
	t.Helper()
	f := fixture.NewWith(t, nil, reschedulingConfig, append([]string{"tenancy.org.read", "inventory.stock.read", "ledger.account.read",
		"procurement.requisition.read", "procurement.requisition.create", "procurement.order.read", "sales.order.read", "sales.order.write",
		"sales.order.confirm", "mrp.plan.read", "mrp.plan.write", "mrp.run.start"}, fixture.InventoryPermissions...)...)
	s := rescheduling{planning: planning{f: f}}
	plant, location := f.Plant(t, f.DE, "P100")
	s.plant = plant
	var material string
	material, s.bracket = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS",
		Control: "moving_average", Price: "2.50", Currency: "EUR", Quantity: "10"})
	stock := f.Account(t, "2000", "150000")
	p, _ := f.Must(201, "POST", "/v1/material-plans", fmt.Sprintf(`{"plant_id": %q, "material_id": %q, "mrp_type": "reorder_point",
		"reorder_point": "0", "account_id": %q, "push_out_tolerance_days": 3}`, plant, material, stock), "")
	s.plan = uuid.MustParse(p["id"].(string))
	first, _ := f.Must(200, "GET", "/v1/mrp-runs/"+s.startMrp(t, true).String(), "", "") // a run of nothing short: the company's day
	today, err := time.Parse(time.DateOnly, first["run_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	s.need, s.due = today.AddDate(0, 0, 7), today.AddDate(0, 0, 14)

	customer := f.Customer(t, "BP70000001", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
		created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	o, _ := f.Must(201, "POST", "/v1/sales-orders", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "currency": "EUR", "plant_id": %q,
		"requested_delivery_date": %q, "items": [{"material_id": %q, "quantity": {"value": "50", "unit": "EA"},
		"unit_price": {"amount": "4.00", "currency": "EUR"}, "account_id": %q}]}`, f.DE, customer, plant, s.need.Format(time.DateOnly), material,
		f.Account(t, "2000", "400000")), "")
	f.Must(200, "POST", "/v1/sales-orders/"+o["id"].(string)+":confirm", "", `"1"`)

	// The order is written as procurement leaves a released one, as the
	// planning context's own tests write theirs: no supplier is needed.
	s.order = uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO procurement.purchase_order (tenant_id, id, document_number, legal_entity_id, supplier_id, currency, order_date,
		payment_term_code, status, created_by, updated_by)
		VALUES ($1, $2, 'PO-LATE', $3, gen_random_uuid(), 'EUR', $5::date, 'NT30', 'draft', $4, $4)`, f.Tenant.ID, s.order, f.DE, f.Tenant.Human.ID,
		today.Format(time.DateOnly))
	pgtest.Exec(t, `INSERT INTO procurement.purchase_order_item (tenant_id, purchase_order_id, item_no, material_id, description, quantity, uom_code,
		unit_price, price_unit, account_id, plant_id, storage_location_id, delivery_date)
		VALUES ($1, $2, 1, $3, 'Bracket', 30, 'EA', 250, 1, $4, $5, $6, $7::date)`, f.Tenant.ID, s.order, material, stock, plant, location,
		s.due.Format(time.DateOnly))
	pgtest.Exec(t, `UPDATE procurement.purchase_order SET status = 'released', version = version + 1 WHERE id = $1`, s.order)
	s.run = s.startMrp(t, true)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// TestPlanningReschedulingInTheBrowser (V462): the run's page shows its
// proposal as the API holds it: purchase order PO-LATE's item, linked to
// the order, 30 EA due in two weeks, to bring forward to the sales
// orders' day, and the tolerance of 3 days the line was planned with.
// Nothing on the card changes the order. The page passes every check of
// TestPagesInTheBrowser in English and French, at a desktop's and a
// phone's width.
func TestPlanningReschedulingInTheBrowser(t *testing.T) {
	s := newRescheduling(t)
	run := "/planning/runs/" + s.run.String()
	code, held := apiRead(t, s.stack, s.ten.Human, "/v1/mrp-runs/"+s.run.String())
	if code != 200 {
		t.Fatalf("the run through the API: got %d, want 200", code)
	}
	lines, _ := held["lines"].([]any) // a completed run has its lines
	if len(lines) != 1 {
		t.Fatalf("the run through the API: got %d lines (%v), want the bracket's", len(lines), held)
	}
	line, _ := lines[0].(map[string]any)
	proposals, _ := line["rescheduling"].([]any) // absent when the run proposes none
	if len(proposals) != 1 || line["push_out_tolerance_days"] != float64(3) {
		t.Fatalf("the run through the API: got proposals %v and a tolerance of %v, want one proposal and 3 days", proposals, line["push_out_tolerance_days"])
	}
	got, _ := proposals[0].(map[string]any)
	want := fmt.Sprintf("bring_forward purchase_order %s PO-LATE 1 %s>%s sales_order", s.order, s.due.Format(time.DateOnly), s.need.Format(time.DateOnly))
	if is := fmt.Sprintf("%v %v %v %v %v %v>%v %v", got["action"], got["receipt_kind"], got["document_id"], got["document_number"], got["item_no"],
		got["present_date"], got["proposed_date"], got["requirement_kind"]); is != want {
		t.Fatalf("the proposal through the API: got %s, want %s", is, want)
	}

	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	for _, l := range []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}} {
		for _, width := range []int64{1280, 390} {
			t.Run(fmt.Sprintf("%s %d", l.lang, width), func(t *testing.T) {
				checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, run)
			})
		}
	}
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+run)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, run, "Rescheduling proposals")
	shot(t, desk, "mrp-run-rescheduling-1280")
	row, err := chromedp.Run(desk, chromedp.Evaluate[string](
		`(() => { const a = document.querySelector('a[href="/purchasing/orders/`+s.order.String()+`"]'); return a ? a.closest("tr").innerText : ""; })()`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{s.bracket, "Purchase order", "PO-LATE", "30", "EA", "Bring forward", "Sales orders"} {
		if !strings.Contains(row, want) {
			t.Errorf("the proposal's row: got %q, want %q in it", row, want)
		}
	}
	page, err := chromedp.Run(desk, chromedp.Evaluate[string](`document.querySelector("main").innerText`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"3 days", "These proposals inform only"} {
		if !strings.Contains(page, want) {
			t.Errorf("the run's page: got %q, want %q in it", page, want)
		}
	}
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll("main form").length`)); err != nil || forms != 0 {
		t.Errorf("the run's page: got %d forms in it (%v), want none: proposals inform only", forms, err)
	}
	for _, e := range dc.errors() {
		t.Errorf("browser: %s", e)
	}
}
