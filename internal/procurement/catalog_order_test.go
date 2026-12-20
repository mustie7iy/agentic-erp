package procurement_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// A requisition of catalog items under a contract ordered at once (V216,
// ADR-0071 §7).

// orderingCatalog is setupIn2026 with the tenant ordering catalog
// requisitions under a contract at once (purchasing.order_catalog_requisitions),
// a requisition up to 100.00 needing no approval.
func orderingCatalog(t *testing.T) env {
	t.Helper()
	return in2026(t, func(c *config.Config) {
		c.Purchasing.OrderCatalogRequisitions = true
		noApprovalUpTo100(c)
	})
}

// noApprovalUpTo100 routes a requisition up to 100.00 to no approval.
func noApprovalUpTo100(c *config.Config) {
	c.Purchasing.RequisitionApproval = append([]config.ApprovalTier{{UpTo: "100.00"}}, c.Purchasing.RequisitionApproval...)
}

// in2026 is setupWith extend, with the API's clock on 15 June 2026.
func in2026(t *testing.T, extend func(*config.Config)) env {
	t.Helper()
	e := setupWith(t, extend)
	e.API = apitest.NewWith(t, func(cfg *app.Config) {
		cfg.Now = func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	})
	return e
}

// underContract is an active contract of 2026 (items A, 5.00 EUR per EA,
// and B) and a catalog item PAPER priced by its item 1.
func (e env) underContract(t *testing.T) (contract, paper map[string]any) {
	t.Helper()
	contract, _ = e.activeContract(t)
	paper = e.catalogItem(t, e.Supplier, "PAPER", "Paper", "5.00", fmt.Sprintf(`, "contract_id": %q, "contract_item_no": 1`, id(contract)))
	return contract, paper
}

// catalogOrderOf is the purchase order requisition r became, found by
// the list's requisition filter and named by RequisitionOrdered.
func (e env) catalogOrderOf(t *testing.T, r map[string]any) map[string]any {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/purchase-orders?requisition_id="+id(r), "", "")
	found := apitest.List(t, page, "items")
	if len(found) != 1 {
		t.Fatalf("requisition %v: got %d orders, want 1", r["document_number"], len(found))
	}
	o := found[0].(map[string]any)
	named := 0
	for _, ev := range events(t, e, "requisition_ordered") {
		if ev["requisition_id"] == r["id"] && ev["purchase_order_id"] == o["id"] {
			named++
		}
	}
	if named != 1 {
		t.Errorf("RequisitionOrdered naming the order: got %d, want 1", named)
	}
	return o
}

