package procurement_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The reference prices of a bid comparison (T82i, ADR-0069 As built
// T82i): each RFQ item of a material against its last purchase price and
// its best contract price in the company. The tests' clock is 15 June 2026
// (setupIn2026), the comparison's as_of.

// refItem is an order item of the material: quantity "value unit" at the
// price per price unit in currency EUR, on the office account.
func (e env) refItem(material, quantity, price string, per int) string {
	var value, unit string
	fmt.Sscan(quantity, &value, &unit) //nolint:errcheck // the tests' own literal
	return fmt.Sprintf(`{"material_id": %q, "description": "Part", "quantity": {"value": %q, "unit": %q}, "unit_price": {"amount": %q, "currency": "EUR"},
		"price_unit": %d, "account_id": %q}`, material, value, unit, price, per, e.office)
}

// refOrder creates an order of company 2000 from the supplier on the date
// with the items, releases it and returns its id and document number.
func (e env) refOrder(t *testing.T, supplier uuid.UUID, date string, its ...string) (string, string) {
	t.Helper()
	o, _ := e.Must(201, "POST", "/v1/purchase-orders", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "currency": "EUR", "order_date": %q,
		"items": %s}`, e.DE, supplier, date, items(its...)), "")
	e.act(t, "/v1/purchase-orders/"+id(o), "release", "")
	return id(o), o["document_number"].(string)
}

// refContract creates a contract of company 2000 with the supplier for
// 2026 in the currency with one item of the material in the unit at the
// price per price unit, releases it and returns its id and number. Its
// target value is 1,000 in the currency's own minor units (none for JPY).
func (e env) refContract(t *testing.T, supplier uuid.UUID, currency, material, unit, price string, per int) (string, string) {
	t.Helper()
	target := "1000.00"
	if currency == "JPY" {
		target = "1000"
	}
	c, _ := e.Must(201, "POST", "/v1/contracts", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "currency": %q, "valid_from": "2026-01-01",
		"valid_to": "2026-12-31", "target_value": {"amount": %q, "currency": %q}, "items": [{"material_key": %q, "material_id": %q,
		"description": "Part", "unit_price": {"amount": %q, "currency": %q}, "price_unit": %d, "uom_code": %q, "account_id": %q}]}`,
		e.DE, supplier, currency, target, currency, uuid.NewString()[:8], material, price, currency, per, unit, e.office), "")
	e.act(t, "/v1/contracts/"+id(c), "release", "")
	return id(c), c["document_number"].(string)
}

// converted is a reference price's conversion (T82l): "price/per unit",
// with " at from/to rate" in another currency, or the reason in brackets.
func converted(t *testing.T, ref map[string]any) string {
	t.Helper()
	if why, ok := ref["not_converted_reason"]; ok {
		return fmt.Sprintf("(%v)", why)
	}
	c := apitest.Object(t, ref, "converted")
	out := fmt.Sprintf("%s/%v %v", amountOf(t, c, "unit_price"), c["price_unit"], c["unit"])
	if x, ok := c["exchange_rate"].(map[string]any); ok {
		out += fmt.Sprintf(" at %v/%v %v", x["from_currency"], x["to_currency"], x["rate"])
	}
	return out
}

// references are a comparison's items' reference prices, by RFQ item
// number: "last: order item date supplier price/per unit = converted" and
// "contract: number item supplier price/per unit from-to = converted",
// "-" for none.
func references(t *testing.T, c map[string]any) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, it := range apitest.List(t, c, "items") {
		m := it.(map[string]any)
		last, contract := "-", "-"
		if l, ok := m["last_purchase"].(map[string]any); ok {
			last = fmt.Sprintf("%v %v %v %v %v %s/%v %v = %s", l["purchase_order_document_number"], l["item_no"], l["order_date"], l["supplier_number"],
				l["supplier_name"], amountOf(t, l, "unit_price"), l["price_unit"], l["unit"], converted(t, l))
		}
		if k, ok := m["contract_price"].(map[string]any); ok {
			contract = fmt.Sprintf("%v %v %v %v %s/%v %v %v-%v = %s", k["contract_document_number"], k["item_no"], k["supplier_number"], k["supplier_name"],
				amountOf(t, k, "unit_price"), k["price_unit"], k["unit"], k["valid_from"], k["valid_to"], converted(t, k))
		}
		out[fmt.Sprint(m["rfq_item_no"])] = "last: " + last + " | contract: " + contract
	}
	return out
}

