package inventory_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// gaugePlaces is the gauge's stock as the semantic layer answers it, the
// measure by plant, storage location and stock type, each row "plant
// location type quantity" (fixture.QuantityRows; V550).
func (e serialEnv) gaugePlaces(t *testing.T, measure string) []string {
	t.Helper()
	by := `["plant", "storage_location", "stock_type"]`
	if measure == "stock_in_transit_quantity" {
		by = `["plant"]`
	}
	res, _ := e.Must(200, "POST", "/v1/analytics-queries", fmt.Sprintf(`{"measures": [%q], "by": %s, "companies": ["2000"],
		"where": [{"dim": "material_description", "op": "in", "values": ["Pressure gauge"]}]}`, measure, by), "")
	return fixture.QuantityRows(res)
}

// TestSerialsInTransitInStockViews (batch 113 S, V550 x S2g3 of batch
// 111 S): the units a stock transport order's goods issue names leave
// the issuing location's stock and are the receiving plant's stock in
// transit, at no storage location, until the goods receipt takes them
// into its location; the stock by storage location and stock type and
// the stock in transit say so at each step, as the serial numbers'
// whereabouts do.
func TestSerialsInTransitInStockViews(t *testing.T) {
	e := stoSerialSetup(t)
	e.Tenant.Grant(t, "analytics.query.run", e.Tenant.Human)
	e.Tenant.Grant(t, "tenancy.org.read", e.Tenant.Human)
	for _, step := range []struct {
		name              string
		move              func()
		places, inTransit []string
	}{
		{"before the issue", func() {}, []string{"P1 S1 unrestricted 3"}, nil},
		{"after the issue", func() { e.move(t, "postGoodsIssue", 200, units(1, "G2", "G1")) },
			[]string{"P1 S1 unrestricted 1", "P2  in_transit 2"}, []string{"P2 2"}},
		{"after the receipt", func() { e.move(t, "postGoodsReceipt", 200, units(1, "G2", "G1")) },
			[]string{"P1 S1 unrestricted 1", "P2 S3 unrestricted 2"}, nil},
	} {
		step.move()
		if got := e.gaugePlaces(t, "stock_quantity_as_at"); !slices.Equal(got, step.places) {
			t.Errorf("%s, by place: got %q, want %q", step.name, got, step.places)
		}
		if got := e.gaugePlaces(t, "stock_in_transit_quantity"); !slices.Equal(got, step.inTransit) {
			t.Errorf("%s, in transit: got %q, want %q", step.name, got, step.inTransit)
		}
	}
	if got, want := e.whereabouts(t), "G1:S3 G2:S3 G3:S1"; got != want {
		t.Errorf("the units at the end: got %s, want %s", got, want)
	}
}
