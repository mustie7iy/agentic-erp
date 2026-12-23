package mrp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/agents"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/mrp"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/procurement"
)

// A planning run's proposal ordered when a person accepts the
// replenishment agent's order on it (V466; ADR-0072 As built V466), where
// the tenant's purchasing configuration orders accepted proposals: the
// bracket planned at P1 below a reorder point of 50 with its 200 EA
// promised is 50 EA short, which the run proposes.

// accepting is setup where the tenant orders accepted proposals.
func accepting(t *testing.T) env {
	t.Helper()
	return setupWith(t, func(c *config.Config) {
		valued(c)
		c.Purchasing.OrderAcceptedProposals = true
	})
}

// proposed runs P1 with the bracket's stock promised to Northwind's order
// of qty and returns the run's proposal of the bracket and the run's day.
func (e env) proposed(t *testing.T, qty string) (string, string) {
	t.Helper()
	e.confirmed(t, qty)
	r := e.run(t)
	for _, l := range rows(t, r, "lines") {
		if l["material_id"] == e.bracket {
			return l["requisition_id"].(string), r["run_date"].(string)
		}
	}
	t.Fatal("the run proposed nothing for the bracket")
	return "", ""
}

// recommended records the replenishment agent's recommendation of the
// kind on the requisition, with the content's first line and a reason:
// the tenant's agent's, of the replenishment agent's type.
func (e env) recommended(t *testing.T, requisition, kind, first string) string {
	t.Helper()
	e.typed(t)
	return e.recommendedBy(t, e.Tenant.Agent.ID, requisition, kind, first)
}

// typed gives the tenant's agent the replenishment agent's type.
func (e env) typed(t *testing.T) {
	t.Helper()
	pgtest.Exec(t, `UPDATE identity.agent_profile SET agent_type = 'replenishment', version = version + 1
		WHERE tenant_id = $1 AND principal_id = $2 AND agent_type IS NULL`, e.Tenant.ID, e.Tenant.Agent.ID)
}

