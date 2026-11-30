package shipping_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Partial goods issues beside the other lanes (batch 100S integration):
// movement reasons (S1c2), customers' returns into stock (S2b4) and the
// planning run's demand by day (sales' PlantRequirementsDue, ADR-0084 As
// built, period lot sizes).

// reasonsEverywhere is valued with every movement type that takes a
// reason (config.ReasonMovementTypes: those a person posts, S1c2, and a
// count's differences, 701 and 702, S2d3) requiring one, but the initial
// entry (561), which setup posts without one. The goods issue's 601 and
// its 602 are not among them: the configuration takes none.
func reasonsEverywhere(c *config.Config) {
	valued(c)
	for _, mt := range config.ReasonMovementTypes {
		c.Inventory.MovementTypes = append(c.Inventory.MovementTypes, config.MovementTypeReasons{MovementType: mt, ReasonRequired: mt != "561",
			Reasons: []config.MovementReason{{Code: "0001", Description: "Damaged"}}})
	}
}

// reasonCodes are the material document's lines' reason codes, "-" for a
// line without one.
func (e env) reasonCodes(t *testing.T, doc any) string {
	t.Helper()
	d, _ := e.Must(200, "GET", "/v1/material-documents/"+doc.(string), "", "")
	out := fmt.Sprint(d["movement_type"])
	for _, l := range rows(t, d, "lines") {
		code, ok := l["reason_code"]
		if !ok {
			code = "-"
		}
		out += fmt.Sprintf(" %v", code)
	}
	return out
}

// TestPartialGoodsIssueReasonsRequired: with a reason required on every
// movement type a person posts, a delivery's partial goods issue, its
// reversal and the goods issue of the rest post as before, naming no
// reason: their 601s and 602 are posted by the delivery, not a person.
// The reversal's 602 carries its 601's reason, none, and gives the
// quantity back to the order as open.
func TestPartialGoodsIssueReasonsRequired(t *testing.T) {
	e := setupWith(t, reasonsEverywhere)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	got, tag := e.partly(t, id, tag, part("1 6 EA", ""))
	issue := rows(t, got, "partial_goods_issues")[0]
	got, tag = e.unpartly(t, id, tag, 1)
	if o := e.orderItem(t, order); o != "0 delivered, 4 in delivery, 0 billed" {
		t.Errorf("the order's item after the reversal: got %s, want the 6 open again and 4 in delivery", o)
	}
	reversal := rows(t, got, "partial_goods_issues")[0]["reversal_material_document_id"]
	closed, _ := e.issued(t, id, tag)
	for _, c := range []struct {
		name string
		doc  any
		want string
	}{
		{"the partial goods issue", issue["material_document_id"], "601 -"},
		{"its reversal", reversal, "602 -"},
		{"the goods issue of the rest", closed["material_document_id"], "601 -"},
	} {
		if got := e.reasonCodes(t, c.doc); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	if s := e.stockOf(t, e.bracket); s != "196" {
		t.Errorf("the stock: got %v, want 196 EA, the 4 of the goods issue out", s)
	}
}

// TestReturnAfterPartialGoodsIssues: a customer's return of a delivery
// issued in parts takes back what the parts issued and were not reversed,
// at their cost. 6 EA issued at 2.00, the price raised to 4.00, 2 EA
// issued and 1 more issued and reversed: the 8 billed come back at 20.00
// EUR, 12.00 and 8.00, not at a share of the reversed part's cost or of
// the delivery's 10.
func TestReturnAfterPartialGoodsIssues(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	first, tag := e.partly(t, id, tag, part("1 6 EA", ""))
	// 194 EA worth 388.00 and 194 more worth 1164.00: 4.00 an EA.
	e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": "561", "items": []any{map[string]any{"material_id": e.bracket,
		"plant_id": e.p1, "storage_location_id": e.s1, "quantity": map[string]any{"value": "194", "unit": "EA"},
		"amount": map[string]any{"amount": "1164.00", "currency": "EUR"}}}}), "")
	_, tag = e.partly(t, id, tag, part("1 2 EA", ""))
	_, tag = e.partly(t, id, tag, part("1 1 EA", ""))
	e.unpartly(t, id, tag, 3)
	doc := e.posted(t, order)
	if o := e.orderItem(t, order); o != "8 delivered, 1 in delivery, 8 billed" {
		t.Fatalf("the order's item: got %s, want 8 delivered and billed", o)
	}
	back, _ := e.returning(t, doc, "1 8 EA")
	got, _ := e.Must(201, "POST", returnsOrders+"/"+back+"/receipts", receipt(t, rows(t, first, "partial_goods_issues")[0]["goods_issue_date"].(string), received("1 8 EA", at(e.s1))), "")
	if c := money(rows(t, got, "items")[0]["cost"]); c != "20.00 EUR" {
		t.Errorf("the return's cost: got %s, want 20.00 EUR, the two parts not reversed", c)
	}
}

// TestDemandAfterPartialGoodsIssue: the planning run's demand by day
// (sales' PlantRequirementsDue) of an order of 10 EA at P1 is the 4 not
// yet issued after a partial goods issue of 6, and the 10 again after its
// reversal.
func TestDemandAfterPartialGoodsIssue(t *testing.T) {
	e := setup(t)
	order, _ := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	demand := func(t *testing.T) string {
		t.Helper()
		var got []sales.DueRequirement
		e.committed(t, func(ctx context.Context) error {
			var err error
			got, err = sales.Orders{}.PlantRequirementsDue(ctx, e.p1, []uuid.UUID{uuid.MustParse(e.bracket)})
			return err
		})
		if len(got) != 1 {
			t.Fatalf("the requirements: got %v, want one", got)
		}
		return got[0].Quantity + " " + got[0].Unit
	}
	_, tag = e.partly(t, id, tag, part("1 6 EA", ""))
	if got := demand(t); got != "4 EA" {
		t.Errorf("the demand after the partial goods issue: got %s, want 4 EA", got)
	}
	e.unpartly(t, id, tag, 1)
	if got := demand(t); got != "10 EA" {
		t.Errorf("the demand after its reversal: got %s, want 10 EA", got)
	}
}
