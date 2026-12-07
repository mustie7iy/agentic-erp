package procurement_test

import (
	"context"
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

// Reference prices converted (T82l, ADR-0069 As built T82l): a last
// purchase price or contract price in another unit of the material or
// another currency is converted to the RFQ item's unit and the company's
// currency (EUR), at the average rate of the comparison's day, 15 June
// 2026 (USD→EUR 0.9, rates); the test materials' box is 20 each.

// usdOrder is refOrder in USD: the order is recorded in EUR and moved to
// USD, its prices kept, as the tests of T82i do.
func (e env) usdOrder(t *testing.T, its ...string) string {
	t.Helper()
	o, number := e.refOrder(t, e.Supplier, "2026-05-01", its...)
	pgtest.Unguarded(t, `UPDATE procurement.purchase_order SET currency = 'USD' WHERE id = $1`, o)
	return number
}

// TestRFQReferencesConverted: the bracket was last bought in USD and has
// contracts in EUR each, in USD by the box (the cheapest in EUR, so the
// best), in JPY (no rate) and in litres (not a unit of the material);
// the bolt was last bought in litres and has a contract in JPY only. Each
// quotation's price is set against the references in its own currency
// where they share one, else both in EUR; a quotation in JPY has no
// difference to a USD reference.
func TestRFQReferencesConverted(t *testing.T) {
	e := setupIn2026(t)
	e.nameSuppliers(t)
	e.rates(t)
	third := e.NewSupplier(t, "BP90000003")
	bracket, bolt := e.material(t, "MA-CNV-1", "active"), e.material(t, "MA-CNV-2", "active")
	last := e.usdOrder(t, e.refItem(bracket, "10 EA", "2.00", 1))
	_, lastBolt := e.refOrder(t, e.Supplier, "2026-05-01", e.refItem(bolt, "5 L", "3.00", 1))
	e.refContract(t, e.Supplier, "EUR", bracket, "EA", "2.00", 1)
	_, box := e.refContract(t, e.Vendor, "USD", bracket, "BOX", "40.00", 1)
	e.refContract(t, e.Supplier, "JPY", bracket, "EA", "1", 1)
	e.refContract(t, e.Supplier, "EUR", bracket, "L", "0.01", 1)
	e.refContract(t, e.Supplier, "JPY", bolt, "EA", "1", 1)
	r, _ := e.Must(201, "POST", "/v1/rfqs", e.rfqBody("2026-07-31", items(e.rfqOfMaterial(bracket, "100 EA", ""), e.rfqOfMaterial(bolt, "10 EA", "")),
		e.Supplier, e.Vendor, third), "")
	path := "/v1/rfqs/" + id(r)
	e.act(t, path, "publish", "")
	e.Must(201, "POST", path+"/quotations", quotationBody(e.Supplier, "TY-1", price(1, "1.98", "EUR", ""), price(2, "1.00", "EUR", "")), "")
	e.Must(201, "POST", path+"/quotations", quotationIn(e.Vendor, "CB-1", "USD", price(1, "2.10", "USD", ""), price(2, "1.00", "USD", "")), "")
	e.Must(201, "POST", path+"/quotations", quotationIn(third, "JP-1", "JPY", price(1, "300", "JPY", ""), price(2, "100", "JPY", "")), "")
	got, _ := e.Must(200, "GET", path+"/comparison", "", "")
	t.Run("the references", func(t *testing.T) {
		want := map[string]string{
			"1": "last: " + last + " 1 2026-05-01 BP90000001 " + tyrell + " 2.00 USD/1 EA = 1.80 EUR/1 EA at USD/EUR 0.900000000000 | contract: " + box +
				" 1 BP90000002 " + cabot + " 40.00 USD/1 BOX 2026-01-01-2026-12-31 = 1.80 EUR/1 EA at USD/EUR 0.900000000000",
			"2": "last: " + lastBolt + " 1 2026-05-01 BP90000001 " + tyrell + " 3.00 EUR/1 L = (no_unit_conversion) | contract: -",
		}
		refs := references(t, got)
		for _, no := range slices.Sorted(maps.Keys(want)) {
			if refs[no] != want[no] {
				t.Errorf("item %s:\n got %s\nwant %s", no, refs[no], want[no])
			}
		}
	})
	t.Run("the differences", func(t *testing.T) {
		want := []string{"BP90000002 1: 5.00/5.00", "BP90000002 2: -/-", "BP90000001 1: 10.00/10.00", "BP90000001 2: -/-",
			"BP90000003 1: -/-", "BP90000003 2: -/-"}
		if d := differences(t, got); !slices.Equal(d, want) {
			t.Errorf("got %v, want %v", d, want)
		}
	})
}

// TestRFQReferencesWithoutRate: an RFQ in JPY, which has no rate into
// EUR, whose material has contracts in JPY only: none converts, so the
// lowest per unit in the RFQ's currency and the item's unit is shown with
// its reason, not the dearer one nor the one by the box; a quotation in
// JPY is set against it as it is, without a rate.
func TestRFQReferencesWithoutRate(t *testing.T) {
	e := setupIn2026(t)
	e.nameSuppliers(t)
	bracket := e.material(t, "MA-CNV-3", "active")
	e.refContract(t, e.Supplier, "JPY", bracket, "EA", "120", 1)
	_, low := e.refContract(t, e.Supplier, "JPY", bracket, "EA", "200", 2)
	e.refContract(t, e.Supplier, "JPY", bracket, "BOX", "1", 1)
	body := strings.Replace(e.rfqBody("2026-07-31", items(e.rfqOfMaterial(bracket, "100 EA", "")), e.Supplier), `"currency": "EUR"`, `"currency": "JPY"`, 1)
	r, _ := e.Must(201, "POST", "/v1/rfqs", body, "")
	path := "/v1/rfqs/" + id(r)
	e.act(t, path, "publish", "")
	e.Must(201, "POST", path+"/quotations", quotationBody(e.Supplier, "TY-1", price(1, "110", "JPY", "")), "")
	got, _ := e.Must(200, "GET", path+"/comparison", "", "")
	want := "last: - | contract: " + low + " 1 BP90000001 " + tyrell + " 200 JPY/2 EA 2026-01-01-2026-12-31 = (no_exchange_rate)"
	if refs := references(t, got); refs["1"] != want {
		t.Errorf("item 1:\n got %s\nwant %s", refs["1"], want)
	}
	if d := differences(t, got); !slices.Equal(d, []string{"BP90000001 1: -/10.00"}) {
		t.Errorf("differences: got %v, want [BP90000001 1: -/10.00]", d)
	}
}

// TestRFQReferencesConvertedDatabaseFailures calls the comparison of an
// RFQ whose material's references are in USD with each of its database
// statements failing in turn, the reference rate's read among them.
func TestRFQReferencesConvertedDatabaseFailures(t *testing.T) {
	e := setupIn2026(t)
	e.rates(t)
	bracket := e.material(t, "MA-CNV-4", "active")
	e.usdOrder(t, e.refItem(bracket, "10 EA", "2.00", 1))
	r, _ := e.Must(201, "POST", "/v1/rfqs", e.rfqBody("2026-07-31", items(e.rfqOfMaterial(bracket, "100 EA", "")), e.Supplier), "")
	e.act(t, "/v1/rfqs/"+id(r), "publish", "")
	h := endpoints()
	h.Now = func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "compare against references in USD", func(ctx context.Context) error {
		_, err := h.GetRfqComparison(ctx, gen.GetRfqComparisonParams{ID: uuid.MustParse(id(r))})
		return err
	})
}

// TestRFQReferenceOutOfRange: a last purchase price that, converted at
// its rate, leaves the range of an amount fails the comparison rather
// than showing a wrong figure, as a quotation's does (T82k).
func TestRFQReferenceOutOfRange(t *testing.T) {
	e := setupIn2026(t)
	e.rate(t, "USD", "EUR", "2026-01-01", "1000000000")
	bracket := e.material(t, "MA-CNV-5", "active")
	e.usdOrder(t, e.refItem(bracket, "10 EA", "2.00", 1))
	pgtest.Unguarded(t, `UPDATE procurement.purchase_order_item SET unit_price = 10000000000000 WHERE material_id = $1`, bracket)
	r, _ := e.Must(201, "POST", "/v1/rfqs", e.rfqBody("2026-07-31", items(e.rfqOfMaterial(bracket, "100 EA", "")), e.Supplier), "")
	e.act(t, "/v1/rfqs/"+id(r), "publish", "")
	e.Problem(500, "platform.internal", "GET", "/v1/rfqs/"+id(r)+"/comparison", "", "")
}