func TestCatalogRequisitionOrderedOnSubmission(t *testing.T) {
	e := orderingCatalog(t)
	contract, paper := e.underContract(t)
	r := e.requisition(t, items(e.fromCatalog(id(paper), "2", "")), "")
	submitted := e.act(t, "/v1/requisitions/"+id(r), "submit", "")
	want(t, "requisition submitted and ordered", submitted, map[string]any{"status": "ordered", "contract_id": contract["id"]})
	o := e.catalogOrderOf(t, r)
	want(t, "the order", o, map[string]any{"status": "draft", "legal_entity_id": e.DE.String(), "supplier_id": e.Supplier.String(), "currency": "EUR",
		"contract_id": contract["id"], "requisition_id": r["id"], "order_date": "2026-06-15"})
	it := orderItem(t, o, 0)
	want(t, "the order's item", it, map[string]any{"description": "Paper", "contract_item_no": float64(1), "account_id": e.office, "price_unit": float64(1)})
	if got := fmt.Sprintf("%v %s", it["quantity"], amountOf(t, it, "unit_price")); got != "map[unit:EA value:2] 5.00 EUR" {
		t.Errorf("the order's quantity and price: got %s, want 2 EA at the contract's 5.00 EUR", got)
	}
	if n := len(apitest.List(t, o, "items")); n != 1 {
		t.Errorf("the order's items: got %d, want 1", n)
	}
	for _, name := range []string{"requisition_approved", "requisition_ordered"} {
		if n := len(events(t, e, name)); n != 1 {
			t.Errorf("%s events: got %d, want 1", name, n)
		}
	}
	if n := audits(t, e, "procurement.purchase_order.create", id(o)); n != 1 {
		t.Errorf("procurement.purchase_order.create audit records: got %d, want 1", n)
	}
	// Its item names the catalog item it was ordered from (V219), which the
	// buyer's change of the draft's items keeps.
	if got := fmt.Sprintf("%v %v", it["catalog_item_id"], it["catalog_item_key"]); got != id(paper)+" PAPER" {
		t.Errorf("the order item's catalog item: got %s, want %s PAPER", got, id(paper))
	}
	changed, _ := e.Must(200, "PATCH", "/v1/purchase-orders/"+id(o), fmt.Sprintf(`{"items": %s}`,
		items(item(e.office, "3", "EA", "5.00", "EUR", `, "contract_item_no": 1`))), `"1"`)
	if got := fmt.Sprintf("%v %v", orderItem(t, changed, 0)["quantity"], orderItem(t, changed, 0)["catalog_item_key"]); got != "map[unit:EA value:3] PAPER" {
		t.Errorf("the changed item's quantity and catalog item: got %s, want 3 EA of PAPER", got)
	}
	// Other goods on the item (no longer the contract's item 1) are no
	// longer the catalog item's.
	other, _ := e.Must(200, "PATCH", "/v1/purchase-orders/"+id(o), fmt.Sprintf(`{"items": %s}`,
		items(item(e.office, "3", "EA", "5.00", "EUR", ""))), `"2"`)
	if got := orderItem(t, other, 0)["catalog_item_id"]; got != nil {
		t.Errorf("the item rewritten to other goods: got catalog item %v, want none", got)
	}
	// From there the order is any order: the buyer releases it against the contract.
	released := e.act(t, "/v1/purchase-orders/"+id(o), "release", "")
	want(t, "the order released", released, map[string]any{"status": "released"})
}

func TestCatalogRequisitionOrderedOnApproval(t *testing.T) {
	e := orderingCatalog(t)
	contract, paper := e.underContract(t)
	r := e.requisition(t, items(e.fromCatalog(id(paper), "250", "")), "")
	pending := e.act(t, "/v1/requisitions/"+id(r), "submit", "")
	want(t, "requisition above the first tier", pending, map[string]any{"status": "pending_approval"})
	e.Approve(t, id(r))
	got, _ := e.Must(200, "GET", "/v1/requisitions/"+id(r), "", "")
	want(t, "requisition approved and ordered", got, map[string]any{"status": "ordered"})
	o := e.catalogOrderOf(t, r)
	want(t, "the order", o, map[string]any{"status": "draft", "contract_id": contract["id"], "requisition_id": r["id"], "created_by": e.Approver.ID.String()})
}

// TestCatalogRequisitionNotOrdered: a requisition is ordered at once only
// when the tenant says so and every item is a catalog item priced by the
// requisition's contract; any other stays approved for a buyer.
func TestCatalogRequisitionNotOrdered(t *testing.T) {
	e := orderingCatalog(t)
	contract, paper := e.underContract(t)
	pens := e.catalogItem(t, e.Supplier, "PENS", "Pens", "2.00", "")
	off := in2026(t, noApprovalUpTo100)
	_, offPaper := off.underContract(t)
	for name, c := range map[string]struct {
		e     env
		items string
		extra string
	}{
		"the tenant does not order catalog requisitions": {off, items(off.fromCatalog(id(offPaper), "1", "")), ""},
		"an item described, not from the catalog": {e, items(e.fromCatalog(id(paper), "1", ""), item(e.office, "1", "EA", "1.00", "EUR", "")),
			fmt.Sprintf(`, "supplier_id": %q`, e.Supplier)},
		"a catalog item priced by no contract":          {e, items(e.fromCatalog(id(paper), "1", ""), e.fromCatalog(id(pens), "1", "")), ""},
		"no contract":                                   {e, items(e.fromCatalog(id(pens), "1", "")), ""},
		"the contract named, its item not priced by it": {e, items(e.fromCatalog(id(pens), "1", "")), fmt.Sprintf(`, "contract_id": %q`, contract["id"])},
	} {
		t.Run(name, func(t *testing.T) {
			e := c.e.in(t)
			r := e.requisition(t, c.items, c.extra)
			submitted := e.act(t, "/v1/requisitions/"+id(r), "submit", "")
			want(t, "requisition submitted", submitted, map[string]any{"status": "approved"})
			page, _ := e.Must(200, "GET", "/v1/purchase-orders?requisition_id="+id(r), "", "")
			if n := len(apitest.List(t, page, "items")); n != 0 {
				t.Errorf("orders of the requisition: got %d, want 0", n)
			}
		})
	}
	for _, env := range []env{e, off} {
		if n := len(events(t, env, "requisition_ordered")); n != 0 {
			t.Errorf("requisition_ordered events: got %d, want 0", n)
		}
	}
}

