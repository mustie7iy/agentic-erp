package payments_test

import (
	"context"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
)

// The input tax of a non-resident simplified registration recorded after
// a down payment request named a tax code (ADR-0088 §3): no run claims it
// without a person's review, which a request has no hold for.

const reviewRequired = "input_tax_review_required 119.00"

// TestUnreviewedRequestLeftOut: a proposed run that pays the request is
// refused at release once the supplier holds the registration, and the
// next proposal leaves the request out, naming no tax code, and pays one
// without tax; the request stays open until it is cancelled, and is paid
// once requested again without a tax code.
func TestUnreviewedRequestLeftOut(t *testing.T) {
	e := downPaymentSetup(t)
	e.bankAccount(t, e.Supplier, "DE89370400440532013000", "Supplier", "2026-01-01", "", "create")
	taxed := e.request(t, e.Supplier, "119.00", "2026-03-15", `, "tax_code": "V1"`)
	e.request(t, e.Supplier, "50.00", "2026-03-15", "")
	run := e.run(t, "2026-03-31", "2026-03-31")
	apitest.TaxIdentifier(t, e.Tenant.ID, e.Supplier, e.Tenant.Human.ID, "CA_GST_HST", "123456789RT9999")
	_, tag := e.Must(200, "GET", "/v1/payment-runs/"+id(run), "", "")
	e.As(e.Approver).Problem(409, "payments.proposal_outdated", "POST", "/v1/payment-runs/"+id(run)+":release", "", tag)
	e.decide(t, 200, run, "reject", `{"reason": "Input tax to review"}`)

	next := e.run(t, "2026-04-01", "2026-04-01")
	if got := e.exclusions(t, next); len(got) != 1 || got["request "+id(taxed)] != reviewRequired {
		t.Errorf("exclusions: got %v, want the taxed request with %s", got, reviewRequired)
	}
	page, _ := e.Must(200, "GET", "/v1/payment-runs/"+id(next)+"/exclusions", "", "")
	if code, named := page["items"].([]any)[0].(map[string]any)["tax_code"]; named {
		t.Errorf("the exclusion's tax code: got %v, want none", code)
	}
	if pays := e.payments(t, next); len(pays) != 1 {
		t.Errorf("payments: got %d, want the request without tax alone", len(pays))
	}
	if got, _ := e.Must(200, "GET", "/v1/down-payment-requests/"+id(taxed), "", ""); got["status"] != "open" {
		t.Errorf("the request left out: got %v, want open", got["status"])
	}

	// Its way out: requested again without a tax code, it is paid.
	_, tag = e.Must(200, "GET", "/v1/down-payment-requests/"+id(taxed), "", "")
	e.Must(200, "POST", "/v1/down-payment-requests/"+id(taxed)+":cancel", `{"reason": "Requested again without tax"}`, tag)
	e.request(t, e.Supplier, "119.00", "2026-03-15", "")
	last := e.run(t, "2026-04-02", "2026-04-02")
	if left, pays := e.exclusions(t, last), e.payments(t, last); len(left) != 0 || len(pays) != 1 {
		t.Errorf("requested again without a tax code: got exclusions %v and %d payments, want none and one", left, len(pays))
	}
}

// TestResumedReleaseDropsAnUnreviewedRequest: a release stopped with a
// payment posted is resumed after the supplier of a taxed request it pays
// got the registration: the down payment is dropped with the reason and
// the release finishes with what posted.
func TestResumedReleaseDropsAnUnreviewedRequest(t *testing.T) {
	e := downPaymentSetup(t)
	h := endpoints(e.connector)
	e.bankAccount(t, e.Supplier, "DE89370400440532013000", "Supplier", "2026-01-01", "", "create")
	e.bankAccount(t, e.Vendor, "DE02120300000000202051", "Vendor", "2026-01-01", "", "create")
	e.invoice(t, e.Supplier, "INV-A", "100.00", "2026-03-01")
	taxed := e.request(t, e.Vendor, "119.00", "2026-03-15", `, "tax_code": "V1"`)
	run := e.run(t, "2026-03-31", "2026-03-31")
	e.decide(t, 202, run, "release", "")
	e.postOneAndFail(t, h, run, e.paymentOf(t, run, e.Supplier))
	apitest.TaxIdentifier(t, e.Tenant.ID, e.Vendor, e.Tenant.Human.ID, "CA_QST", "NR12345678")
	apitest.EveryFailure(t, e.Tenant, e.Approver, "resumed release", func(ctx context.Context) error {
		_, err := h.StartRelease(ctx, uuidOf(id(run)), func(int32) error { return nil }, "")
		return err
	})
	e.resumed(t, run)
	if got := e.exclusions(t, run); len(got) != 1 || got["request "+id(taxed)] != reviewRequired {
		t.Errorf("exclusions: got %v, want the request with %s", got, reviewRequired)
	}
	if dropped := events(t, e.Tenant, "payment_excluded"); len(dropped) != 1 || dropped[0]["reason_code"] != "input_tax_review_required" {
		t.Errorf("payment_excluded events: got %v, want one with input_tax_review_required", dropped)
	}
}
