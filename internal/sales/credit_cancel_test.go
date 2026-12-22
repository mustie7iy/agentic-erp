package sales_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// creditCancelling is the path that cancels the credit memo request.
func creditCancelling(id string) string { return creditRequests + "/" + id + ":cancel" }

// TestCreditMemoRequestCancelled (V307 acceptance): a posted request is
// cancelled once at its version: its credit memo is reversed on its own
// posting date with the reason, the request names the reversal and keeps
// its posting, the customer's open items are as before the credit, the
// billing item's credited amount no longer counts it and a new request
// may take its amount again; audited with the reason and published
// without it.
func TestCreditMemoRequestCancelled(t *testing.T) {
	e := setup(t)
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	before := e.openItems(t)
	id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 20.00"))["id"].(string)
	posted, _ := e.Must(200, "POST", creditPosting(id), "", `"2"`)
	rec := e.API.Do(apitest.Req{Method: "POST", Path: creditCancelling(id), Body: `{"reason": "Credited to the wrong customer"}`, Tenant: e.Tenant.ID,
		As: e.Tenant.Human, Key: apitest.NewKey(), IfMatch: `"3"`})
	if rec.Code != 200 {
		t.Fatalf("status: got %d, want 200: %s", rec.Code, rec.Body)
	}
	if tag := rec.Header().Get("ETag"); tag != `"4"` {
		t.Errorf("ETag: got %s, want \"4\"", tag)
	}
	got := apitest.JSON(t, rec)
	fields(t, got, map[string]any{"status": "cancelled", "version": float64(4), "cancellation_reason": "Credited to the wrong customer",
		"cancellation_date": posted["posting_date"], "posting_date": posted["posting_date"], "customer_invoice_id": posted["customer_invoice_id"],
		"journal_entry_id": posted["journal_entry_id"]})
	for _, f := range []string{"reversal_journal_entry_id", "reversal_journal_entry_year", "reversal_journal_entry_number"} {
		if got[f] == nil {
			t.Errorf("%s: got none, want the reversal's", f)
		}
	}
	memo := e.creditMemoOf(t, posted)
	fields(t, memo, map[string]any{"status": "reversed", "reversal_entry_id": got["reversal_journal_entry_id"], "reversal_reason": "Credited to the wrong customer"})
	t.Run("the reversal's entry", func(t *testing.T) {
		if lines := e.entryLines(t, got["reversal_journal_entry_id"]); lines != "120000 2380 - t; 400000 -2000 A1 f; 230000 -380 A1 f" {
			t.Errorf("the reversal's lines: got %s, want the credit memo's with the signs turned", lines)
		}
	})
	t.Run("the credit is taken back", func(t *testing.T) {
		if after := e.openItems(t); !slices.Equal(after, before) {
			t.Errorf("the customer's open items: got %v, want %v, as before the credit", after, before)
		}
		read, _ := e.In(t).Must(200, "GET", billings+"/"+doc, "", "")
		if c := amount(t, items(t, read)[0], "credited_amount"); c != "0.00 EUR" {
			t.Errorf("the billing item's credited amount: got %s, want 0.00 EUR", c)
		}
		e.In(t).Must(201, "POST", creditRequests, byAmount(doc, "Goodwill again", "1 30.00"), "")
	})
	t.Run("read back", func(t *testing.T) {
		read, _ := e.In(t).Must(200, "GET", creditRequests+"/"+id, "", "")
		if a, b := mustJSON(t, read), mustJSON(t, got); a != b {
			t.Errorf("read back: got %s, want %s", a, b)
		}
		list, _ := e.In(t).Must(200, "GET", creditRequests+"?status=cancelled&billing_document_id="+doc, "", "")
		if its := items(t, list); len(its) != 1 || its[0]["id"] != id {
			t.Errorf("the cancelled requests of the document: got %v, want the one", its)
		}
	})
	t.Run("audited and published", func(t *testing.T) {
		if n := e.audits(t, "sales.credit_memo_request.cancel", id); n != 1 {
			t.Errorf("audit records: got %d, want 1", n)
		}
		ev := e.events(t, "credit_memo_request_cancelled", "credit_memo_request_id", id)
		if len(ev) != 1 {
			t.Fatalf("CreditMemoRequestCancelled: got %d, want 1", len(ev))
		}
		fields(t, ev[0], map[string]any{"status": "cancelled", "status_before": "posted", "version": float64(4), "cancellation_date": posted["posting_date"],
			"customer_invoice_id": posted["customer_invoice_id"], "journal_entry_number": posted["journal_entry_number"],
			"reversal_journal_entry_id": got["reversal_journal_entry_id"], "reversal_journal_entry_number": got["reversal_journal_entry_number"]})
		if a := mustJSON(t, []any{ev[0]["net_amount"], ev[0]["tax_amount"], ev[0]["gross_amount"]}); a != `[{"amount":"20.00","currency":"EUR"},{"amount":"3.80","currency":"EUR"},{"amount":"23.80","currency":"EUR"}]` {
			t.Errorf("the event's amounts: got %s", a)
		}
		if _, ok := ev[0]["reason"]; ok {
			t.Error("the event carries the reason; want it on the request alone")
		}
		apitest.NeverPublished(t, e.Tenant, "sales", "Northwind Traders")
	})
	t.Run("cancelled once", func(t *testing.T) {
		e.In(t).Problem(412, "request.version_mismatch", "POST", creditCancelling(id), `{"reason": "Again"}`, `"3"`)
		e.In(t).Problem(409, "sales.invalid_status", "POST", creditCancelling(id), `{"reason": "Again"}`, `"4"`)
	})
}

