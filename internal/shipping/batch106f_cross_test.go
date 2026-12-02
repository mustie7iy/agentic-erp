package shipping_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/apitools"
)

// Batch 106F's cross-lane checks of the open orders (T91c; ADR-0044 As
// built, open orders) against a delivery closed short (S2b6, batch 106S)
// and an order blocked for credit and rejected (T77e, T77f, batch 105F).

// TestOpenOrdersAfterCloseShort (batch 106F: T91c × S2b6): an order of 10
// BOX at 1.00 EUR, asked for on 5 January 2099, is issued in part (6 BOX)
// and its delivery closed short. The 4 the delivery held go back to the
// order, open for another delivery as billing and the availability check
// read them, so they stay open in the governed metric: 4.00 EUR, not past
// due (a day far ahead, so no midnight during the test moves it). The
// facts are the semantic layer's database path's, which the parity test
// holds the store's extract to.
func TestOpenOrdersAfterCloseShort(t *testing.T) {
	e := setupWith(t, valued, "tenancy.org.read", "partner.supplier.read")
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "10 BOX"))
	e.confirmedOn(t, id)
	order := id.String()
	d, tag := e.picked(t, order, "1 10 BOX")
	_, tag = e.partly(t, d, tag, part("1 6 BOX", ""))
	_, tag = e.Must(200, "POST", deliveries+"/"+d+":pick", pick("1 6 BOX"), tag)
	if got, _ := e.closeShort(t, d, tag); got["status"] != "closed_short" {
		t.Fatalf("the delivery: got %v, want closed_short", got["status"])
	}
	if got := e.orderItem(t, order); got != "6 delivered, 0 in delivery, 0 billed" {
		t.Fatalf("the order's item: got %s, want 6 delivered and the 4 open again", got)
	}
	if got := e.openOrders(t, order); got != "4.00 EUR past due false" {
		t.Errorf("the order's open items: got %q, want the 4 BOX closed short off the delivery, 4.00 EUR, not past due", got)
	}
}

// openOrders are the order's facts of open_orders as the semantic layer's
// database path reads them, which the parity test holds the store's
// extract to: "amount currency past due bool" each, joined by "; ".
func (e env) openOrders(t *testing.T, order string) string {
	t.Helper()
	srv := httptest.NewServer(e.API.Handler)
	defer srv.Close()
	m, err := analytics.DefaultModel()
	if err != nil {
		t.Fatal(err)
	}
	src := analytics.Source{API: &apitools.Client{BaseURL: srv.URL, Token: e.API.Issuer.Token(t, e.Tenant.ID, e.Tenant.Human.Subject, nil), HTTP: srv.Client()},
		Datasets: []string{"open_orders"}}
	f, err := src.Facts(t.Context(), m, time.Now())
	if err != nil {
		t.Fatalf("got %v, want the open orders' facts", err)
	}
	var got []string
	for _, l := range f.Tables["open_orders"] {
		if l.ID == order {
			got = append(got, l.Amount.Plain(2)+" "+l.Currency+" past due "+l.Dims["past_due"])
		}
	}
	return strings.Join(got, "; ")
}

// TestOpenOrdersOfACreditBlock (batch 106F: T91c × T77e, T77f): an order
// of 6 BOX at 1.00 EUR, confirmed within Northwind's credit, is raised to
// 8 BOX after its limit fell to 1.00 EUR and is blocked for credit: still
// confirmed and undelivered, it is open at 8.00 EUR (the lane's default:
// its block decides its delivery, not what the customer ordered).
// Rejected, it is cancelled and leaves the open orders as a cancellation
// does.
func TestOpenOrdersOfACreditBlock(t *testing.T) {
	e := setupWith(t, valued, "credit.limit.write", "sales.order.credit_release", "tenancy.org.read", "partner.supplier.read")
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "6 BOX"))
	e.confirmedOn(t, id)
	order := id.String()
	limit, _ := e.Must(201, "POST", "/v1/credit-limits", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "limit": {"amount": "1.00", "currency": "EUR"}}`,
		e.DE, e.customer), "")
	e.Controller(t)
	e.Approve(t, limit["pending_change_id"].(string))
	_, tag := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	changed, tag := e.Must(200, "POST", "/v1/sales-orders/"+order+":change", `{"items": [{"item_no": 1, "quantity": {"value": "8", "unit": "BOX"}}]}`, tag)
	if changed["credit_block"] != "blocked" {
		t.Fatalf("credit_block after the raise: got %v, want blocked", changed["credit_block"])
	}
	if got := e.openOrders(t, order); got != "8.00 EUR past due false" {
		t.Errorf("blocked: got %q, want the 8 BOX open, 8.00 EUR, due in 2099", got)
	}
	e.Must(200, "POST", "/v1/sales-orders/"+order+":rejectCreditBlock", `{"reason": "Not paid"}`, tag)
	if got := e.openOrders(t, order); got != "" {
		t.Errorf("rejected: got %q, want none open", got)
	}
}
