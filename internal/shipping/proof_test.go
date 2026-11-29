package shipping_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/shipping"
)

// Proofs of delivery (S2a2; ADR-0083 As built S2a2), through the API.

// confirm records the delivery's proof of delivery of the body at its
// version and returns the delivery.
func (e env) confirm(t *testing.T, id, tag, body string) (map[string]any, string) {
	t.Helper()
	return e.Must(200, "POST", deliveries+"/"+id+":confirmProofOfDelivery", body, tag)
}

// proofBody is a proof's body received on the day, signed by signer when
// not empty, with the items "item quantity unit reason" each (reason "-"
// for none).
func proofBody(t *testing.T, day, signer string, items ...string) string {
	t.Helper()
	body := map[string]any{"received_date": day}
	if signer != "" {
		body["signed_by"] = signer
	}
	var list []any
	for _, it := range items {
		f := strings.Fields(it)
		var no int
		fmt.Sscan(f[0], &no) //nolint:errcheck // the tests' own literal
		r := map[string]any{"item_no": no, "received_quantity": map[string]any{"value": f[1], "unit": f[2]}}
		if f[3] != "-" {
			r["difference_reason"] = f[3]
		}
		list = append(list, r)
	}
	if list != nil {
		body["items"] = list
	}
	return mustJSON(t, body)
}

// proofItems are a proof's items as "item: issued, received, difference
// reason" each.
func proofItems(t *testing.T, proof map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range rows(t, proof, "items") {
		q := func(f string) any { return it[f].(map[string]any)["value"] }
		out = append(out, fmt.Sprintf("%v: %v, %v, %v %v", it["item_no"], q("issued_quantity"), q("received_quantity"), q("difference_quantity"),
			it["difference_reason"]))
	}
	return strings.Join(out, "; ")
}

