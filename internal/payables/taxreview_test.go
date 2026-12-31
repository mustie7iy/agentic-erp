package payables_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/payables"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// nonResident gives the supplier a GST/HST number of a non-resident
// simplified registration.
func (e env) nonResident(t *testing.T, supplier uuid.UUID) {
	t.Helper()
	apitest.TaxIdentifier(t, e.Tenant.ID, supplier, e.Tenant.Human.ID, "CA_GST_HST", "123456789RT9999")
}

// awaitsReview checks that the invoice is on hold for its input tax's
// review, its reason ending with what the release says.
func awaitsReview(t *testing.T, inv map[string]any, starts string) {
	t.Helper()
	want := starts + "Input tax review: the supplier's CA_GST_HST number is a non-resident simplified registration; release the invoice once a person has reviewed " +
		"whether its input tax may be claimed."
	if inv["status"] != "on_hold" || inv["hold_reason"] != want {
		t.Errorf("the invoice: got %v, %v; want on_hold, %s", inv["status"], inv["hold_reason"], want)
	}
}

// TestInputTaxReview (ADR-0088; product owner 2026-12-30): an invoice with
// tax of a supplier whose tax number is a non-resident simplified
// registration is created on hold and posts once a person has released it;
// a change of its tax drops the review.
func TestInputTaxReview(t *testing.T) {
	e := setup(t)
	e.nonResident(t, e.Supplier)
	inv, _ := e.Must(201, "POST", "/v1/supplier-invoices", e.invoice(e.Supplier, "NR-1", "119.00", "19.00", accountItem(e.expense, "100.00")), "")
	awaitsReview(t, inv, "")
	if held := events(t, e.Tenant, "invoice_held"); len(held) != 1 {
		t.Errorf("held events: got %d, want 1", len(held))
	}
	e.act(t, 200, id(inv), "release", `{"comment": "The tax may be claimed"}`)
	var by uuid.UUID
	if err := pgtest.Admin(t).QueryRow(context.Background(), `SELECT input_tax_reviewed_by FROM payables.supplier_invoice WHERE id = $1 AND input_tax_reviewed_at IS NOT NULL`,
		id(inv)).Scan(&by); err != nil || by != e.Tenant.Human.ID {
		t.Errorf("reviewed by: got %s (%v), want the person who released it", by, err)
	}
	e.Must(200, "PATCH", "/v1/supplier-invoices/"+id(inv), `{"supplier_reference": "NR-1A"}`, e.tag(t, id(inv)))
	e.Must(200, "PATCH", "/v1/supplier-invoices/"+id(inv), `{"gross_amount": {"amount": "117.00", "currency": "EUR"}, "tax_amount": {"amount": "17.00", "currency": "EUR"}}`,
		e.tag(t, id(inv)))
	e.Problem(409, "payables.input_tax_review_required", "POST", "/v1/supplier-invoices/"+id(inv)+":post", `{"posting_date": "2026-03-21"}`, e.tag(t, id(inv)))
	e.Must(200, "PATCH", "/v1/supplier-invoices/"+id(inv), `{"gross_amount": {"amount": "119.00", "currency": "EUR"}, "tax_amount": {"amount": "19.00", "currency": "EUR"}}`,
		e.tag(t, id(inv)))
	awaitsReview(t, e.act(t, 200, id(inv), "hold", `{"reason": "Tax changed."}`), "Tax changed. ")
	e.act(t, 200, id(inv), "release", `{"comment": "Reviewed again"}`)
	if posted := e.act(t, 200, id(inv), "post", `{"posting_date": "2026-03-21"}`); posted["status"] != "posted" {
		t.Errorf("after the review: got %v, want posted", posted["status"])
	}
}

// TestInputTaxReviewNotAsked: a document without tax claims none and a
// credit memo reduces a claim, so neither waits for a review, nor does an
// invoice of a resident supplier; a hold for another reason says that
// reason alone.
func TestInputTaxReviewNotAsked(t *testing.T) {
	e := setup(t)
	apitest.TaxIdentifier(t, e.Tenant.ID, e.Vendor, e.Tenant.Human.ID, "CA_GST_HST", "123456789RT0001")
	e.nonResident(t, e.Supplier)
	credit := strings.Replace(e.invoice(e.Supplier, "NR-CM", "119.00", "19.00", accountItem(e.expense, "100.00")), `{`, `{"kind": "credit_memo", `, 1)
	for name, body := range map[string]string{
		"no tax":              e.invoice(e.Supplier, "NR-2", "100.00", "0.00", untaxedItem(e.expense, "100.00")),
		"a credit memo":       credit,
		"a resident supplier": e.invoice(e.Vendor, "R-1", "119.00", "19.00", accountItem(e.expense, "100.00")),
	} {
		t.Run(name, func(t *testing.T) {
			e := e.in(t)
			inv, _ := e.Must(201, "POST", "/v1/supplier-invoices", body, "")
			if inv["status"] != "parked" {
				t.Errorf("status: got %v (%v), want parked", inv["status"], inv["hold_reason"])
			}
			if held := e.act(t, 200, id(inv), "hold", `{"reason": "Later"}`); held["hold_reason"] != "Later" {
				t.Errorf("hold reason: got %v, want Later", held["hold_reason"])
			}
			e.act(t, 200, id(inv), "release", `{"comment": "Now"}`)
			e.act(t, 200, id(inv), "post", `{"posting_date": "2026-03-21"}`)
		})
	}
}

