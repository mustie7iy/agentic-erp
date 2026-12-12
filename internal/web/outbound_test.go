package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// outboundData is what outboundStack adds to the tenant: a confirmed
// order of 5 EA of a material kept at plant P100's storage location.
type outboundData struct {
	order uuid.UUID
	bolt  string // the material's number
}

// withCostOfSales gives company 2000 the customers' reconciliation account
// and the stock accounts of valuation class 3000 with cost of goods sold
// 519000, which a goods issue posts to.
func withCostOfSales(doc *config.Config) {
	fixture.Inventory(doc)
	withReceivables(doc)
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "519000", Name: "Cost of goods sold", Type: config.Expense})
	for i := range de.AccountDetermination.Inventory {
		de.AccountDetermination.Inventory[i].CostOfGoodsSold = "519000"
	}
}

// outboundStack is the workspace in front of a configured tenant whose
// approver delivers: plant P100 holding 100 EA of "Bolt M8", and a
// confirmed order of 5 EA of it to Northwind Traders of no plant.
func outboundStack(t *testing.T) (*stack, *outboundData) {
	t.Helper()
	d := &outboundData{}
	perms := append([]string{permReadShipping, permWriteShipping, permPostOutbound, permReadSalesOrders, "sales.order.write", permReadStock}, fixture.InventoryPermissions...)
	s := newStack(t, stackOptions{extend: withCostOfSales, permissions: perms, seed: func(f fixture.Env) {
		plant, location := f.Plant(t, f.DE, "P100")
		material, number := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: "100"})
		d.bolt = number
		customer := f.Customer(t, "BP70000001", "Northwind Traders")
		pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
			created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
		o, _ := f.Must(201, "POST", "/v1/sales-orders", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "currency": "EUR", "items": [
			{"material_id": %q, "quantity": {"value": "5", "unit": "EA"}, "unit_price": {"amount": "4.00", "currency": "EUR"}, "account_id": %q}]}`,
			f.DE, customer, material, f.Account(t, "2000", "400000")), "")
		d.order = uuid.MustParse(o["id"].(string))
		// Confirmed as shipping's own tests confirm one, of no plant: the
		// delivery names its plant.
		pgtest.Exec(t, `UPDATE sales.sales_order SET status = 'confirmed', plant_id = NULL, version = version + 1 WHERE tenant_id = $1 AND id = $2`,
			f.Tenant.ID, d.order)
	}})
	return s, d
}

// TestOutbound: against the real API, the list is empty until the person
// delivers the order from its only storage location, with the stock there
// shown; picking more than the delivery holds is refused in the form's
// words; the picking recorded, a part is issued on its own page, then the
// rest, and the customer's receipt of less recorded; the list shows the
// delivery. Each route calls only what its inventory lists.
func TestOutbound(t *testing.T) {
	t.Parallel()
	s, d := outboundStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	holds(t, "the list, empty", b.get("/outbound-deliveries").page(t).mainText(), "No outbound deliveries here yet.")
	inventoried(t, "GET /outbound-deliveries", rec.take())

	form := b.get(ui.NewOutboundDeliveryFor(d.order.String())).page(t)
	inventoried(t, "GET /outbound-deliveries/new", rec.take())
	holds(t, "the form", form.mainText(), "Northwind Traders", "P100 / P100", "Bolt M8", "100")
	created := b.do(http.MethodPost, ui.NewOutboundDeliveryPath, formValues(formTo(form, ui.NewOutboundDeliveryPath)))
	inventoried(t, "POST /outbound-deliveries/new", rec.take())
	if created.status != http.StatusSeeOther {
		t.Fatalf("created: got %d, want 303 in %s", created.status, created.page(t).mainText())
	}
	doc, _, _ := strings.Cut(created.location(), "?")
	page := b.get(created.location()).page(t)
	inventoried(t, "GET /outbound-deliveries/{id}", rec.take())
	holds(t, "the delivery", page.mainText(), "The outbound delivery was created.", "Not issued", "Not picked", d.bolt, "100 EA")

	act := func(verb string, set map[string]string) response {
		t.Helper()
		v := formValues(formTo(b.get(doc).page(t), doc+"/"+verb))
		for k, val := range set {
			v.Set(k, val)
		}
		rec.take()
		return b.do(http.MethodPost, doc+"/"+verb, v)
	}
	refused := act(ui.OutboundPick, map[string]string{ui.FieldDeliveryQuantity: "9"})
	inventoried(t, "POST /outbound-deliveries/{id}/pick", rec.take())
	status(t, "picked too much", refused, http.StatusUnprocessableEntity)
	holds(t, "picked too much", refused.page(t).raw, "The outbound delivery was not changed", `value="9"`)
	if r := act(ui.OutboundPick, map[string]string{ui.FieldDeliveryQuantity: "5"}); r.status != http.StatusSeeOther {
		t.Fatalf("picked: got %d, want 303 in %s", r.status, r.page(t).mainText())
	}
	rec.take()

	partial := doc + "/" + ui.OutboundPartial
	pv := formValues(formTo(b.get(partial).page(t), partial))
	inventoried(t, "GET /outbound-deliveries/{id}/partial", rec.take())
	pv.Set(ui.FieldDeliveryQuantity, "2")
	if r := b.do(http.MethodPost, partial, pv); r.status != http.StatusSeeOther {
		t.Fatalf("issued in part: got %d, want 303 in %s", r.status, r.page(t).mainText())
	}
	inventoried(t, "POST /outbound-deliveries/{id}/partial", rec.take())
	if r := act(ui.OutboundIssue, nil); r.status != http.StatusSeeOther {
		t.Fatalf("issued: got %d, want 303 in %s", r.status, r.page(t).mainText())
	}
	holds(t, "issued", b.get(doc).page(t).mainText(), "Goods issued", "Partial goods issues", "Cost of goods sold")
	var issued string
	pgtest.Scan(t, `SELECT goods_issue_date::text FROM shipping.outbound_delivery WHERE id = $1`, []any{strings.TrimPrefix(doc, ui.OutboundDeliveriesPath+"/")},
		&issued)
	if r := act(ui.OutboundProof, map[string]string{ui.FieldDate: issued, ui.FieldDeliveryQuantity: "4"}); r.status != http.StatusSeeOther {
		t.Fatalf("received: got %d, want 303 in %s", r.status, r.page(t).mainText())
	}
	holds(t, "received", b.get(doc).page(t).mainText(), "Customer's receipt", "Short")
	holds(t, "the list", b.get("/outbound-deliveries").page(t).mainText(), "Northwind Traders", "Goods issued", "Picked")
}