// differences are a comparison's prices' differences, as "supplier
// item: last/contract", "-" for none.
func differences(t *testing.T, c map[string]any) []string {
	t.Helper()
	var out []string
	for _, s := range apitest.List(t, c, "suppliers") {
		m := s.(map[string]any)
		for _, p := range apitest.List(t, m, "prices") {
			pm := p.(map[string]any)
			last, contract := "-", "-"
			if d, ok := pm["last_purchase_difference_percent"]; ok {
				last = fmt.Sprint(d)
			}
			if d, ok := pm["contract_difference_percent"]; ok {
				contract = fmt.Sprint(d)
			}
			out = append(out, fmt.Sprintf("%v %v: %s/%s", m["supplier_number"], pm["rfq_item_no"], last, contract))
		}
	}
	return out
}

// refMaterials are the test's materials: the bracket bought often, the
// bolt last bought in USD, the washer in boxes, the gear free of charge,
// and the hinge never.
type refMaterials struct{ bracket, bolt, washer, gear, hinge string }

// refPurchases buys the materials, and returns the number of each one's
// last order: the bracket's, the bolt's, the washer's and the gear's. Of the bracket's orders the last is the one created
// last on the latest date up to 15 June: not the earlier one that day,
// the order of March, the draft, the order cancelled, the intercompany
// stock transport order, the order dated after 15 June, the order whose
// bracket item was removed nor the order of another company.
func (e env) refPurchases(t *testing.T, m refMaterials) (bracket, bolt, washer, gear string) {
	t.Helper()
	e.refOrder(t, e.Supplier, "2026-03-01", e.refItem(m.bracket, "10 EA", "4.00", 1))
	e.refOrder(t, e.Supplier, "2026-05-20", e.refItem(m.bracket, "10 EA", "7.00", 1))
	_, bracket = e.refOrder(t, e.Vendor, "2026-05-20", e.refItem(m.bracket, "10 EA", "5.00", 2), e.refItem(m.bracket, "4 EA", "9.99", 1))
	e.Must(201, "POST", "/v1/purchase-orders", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "currency": "EUR", "order_date": "2026-06-01",
		"items": %s}`, e.DE, e.Supplier, items(e.refItem(m.bracket, "1 EA", "1.00", 1))), "")
	cancelled, _ := e.refOrder(t, e.Supplier, "2026-06-10", e.refItem(m.bracket, "1 EA", "1.00", 1))
	e.act(t, "/v1/purchase-orders/"+cancelled, "cancel", "")
	transport, _ := e.refOrder(t, e.Supplier, "2026-06-11", e.refItem(m.bracket, "1 EA", "1.00", 1))
	pgtest.Unguarded(t, `UPDATE procurement.purchase_order SET supplying_plant_id = $2 WHERE id = $1`, transport, uuid.New())
	e.refOrder(t, e.Supplier, "2026-06-16", e.refItem(m.bracket, "1 EA", "1.00", 1))
	removed, _ := e.refOrder(t, e.Supplier, "2026-06-12", item(e.office, "1", "EA", "1.00", "EUR", ""), e.refItem(m.bracket, "1 EA", "1.00", 1))
	pgtest.Unguarded(t, `UPDATE procurement.purchase_order_item SET is_removed = true WHERE purchase_order_id = $1 AND item_no = 2`, removed)
	other, _ := e.refOrder(t, e.Supplier, "2026-06-13", e.refItem(m.bracket, "1 EA", "1.00", 1))
	pgtest.Unguarded(t, `UPDATE procurement.purchase_order SET legal_entity_id = $2 WHERE id = $1`, other, e.US)
	usd, bolt := e.refOrder(t, e.Supplier, "2026-04-01", e.refItem(m.bolt, "5 EA", "3.00", 1))
	pgtest.Unguarded(t, `UPDATE procurement.purchase_order SET currency = 'USD' WHERE id = $1`, usd)
	_, washer = e.refOrder(t, e.Supplier, "2026-04-01", e.refItem(m.washer, "2 BOX", "20.00", 1))
	_, gear = e.refOrder(t, e.Supplier, "2026-04-01", e.refItem(m.gear, "1 EA", "0.00", 1))
	return bracket, bolt, washer, gear
}

// refContracts gives the materials contracts, and returns the bracket's
// best one's number, Cabot's at 4.50 for two, below Tyrell's 2.40 for
// one, and the bolt's. Not compared: a draft, a contract that ended the
// day before, one whose item was removed and one of another company, each
// cheaper. The bolt has a contract in boxes of 20 only, at 60.00 a box
// (T82l: converted, 3.00 a bolt; contracts in other units and currencies
// are TestRFQReferencesConverted's).
func (e env) refContracts(t *testing.T, m refMaterials) (string, string) {
	t.Helper()
	e.refContract(t, e.Supplier, "EUR", m.bracket, "EA", "2.40", 1)
	_, best := e.refContract(t, e.Vendor, "EUR", m.bracket, "EA", "4.50", 2)
	draft, _ := e.Must(201, "POST", "/v1/contracts", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "currency": "EUR", "valid_from": "2026-01-01",
		"valid_to": "2026-12-31", "target_value": {"amount": "10.00", "currency": "EUR"}, "items": [{"material_key": "DRAFT", "material_id": %q,
		"description": "Part", "unit_price": {"amount": "1.00", "currency": "EUR"}, "uom_code": "EA", "account_id": %q}]}`, e.DE, e.Supplier, m.bracket, e.office), "")
	if draft["status"] != "draft" {
		t.Fatalf("draft contract: got %v, want draft", draft["status"])
	}
	ended, _ := e.refContract(t, e.Supplier, "EUR", m.bracket, "EA", "1.00", 1)
	pgtest.Unguarded(t, `UPDATE procurement.contract SET valid_to = '2026-06-14' WHERE id = $1`, ended)
	removed, _ := e.refContract(t, e.Supplier, "EUR", m.bracket, "EA", "1.00", 1)
	pgtest.Unguarded(t, `UPDATE procurement.contract_item SET is_removed = true WHERE contract_id = $1`, removed)
	other, _ := e.refContract(t, e.Supplier, "EUR", m.bracket, "EA", "1.00", 1)
	pgtest.Unguarded(t, `UPDATE procurement.contract SET legal_entity_id = $2 WHERE id = $1`, other, e.US)
	_, bolt := e.refContract(t, e.Supplier, "EUR", m.bolt, "BOX", "60.00", 1)
	return best, bolt
}