// TestInputTaxReviewOfTaxNotClaimed: tax that is wholly a cost (a BC PST,
// a blocked input tax) claims nothing, so its invoice is not held and
// posts; one code that recovers a part of its tax is enough to wait, and
// so is tax stated without a code.
func TestInputTaxReviewOfTaxNotClaimed(t *testing.T) {
	e := setup(t)
	inputCodes(t, e)
	e.nonResident(t, e.Supplier)
	for name, c := range map[string]struct{ body, status string }{
		"a cost":            {e.invoice(e.Supplier, "NC-1", "107.00", "7.00", coded(e, "100.00", "P7")), "parked"},
		"blocked":           {e.invoice(e.Supplier, "NC-2", "105.00", "5.00", coded(e, "100.00", "B0")), "parked"},
		"partly claimed":    {e.invoice(e.Supplier, "NC-3", "119.00", "19.00", coded(e, "100.00", "M5")), "on_hold"},
		"one of two":        {e.invoice(e.Supplier, "NC-4", "226.00", "26.00", coded(e, "100.00", "P7"), accountItem(e.expense, "100.00")), "on_hold"},
		"without a code":    {e.invoice(e.Supplier, "NC-5", "119.00", "19.00", untaxedItem(e.expense, "100.00")), "on_hold"},
		"a code on nothing": {e.invoice(e.Supplier, "NC-6", "105.00", "5.00", untaxedItem(e.expense, "100.00"), coded(e, "0.00", "P7")), "on_hold"},
	} {
		t.Run(name, func(t *testing.T) {
			e := e.in(t)
			inv, _ := e.Must(201, "POST", "/v1/supplier-invoices", c.body, "")
			if inv["status"] != c.status {
				t.Errorf("status: got %v (%v), want %s", inv["status"], inv["hold_reason"], c.status)
			}
			if c.status == "parked" {
				e.act(t, 200, id(inv), "post", `{"posting_date": "2026-03-21"}`)
			}
		})
	}
}

