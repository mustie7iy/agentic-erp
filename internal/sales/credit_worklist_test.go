package sales_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// noonIn is noon UTC days after the host's date: an instant whose date
// in company 2000's time zone (America/Toronto, five or four hours behind)
// is its UTC date, moving by one a day, never by the hour of the run.
func noonIn(days int) time.Time {
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, days).Add(12 * time.Hour)
}

// committed runs fn as the tenant's person in a request's transaction it
// commits.
func (e env) committed(t *testing.T, fn func(ctx context.Context) error) error {
	t.Helper()
	return apitest.Committed(t, e.Tenant, e.Tenant.Human, fn)
}

// confirmedAt confirms a draft order of the customer's items in EUR at the
// instant, through the endpoints with their clock there, as a person
// would through the API that instant.
func (e env) confirmedAt(t *testing.T, at time.Time, customer uuid.UUID, items ...string) string {
	t.Helper()
	return e.confirmedIn(t, at, e.drafted(t, customer, "EUR", items...))
}

// confirmedIn confirms the draft order at the instant, as confirmedAt.
func (e env) confirmedIn(t *testing.T, at time.Time, id string) string {
	t.Helper()
	if err := e.committed(t, func(ctx context.Context) error {
		_, err := endpoints(t, at).ConfirmOrder(ctx, uuid.MustParse(id), etag.IfMatch(`"1"`))
		return err
	}); err != nil {
		t.Fatalf("confirm %s at %s: %v", id, at, err)
	}
	return id
}

// worklist reads company 2000's credit block worklist at the instant.
func (e env) worklist(t *testing.T, at time.Time, params gen.GetCreditBlockWorklistParams) *gen.CreditBlockWorklist {
	t.Helper()
	params.LegalEntityID = e.DE
	var out *gen.CreditBlockWorklist
	if err := e.inRequest(t, func(ctx context.Context) error {
		res, err := endpoints(t, at).GetCreditBlockWorklist(ctx, params)
		if err == nil {
			out = res.(*gen.CreditBlockWorklist)
		}
		return err
	}); err != nil {
		t.Fatalf("the worklist at %s: %v", at, err)
	}
	return out
}

// lines words the worklist's orders as "id age blocked_on gross company_gross".
func lines(w *gen.CreditBlockWorklist) string {
	out := make([]string, len(w.Items))
	for i, it := range w.Items {
		gross, local := "-", "-"
		if g, ok := it.GrossAmount.Get(); ok {
			gross = g.Amount + " " + g.Currency
		}
		if l, ok := it.CompanyGrossAmount.Get(); ok {
			local = l.Amount + " " + l.Currency
		}
		out[i] = fmt.Sprintf("%s %d %s %s %s", it.SalesOrderID, it.AgeDays, it.BlockedOn.Format(time.DateOnly), gross, local)
	}
	return strings.Join(out, "\n")
}