// TestCreditMemoRequestCancelRefusals: only a posted request with a
// reason is cancelled, and the reversal's own rules refuse a credit held
// by a refund or a date it cannot post on, leading with the request (a
// cleared credit is the reversal's receivables.document_cleared, tested
// with it); each refusal leaves the request posted and its credit memo as
// it was.
func TestCreditMemoRequestCancelRefusals(t *testing.T) {
	e := refundSetup(t)
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	approved := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 5.00"))
	e.Problem(409, "sales.invalid_status", "POST", creditCancelling(approved["id"].(string)), `{"reason": "Not posted"}`, `"2"`)
	posted := e.postedRequest(t)
	id := posted["id"].(string)
	lead := "Credit memo request " + posted["document_number"].(string) + " cannot be cancelled: "
	t.Run("a reason of white space alone", func(t *testing.T) {
		got := e.In(t).Problem(422, "request.validation_failed", "POST", creditCancelling(id), `{"reason": "  "}`, `"3"`)
		if f := field(got); f != "reason" {
			t.Errorf("field: got %v, want reason", f)
		}
	})
	t.Run("a date before the credit memo posted", func(t *testing.T) {
		got := e.In(t).Problem(422, "receivables.reversal_before_posting", "POST", creditCancelling(id), `{"reason": "Wrong", "posting_date": "2026-01-02"}`, `"3"`)
		if d, _ := got["detail"].(string); !strings.HasPrefix(d, lead) {
			t.Errorf("detail: got %q, want it to lead with %q", d, lead)
		}
		if f := field(got); f != "posting_date" {
			t.Errorf("field: got %v, want posting_date", f)
		}
	})
	t.Run("a credit held by a refund", func(t *testing.T) {
		refund, _ := e.In(t).Must(201, "POST", creditRequests+"/"+id+":refund", `{}`, `"3"`)
		e.In(t).Problem(409, "ledger.item_reserved", "POST", creditCancelling(id), `{"reason": "Wrong"}`, `"3"`)
		e.In(t).Must(200, "POST", "/v1/customer-refunds/"+refund["id"].(string)+":cancel", `{"reason": "Not wanted"}`, `"1"`)
	})
	read, _ := e.Must(200, "GET", creditRequests+"/"+id, "", "")
	fields(t, read, map[string]any{"status": "posted", "version": float64(3), "cancellation_reason": nil})
	fields(t, e.creditMemoOf(t, posted), map[string]any{"status": "posted"})
	e.Problem(404, "request.not_found", "POST", creditCancelling(uuid.NewString()), `{"reason": "Wrong"}`, `"1"`)
	e.As(e.Tenant.Agent).Problem(403, "identity.agent_not_allowed", "POST", creditCancelling(id), `{"reason": "Wrong"}`, `"3"`)
	t.Run("without the permission to post", func(t *testing.T) {
		pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = 'sales.billing.post'`, e.Tenant.ID)
		e.In(t).Problem(403, "identity.permission_missing", "POST", creditCancelling(id), `{"reason": "Wrong"}`, `"3"`)
	})
}

// TestCreditMemoRequestCancelInClosedPeriod: a reversal on the credit
// memo's own posting date in a period no longer open is refused with the
// period's problem; a date in an open period cancels it.
func TestCreditMemoRequestCancelInClosedPeriod(t *testing.T) {
	e := setup(t)
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 5.00"))["id"].(string)
	e.Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
	pgtest.Exec(t, `UPDATE ledger.period_status SET status = 'closed', version = version + 1 WHERE tenant_id = $1 AND fiscal_year = 2026 AND period = 3`, e.Tenant.ID)
	e.Problem(409, "ledger.period_not_open", "POST", creditCancelling(id), `{"reason": "Wrong"}`, `"3"`)
	got, _ := e.Must(200, "POST", creditCancelling(id), `{"reason": "Wrong", "posting_date": "2026-04-01"}`, `"3"`)
	fields(t, got, map[string]any{"status": "cancelled", "cancellation_date": "2026-04-01", "posting_date": "2026-03-12"})
}

// TestCancelledCreditFreesItsDocument: a billing document a cancelled
// request names is cancelled as one a rejected request names is; the
// order item's credits and net revenue by segment show the credit on its
// posting date and its cancellation on its own.
func TestCancelledCreditFreesItsDocument(t *testing.T) {
	e := setup(t)
	order, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "2"})}, "1 2 EA")
	id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 5.00"))["id"].(string)
	posted, _ := e.Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
	e.Problem(409, "sales.billing_document_referenced", "POST", cancelBilling(doc), `{"reason": "Wrong"}`, `"2"`)
	cancelled, _ := e.Must(200, "POST", creditCancelling(id), `{"reason": "Wrong", "posting_date": "2026-04-01"}`, `"3"`)
	t.Run("the order item's credits", func(t *testing.T) {
		var got []string
		if err := e.inRequest(t, func(ctx context.Context) error {
			o, _, err := sales.Orders{}.Order(ctx, uuid.MustParse(order))
			for _, c := range o.Items[0].Credits {
				got = append(got, fmt.Sprintf("%s %d %s %s", c.PostingDate.Format(time.DateOnly), c.Net, c.InvoiceID, c.EntryID))
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		want := []string{fmt.Sprintf("2026-03-12 500 %s %s", posted["customer_invoice_id"], posted["journal_entry_id"]),
			fmt.Sprintf("2026-04-01 -500 %s %s", posted["customer_invoice_id"], cancelled["reversal_journal_entry_id"])}
		if !slices.Equal(got, want) {
			t.Errorf("credits: got %v, want %v", got, want)
		}
	})
	t.Run("net revenue by segment", func(t *testing.T) {
		for _, c := range []struct {
			name, from, to string
			want           int64
		}{{"in March", "2026-03-01", "2026-03-31", 500}, {"in April", "2026-04-01", "2026-04-30", -500}, {"both", "2026-03-01", "2026-04-30", 0}} {
			t.Run(c.name, func(t *testing.T) {
				if got := e.creditsBySegment(t, c.from, c.to); got != c.want {
					t.Errorf("credits: got %d, want %d", got, c.want)
				}
			})
		}
	})
	e.Must(200, "POST", cancelBilling(doc), `{"reason": "Wrong"}`, `"2"`)
}

// creditsBySegment adds up the credits of company 2000's segments from
// one day to another, both included.
func (e env) creditsBySegment(t *testing.T, from, to string) int64 {
	t.Helper()
	var sum int64
	if err := e.inRequest(t, func(ctx context.Context) error {
		segments, _, err := sales.Orders{}.Segments(ctx, sales.SegmentQuery{LegalEntityID: e.DE, From: instant(t, from+"T00:00:00Z"),
			To: instant(t, to+"T00:00:00Z"), Currency: "EUR"})
		for _, s := range segments {
			sum += int64(s.Credits)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return sum
}

// TestCreditMemoRequestCancelsRacing: two cancellations of one request at
// its version: one cancels it, the other waits on the request's row and
// then meets another version; one reversal is posted.
func TestCreditMemoRequestCancelsRacing(t *testing.T) {
	e := setup(t)
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 5.00"))["id"].(string)
	posted, _ := e.Must(200, "POST", creditPosting(id), "", `"2"`)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			codes[i] = e.API.Do(apitest.Req{Method: "POST", Path: creditCancelling(id), Body: `{"reason": "Wrong"}`, Tenant: e.Tenant.ID, As: e.Tenant.Human,
				Key: apitest.NewKey(), IfMatch: `"3"`}).Code
		})
	}
	wg.Wait()
	slices.Sort(codes)
	if !slices.Equal(codes, []int{200, 412}) {
		t.Errorf("statuses: got %v, want 200 and 412", codes)
	}
	var reversals int
	pgtest.Scan(t, `SELECT count(*) FROM ledger.journal_entry WHERE tenant_id = $1 AND reversal_of_id = $2`, []any{e.Tenant.ID, posted["journal_entry_id"]}, &reversals)
	if reversals != 1 {
		t.Errorf("reversals of the credit memo's entry: got %d, want 1", reversals)
	}
}

// TestCreditMemoRequestCancelFailures: every database failure of a
// cancellation is an error, never a partial change.
func TestCreditMemoRequestCancelFailures(t *testing.T) {
	e := setup(t)
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 5.00"))["id"].(string)
	e.Must(200, "POST", creditPosting(id), "", `"2"`)
	h := endpoints(t, time.Now())
	call := func(ctx context.Context) error {
		_, err := h.CancelCreditMemoRequest(ctx, &gen.CreditMemoRequestCancel{Reason: "Wrong"}, gen.CancelCreditMemoRequestParams{ID: uuid.MustParse(id), IfMatch: `"3"`})
		return err
	}
	if err := call(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "cancel", call)
}