// recommendedBy is recommended by the agent, in a session of its own,
// straight into agents, and returns its id.
func (e env) recommendedBy(t *testing.T, agent uuid.UUID, requisition, kind, first string) string {
	t.Helper()
	session, id := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO agents.session (tenant_id, id, agent_id, purpose, model, status, cost_currency)
		VALUES ($1, $2, $3, 'replenishment', 'erp-default', 'completed', 'USD')`, e.Tenant.ID, session, agent)
	pgtest.Exec(t, `INSERT INTO agents.recommendation (tenant_id, id, session_id, object_type, object_id, kind, content)
		VALUES ($1, $2, $3, 'requisition', $4, $5, $6)`, e.Tenant.ID, id, session, requisition, kind, first+"\nWhy: the run proposed it.")
	return id.String()
}

// accept accepts the recommendation and returns it as decided.
func (e env) accept(t *testing.T, rec string) map[string]any {
	t.Helper()
	r, _ := e.Must(200, "POST", "/v1/recommendations/"+rec+":decide", `{"outcome": "accepted"}`, `"1"`)
	return r
}

// orderLine is an order recommendation's first line.
func orderLine(qty string, supplier uuid.UUID, day, source string) string {
	return fmt.Sprintf("Order %s from supplier %s by %s: %s", qty, supplier, day, source)
}

// catalogItem creates a catalog item of the bracket in EA from the
// supplier at the price in the currency and returns its id.
func (e env) catalogItem(t *testing.T, supplier uuid.UUID, price, currency string) string {
	t.Helper()
	c, _ := e.Must(201, "POST", "/v1/catalog-items", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "supplier_id": supplier,
		"material_id": e.bracket, "unit": "EA", "unit_price": map[string]any{"amount": price, "currency": currency}}), "")
	return c["id"].(string)
}

// contract writes an active contract of company 2000 with the supplier,
// whose item 1 is the bracket in EA at 1.80 EUR, straight into
// procurement, and returns its id.
func (e env) contract(t *testing.T, supplier uuid.UUID) string {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO procurement.contract (tenant_id, id, document_number, legal_entity_id, supplier_id, currency, valid_from, valid_to,
			target_value, status, created_by, updated_by)
		VALUES ($1, $2, 'CT9001', $3, $4, 'EUR', '2026-01-01', '2099-12-31', 100000000, 'active', $5, $5)`, e.Tenant.ID, id, e.DE, supplier, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO procurement.contract_item (tenant_id, contract_id, item_no, material_id, material_key, description, unit_price, price_unit,
			uom_code, account_id)
		VALUES ($1, $2, 1, $3, 'BRACKET', 'Bracket', 180, 1, 'EA', $4)`, e.Tenant.ID, id, e.bracket, e.stock)
	return id.String()
}

// orderOf reads the purchase order as "status supplier requisition
// contract" and its items, each as "quantity unit at price currency by
// day at plant/storage location catalog item".
func (e env) orderOf(t *testing.T, id any) (string, string) {
	t.Helper()
	o, _ := e.Must(200, "GET", fmt.Sprintf("/v1/purchase-orders/%v", id), "", "")
	var items []string
	for _, it := range rows(t, o, "items") {
		q, p := it["quantity"].(map[string]any), it["unit_price"].(map[string]any)
		items = append(items, fmt.Sprintf("%v %v at %v %v by %v at %v/%v %v", q["value"], q["unit"], p["amount"], p["currency"], it["delivery_date"],
			it["plant_id"] == e.p1.String(), it["storage_location_id"] == e.s1.String(), it["catalog_item_id"] != nil))
	}
	return fmt.Sprintf("%v %v %v %v", o["status"], o["supplier_id"] == e.Supplier.String(), o["requisition_id"], o["contract_id"] != nil),
		strings.Join(items, ", ")
}

// statusOf is the requisition's status.
func (e env) statusOf(t *testing.T, id string) string {
	t.Helper()
	r, _ := e.Must(200, "GET", "/v1/requisitions/"+id, "", "")
	return fmt.Sprint(r["status"])
}

// TestAcceptedOrderFromTheCatalog: accepting the agent's order of the
// proposal from a catalog item creates a draft purchase order of it from
// the supplier at the catalog's price, by the proposal's day, at P1 into
// S1, naming no requisition, which the recommendation names; the proposal
// is cancelled, and the next run counts the order as its receipt and
// closes the proposal.
func TestAcceptedOrderFromTheCatalog(t *testing.T) {
	e := accepting(t)
	e.plan(t, e.bracket, "50")
	req, day := e.proposed(t, "10 BOX")
	item := e.catalogItem(t, e.Supplier, "1.50", "EUR")
	rec := e.recommended(t, req, "order", orderLine("50 EA", e.Supplier, day, "catalog item "+item))
	decided := e.accept(t, rec)
	acted, _ := decided["acted"].(map[string]any)
	if got := fmt.Sprint(decided["outcome"], " ", acted["object_type"]); got != "accepted purchase_order" {
		t.Fatalf("the decision: got %s, want accepted, naming a purchase order", got)
	}
	head, items := e.orderOf(t, acted["object_id"])
	if head != "draft true <nil> false" {
		t.Errorf("the order: got %s, want a draft from the supplier naming no requisition", head)
	}
	if want := "50 EA at 1.50 EUR by " + day + " at true/true true"; items != want {
		t.Errorf("its items: got %s, want %s", items, want)
	}
	if got := e.statusOf(t, req); got != "cancelled" {
		t.Errorf("the proposal: got %s, want it cancelled", got)
	}
	if got, _ := e.Must(200, "GET", "/v1/recommendations/"+rec, "", ""); fmt.Sprint(got["acted"]) != fmt.Sprint(acted) {
		t.Errorf("the recommendation read again: got %v, want it naming %v", got["acted"], acted)
	}
	if got := line(t, e.run(t), e.bracket); got != "200 200 50 0 -" {
		t.Errorf("the next run: got %s, want the order counted as a receipt and nothing proposed", got)
	}
	if got := e.proposals(t); fmt.Sprint(got) != "map["+pr(0)+":closed]" {
		t.Errorf("the proposals: got %v, want the ordered one closed", got)
	}
}

// TestAcceptedOrderFromAContractAndAnOrder: an order of the proposal on a
// contract's item is priced by the contract and names it; a later
// proposal's order from that earlier purchase order takes its price.
func TestAcceptedOrderFromAContractAndAnOrder(t *testing.T) {
	e := accepting(t)
	e.plan(t, e.bracket, "50")
	req, day := e.proposed(t, "10 BOX")
	contract := e.contract(t, e.Supplier)
	first, _ := e.accept(t, e.recommended(t, req, "order", orderLine("50 EA", e.Supplier, day, "contract "+contract+" item 1")))["acted"].(map[string]any)
	head, items := e.orderOf(t, first["object_id"])
	if got := head + ": " + items; got != "draft true <nil> true: 50 EA at 1.80 EUR by "+day+" at true/true false" {
		t.Errorf("the order on the contract: got %s, want it at the contract's 1.80, naming the contract", got)
	}
	req, day = e.proposed(t, "30 EA")
	second, _ := e.accept(t, e.recommended(t, req, "order", orderLine("30 EA", e.Supplier, day, fmt.Sprint("purchase order ", first["object_id"]))))["acted"].(map[string]any)
	head, items = e.orderOf(t, second["object_id"])
	if got := head + ": " + items; got != "draft true <nil> false: 30 EA at 1.80 EUR by "+day+" at true/true false" {
		t.Errorf("the order from the earlier order: got %s, want it at that order's 1.80", got)
	}
}

// TestAcceptedOrderOfLots: a proposal of weekly lots is ordered as one
// order of its lots, each item delivered by its lot's day.
func TestAcceptedOrderOfLots(t *testing.T) {
	e := accepting(t)
	first := e.confirmedOn(t, "150", "")
	today, err := time.Parse(time.DateOnly, first["order_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	week, fortnight := today.AddDate(0, 0, 7).Format(time.DateOnly), today.AddDate(0, 0, 14).Format(time.DateOnly)
	e.confirmedOn(t, "30", week)
	e.confirmedOn(t, "25", fortnight)
	e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "50", "account_id": e.stock, "lot_size": "weekly", "rounding_value": "10"}), "")
	req := rows(t, e.run(t), "lines")[0]["requisition_id"].(string)
	item := e.catalogItem(t, e.Supplier, "1.50", "EUR")
	acted, _ := e.accept(t, e.recommended(t, req, "order", orderLine("60 EA", e.Supplier, week, "catalog item "+item)))["acted"].(map[string]any)
	if _, items := e.orderOf(t, acted["object_id"]); items != "30 EA at 1.50 EUR by "+week+" at true/true true, 30 EA at 1.50 EUR by "+fortnight+" at true/true true" {
		t.Errorf("the order of the lots: got %s, want one item per lot by its day", items)
	}
}

// refusedOrders are the automatic orders' refusals audited on the
// requisition, by problem code.
func (e env) refusedOrders(t *testing.T, requisition string) []string {
	t.Helper()
	var codes []string
	pgtest.Scan(t, `SELECT coalesce(array_agg(detail->>'code' ORDER BY seq), '{}') FROM audit.audit_event
		WHERE tenant_id = $1 AND object_id = $2 AND action = 'procurement.requisition.order' AND outcome = 'refused' AND detail->>'automatic' = 'true'`,
		[]any{e.Tenant.ID, requisition}, &codes)
	return codes
}

// TestAcceptedOrderRefused: what the order's path refuses, or a proposal
// or source no longer as the recommendation read it, leaves the proposal
// a draft and the acceptance standing, naming nothing, the refusal
// audited as the automatic order's.
func TestAcceptedOrderRefused(t *testing.T) {
	e := accepting(t)
	e.plan(t, e.bracket, "50")
	req, day := e.proposed(t, "10 BOX")
	dollars := e.catalogItem(t, e.Vendor, "1.60", "USD") // the supplier has one catalog item of the bracket: its euros
	euros := e.catalogItem(t, e.Supplier, "1.50", "EUR")
	contract := e.contract(t, e.Supplier)
	other := e.ordered(t, "PO9", "released", "10") // from another supplier
	cancelled := e.orderedFrom(t, "PO8", "draft", "10", nil, e.Supplier)
	pgtest.Exec(t, `UPDATE procurement.purchase_order SET status = 'cancelled', version = version + 1 WHERE id = $1`, cancelled)
	for _, c := range []struct{ name, first, code string }{
		{"a catalog item in dollars, not the company's currency", orderLine("50 EA", e.Vendor, day, "catalog item "+dollars),
			"procurement.invalid_catalog_item"},
		{"a cancelled order", orderLine("50 EA", e.Supplier, day, "purchase order "+cancelled.String()), "procurement.recommendation_stale"},
		{"another quantity", orderLine("40 EA", e.Supplier, day, "catalog item "+euros), "procurement.recommendation_stale"},
		{"another unit", orderLine("50 BOX", e.Supplier, day, "catalog item "+euros), "procurement.recommendation_stale"},
		{"the catalog item of another supplier", orderLine("50 EA", e.Vendor, day, "catalog item "+euros), "procurement.recommendation_stale"},
		{"no such contract item", orderLine("50 EA", e.Supplier, day, "contract "+contract+" item 2"), "procurement.recommendation_stale"},
		{"an order from another supplier", orderLine("50 EA", e.Supplier, day, "purchase order "+other.String()), "procurement.recommendation_stale"},
		{"no catalog item", orderLine("50 EA", e.Supplier, day, "catalog item "+uuid.NewString()), "procurement.invalid_catalog_item"},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := len(e.refusedOrders(t, req))
			decided := e.accept(t, e.recommended(t, req, "order", c.first))
			if got := fmt.Sprint(decided["outcome"], " ", decided["acted"]); got != "accepted <nil>" {
				t.Errorf("the decision: got %s, want accepted, naming nothing", got)
			}
			if got := e.refusedOrders(t, req); len(got) != before+1 || got[len(got)-1] != c.code {
				t.Errorf("the refusals: got %v, want %s added", got, c.code)
			}
			if got := e.statusOf(t, req); got != "draft" {
				t.Errorf("the proposal: got %s, want it left a draft", got)
			}
		})
	}
	r, tag := e.Must(200, "GET", "/v1/requisitions/"+req, "", "")
	e.Must(200, "POST", "/v1/requisitions/"+req+":cancel", "", tag)
	e.accept(t, e.recommended(t, req, "order", orderLine("50 EA", e.Supplier, day, "catalog item "+euros)))
	if got := e.refusedOrders(t, req); got[len(got)-1] != "procurement.invalid_status" {
		t.Errorf("a cancelled proposal: got %v, want it refused as no longer a draft (was %v)", got, r["status"])
	}
}

// TestAcceptedNothingMade: an acceptance makes nothing where the tenant
// does not order accepted proposals, for a recommendation of another kind
// or one whose first line is no order, and for a requisition no run
// proposed.
func TestAcceptedNothingMade(t *testing.T) {
	off := setup(t)
	off.plan(t, off.bracket, "50")
	req, day := off.proposed(t, "10 BOX")
	item := off.catalogItem(t, off.Supplier, "1.50", "EUR")
	if got := off.accept(t, off.recommended(t, req, "order", orderLine("50 EA", off.Supplier, day, "catalog item "+item))); got["acted"] != nil {
		t.Errorf("not configured: got %v, want nothing made", got["acted"])
	}
	e := accepting(t)
	e.plan(t, e.bracket, "50")
	req, day = e.proposed(t, "10 BOX")
	item = e.catalogItem(t, e.Supplier, "1.50", "EUR")
	own, _ := e.Must(201, "POST", "/v1/requisitions", fmt.Sprintf(`{"legal_entity_id": %q, "currency": "EUR", "items": [{"material_id": %q,
		"quantity": {"value": "50", "unit": "EA"}, "unit_price": {"amount": "2.00", "currency": "EUR"}, "account_id": %q}]}`, e.DE, e.bracket, e.stock), "")
	line := orderLine("50 EA", e.Supplier, day, "catalog item "+item)
	e.typed(t)
	for name, c := range map[string]struct {
		agent            uuid.UUID
		req, kind, first string
	}{
		"another kind":          {e.Tenant.Agent.ID, req, "source_needed", line},
		"no order's line":       {e.Tenant.Agent.ID, req, "order", "Order fifty brackets"},
		"no run proposed it":    {e.Tenant.Agent.ID, own["id"].(string), "order", line},
		"another agent's order": {e.Tenant.Service.ID, req, "order", line},
	} {
		t.Run(name, func(t *testing.T) {
			if got := e.accept(t, e.recommendedBy(t, c.agent, c.req, c.kind, c.first)); got["acted"] != nil {
				t.Errorf("got %v, want nothing made", got["acted"])
			}
			if got := e.statusOf(t, c.req); got != "draft" {
				t.Errorf("the requisition: got %s, want it left a draft", got)
			}
		})
	}
	if got := e.accept(t, e.recommended(t, req, "order", orderLine("50 EA", e.Supplier, day, "catalog item "+item))); got["acted"] == nil {
		t.Error("the proposal's order after them: got nothing made, want its order")
	}
}

// TestAcceptedOrderDatabaseFailures: a failure of any statement of an
// acceptance that orders the proposal, on each kind of source and of the
// run's lots, fails the decision.
func TestAcceptedOrderDatabaseFailures(t *testing.T) {
	e := accepting(t)
	e.plan(t, e.bracket, "50")
	req, day := e.proposed(t, "10 BOX")
	item := e.catalogItem(t, e.Supplier, "1.50", "EUR")
	contract := e.contract(t, e.Supplier)
	order := e.orderedFrom(t, "PO9", "released", "10", nil, e.Supplier)
	acting := app.Acting(app.Config{})
	for name, source := range map[string]string{"catalog": "catalog item " + item, "contract": "contract " + contract + " item 1",
		"purchase order": "purchase order " + order.String()} {
		rec := uuid.MustParse(e.recommended(t, req, "order", orderLine("50 EA", e.Supplier, day, source)))
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, func(ctx context.Context) error {
			r, err := agents.Decide(ctx, rec, etag.IfMatch(`"1"`), "accepted", "", acting)
			if err == nil && r.Acted == nil {
				return fmt.Errorf("%s: nothing made", name)
			}
			return err
		})
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "proposed", func(ctx context.Context) error {
		_, _, err := mrp.Plans{}.Proposed(ctx, uuid.MustParse(req))
		return err
	})
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "a refusal", func(ctx context.Context) error {
		_, err := app.Procurement(app.Config{}).OrderProposal(ctx, procurement.ProposalOrder{RequisitionID: uuid.MustParse(req), Quantity: "40",
			Unit: "EA", SupplierID: e.Supplier, PlantID: e.p1})
		return err
	})
}

// TestAcceptedOrderOutsideARequest: what an acceptance reads is read in
// the request's unit of work, and outside one fails.
func TestAcceptedOrderOutsideARequest(t *testing.T) {
	ctx := context.Background()
	if _, err := app.Acting(app.Config{}).Accepted(ctx, agents.Recommendation{ObjectType: "requisition", Kind: "order"}); err == nil {
		t.Error("an acceptance: got nil error, want an error")
	}
	if _, err := app.Procurement(app.Config{}).OrderProposal(ctx, procurement.ProposalOrder{}); err == nil {
		t.Error("an order of a proposal: got nil error, want an error")
	}
	if _, _, err := (mrp.Plans{}).Proposed(ctx, uuid.New()); err == nil {
		t.Error("a proposal's plant and lots: got nil error, want an error")
	}
}

// TestProposalOrderNotAsRead: an order of the proposal naming no source,
// or lots other than its items, is refused as no longer fitting
// (audited); nothing is ordered.
func TestProposalOrderNotAsRead(t *testing.T) {
	e := accepting(t)
	e.plan(t, e.bracket, "50")
	req, _ := e.proposed(t, "10 BOX")
	day := time.Now()
	for name, in := range map[string]procurement.ProposalOrder{
		"no source":    {RequisitionID: uuid.MustParse(req), Quantity: "50", Unit: "EA", SupplierID: e.Supplier, PlantID: e.p1},
		"another lots": {RequisitionID: uuid.MustParse(req), Quantity: "50", Unit: "EA", SupplierID: e.Supplier, PlantID: e.p1, Lots: []time.Time{day, day}},
	} {
		t.Run(name, func(t *testing.T) {
			before := len(e.refusedOrders(t, req))
			err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
				id, err := app.Procurement(app.Config{}).OrderProposal(ctx, in)
				if err == nil && id != nil {
					return fmt.Errorf("ordered %s", id)
				}
				return err
			})
			if err != nil {
				t.Errorf("got %v, want nothing ordered and no error", err)
			}
			if got := e.refusedOrders(t, req); len(got) != before+1 || got[len(got)-1] != "procurement.recommendation_stale" {
				t.Errorf("the refusals: got %v, want procurement.recommendation_stale added", got)
			}
		})
	}
}