// TestRFQReferencePrices: an RFQ of six items, five of materials and one
// named by its key alone, quoted by Tyrell and Cabot. The bracket shows
// its last purchase price and its best contract price, each quotation's
// price set against both; the bolt's last price is in USD, without a rate
// and so without a difference, and its contract price in boxes, the
// washer's last price in boxes, both converted to the RFQ's unit and set
// against the quotations (T82l); the gear's last price is zero,
// shown without one; the hinge was never bought and the free item has no
// material. The ranking is the comparison's without them.
func TestRFQReferencePrices(t *testing.T) {
	e := setupIn2026(t)
	e.nameSuppliers(t)
	m := refMaterials{e.material(t, "MA-REF-1", "active"), e.material(t, "MA-REF-2", "active"), e.material(t, "MA-REF-3", "active"),
		e.material(t, "MA-REF-4", "active"), e.material(t, "MA-REF-5", "active")}
	bracket, bolt, washer, gear := e.refPurchases(t, m)
	best, boltContract := e.refContracts(t, m)
	r, _ := e.Must(201, "POST", "/v1/rfqs", e.rfqBody("2026-07-31", items(e.rfqOfMaterial(m.bracket, "10 EA", ""), e.rfqOfMaterial(m.bolt, "5 EA", ""),
		e.rfqOfMaterial(m.washer, "40 EA", ""), e.rfqOfMaterial(m.gear, "1 EA", ""), e.rfqOfMaterial(m.hinge, "1 EA", ""),
		rfqItem("FREE", "1", "EA", e.office, "")), e.Supplier, e.Vendor), "")
	path := "/v1/rfqs/" + id(r)
	e.act(t, path, "publish", "")
	e.Must(201, "POST", path+"/quotations", quotationBody(e.Supplier, "TY-1", price(1, "2.40", "EUR", ""), price(2, "3.30", "EUR", ""),
		price(3, "1.10", "EUR", ""), price(4, "1.00", "EUR", ""), price(5, "1.00", "EUR", ""), price(6, "1.00", "EUR", "")), "")
	e.Must(201, "POST", path+"/quotations", quotationBody(e.Vendor, "CB-1", price(1, "7.50", "EUR", `, "price_unit": 3`), price(2, "3.00", "EUR", ""),
		price(3, "1.00", "EUR", ""), price(4, "1.00", "EUR", ""), price(5, "1.00", "EUR", ""), price(6, "1.00", "EUR", "")), "")
	got, _ := e.Must(200, "GET", path+"/comparison", "", "")
	t.Run("the references", func(t *testing.T) {
		want := map[string]string{
			"1": fmt.Sprintf("last: %s 1 2026-05-20 BP90000002 %s 5.00 EUR/2 EA = 5.00 EUR/2 EA | contract: %s 1 BP90000002 %s 4.50 EUR/2 EA 2026-01-01-2026-12-31 = 4.50 EUR/2 EA",
				bracket, cabot, best, cabot),
			"2": fmt.Sprintf("last: %s 1 2026-04-01 BP90000001 %s 3.00 USD/1 EA = (no_exchange_rate) | contract: %s 1 BP90000001 %s 60.00 EUR/1 BOX 2026-01-01-2026-12-31 = 3.00 EUR/1 EA",
				bolt, tyrell, boltContract, tyrell),
			"3": fmt.Sprintf("last: %s 1 2026-04-01 BP90000001 %s 20.00 EUR/1 BOX = 1.00 EUR/1 EA | contract: -", washer, tyrell),
			"4": fmt.Sprintf("last: %s 1 2026-04-01 BP90000001 %s 0.00 EUR/1 EA = 0.00 EUR/1 EA | contract: -", gear, tyrell),
			"5": "last: - | contract: -",
			"6": "last: - | contract: -",
		}
		gotRefs := references(t, got)
		for _, no := range slices.Sorted(maps.Keys(want)) {
			if gotRefs[no] != want[no] {
				t.Errorf("item %s: got %q, want %q", no, gotRefs[no], want[no])
			}
		}
	})
	t.Run("the differences", func(t *testing.T) {
		want := []string{"BP90000002 1: 0.00/11.11", "BP90000002 2: -/0.00", "BP90000002 3: 0.00/-", "BP90000002 4: -/-", "BP90000002 5: -/-", "BP90000002 6: -/-",
			"BP90000001 1: -4.00/6.67", "BP90000001 2: -/10.00", "BP90000001 3: 10.00/-", "BP90000001 4: -/-", "BP90000001 5: -/-", "BP90000001 6: -/-"}
		if d := differences(t, got); !slices.Equal(d, want) {
			t.Errorf("got %v, want %v", d, want)
		}
	})
	t.Run("the ranking and what was looked for", func(t *testing.T) {
		rows := comparedRows(t, got)
		if !strings.HasPrefix(rows[0], "BP90000002 rank 1") || !strings.HasPrefix(rows[1], "BP90000001 rank 2") {
			t.Errorf("ranking: got %v, want Cabot first, Tyrell second", rows)
		}
		if got["last_purchase_shown"] != true || got["contract_price_shown"] != true {
			t.Errorf("shown: got %v and %v, want true and true", got["last_purchase_shown"], got["contract_price_shown"])
		}
		items := apitest.List(t, got, "items")
		if mid := items[0].(map[string]any)["material_id"]; mid != m.bracket {
			t.Errorf("item 1's material: got %v, want %s", mid, m.bracket)
		}
		if _, ok := items[5].(map[string]any)["material_id"]; ok {
			t.Error("item 6's material: got one, want none")
		}
	})
}

