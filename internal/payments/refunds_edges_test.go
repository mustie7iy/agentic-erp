package payments_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/payments"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// reverseUnder reverses a customer's credit a refund holds, as data that
// drifted from the reservation would: the reservation is ended in the
// database first, since the ledger refuses to reverse a held item. It is
// how a refund's item can no longer be paid when a run reaches it.
func (e env) reverseUnder(t *testing.T, entry string) {
	t.Helper()
	pgtest.Exec(t, `UPDATE ledger.item_reservation SET released_at = now(), released_by = $2 WHERE journal_entry_id = $1 AND released_at IS NULL`,
		uuidOf(entry), e.Tenant.Human.ID)
	_, tag := e.Must(200, "GET", "/v1/journal-entries/"+entry, "", "")
	e.Must(200, "POST", "/v1/journal-entries/"+entry+":reverse", `{}`, tag)
}

// TestRefundsLeftOut: a refund with an item posted after the run date waits
// for a later run, neither paid nor excluded; one whose item was reversed is
// left out with item_reversed; a run without a house bank in a company
// that ranks no method leaves a refund out with no_house_bank; a proposed
// run whose refund's customer was blocked since is refused at release,
// naming the customer and its refund.
func TestRefundsLeftOut(t *testing.T) {
	e := refundSetup(t)
	e.bankAccount(t, e.Supplier, "DE75512108001245126199", "Supplier", "2026-01-01", "", "create")
	e.invoice(t, e.Supplier, "INV-1", "500.00", "2026-03-01")
	c := e.customer(t, "BP80000006")
	e.bankAccount(t, c, "DE89370400440532013000", "Customer Six", "2026-01-01", "", "create")
	laterItem, _ := e.customerCreditOn(t, c, "12.00", "2026-04-10")
	later := e.requestRefund(t, c, "", laterItem)
	gone, entry := e.customerCreditOn(t, c, "8.00", "2026-03-01")
	reversed := e.requestRefund(t, c, "", gone)
	e.reverseUnder(t, entry)

	run := e.run(t, "2026-03-31", "2026-03-31")
	if pays := byKind(e.payments(t, run)); pays[c.String()+" refund"] != nil {
		t.Errorf("payments: got %v, want no refund paid", pays)
	}
	got := e.refundExclusions(t, run)
	if _, ok := got[later["document_number"].(string)]; ok {
		t.Errorf("the refund of a later item: got it excluded (%v), want it left for a later run", got)
	}
	if want := "item_reversed 8.00"; got[reversed["document_number"].(string)] != want {
		t.Errorf("the refund of a reversed item: got %q, want %q", got[reversed["document_number"].(string)], want)
	}
	e.decide(t, 200, run, "reject", `{"reason": "Next"}`)

	byMethod := e.runByMethod(t)
	if got := e.refundExclusions(t, byMethod); got[later["document_number"].(string)] != "no_house_bank 12.00" {
		t.Errorf("a run by method without a ranked method: got %v, want the refund left out with no_house_bank", got)
	}
	e.decide(t, 200, byMethod, "reject", `{"reason": "No method"}`)

	d := e.customer(t, "BP80000007")
	e.bankAccount(t, d, "DE02120300000000202051", "Customer Seven", "2026-01-01", "", "create")
	e.requestRefund(t, d, "", e.customerCredit(t, d, "9.00"))
	proposed := e.run(t, "2026-03-31", "2026-03-31")
	pgtest.Exec(t, `UPDATE partner.customer_company SET is_posting_blocked = true, version = version + 1 WHERE partner_id = $1`, d)
	_, tag := e.Must(200, "GET", "/v1/payment-runs/"+id(proposed), "", "")
	refused := e.As(e.Approver).Problem(409, "payments.proposal_outdated", "POST", "/v1/payment-runs/"+id(proposed)+":release", "", tag)
	if detail, _ := refused["detail"].(string); !strings.HasPrefix(detail, "Customer ") || !strings.Contains(detail, "refund") {
		t.Errorf("refusal: got %q, want it to name the customer and its refund", detail)
	}
}

