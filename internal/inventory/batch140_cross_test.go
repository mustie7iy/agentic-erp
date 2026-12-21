package inventory_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
)

// Batch 140's cross-lane checks: a catalog requisition ordered when
// approved (V216, lane procure) whose goods are received into quality
// inspection and returned to the supplier out of it (V377, lane qstock),
// and the spend by material group and catalog item (V219, lane procure)
// after the return.

// spendSource is the spend lines by material group and catalog item, as
// the semantic layer reads them.
var spendSource = analytics.Source{Datasets: []string{"spend_lines"}, Groups: true}

// TestCatalogOrderReturnedFromInspection (batch 140: V216 × V377 × V219):
// Ben's requisition of 10 brackets from the catalog, priced by a contract,
// is a draft order against the contract once submitted (within the tier
// needing no approval). The buyer makes its item a stock item of S1 and
// releases it; the brackets are received into quality inspection, six
// invoiced, and four returned out of quality inspection. The order item
// keeps its catalog item throughout; a return that would leave it received
// below what was invoiced is refused; the spend is the invoice's, 15.00
// EUR under the material's group and the catalog item (keyed by the
// material's number), whatever was returned after it (the spend counts
// invoices, not receipts).
func TestCatalogOrderReturnedFromInspection(t *testing.T) {
	e := setupOrdersWith(t, func(c *config.Config) {
		receiving(c)
		c.Purchasing.OrderCatalogRequisitions = true
		c.Purchasing.RequisitionApproval = append([]config.ApprovalTier{{UpTo: "1000.00"}}, c.Purchasing.RequisitionApproval...)
	}, append(spendSource.Permissions(), "procurement.requisition.create", "procurement.requisition.read", "procurement.contract.manage",
		"procurement.contract.read", "procurement.catalog.manage", "procurement.catalog.read", "procurement.order.read", "procurement.order.release",
		"procurement.receipt.read")...)
	e.API = apitest.NewWith(t, func(cfg *app.Config) {
		cfg.Now = func() time.Time { return time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC) }
	})
	po := e.catalogOrder(t)
	e.Must(201, "POST", "/v1/goods-receipts", e.typedReceipt(t, po, "", 1, "10", "quality_inspection"), "")
	if code, got := e.invoice(t, "", nil, po, "15.00", invoiced{1, "6", "15.00"}); code != 200 {
		t.Fatalf("the invoice of six: got %d %v, want 200", code, got)
	}
	e.Problem(409, "procurement.return_below_invoiced", "POST", "/v1/goods-receipts", e.typedReceipt(t, po, "122", 1, "5", "quality_inspection"), "")
	ret, _ := e.Must(201, "POST", "/v1/goods-receipts", e.typedReceipt(t, po, "122", 1, "4", "quality_inspection"), "")
	if got, want := receiptTypes(t, ret), "1:quality_inspection"; got != want {
		t.Errorf("the return's stock type: got %s, want %s", got, want)
	}
	if got := e.byType(t, e.s1, ""); got != "0 / 6 / 0" {
		t.Errorf("the bracket at S1 after the return: got %s, want 0 / 6 / 0", got)
	}
	order, _ := e.Must(200, "GET", orders+"/"+po.String(), "", "")
	it := rows(t, order, "items")[0]
	key := e.materialNumber(t, e.bracket) // a catalog item of a material is keyed by its number
	if got, want := fmt.Sprintf("%v %v %v", it["received_quantity"].(map[string]any)["value"], it["catalog_item_key"], it["material_id"]),
		"6 "+key+" "+e.bracket; got != want {
		t.Errorf("the order item after the return: got %s, want %s: 6 received, its catalog item and material kept", got, want)
	}
	if got, want := e.spend(t), "BRACKETS "+key+" 15.00 EUR"; got != want {
		t.Errorf("the spend lines: got %q, want %q, the invoice's under the material's group and the catalog item", got, want)
	}
}

// catalogOrder is the released order Ben's catalog requisition of 10
// brackets became (V216), its item made a stock item of S1 by the buyer.
func (e orderEnv) catalogOrder(t *testing.T) uuid.UUID {
	t.Helper()
	contract, tag := e.Must(201, "POST", "/v1/contracts", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "supplier_id": e.supplier,
		"currency": "EUR", "valid_from": "2026-01-01", "valid_to": "2026-12-31", "target_value": amount("1000.00"), "items": []any{map[string]any{
			"material_key": "BRACKET", "material_id": e.bracket, "description": "Bracket", "unit_price": amount("2.50"), "uom_code": "EA",
			"account_id": e.expense}}}), "")
	e.Must(200, "POST", "/v1/contracts/"+contract["id"].(string)+":release", "", tag)
	item, _ := e.Must(201, "POST", "/v1/catalog-items", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "supplier_id": e.supplier,
		"description": "Bracket", "unit": "EA", "unit_price": amount("2.50"), "contract_id": contract["id"], "contract_item_no": 1,
		"material_id": e.bracket}), "")
	r, tag := e.Must(201, "POST", "/v1/requisitions", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "currency": "EUR", "items": []any{
		map[string]any{"catalog_item_id": item["id"], "quantity": map[string]any{"value": "10", "unit": "EA"}, "account_id": e.expense}}}), "")
	if got, _ := e.Must(200, "POST", "/v1/requisitions/"+r["id"].(string)+":submit", "", tag); got["status"] != "ordered" {
		t.Fatalf("the requisition submitted: got %v, want ordered", got["status"])
	}
	page, _ := e.Must(200, "GET", orders+"?requisition_id="+r["id"].(string), "", "")
	found := rows(t, page, "items")
	if len(found) != 1 {
		t.Fatalf("orders of the requisition: got %d, want 1", len(found))
	}
	id := found[0]["id"].(string)
	_, tag = e.Must(200, "GET", orders+"/"+id, "", "")
	changed, tag := e.Must(200, "PATCH", orders+"/"+id, mustJSON(t, map[string]any{"items": []any{map[string]any{"material_id": e.bracket,
		"description": "Bracket", "quantity": map[string]any{"value": "10", "unit": "EA"}, "unit_price": amount("2.50"), "account_id": e.expense,
		"contract_item_no": 1, "plant_id": e.p1, "storage_location_id": e.s1}}}), tag)
	if got := rows(t, changed, "items")[0]["catalog_item_id"]; got != item["id"] {
		t.Fatalf("the item made a stock item: got catalog item %v, want %v kept", got, item["id"])
	}
	e.Must(200, "POST", orders+"/"+id+":release", "", tag)
	return uuid.MustParse(id)
}

// spend is the spend lines of company 2000 as the semantic layer reads
// them through the API: "material group, catalog item, amount, currency"
// each, joined by "; ".
func (e orderEnv) spend(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(e.API.Handler)
	defer srv.Close()
	m, err := analytics.DefaultModel()
	if err != nil {
		t.Fatal(err)
	}
	src := spendSource
	src.API = &apitools.Client{BaseURL: srv.URL, Token: e.API.Issuer.Token(t, e.Tenant.ID, e.Tenant.Human.Subject, nil), HTTP: srv.Client()}
	f, err := src.Facts(t.Context(), m, time.Now())
	if err != nil {
		t.Fatalf("got %v, want the spend lines", err)
	}
	var got []string
	for _, l := range f.Tables["spend_lines"] {
		got = append(got, fmt.Sprintf("%s %s %s %s", l.Dims["material_group"], l.Dims["catalog_item"], l.Amount.Plain(2), l.Dims["currency"]))
	}
	return strings.Join(got, "; ")
}