// day is the date d days after the delivery's goods issue's.
func day(t *testing.T, d map[string]any, days int) string {
	t.Helper()
	gi, err := time.Parse(time.DateOnly, d["goods_issue_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return gi.AddDate(0, 0, days).Format(time.DateOnly)
}

// TestProofOfDelivery: a delivery of 10 EA issued in parts (3, 3, the
// first reversed, then 4 by its goods issue) is confirmed as a whole once
// its goods issue closes it, not before: 7 issued, 6 received, 1 short,
// signed for by Dana. Nothing changes in stock or on the order; the event
// and audit record name no person. A correction receives all 7, the audit
// record keeping the proof before. Once confirmed, neither the goods
// issue nor the partial goods issue left is reversed.
func TestProofOfDelivery(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	_, tag = e.partly(t, id, tag, part("1 3 EA", ""))
	_, tag = e.partly(t, id, tag, part("1 3 EA", ""))
	_, tag = e.unpartly(t, id, tag, 1)
	e.Problem(409, "shipping.goods_issue_not_posted", "POST", deliveries+"/"+id+":confirmProofOfDelivery", proofBody(t, "2026-11-20", ""), tag)
	issued, tag := e.issued(t, id, tag)
	stock, ordered := e.stockOf(t, e.bracket), e.orderItem(t, order)

	got, tag := e.confirm(t, id, tag, proofBody(t, day(t, issued, 0), "Dana Fischer", "1 6 EA short"))
	proof, _ := got["proof_of_delivery"].(map[string]any)
	if r := proofItems(t, proof); r != "1: 7, 6, 1 short" {
		t.Errorf("the proof's items: got %s, want 7 issued (the reversed partial goods issue's 3 not), 6 received, 1 short", r)
	}
	if proof["received_date"] != issued["goods_issue_date"] || proof["signed_by"] != "Dana Fischer" || proof["recorded_by"] != e.Tenant.Human.ID.String() ||
		proof["recorded_by_name"] != "human" || proof["recorded_at"] == nil {
		t.Errorf("the proof: got %v, want received on the goods issue's day, signed by Dana Fischer, recorded by the caller by id and name", proof)
	}
	if got["status"] != "goods_issued" || got["version"] != issued["version"].(float64)+1 {
		t.Errorf("the delivery: got %v at version %v, want goods_issued, its version moved", got["status"], got["version"])
	}
	if s := e.stockOf(t, e.bracket); s != stock {
		t.Errorf("the stock: got %v, want %v, unchanged", s, stock)
	}
	if o := e.orderItem(t, order); o != ordered {
		t.Errorf("the order's item: got %s, want %s, unchanged", o, ordered)
	}
	ev := e.events(t, id)
	pe, _ := ev[len(ev)-1]["proof_of_delivery"].(map[string]any)
	if pe == nil || pe["received_date"] != issued["goods_issue_date"] || pe["signed_by"] != nil || pe["recorded_by_name"] != nil || proofItems(t, pe) != "1: 7, 6, 1 short" {
		t.Errorf("the event's proof: got %v, want the day and items, naming no person", pe)
	}
	a := e.audits(t, id, "shipping.outbound_delivery.confirm_proof_of_delivery")
	if len(a) != 1 || a[0]["proof_of_delivery"] == nil || strings.Contains(mustJSON(t, a[0]), "Dana") || strings.Contains(mustJSON(t, a[0]), "recorded_by_name") {
		t.Errorf("the audit records: got %v, want one with the proof, naming no person", a)
	}

	stale := tag
	got, tag = e.confirm(t, id, tag, proofBody(t, day(t, issued, 0), ""))
	proof, _ = got["proof_of_delivery"].(map[string]any)
	if r := proofItems(t, proof); r != "1: 7, 7, 0 <nil>" || proof["signed_by"] != nil {
		t.Errorf("the corrected proof: got %s signed by %v, want all 7 received, signed by no one", r, proof["signed_by"])
	}
	e.Problem(412, "request.version_mismatch", "POST", deliveries+"/"+id+":confirmProofOfDelivery", proofBody(t, day(t, issued, 0), ""), stale)
	c := e.audits(t, id, "shipping.outbound_delivery.correct_proof_of_delivery")
	if len(c) != 1 {
		t.Fatalf("the correction's audit records: got %d, want 1", len(c))
	}
	if before, _ := c[0]["proof_of_delivery_before"].(map[string]any); before == nil || proofItems(t, before) != "1: 7, 6, 1 short" {
		t.Errorf("the correction's audit record: got %v, want it keeping the proof before", c[0])
	}
	e.Problem(409, "shipping.proof_of_delivery_recorded", "POST", deliveries+"/"+id+":reverseGoodsIssue", "", tag)
	e.Problem(409, "shipping.proof_of_delivery_recorded", "POST", deliveries+"/"+id+":reversePartialGoodsIssue", `{"goods_issue_no": 2}`, tag)
}

// TestProofOfDeliveryRefusals: a proof is received from the goods
// issue's day to the company's date today, signed for by a name if any;
// it names items the delivery
// has, once, in their unit, at most what was issued, with a reason,
// short or damaged, exactly when less; a delivery reversed, or of a
// company the caller cannot act in, is not confirmed.
func TestProofOfDeliveryRefusals(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "5 EA"), e.ofMaterial(e.bracket, "3 EA"))
	id, tag := e.picked(t, order, "1 5 EA", "2 0 EA")
	d, tag := e.issued(t, id, tag)
	for _, c := range []struct {
		name, body, code, field string
	}{
		{"before the goods issue", proofBody(t, day(t, d, -1), ""), "shipping.invalid_received_date", "received_date"},
		{"after today", proofBody(t, day(t, d, 1), ""), "shipping.invalid_received_date", "received_date"},
		{"an item twice", proofBody(t, day(t, d, 0), "", "1 4 EA short", "1 3 EA short"), "shipping.item_repeated", "items[1].item_no"},
		{"an item the delivery lacks", proofBody(t, day(t, d, 0), "", "3 1 EA short"), "shipping.unknown_item", "items[0].item_no"},
		{"below zero", proofBody(t, day(t, d, 0), "", "1 -1 EA short"), "shipping.invalid_quantity", "items[0].received_quantity.value"},
		{"another unit", proofBody(t, day(t, d, 0), "", "1 1 BOX short"), "shipping.unit_mismatch", "items[0].received_quantity.unit"},
		{"more than issued", proofBody(t, day(t, d, 0), "", "1 6 EA -"), "shipping.exceeds_issued_quantity", "items[0].received_quantity.value"},
		{"of an item not issued", proofBody(t, day(t, d, 0), "", "2 1 EA -"), "shipping.exceeds_issued_quantity", "items[0].received_quantity.value"},
		{"less without a reason", proofBody(t, day(t, d, 0), "", "1 4 EA -"), "shipping.difference_reason_required", "items[0].difference_reason"},
		{"all with a reason", proofBody(t, day(t, d, 0), "", "1 5 EA damaged"), "shipping.unexpected_difference_reason", "items[0].difference_reason"},
		{"an unknown reason", proofBody(t, day(t, d, 0), "", "1 4 EA lost"), "shipping.unknown_difference_reason", "items[0].difference_reason"},
		{"a signer of white space alone", proofBody(t, day(t, d, 0), "   "), "request.validation_failed", "signed_by"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := e.Problem(422, c.code, "POST", deliveries+"/"+id+":confirmProofOfDelivery", c.body, tag)
			if f := field(m); f != c.field {
				t.Errorf("the field: got %v, want %s", f, c.field)
			}
		})
	}
	got, _ := e.confirm(t, id, tag, proofBody(t, day(t, d, 0), "", "1 0 EA damaged", "2 0 EA -"))
	if r := proofItems(t, got["proof_of_delivery"].(map[string]any)); r != "1: 5, 0, 5 damaged; 2: 0, 0, 0 <nil>" {
		t.Errorf("the proof: got %s, want item 1 all damaged, item 2 issued and received at nothing", r)
	}
	e.Problem(404, "request.not_found", "POST", deliveries+"/"+uuid.NewString()+":confirmProofOfDelivery", proofBody(t, day(t, d, 0), ""), tag)

	other := e.order(t, false, e.ofMaterial(e.bracket, "1 EA"))
	rid, rtag := e.picked(t, other, "1 1 EA")
	_, rtag = e.issued(t, rid, rtag)
	_, rtag = e.Must(200, "POST", deliveries+"/"+rid+":reverseGoodsIssue", "", rtag)
	e.Problem(409, "shipping.goods_issue_reversed", "POST", deliveries+"/"+rid+":confirmProofOfDelivery", proofBody(t, day(t, d, 0), ""), rtag)
}

