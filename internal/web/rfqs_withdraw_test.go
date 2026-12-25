package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestRfqWithdrawStubbed: an awarded request's page offers the award's
// withdrawal to a person who may award requests and to no other, and
// lists the awards withdrawn before with their reasons; the reason is
// required before the API is called; the withdrawal is sent at the
// version read with the form's key; the API's refusals are said in the
// lane's words with the reason kept.
func TestRfqWithdrawStubbed(t *testing.T) {
	x := newRfqStub()
	var sent string
	withdrawn := func(r *gen.Rfq) {
		r.WithdrawnAwards = []gen.RfqWithdrawnAward{{ID: uuid.New(), SupplierQuotationID: uuid.New(), SupplierID: x.second, SupplierNumber: "BP2",
			SupplierName: "Cabot", AwardTo: "purchase_order", PurchaseOrderID: gen.NewOptUUID(uuid.New()), PurchaseOrderDocumentNumber: gen.NewOptString("PO100009"),
			AwardReason: gen.NewOptString("Cheapest"), Reason: "Cannot deliver after all", WithdrawnAt: rfqDay, WithdrawnBy: uuid.New()}}
	}
	route := "POST /v1/rfqs/" + x.id.String() + ":withdrawAward"
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":    answer(200, meJSON(permReadRfqs, permManageRfqs, permAwardRfqs)),
		"GET /v1/rfqs/": answer(200, x.rfq(t, "awarded", withdrawn)),
		"GET /v1/rfqs/" + x.id.String() + "/quotations": answer(200, `{"items":[]}`),
		route: sentTo(&sent, 200, x.rfq(t, "published", withdrawn)),
	}}
	_, b, token := stubStack(t, st)
	path := ui.RfqActionPath(x.id.String(), ui.RfqWithdraw)
	p := b.get(rfqPath(x.id)).page(t)
	holds(t, "an awarded request", p.mainText(), "Withdraw the award", "Awards withdrawn", "2027-01-15 BP2 Cabot A draft purchase order PO100009 Cheapest Cannot deliver after all")
	if v := formValues(p.form(path)); v.Get("if_match") != `"3"` || v.Get("idempotency_key") == "" {
		t.Errorf("the withdrawal's form: got %v, want the request's version and a key", v)
	}
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}, "comment": {" The supplier cannot deliver "}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	none := b.do(http.MethodPost, path, form(url.Values{"comment": {"  "}}))
	status(t, "no reason", none, http.StatusUnprocessableEntity)
	holds(t, "no reason", none.page(t).mainText(), "Give the reason.")
	if sent != "" {
		t.Errorf("no reason: got %q sent, want nothing", sent)
	}
	done := b.do(http.MethodPost, path, form(nil))
	if done.status != http.StatusSeeOther || done.location() != rfqPath(x.id)+"?done="+ui.RfqWithdraw {
		t.Fatalf("the withdrawal: got %d to %q, want the request's page saying so", done.status, done.location())
	}
	if want := `"3" ` + key + ` {"reason":"The supplier cannot deliver"}`; sent != want {
		t.Errorf("the withdrawal: got %q, want %q", sent, want)
	}
	holds(t, "withdrawn", b.follow(done.location()).page(t).mainText(), "The award is withdrawn. The request is published again.")
	for name, tc := range map[string]struct {
		status     int
		code, says string
	}{
		"the contract active": {409, "procurement.award_not_withdrawable", "can no longer be cancelled"},
		"goods received":      {409, "procurement.order_received", "Goods were received against the award's purchase order"},
		"invoiced":            {409, "procurement.order_invoiced", "A supplier invoice names the award's purchase order"},
		"in transit":          {409, "procurement.order_in_transit", "is in transit"},
		"no longer awarded":   {409, "procurement.invalid_status", "The award could not be withdrawn"},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes[route] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, path, form(nil))
			status(t, name, r, tc.status)
			holds(t, name, r.page(t).mainText(), "The award could not be withdrawn", tc.says)
			if !strings.Contains(r.body, "The supplier cannot deliver") {
				t.Error("got the reason typed dropped, want it kept")
			}
		})
	}
	st.routes[route] = rfqUnavailable
	status(t, "unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
	status(t, "no id", b.do(http.MethodPost, ui.RfqsPath+"/x/"+ui.RfqWithdraw, form(nil)), http.StatusNotFound)
	status(t, "no version", b.do(http.MethodPost, path, form(url.Values{"if_match": {""}})), http.StatusBadRequest)

	st.routes["GET /v1/me"] = answer(200, meJSON(permReadRfqs, permManageRfqs))
	if body := b.get(rfqPath(x.id)).body; strings.Contains(body, ui.RfqWithdraw) || !strings.Contains(body, "Awards withdrawn") {
		t.Error("a person who may not award: got the withdrawal offered, or the awards withdrawn before left out")
	}
	st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
}