// TestRefundDroppedAtRelease: a refund's payment whose item was reversed
// after the release started is dropped when the release reaches it: the
// refund is excluded with item_reversed and named in PaymentExcluded, stays
// requested, and the run releases its other payment. A resumed release
// drops a refund's payment whose customer was blocked since, likewise.
func TestRefundDroppedAtRelease(t *testing.T) {
	e := refundSetup(t)
	e.bankAccount(t, e.Supplier, "DE75512108001245126199", "Supplier", "2026-01-01", "", "create")
	e.invoice(t, e.Supplier, "INV-1", "500.00", "2026-03-01")
	c := e.customer(t, "BP80000008")
	e.bankAccount(t, c, "DE89370400440532013000", "Customer Eight", "2026-01-01", "", "create")
	item, entry := e.customerCreditOn(t, c, "20.00", "2026-03-01")
	refund := e.requestRefund(t, c, "", item)
	run := e.run(t, "2026-03-31", "2026-03-31")
	e.decide(t, 202, run, "release", "")
	e.reverseUnder(t, entry)
	if _, err := e.releaser(t).RunOnce(context.Background()); err != nil {
		t.Fatalf("release worker: %v", err)
	}
	got, _ := e.Must(200, "GET", "/v1/payment-runs/"+id(run), "", "")
	if got["status"] != "released" {
		t.Fatalf("run: got %v, want released", got["status"])
	}
	if ex := e.refundExclusions(t, run)[refund["document_number"].(string)]; ex != "item_reversed 20.00" {
		t.Errorf("the refund's exclusion: got %q, want item_reversed 20.00", ex)
	}
	named := false
	for _, ev := range events(t, e.Tenant, "payment_excluded") {
		named = named || ev["customer_refund_number"] == refund["document_number"]
	}
	if !named {
		t.Error("PaymentExcluded: got no event naming the refund, want one")
	}
	if still, _ := e.Must(200, "GET", "/v1/customer-refunds/"+id(refund), "", ""); still["status"] != "requested" {
		t.Errorf("the refund dropped: got %v, want requested", still["status"])
	}

	d := e.customer(t, "BP80000009")
	e.bankAccount(t, d, "DE02120300000000202051", "Customer Nine", "2026-01-01", "", "create")
	blocked := e.requestRefund(t, d, "", e.customerCredit(t, d, "6.00"))
	e.invoice(t, e.Supplier, "INV-2", "50.00", "2026-03-01")
	resumed := e.run(t, "2026-03-31", "2026-03-31")
	supplierPay := uuidOf(id(byKind(e.payments(t, resumed))[e.Supplier.String()+" items"]))
	e.decide(t, 202, resumed, "release", "")
	h := endpoints(e.connector)
	if err := apitest.Committed(t, e.Tenant, e.Approver, func(ctx context.Context) error {
		r, err := payments.GetRun(ctx, uuidOf(id(resumed)))
		if err != nil {
			return err
		}
		if _, err := h.PostPayment(ctx, r, supplierPay); err != nil {
			return err
		}
		_, err = h.FailRelease(ctx, r, problem.Unavailable("The bank file could not be stored.", 0))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	pgtest.Exec(t, `UPDATE partner.customer_company SET is_posting_blocked = true, version = version + 1 WHERE partner_id = $1`, d)
	e.decide(t, 202, resumed, "release", "")
	if _, err := e.releaser(t).RunOnce(context.Background()); err != nil {
		t.Fatalf("release worker: %v", err)
	}
	if ex := e.refundExclusions(t, resumed)[blocked["document_number"].(string)]; ex != "customer_blocked 6.00" {
		t.Errorf("the resumed release's refund: got %q, want customer_blocked 6.00", ex)
	}
}

// TestRefundDatabaseFailures fails each database statement in turn of the
// steps that pay refunds: a proposal with refunds, one paid and one left
// out, the run a refund is in, the payments and exclusions naming refunds,
// a refund payment's posting, the release of a run with a refund and its
// finish, which writes the refund's remittance to the bank file.
func TestRefundDatabaseFailures(t *testing.T) {
	e := refundSetup(t)
	workLeftovers(t)
	h := endpoints(e.connector)
	h.Objects = e.objects
	paid := e.customer(t, "BP80000010")
	e.bankAccount(t, paid, "DE89370400440532013000", "Customer Ten", "2026-01-01", "", "create")
	e.requestRefund(t, paid, "", e.customerCredit(t, paid, "10.00"))
	finishing := e.run(t, "2026-03-31", "2026-03-31")
	e.decide(t, 202, finishing, "release", "")
	if err := apitest.Committed(t, e.Tenant, e.Approver, func(ctx context.Context) error {
		r, err := payments.GetRun(ctx, uuidOf(id(finishing)))
		if err != nil {
			return err
		}
		_, err = h.PostPayment(ctx, r, uuidOf(id(e.payments(t, finishing)[0].(map[string]any))))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	pending := e.requestRefund(t, paid, "", e.customerCredit(t, paid, "11.00"))
	releasing := e.run(t, "2026-04-01", "2026-04-01")
	e.decide(t, 202, releasing, "release", "")
	pay := uuidOf(id(e.payments(t, releasing)[0].(map[string]any)))
	e.requestRefund(t, paid, "", e.customerCredit(t, paid, "12.00"))
	unbanked := e.customer(t, "BP80000011")
	e.requestRefund(t, unbanked, "", e.customerCredit(t, unbanked, "13.00"))
	proposedRun := e.run(t, "2026-04-01", "2026-04-01")
	e.requestRefund(t, paid, "", e.customerCredit(t, paid, "14.00"))
	e.requestRefund(t, unbanked, "", e.customerCredit(t, unbanked, "15.00"))
	dropping := e.customer(t, "BP80000014")
	e.bankAccount(t, dropping, "DE02120300000000202051", "Customer Fourteen", "2026-01-01", "", "create")
	gone, entry := e.customerCreditOn(t, dropping, "16.00", "2026-03-01")
	e.requestRefund(t, dropping, "", gone)
	droppingRun := e.run(t, "2026-04-01", "2026-04-01")
	e.decide(t, 202, droppingRun, "release", "")
	dropPay := uuidOf(id(byKind(e.payments(t, droppingRun))[dropping.String()+" refund"]))
	e.reverseUnder(t, entry)
	queued := e.propose(t, "2026-04-02", "2026-04-02")
	var job payments.Job
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		tx, _ := reqctx.TxFrom(ctx)
		j, _, err := h.NextJob(ctx, tx)
		job = j
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if job.RunID.String() != queued["resource"].(string)[len("/v1/payment-runs/"):] {
		t.Fatalf("queued job: got run %s, want %s", job.RunID, queued["resource"])
	}
	for name, call := range map[string]func(ctx context.Context) error{
		"build with refunds": func(ctx context.Context) error { return h.Process(ctx, job) },
		"refund run of": func(ctx context.Context) error {
			_, _, err := payments.Reservations{}.RefundRunOf(ctx, e.DE, uuidOf(id(pending)))
			return err
		},
		"post a refund": func(ctx context.Context) error {
			r, err := payments.GetRun(ctx, uuidOf(id(releasing)))
			if err != nil {
				return err
			}
			_, err = h.PostPayment(ctx, r, pay)
			return err
		},
		"drop a refund at posting": func(ctx context.Context) error {
			r, err := payments.GetRun(ctx, uuidOf(id(droppingRun)))
			if err != nil {
				return err
			}
			_, err = h.PostPayment(ctx, r, dropPay)
			return err
		},
		"payments naming a refund": func(ctx context.Context) error {
			_, err := h.ListPayments(ctx, gen.ListPaymentsParams{ID: uuidOf(id(releasing))})
			return err
		},
		"exclusions naming a refund": func(ctx context.Context) error {
			_, err := h.ListPaymentExclusions(ctx, gen.ListPaymentExclusionsParams{ID: uuidOf(id(proposedRun))})
			return err
		},
		"release a run with a refund": func(ctx context.Context) error {
			_, err := h.StartRelease(ctx, uuidOf(id(proposedRun)), yes, "")
			return err
		},
		"finish with a refund": func(ctx context.Context) error {
			r, err := payments.GetRun(ctx, uuidOf(id(finishing)))
			if err != nil {
				return err
			}
			_, err = h.FinishRelease(ctx, r)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Approver, name, call)
		})
	}
}
