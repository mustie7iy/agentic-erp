package sales_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// refundSetup is setup with company 2000's customer_refund number range
// (RF) and the permission to request refunds (V306).
func refundSetup(t *testing.T) env {
	t.Helper()
	e := setupWith(t, func(doc *config.Config) {
		outputCodes(doc)
		for i, y := range fixture.Years() {
			first := int64(1 + i*100000) // a range may not repeat another year's numbers
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: receivables.RefundNumberRange, FiscalYear: y,
				Prefix: "RF", First: first, Last: first + 99999})
		}
	})
	e.Tenant.Grant(t, "receivables.refund.request", e.Tenant.Human)
	return e
}

// postedRequest is a goodwill credit memo request of 20.00 on a posted
// billing document, approved and posted: at version 3.
func (e env) postedRequest(t *testing.T) map[string]any {
	t.Helper()
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	id := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 20.00"))["id"].(string)
	posted, _ := e.Must(200, "POST", creditPosting(id), "", `"2"`)
	return posted
}

// TestCreditMemoRequestRefund (V306 acceptance): a posted credit memo
// request's credit is paid out at the request's version: the refund
// names the request's credit memo, takes its number as the reference and
// holds its credit; the request is unchanged; a second payout is refused
// by the hold; an approved request, a stale version, an agent and an
// unknown request are refused.
func TestCreditMemoRequestRefund(t *testing.T) {
	e := refundSetup(t)
	posted := e.postedRequest(t)
	id, memo := posted["id"].(string), posted["customer_invoice_id"].(string)
	path := creditRequests + "/" + id + ":refund"
	e.Problem(412, "request.version_mismatch", "POST", path, `{}`, `"2"`)
	got, _ := e.Must(201, "POST", path, `{}`, `"3"`)
	fields(t, got, map[string]any{"status": "requested", "customer_invoice_id": memo, "customer_invoice_number": posted["customer_invoice_number"],
		"reference": posted["customer_invoice_number"]})
	if a := amount(t, got, "amount"); a != "23.80 EUR" {
		t.Errorf("the refund's amount: got %s, want the memo's gross, 23.80 EUR", a)
	}
	read, _ := e.Must(200, "GET", creditRequests+"/"+id, "", "")
	fields(t, read, map[string]any{"status": "posted", "version": float64(3)})
	e.Problem(409, "ledger.item_reserved", "POST", path, `{}`, `"3"`)
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	approved := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 5.00"))
	e.Problem(409, "sales.invalid_status", "POST", creditRequests+"/"+approved["id"].(string)+":refund", `{}`, `"2"`)
	e.Problem(404, "request.not_found", "POST", creditRequests+"/"+uuid.NewString()+":refund", `{}`, `"1"`)
	e.As(e.Tenant.Agent).Problem(403, "identity.agent_not_allowed", "POST", path, `{}`, `"3"`)
}

// TestCreditMemoRequestRefundFailures: every database failure of paying a
// request's credit out is an error, never a partial change.
func TestCreditMemoRequestRefundFailures(t *testing.T) {
	e := refundSetup(t)
	posted := e.postedRequest(t)
	h := endpoints(t, time.Now())
	call := func(ctx context.Context) error {
		_, err := h.RefundCreditMemoRequest(ctx, &gen.CustomerCreditMemoRefund{}, gen.RefundCreditMemoRequestParams{ID: uuid.MustParse(posted["id"].(string)),
			IfMatch: `"3"`})
		return err
	}
	if err := call(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "refund", call)
}