// TestCatalogRequisitionOrderRefused: what the order's path refuses
// leaves the requisition approved, the approval standing, and is audited
// as the automatic order's refusal, by its code alone.
func TestCatalogRequisitionOrderRefused(t *testing.T) {
	e := orderingCatalog(t)
	_, paper := e.underContract(t)
	refused := func(t *testing.T, r map[string]any, code string) {
		t.Helper()
		var n int
		pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'procurement.requisition.order' AND object_id = $2
			AND outcome = 'refused' AND detail->>'code' = $3 AND detail->>'automatic' = 'true' AND NOT detail ? 'detail'`, []any{e.Tenant.ID, id(r), code}, &n)
		if n != 1 {
			t.Errorf("refusals of the automatic order with %s: got %d, want 1", code, n)
		}
	}
	t.Run("a supplier no longer usable, on submission", func(t *testing.T) {
		e := e.in(t)
		r := e.requisition(t, items(e.fromCatalog(id(paper), "1", "")), "")
		pgtest.Exec(t, `UPDATE partner.supplier_company SET is_posting_blocked = true, version = version + 1 WHERE partner_id = $1`, e.Supplier)
		defer pgtest.Exec(t, `UPDATE partner.supplier_company SET is_posting_blocked = false, version = version + 1 WHERE partner_id = $1`, e.Supplier)
		submitted := e.act(t, "/v1/requisitions/"+id(r), "submit", "")
		want(t, "requisition submitted, not ordered", submitted, map[string]any{"status": "approved"})
		refused(t, r, "procurement.supplier_not_usable")
	})
	t.Run("an approver who may not create orders", func(t *testing.T) {
		e := e.in(t)
		r := e.requisition(t, items(e.fromCatalog(id(paper), "250", "")), "")
		e.act(t, "/v1/requisitions/"+id(r), "submit", "")
		pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = 'procurement.order.create'`, e.Tenant.ID)
		e.Approve(t, id(r))
		got, _ := e.Must(200, "GET", "/v1/requisitions/"+id(r), "", "")
		want(t, "requisition approved, not ordered", got, map[string]any{"status": "approved"})
		refused(t, r, "identity.permission_missing")
	})
	if n := len(events(t, e, "requisition_ordered")); n != 0 {
		t.Errorf("requisition_ordered events: got %d, want 0", n)
	}
	list, _ := e.Must(200, "GET", "/v1/purchase-orders", "", "")
	if got := listed(t, list, "id"); got != "" {
		t.Errorf("purchase orders: got %s, want none", got)
	}
}

// TestCatalogRequisitionOrderDatabaseFailures submits a requisition the
// tenant orders at once with each database statement failing in turn.
func TestCatalogRequisitionOrderDatabaseFailures(t *testing.T) {
	e := orderingCatalog(t)
	_, paper := e.underContract(t)
	r := e.requisition(t, items(e.fromCatalog(id(paper), "1", "")), "")
	h := endpoints()
	h.Now = func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	submit := func(r map[string]any) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := h.SubmitRequisition(ctx, gen.SubmitRequisitionParams{ID: uuid.MustParse(id(r)), IfMatch: "*"})
			return err
		}
	}
	refused := e.requisition(t, items(e.fromCatalog(id(paper), "1", "")), "")
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "submit and order a catalog requisition", submit(r))
	// And with the order refused, so the savepoint is rolled back to.
	pgtest.Exec(t, `UPDATE partner.supplier_company SET is_posting_blocked = true, version = version + 1 WHERE partner_id = $1`, e.Supplier)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "submit a catalog requisition whose order is refused", submit(refused))
}