// TestProofOfDeliveryDatabaseFailures: every statement of a proof of
// delivery fails the request, as does one outside a unit of work.
func TestProofOfDeliveryDatabaseFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "2 EA"))
	id, tag := e.picked(t, order, "1 2 EA")
	d, tag := e.issued(t, id, tag)
	gi, err := time.Parse(time.DateOnly, d["goods_issue_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	body := &gen.OutboundDeliveryProofOfDeliveryInput{ReceivedDate: gi, SignedBy: gen.NewOptString("Dana"), Items: []gen.OutboundDeliveryProofOfDeliveryItemInput{
		{ItemNo: 1, ReceivedQuantity: gen.Quantity{Value: "1", Unit: "EA"}, DifferenceReason: gen.NewOptString("short")}}}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "confirm a proof of delivery", func(ctx context.Context) error {
		_, err := h.ConfirmOutboundDeliveryProofOfDelivery(ctx, body, gen.ConfirmOutboundDeliveryProofOfDeliveryParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	})
	if _, err := h.ConfirmProofOfDelivery(context.Background(), uuid.MustParse(id), func(int32) error { return nil }, shipping.ProofInput{ReceivedDate: gi}); err == nil {
		t.Error("a proof of delivery outside a unit of work: got nil error, want an error")
	}
}
