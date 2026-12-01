package shipping_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/apitools"
)

// Batch 106F's cross-lane check of the open orders (T91c; ADR-0044 As
// built, open orders) against a delivery closed short (S2b6, batch 106S).

// TestOpenOrdersAfterCloseShort (batch 106F: T91c × S2b6): an order of 10
// EA at 1.00 EUR is issued in part (6 EA) and its delivery closed short.
// The 4 the delivery held go back to the order, open for another
// delivery as billing and the availability check read them, so they stay
// open in the governed metric: 4.00 EUR, due today, not past due. The
// facts are the semantic layer's database path's, which the parity test
// holds the store's extract to.
func TestOpenOrdersAfterCloseShort(t *testing.T) {
	e := setupWith(t, valued, "tenancy.org.read", "partner.supplier.read")
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	_, tag = e.partly(t, id, tag, part("1 6 EA", ""))
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 6 EA"), tag)
	if d, _ := e.closeShort(t, id, tag); d["status"] != "closed_short" {
		t.Fatalf("the delivery: got %v, want closed_short", d["status"])
	}
	if got := e.orderItem(t, order); got != "6 delivered, 0 in delivery, 0 billed" {
		t.Fatalf("the order's item: got %s, want 6 delivered and the 4 open again", got)
	}
	srv := httptest.NewServer(e.API.Handler)
	t.Cleanup(srv.Close)
	m, err := analytics.DefaultModel()
	if err != nil {
		t.Fatal(err)
	}
	src := analytics.Source{API: &apitools.Client{BaseURL: srv.URL, Token: e.API.Issuer.Token(t, e.Tenant.ID, e.Tenant.Human.Subject, nil), HTTP: srv.Client()},
		Datasets: []string{"open_orders"}}
	f, err := src.Facts(context.Background(), m, time.Now())
	if err != nil {
		t.Fatalf("got %v, want the open orders' facts", err)
	}
	var got []string
	for _, l := range f.Tables["open_orders"] {
		if l.ID == order {
			got = append(got, l.Amount.Plain(2)+" "+l.Currency+" past due "+l.Dims["past_due"])
		}
	}
	if len(got) != 1 || got[0] != "4.00 EUR past due false" {
		t.Errorf("the order's open items: got %q, want the 4 EA closed short off the delivery, 4.00 EUR, not past due", got)
	}
}