// refRFQ is a published RFQ of 10 brackets inviting Tyrell, quoted at 2.40
// each, after an order of brackets at 2.50 and a contract at 2.25: its
// path.
func (e env) refRFQ(t *testing.T) string {
	t.Helper()
	bracket := e.material(t, "MA-REF-9", "active")
	e.refOrder(t, e.Supplier, "2026-05-20", e.refItem(bracket, "10 EA", "2.50", 1))
	e.refContract(t, e.Vendor, "EUR", bracket, "EA", "2.25", 1)
	r, _ := e.Must(201, "POST", "/v1/rfqs", e.rfqBody("2026-07-31", items(e.rfqOfMaterial(bracket, "10 EA", "")), e.Supplier), "")
	path := "/v1/rfqs/" + id(r)
	e.act(t, path, "publish", "")
	e.Must(201, "POST", path+"/quotations", quotationBody(e.Supplier, "TY-9", price(1, "2.40", "EUR", "")), "")
	return path
}

// TestRFQReferencePricesShownTo: a reference is shown only to a caller who
// may read the documents it is taken from, as their own reads require; the
// comparison itself is answered either way.
func TestRFQReferencePricesShownTo(t *testing.T) {
	e := setupIn2026(t)
	path := e.refRFQ(t)
	for _, c := range []struct {
		name, revoke string
		shown, refs  string
		differences  []string
	}{
		{"a caller who may read both", "", "true/true", "last true, contract true", []string{"BP90000001 1: -4.00/6.67"}},
		{"without reading purchase orders", "procurement.order.read", "false/true", "last false, contract true", []string{"BP90000001 1: -/6.67"}},
		{"without reading contracts either", "procurement.contract.read", "false/false", "last false, contract false", []string{"BP90000001 1: -/-"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.revoke != "" {
				pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = $2`, e.Tenant.ID, c.revoke)
			}
			got, _ := e.in(t).Must(200, "GET", path+"/comparison", "", "")
			if shown := fmt.Sprintf("%v/%v", got["last_purchase_shown"], got["contract_price_shown"]); shown != c.shown {
				t.Errorf("shown: got %s, want %s", shown, c.shown)
			}
			it := apitest.List(t, got, "items")[0].(map[string]any)
			_, last := it["last_purchase"]
			_, contract := it["contract_price"]
			if refs := fmt.Sprintf("last %v, contract %v", last, contract); refs != c.refs {
				t.Errorf("item 1's references: got %s, want %s", refs, c.refs)
			}
			if d := differences(t, got); !slices.Equal(d, c.differences) {
				t.Errorf("differences: got %v, want %v", d, c.differences)
			}
		})
	}
}

// TestRFQReferencePricesDatabaseFailures calls the comparison of an RFQ
// with reference prices with each of its database statements failing in
// turn: the permissions, both references and their suppliers' names.
func TestRFQReferencePricesDatabaseFailures(t *testing.T) {
	e := setupIn2026(t)
	h := endpoints()
	h.Now = func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	rfq := uuid.MustParse(strings.TrimPrefix(e.refRFQ(t), "/v1/rfqs/"))
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "compare quotations with reference prices", func(ctx context.Context) error {
		_, err := h.GetRfqComparison(ctx, gen.GetRfqComparisonParams{ID: rfq})
		return err
	})
}