// TestCreditBlockWorklist: a company's confirmed orders blocked for
// credit, the longest blocked first, each with its gross value as its
// block recorded it, in its currency and the company's, and its age in
// days counted on the company's dates; a released, a cancelled and an
// unblocked order are not on it; filtered by customer; paged (T77e
// acceptance).
func TestCreditBlockWorklist(t *testing.T) {
	e := setup(t)
	e.usd(t)
	first, second := e.buyer(t, "BP70000060", "100.00"), e.buyer(t, "BP70000061", "100.00")
	over := e.item(line{quantity: "20", code: "A1"}) // 238.00 with 19% tax, over each limit
	a := e.confirmedAt(t, noonIn(2), first, over)
	b := e.confirmedAt(t, noonIn(4), second, over)
	usdLine := e.item(line{quantity: "20", code: "A1", currency: "USD"})
	c := e.confirmedIn(t, noonIn(7), e.drafted(t, first, "USD", usdLine)) // 238.00 USD is 190.40 EUR at 0.80
	released := e.confirmedAt(t, noonIn(3), second, over)
	e.Must(200, "POST", "/v1/sales-orders/"+released+":releaseCreditBlock", "", `"2"`)
	cancelled := e.confirmedAt(t, noonIn(3), second, over)
	e.Must(200, "POST", "/v1/sales-orders/"+cancelled+":cancel", `{"reason": "Duplicate"}`, `"2"`)
	e.confirmedAt(t, noonIn(3), e.buyer(t, "BP70000062", ""), over) // a customer without a limit is never blocked
	read := noonIn(9)
	t.Run("the longest blocked first", func(t *testing.T) {
		w := e.worklist(t, read, gen.GetCreditBlockWorklistParams{})
		want := strings.Join([]string{
			a + " 7 " + noonIn(2).Format(time.DateOnly) + " 238.00 EUR 238.00 EUR",
			b + " 5 " + noonIn(4).Format(time.DateOnly) + " 238.00 EUR 238.00 EUR",
			c + " 2 " + noonIn(7).Format(time.DateOnly) + " 238.00 USD 190.40 EUR",
		}, "\n")
		if got := lines(w); got != want {
			t.Errorf("the worklist:\ngot  %s\nwant %s", got, want)
		}
		fields(t, map[string]any{"company_code": w.CompanyCode, "currency": w.Currency, "today": w.Today.Format(time.DateOnly), "time_zone": w.TimeZone},
			map[string]any{"company_code": "2000", "currency": "EUR", "today": read.Format(time.DateOnly), "time_zone": "America/Toronto"})
		it := w.Items[0]
		fields(t, map[string]any{"customer_number": it.CustomerNumber, "customer_name": it.CustomerName, "version": it.Version, "blocked_at": it.BlockedAt.UTC()},
			map[string]any{"customer_number": "BP70000060", "customer_name": "Customer BP70000060", "version": int32(2), "blocked_at": noonIn(2)})
		if _, ok := w.NextPageToken.Get(); ok {
			t.Errorf("next_page_token: got %v, want none on the only page", w.NextPageToken)
		}
	})
	t.Run("on the day it was blocked, 0 days old", func(t *testing.T) {
		w := e.worklist(t, noonIn(7).Add(11*time.Hour), gen.GetCreditBlockWorklistParams{CustomerID: gen.NewOptUUID(first)})
		if n := len(w.Items); n != 2 || w.Items[1].AgeDays != 0 || w.Items[0].AgeDays != 5 {
			t.Errorf("the first customer's orders at 23:00 of the last one's day: got %s, want ages 5 and 0", lines(w))
		}
	})
	t.Run("a block dated after the read is 0 days old", func(t *testing.T) {
		w := e.worklist(t, noonIn(1), gen.GetCreditBlockWorklistParams{CustomerID: gen.NewOptUUID(second)})
		if n := len(w.Items); n != 1 || w.Items[0].AgeDays != 0 {
			t.Errorf("ages a day before the block: got %s, want one order 0 days old", lines(w))
		}
	})
	t.Run("filtered by customer", func(t *testing.T) {
		w := e.worklist(t, read, gen.GetCreditBlockWorklistParams{CustomerID: gen.NewOptUUID(first)})
		var ids []string
		for _, it := range w.Items {
			ids = append(ids, it.SalesOrderID.String())
		}
		if got := strings.Join(ids, " "); got != a+" "+c {
			t.Errorf("the first customer's blocked orders: got %s, want %s %s", got, a, c)
		}
	})
	t.Run("paged in the worklist's order", func(t *testing.T) {
		page := e.worklist(t, read, gen.GetCreditBlockWorklistParams{PageSize: gen.NewOptInt32(2)})
		token, ok := page.NextPageToken.Get()
		if len(page.Items) != 2 || !ok {
			t.Fatalf("the first page: got %d orders and token %v, want 2 and a token", len(page.Items), ok)
		}
		rest := e.worklist(t, read, gen.GetCreditBlockWorklistParams{PageSize: gen.NewOptInt32(2), PageToken: gen.NewOptString(token)})
		if len(rest.Items) != 1 || rest.Items[0].SalesOrderID.String() != c {
			t.Errorf("the second page: got %s, want %s alone", lines(rest), c)
		}
		path := "/v1/credit-block-worklist?legal_entity_id=" + e.DE.String() + "&customer_id=" + first.String() + "&page_token=" + token
		e.In(t).Problem(400, "request.invalid_page_token", "GET", path, "", "")
	})
	t.Run("the latest blocked first", func(t *testing.T) {
		w := e.worklist(t, read, gen.GetCreditBlockWorklistParams{OrderBy: gen.NewOptString("blocked_at desc")})
		if len(w.Items) != 3 || w.Items[0].SalesOrderID.String() != c || w.Items[2].SalesOrderID.String() != a {
			t.Errorf("the worklist, latest first: got %s, want %s first and %s last", lines(w), c, a)
		}
	})
	t.Run("through the API", func(t *testing.T) {
		got, _ := e.In(t).Must(200, "GET", "/v1/credit-block-worklist?legal_entity_id="+e.DE.String()+"&customer_id="+second.String(), "", "")
		row := items(t, got)
		if len(row) != 1 || row[0]["sales_order_id"] != b || amount(t, row[0], "company_gross_amount") != "238.00 EUR" {
			t.Errorf("the second customer's worklist: got %v, want %s at 238.00 EUR", row, b)
		}
	})
	t.Run("another company's worklist is not found", func(t *testing.T) {
		e.As(e.Reader(t, "US sales", e.US)).In(t).Problem(404, "request.not_found", "GET", "/v1/credit-block-worklist?legal_entity_id="+e.DE.String(), "", "")
		e.In(t).Problem(404, "request.not_found", "GET", "/v1/credit-block-worklist?legal_entity_id="+uuid.NewString(), "", "")
	})
	t.Run("without the permission to read orders", func(t *testing.T) {
		pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = 'sales.order.read'`, e.Tenant.ID)
		e.In(t).Problem(403, "identity.permission_missing", "GET", "/v1/credit-block-worklist?legal_entity_id="+e.DE.String(), "", "")
	})
}

// TestCreditBlockWorklistRecords: an order blocked again by a change
// after its release is on the worklist from the change, at the value
// after it; one a server of the previous version blocked (no record of
// its value) is on it without its amounts (T77e acceptance).
func TestCreditBlockWorklistRecords(t *testing.T) {
	e := setup(t)
	customer := e.buyer(t, "BP70000070", "100.00")
	again := e.confirmedAt(t, noonIn(1), customer, e.item(line{quantity: "20", code: "A1"}))
	e.Must(200, "POST", "/v1/sales-orders/"+again+":releaseCreditBlock", "", `"2"`)
	if err := e.committed(t, func(ctx context.Context) error {
		q := "30"
		_, err := endpoints(t, noonIn(3)).ChangeOrder(ctx, uuid.MustParse(again), etag.IfMatch(`"3"`),
			sales.OrderChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 1, Quantity: &q, Unit: new("EA")}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	old := e.drafted(t, customer, "EUR", e.item(line{quantity: "20", code: "A1"}))
	pgtest.Exec(t, `UPDATE sales.sales_order SET status = 'confirmed', credit_block = 'blocked', version = version + 1 WHERE id = $1`, old)
	var dated time.Time // the transaction's time, which the database gave it
	pgtest.Scan(t, `SELECT credit_blocked_at FROM sales.sales_order WHERE id = $1`, []any{old}, &dated)
	read := noonIn(5)
	w := e.worklist(t, read, gen.GetCreditBlockWorklistParams{})
	zone, err := time.LoadLocation(w.TimeZone)
	if err != nil {
		t.Fatal(err)
	}
	day := clock.DayIn(dated, zone)
	got := lines(w)
	// The change raised 238.00 to 357.00; the order written without a
	// record is dated by its transaction, before the change's day.
	want := strings.Join([]string{
		fmt.Sprintf("%s %d %s - -", old, int(read.Truncate(24*time.Hour).Sub(day).Hours()/24), day.Format(time.DateOnly)),
		again + " 2 " + noonIn(3).Format(time.DateOnly) + " 357.00 EUR 357.00 EUR",
	}, "\n")
	if got != want {
		t.Errorf("the worklist:\ngot  %s\nwant %s", got, want)
	}
}

// TestCreditBlockRejected: a credit manager rejects a blocked order with
// a reason, at the version read, once: it is cancelled with its block
// rejected, naming who rejected it and when, leaves the worklist, and the
// exposure is as it was; audited and published; a retry answers the
// rejected order (T77f acceptance).
func TestCreditBlockRejected(t *testing.T) {
	e := setup(t)
	customer := e.buyer(t, "BP70000080", "100.00")
	order := e.placed(t, customer, e.item(line{quantity: "20", code: "A1"}))
	id := order["id"].(string)
	path := "/v1/sales-orders/" + id + ":rejectCreditBlock"
	before := e.exposed(t, customer)
	t.Run("the rejection takes the caller's version and a reason", func(t *testing.T) {
		e.In(t).Problem(428, "request.precondition_required", "POST", path, `{"reason": "Not paid"}`, "")
		e.In(t).Problem(412, "request.version_mismatch", "POST", path, `{"reason": "Not paid"}`, `"7"`)
		e.In(t).Problem(422, "request.validation_failed", "POST", path, `{"reason": " "}`, `"2"`)
	})
	req := apitest.Req{Method: "POST", Path: path, Body: `{"reason": "Two invoices unpaid for 90 days"}`, Tenant: e.Tenant.ID, As: e.Tenant.Human,
		Key: apitest.NewKey(), IfMatch: `"2"`}
	first, second := e.API.Do(req), e.API.Do(req)
	for i, rec := range []*httptest.ResponseRecorder{first, second} {
		if rec.Code != 200 {
			t.Fatalf("status of call %d: got %d, want 200: %s", i+1, rec.Code, rec.Body)
		}
	}
	got := apitest.JSON(t, first)
	t.Run("cancelled with its block rejected", func(t *testing.T) {
		fields(t, got, map[string]any{"status": "cancelled", "credit_block": "rejected", "version": float64(3),
			"cancellation_reason": "Two invoices unpaid for 90 days", "cancelled_by": e.Tenant.Human.ID.String()})
		if _, ok := got["cancelled_by_name"].(string); !ok {
			t.Errorf("cancelled_by_name: got %v, want the rejecting person's name", got["cancelled_by_name"])
		}
		if tag := first.Header().Get("ETag"); tag != `"3"` {
			t.Errorf("ETag: got %s, want \"3\"", tag)
		}
		if mustJSON(t, got) != mustJSON(t, apitest.JSON(t, second)) || second.Header().Get("Idempotent-Replayed") != "true" {
			t.Errorf("replay: got %s, want the first answer, replayed", second.Body)
		}
	})
	t.Run("audited and published once with the final state", func(t *testing.T) {
		if n := e.audits(t, "sales.sales_order.reject_credit_block", id); n != 1 {
			t.Errorf("audit records of the rejection: got %d, want 1", n)
		}
		changed := e.events(t, "sales_order_changed", "sales_order_id", id)
		last := changed[len(changed)-1]
		fields(t, last, map[string]any{"status": "cancelled", "status_before": "confirmed", "credit_block": "rejected", "version": float64(3)})
		apitest.NeverPublished(t, e.Tenant, "sales", "Customer BP70000080")
	})
	t.Run("the exposure is as it was", func(t *testing.T) {
		if x := e.exposed(t, customer); x != before || x != "0.00 EUR + 0 order(s) 0.00 EUR = 0.00 EUR, within true" {
			t.Errorf("exposure: got %s, want %s, nothing ordered", x, before)
		}
	})
	t.Run("off the worklist", func(t *testing.T) {
		if w := e.worklist(t, noonIn(0), gen.GetCreditBlockWorklistParams{CustomerID: gen.NewOptUUID(customer)}); len(w.Items) != 0 {
			t.Errorf("the customer's worklist: got %s, want none", lines(w))
		}
	})
	t.Run("rejected once", func(t *testing.T) {
		e.In(t).Problem(409, "sales.invalid_status", "POST", path, `{"reason": "Again"}`, `"3"`)
	})
}

// TestCreditBlockRejectionRefused: only a confirmed order blocked for
// credit is rejected, by a person holding the release's permission, of a
// company they may act in; an order blocked again after something of it
// was delivered keeps what was delivered and is refused as its
// cancellation is (T77f).
func TestCreditBlockRejectionRefused(t *testing.T) {
	e := setup(t)
	customer := e.buyer(t, "BP70000090", "100.00")
	reject := func(id string) string { return "/v1/sales-orders/" + id + ":rejectCreditBlock" }
	const reason = `{"reason": "Not paid"}`
	t.Run("an order without a block", func(t *testing.T) {
		free := e.placed(t, e.buyer(t, "BP70000091", ""), e.item(line{}))["id"].(string)
		e.In(t).Problem(409, "sales.order_not_credit_blocked", "POST", reject(free), reason, `"2"`)
	})
	t.Run("a draft", func(t *testing.T) {
		e.In(t).Problem(409, "sales.order_not_credit_blocked", "POST", reject(e.drafted(t, customer, "EUR", e.item(line{}))), reason, `"1"`)
	})
	t.Run("a released order", func(t *testing.T) {
		id := e.placed(t, customer, e.item(line{quantity: "20", code: "A1"}))["id"].(string)
		e.Must(200, "POST", "/v1/sales-orders/"+id+":releaseCreditBlock", "", `"2"`)
		e.In(t).Problem(409, "sales.order_not_credit_blocked", "POST", reject(id), reason, `"3"`)
	})
	t.Run("a blocked order cancelled keeps its block and is not rejected", func(t *testing.T) {
		id := e.placed(t, customer, e.item(line{quantity: "20", code: "A1"}))["id"].(string)
		got, _ := e.In(t).Must(200, "POST", "/v1/sales-orders/"+id+":cancel", reason, `"2"`)
		fields(t, got, map[string]any{"status": "cancelled", "credit_block": "blocked"})
		e.In(t).Problem(409, "sales.invalid_status", "POST", reject(id), reason, `"3"`)
	})
	t.Run("blocked again after a delivery", func(t *testing.T) {
		buyer := e.buyer(t, "BP70000092", "200.00")
		order := e.placed(t, buyer, e.item(line{quantity: "10", code: "A1"})) // 119.00
		id := order["id"].(string)
		e.In(t).Must(201, "POST", deliveries(id), delivered(order["order_date"].(string), "1 5 EA"), "")
		changed, _ := e.In(t).Must(200, "POST", "/v1/sales-orders/"+id+":change", `{"items": [{"item_no": 1, "quantity": {"value": "20", "unit": "EA"}}]}`, `"3"`)
		if changed["credit_block"] != "blocked" {
			t.Fatalf("credit_block after the increase: got %v, want blocked: 238.00 against 200.00", changed["credit_block"])
		}
		e.In(t).Problem(409, "sales.order_delivered", "POST", reject(id), reason, `"4"`)
		if d := e.quantities(t, id, "delivered_quantity"); d != "5 EA" {
			t.Errorf("delivered: got %s, want 5 EA kept", d)
		}
	})
	blocked := func() string { return e.placed(t, customer, e.item(line{quantity: "20", code: "A1"}))["id"].(string) }
	t.Run("an unknown order", func(t *testing.T) {
		e.In(t).Problem(404, "request.not_found", "POST", reject(uuid.NewString()), reason, `"1"`)
	})
	t.Run("another company's order", func(t *testing.T) {
		e.As(e.Reader(t, "US sales", e.US)).In(t).Problem(404, "request.not_found", "POST", reject(blocked()), reason, `"2"`)
	})
	t.Run("without the permission to release", func(t *testing.T) {
		id := blocked()
		pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = 'sales.order.credit_release'`, e.Tenant.ID)
		e.In(t).Problem(403, "identity.permission_missing", "POST", reject(id), reason, `"2"`)
	})
}
