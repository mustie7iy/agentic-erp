package sales_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// takeOverDay is the clock of the take-overs, 19 November 2026: the
// orders' requested delivery date, 15 December 2027, stays after it
// whatever day the tests run.
var takeOverDay = time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)

// migratedOrder is an open order a migration run takes over (V258): 3 EA
// of the material at SAP's 99.00 per 10, from the plant, asked for on 15
// December 2027.
func (e env) migratedOrder(material, plant uuid.UUID) sales.MigratedOrder {
	day := time.Date(2027, 12, 15, 0, 0, 0, 0, time.UTC)
	key, tax := "HINGE-H20", "A1"
	return sales.MigratedOrder{LegalEntityID: e.DE, CustomerID: e.customer, Currency: "EUR", DeliveryDate: &day, PlantID: &plant, SourceNumber: "10001",
		Items: []sales.ItemInput{{ItemKey: &key, MaterialID: &material, Description: "Hinge", Quantity: "3", Unit: "EA",
			UnitPrice: &sales.Amount{Value: "99.00", Currency: "EUR"}, PriceUnit: 10, AccountID: e.revenue, TaxCode: &tax}}}
}

// TestOrdersTakenOver (V258): an order taken over is confirmed, keeps its
// SAP number and SAP's price per its price unit, with no condition of the
// procedure applied (the customer's 5 percent discount on the key is
// not), checks the plant's availability; its audit record and its SAP number
// in the API are checked through a run (TestMigratedSalesOrders). As an
// order created naming none (batch 145's integration, ADR-0067 As built
// V258), it takes the default parties of the customer's sales data (V251;
// a run sets them from SAP's KNVP before it takes orders over), the
// customer itself where they name none, the customer's partial delivery
// rule (V260) and no delivery block (V259).
func TestOrdersTakenOver(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "K007")
	e.Must(201, "POST", "/v1/sales-prices", e.priceBody(rec{key: "HINGE-H20", condition: "K007", percent: "5", customer: e.customer}), "")
	halifax := e.partner(t, "BP70000011", "Northwind Halifax", "active", "customer")
	holdings := e.partner(t, "BP70000013", "Northwind Holdings", "active", "customer")
	e.companyData(t, holdings, e.DE, "NT30")
	e.Must(201, "POST", "/v1/customer-sales-data", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "partial_delivery": "complete_item",
		"partner_functions": [%s, %s, %s]}`, e.DE, e.customer, party("ship_to", e.customer, false), party("ship_to", halifax, true),
		party("payer", holdings, false)), "")
	plant, material := e.plant(t, "P1", ""), e.stocked(t, "HINGE-H20")
	e.atPlant(t, material, plant, "", "")
	m := sales.OrderMigration{Endpoints: endpoints(t, takeOverDay)}
	err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		o, err := m.TakeOver(ctx, e.migratedOrder(material, plant))
		if err != nil {
			return err
		}
		if got := fmt.Sprintf("%s %s %v %v %v", o.Status, o.CreditBlock, *o.SourceNumber, o.DeliveryDate.Format(time.DateOnly), *o.PlantID == plant); got !=
			"confirmed none 10001 2027-12-15 true" {
			t.Errorf("the order: got %s, want confirmed, no credit block, SAP 10001, wanted 2027-12-15, at the plant", got)
		}
		it := o.Items[0]
		if got := fmt.Sprintf("%d %d %s %d %d", it.UnitPrice, it.PriceUnit, it.PriceSource, it.Net, len(it.Conditions)); got != "9900 10 manual 2970 0" {
			t.Errorf("the item: got %s, want 9900 per 10, manual, 2970 and no condition", got)
		}
		if it.Confirmed == nil {
			t.Error("the item's confirmed quantity: got none, want the plant's availability checked")
		}
		want := sales.OrderParties{ShipTo: halifax, BillTo: e.customer, Payer: holdings}
		if o.Parties != want {
			t.Errorf("the parties: got %v, want the sales data's default ship-to and payer and the customer as bill-to %v", o.Parties, want)
		}
		if o.Partial != "complete_item" {
			t.Errorf("the partial delivery rule: got %s, want the customer's complete_item", o.Partial)
		}
		if o.DeliveryBlockCode != nil {
			t.Errorf("the delivery block: got %s, want none", *o.DeliveryBlockCode)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestOrderTakeOverRefused (V258): what MakeOrder refuses is refused for
// an order taken over too, naming createSalesOrder's field.
func TestOrderTakeOverRefused(t *testing.T) {
	e := setupFixedAmounts(t)
	plant, material := e.plant(t, "P1", ""), e.stocked(t, "HINGE-H20")
	e.atPlant(t, material, plant, "", "")
	m := sales.OrderMigration{Endpoints: endpoints(t, takeOverDay)}
	past, other, term := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), uuid.New(), "ZZ99"
	for name, c := range map[string]struct {
		change func(*sales.MigratedOrder)
		want   string
	}{
		"a company of no legal entity": {func(o *sales.MigratedOrder) { o.LegalEntityID = other }, "legal_entity_id"},
		"an unknown currency":          {func(o *sales.MigratedOrder) { o.Currency = "XXX"; o.Items[0].UnitPrice.Currency = "XXX" }, "sales.unknown_currency"},
		"a plant of no org unit":       {func(o *sales.MigratedOrder) { o.PlantID = &other }, "sales.plant_invalid"},
		"an item of no quantity":       {func(o *sales.MigratedOrder) { o.Items[0].Quantity = "0" }, "sales.invalid_quantity"},
		"a customer of no partner":     {func(o *sales.MigratedOrder) { o.CustomerID = other }, "customer_id"},
		"an unknown payment term":      {func(o *sales.MigratedOrder) { o.PaymentTermCode = &term }, "sales.unknown_payment_term"},
		"a delivery date in the past":  {func(o *sales.MigratedOrder) { o.DeliveryDate = &past }, "sales.invalid_requested_delivery_date"},
	} {
		t.Run(name, func(t *testing.T) {
			in := e.migratedOrder(material, plant)
			c.change(&in)
			err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
				_, err := m.TakeOver(ctx, in)
				return err
			})
			if p := problem.From(err); err == nil || (p.Code != c.want && !strings.Contains(fmt.Sprint(p.Errors), c.want)) {
				t.Errorf("got %v (%v), want a refusal naming %s", err, p.Errors, c.want)
			}
		})
	}
	e.plant(t, "P2", "")
	in := e.migratedOrder(material, plant)
	in.PlantID = nil
	err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		_, err := m.TakeOver(ctx, in)
		return err
	})
	if p := problem.From(err); p.Code != "sales.plant_required" {
		t.Errorf("a stock item of a company of two plants, no plant named: got %v, want sales.plant_required", err)
	}
}

// TestOrderTakeOverDatabaseFailures: a take-over outside a unit of work
// and with each of its database statements failing.
func TestOrderTakeOverDatabaseFailures(t *testing.T) {
	e := setupFixedAmounts(t)
	plant, material := e.plant(t, "P1", ""), e.stocked(t, "HINGE-H20")
	e.atPlant(t, material, plant, "", "")
	m := sales.OrderMigration{Endpoints: endpoints(t, takeOverDay)}
	call := func(ctx context.Context) error {
		_, err := m.TakeOver(ctx, e.migratedOrder(material, plant))
		return err
	}
	if err := call(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "take over", call)
}