// TestInputTaxReviewByAPerson: an agent's release returns the invoice to
// parked and is no review, so it does not post; nor does an invoice whose
// supplier got the registration after it was entered, until a person holds
// and releases it.
func TestInputTaxReviewByAPerson(t *testing.T) {
	e := setup(t)
	inv, _ := e.Must(201, "POST", "/v1/supplier-invoices", e.invoice(e.Supplier, "NR-3", "119.00", "19.00", accountItem(e.expense, "100.00")), "")
	e.nonResident(t, e.Supplier)
	post := func() {
		t.Helper()
		e.Problem(409, "payables.input_tax_review_required", "POST", "/v1/supplier-invoices/"+id(inv)+":post", `{"posting_date": "2026-03-21"}`, e.tag(t, id(inv)))
	}
	post()
	e.act(t, 200, id(inv), "hold", `{"reason": "Its number changed."}`)
	e.Tenant.AllCompanies(t, e.Tenant.Agent)
	h := endpoints(nil)
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Agent, func(ctx context.Context) error {
		_, err := h.ReleaseInvoice(ctx, uuid.MustParse(id(inv)), etag.IfMatch("*"), "Agent")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	post()
	e.act(t, 200, id(inv), "hold", `{"reason": "For a person."}`)
	e.act(t, 200, id(inv), "release", `{"comment": "Reviewed"}`)
	e.act(t, 200, id(inv), "post", `{"posting_date": "2026-03-21"}`)
}

// TestInputTaxReviewOfAMatchedInvoice: an order's invoice stays on hold for
// the review when it matches, its decision review rather than an automatic
// posting, and is matched again after the release as any other.
func TestInputTaxReviewOfAMatchedInvoice(t *testing.T) {
	e := setup(t)
	e.nonResident(t, e.Supplier)
	po := e.order(t, e.Supplier, "PO-NR")
	e.receive(t, po, 1, "10")
	e.receive(t, po, 2, "5")
	inv := e.clean(t, po, "NR-4")
	awaitsReview(t, inv, "")
	decision := func() string {
		t.Helper()
		m := e.act(t, 200, id(inv), "match", "")
		return m["decision"].(map[string]any)["outcome"].(string)
	}
	if got := decision(); got != payables.DecisionReview {
		t.Errorf("the decision before the review: got %s, want %s", got, payables.DecisionReview)
	}
	e.act(t, 200, id(inv), "release", `{"comment": "Reviewed"}`)
	if got := decision(); got != payables.DecisionAutoPost {
		t.Errorf("the decision after the review: got %s, want %s", got, payables.DecisionAutoPost)
	}
	e.act(t, 200, id(inv), "post", "")
}

// TestInputTaxReviewOfADownPayment: a down payment request that claims the
// supplier's input tax is refused, one without a tax code is not.
func TestInputTaxReviewOfADownPayment(t *testing.T) {
	e := setup(t)
	e.nonResident(t, e.Supplier)
	e.Problem(409, "payables.input_tax_review_required", "POST", "/v1/down-payment-requests", e.downPayment(e.Supplier, "119.00", "EUR", `, "tax_code": "V1"`), "")
	e.Must(201, "POST", "/v1/down-payment-requests", e.downPayment(e.Supplier, "119.00", "EUR", ""), "")
}

// registrations is a partner context that does not answer whether a
// registration is a non-resident's.
type registrations struct{ partner.Payees }

func (registrations) NonResidentRegistration(context.Context, uuid.UUID) (string, error) {
	return "", errors.New("partner down")
}

// TestInputTaxReviewFailures calls what holds, releases, matches and posts
// an invoice waiting for the review with each statement failing in turn,
// and with the partner context not answering.
func TestInputTaxReviewFailures(t *testing.T) {
	e := setup(t)
	po := e.order(t, e.Supplier, "PO-NRF")
	e.receive(t, po, 1, "10")
	e.receive(t, po, 2, "5")
	parked := e.clean(t, po, "NR-5")
	po = e.order(t, e.Supplier, "PO-NRD")
	e.receive(t, po, 1, "10")
	e.receive(t, po, 2, "5")
	invoiced := e.posted(t, e.clean(t, po, "NR-8"))
	debit, _ := e.Must(201, "POST", "/v1/supplier-invoices", e.document("subsequent_debit", "NR-9", "5.95", "0.95",
		fmt.Sprintf(`, "purchase_order_id": %q, "reference_invoice_id": %q`, po, id(invoiced)), poItem(po, 1, "0", "EA", "5.00")), "")
	e.nonResident(t, e.Supplier)
	held, _ := e.Must(201, "POST", "/v1/supplier-invoices", e.invoice(e.Supplier, "NR-6", "119.00", "19.00", accountItem(e.expense, "100.00")), "")
	ids := func(m map[string]any) uuid.UUID { return uuid.MustParse(id(m)) }
	h, silent := endpoints(nil), endpoints(nil)
	silent.TaxNumbers = registrations{}
	for name, call := range map[string]func(ctx context.Context, h *payables.Endpoints) error{
		"hold": func(ctx context.Context, h *payables.Endpoints) error {
			_, err := h.HoldInvoice(ctx, ids(parked), etag.IfMatch("*"), "r")
			return err
		},
		"hold a debit at its invoice's tax date": func(ctx context.Context, h *payables.Endpoints) error {
			_, err := h.HoldInvoice(ctx, ids(debit), etag.IfMatch("*"), "r")
			return err
		},
		"match": func(ctx context.Context, h *payables.Endpoints) error {
			_, err := h.MatchInvoice(ctx, ids(parked), etag.IfMatch("*"))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, func(ctx context.Context) error { return call(ctx, h) })
			if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error { return call(ctx, silent) }); err == nil ||
				!strings.Contains(err.Error(), "partner down") {
				t.Errorf("the partner context failing: got %v, want its error", err)
			}
		})
	}
	t.Run("release", func(t *testing.T) {
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "release", func(ctx context.Context) error {
			_, err := h.ReleaseInvoice(ctx, ids(held), etag.IfMatch("*"), "r")
			return err
		})
	})
	t.Run("the partner context failing on entry", func(t *testing.T) {
		if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			_, err := silent.CreateInvoice(ctx, payables.Input{LegalEntityID: e.DE, SupplierID: e.Supplier, SupplierReference: "NR-7", InvoiceDate: date("2026-03-10"),
				Gross: payables.Amount{Value: "119.00", Currency: "EUR"}, Tax: payables.Amount{Value: "19.00", Currency: "EUR"}, Items: []payables.ItemInput{{AccountID: &e.expense,
					Quantity: "1", Unit: "EA", Amount: payables.Amount{Value: "100.00", Currency: "EUR"}, TaxCode: new("V1")}}}, "manual")
			return err
		}); err == nil || !strings.Contains(err.Error(), "partner down") {
			t.Errorf("got %v, want its error", err)
		}
	})
}

// TestInputTaxReviewKeptByAMatchHold: an invoice on hold for the review
// that is matched with issues is held for both, so a person's release is
// still the review.
func TestInputTaxReviewKeptByAMatchHold(t *testing.T) {
	e := setup(t)
	e.nonResident(t, e.Supplier)
	po := e.order(t, e.Supplier, "PO-NR-ISSUES") // nothing received
	inv := e.clean(t, po, "NR-ISSUES")
	awaitsReview(t, inv, "")
	e.act(t, 200, id(inv), "match", "")
	held, _ := e.Must(200, "GET", "/v1/supplier-invoices/"+id(inv), "", "")
	reason, _ := held["hold_reason"].(string)
	if held["status"] != "on_hold" || !strings.Contains(reason, "issue(s)") || !strings.Contains(reason, "Input tax review: ") {
		t.Errorf("matched with issues: got %v, %q, want on hold for the issues and the review", held["status"], reason)
	}
}
