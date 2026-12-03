package procurement_test

import (
	"testing"
)

// Batch 111S's cross-lane check of an award withdrawn (T82j) against the
// requisition its RFQ sources (T82e, T82h): back in sourcing, the
// requisition is sourced again.

// TestWithdrawnAwardRequisitionSourcedAgain (batch 111S: T82j × T82e):
// the award of an RFQ from a requisition to an order is withdrawn, the
// requisition in sourcing by the same RFQ, so a second RFQ of it is
// refused; the RFQ is closed without an award, the requisition approved
// again, and a new RFQ sources it, awarded to an order that orders it.
func TestWithdrawnAwardRequisitionSourcedAgain(t *testing.T) {
	e, req, path, _, _ := sourcedQuoted(t)
	awardedToOrderIn(t, e, path)
	e.Must(200, "POST", path+":withdrawAward", withdrawal("The need date moved"), "*")
	e.Problem(409, "procurement.invalid_status", "POST", "/v1/rfqs", e.sourcingBody(req, "", e.Supplier), "")
	e.Must(200, "POST", path+":close", closing("Sourced anew"), "*")
	if got := mustGet(t, e.env, "/v1/requisitions/"+req); got["status"] != "approved" {
		t.Errorf("requisition after the RFQ's close: got %v, want approved", got["status"])
	}
	again, _ := e.Must(201, "POST", "/v1/rfqs", e.sourcingBody(req, "", e.Vendor), "")
	if got := mustGet(t, e.env, "/v1/requisitions/"+req); got["status"] != "in_sourcing" || got["rfq_id"] != id(again) {
		t.Errorf("requisition: got %v naming %v, want in_sourcing naming %v", got["status"], got["rfq_id"], id(again))
	}
	next := "/v1/rfqs/" + id(again)
	e.act(t, next, "publish", "")
	q, _ := e.Must(201, "POST", next+"/quotations", quotationBody(e.Vendor, "Q-3", price(1, "4.40", "EUR", ""), price(2, "3.40", "EUR", "")), "")
	r, _ := e.Must(200, "POST", next+":award", orderAward(id(q), ""), "*")
	if r["status"] != "awarded" || r["purchase_order_id"] == nil {
		t.Errorf("the new RFQ: got %v to %v, want awarded to an order", r["status"], r["purchase_order_id"])
	}
	if got := mustGet(t, e.env, "/v1/requisitions/"+req); got["status"] != "ordered" {
		t.Errorf("requisition: got %v, want ordered", got["status"])
	}
}
