package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// mrpReschedRun is the stub's completed run whose hinge was planned with
// a push-out tolerance of 3 days and has three proposals: a purchase
// order's item to bring forward, a requisition to push out, and one of
// kinds the workspace does not know.
func mrpReschedRun(t *testing.T, x mrpStub, order, requisition uuid.UUID) string {
	t.Helper()
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	q := func(v string) gen.Quantity { return gen.Quantity{Value: v, Unit: "EA"} }
	return mrpRunJSON(t, x, x.run, "completed", func(r *gen.MrpRun) {
		r.Lines[0].PushOutToleranceDays = gen.NewOptInt32(3)
		r.Lines[0].Rescheduling = []gen.MrpRunReschedule{
			{Action: "bring_forward", ReceiptKind: "purchase_order", DocumentID: order, DocumentNumber: "4500000017", ItemNo: gen.NewOptInt32(10),
				Quantity: q("30"), PresentDate: day(14), ProposedDate: day(7), RequirementKind: "sales_order"},
			{Action: "push_out", ReceiptKind: "requisition", DocumentID: requisition, DocumentNumber: "0010000007", Quantity: q("12.5"),
				PresentDate: day(2), ProposedDate: day(21), RequirementKind: "sop_plan"},
			{Action: "cancel", ReceiptKind: "planned_order", DocumentID: uuid.New(), DocumentNumber: "PL-9", Quantity: q("1"), PresentDate: day(3),
				ProposedDate: day(4), RequirementKind: "forecast"}}
	})
}

// TestMrpReschedulingStubbed (V462): a run's page shows its rescheduling
// proposals as the API gives them: the receipt by its document, linked
// for a person who may read it, its item, what it still brings, the day
// it is due and the day proposed, what is proposed in words and the
// requirement that sets it; kinds the workspace does not know are shown
// as they are and not linked; the line names the tolerance it was
// planned with. Nothing on the card changes an order. A run that
// proposes none says so; a queued run has no card yet.
func TestMrpReschedulingStubbed(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	order, requisition := uuid.New(), uuid.New()
	stub := func(permissions ...string) *stubbed {
		st := mrpStubbed(t, x, permissions...)
		st.routes["GET /v1/mrp-runs/"+x.run.String()] = answer(200, mrpReschedRun(t, x, order, requisition))
		return st
	}
	_, b, _ := stubStack(t, stub(append([]string{permReadOrders}, mrpPermissions...)...))
	r := b.get(mrpRunPath(x.run))
	status(t, "a run with proposals", r, http.StatusOK)
	holds(t, "a run with proposals", r.page(t).mainText(), "Rescheduling proposals", "Push-out tolerance", "3 days", "Purchase order", "4500000017", "10",
		"30 EA", "2026-12-14", "2026-12-07", "Bring forward", "Sales orders", "Requisition", "0010000007", "12.5 EA", "2026-12-02", "2026-12-21",
		"Push out", "S&OP plan", "planned_order", "PL-9", "cancel", "forecast", "These proposals inform only")
	for _, want := range []string{`href="/purchasing/orders/` + order.String() + `"`, `href="/purchasing/requisitions/` + requisition.String() + `"`} {
		if !strings.Contains(r.body, want) {
			t.Errorf("a run with proposals: got no %s", want)
		}
	}

	_, reader, _ := stubStack(t, stub(permMrpPlanRead))
	rr := reader.get(mrpRunPath(x.run))
	holds(t, "proposals for a person who may read neither document", rr.page(t).mainText(), "4500000017", "0010000007")
	for _, not := range []string{"/purchasing/orders/", "/purchasing/requisitions/"} {
		if strings.Contains(rr.body, not) {
			t.Errorf("a person who may only read plans: got %q linked", not)
		}
	}

	_, plain, _ := stubStack(t, mrpStubbed(t, x, mrpPermissions...))
	without := plain.get(mrpRunPath(x.run)).page(t)
	holds(t, "a run without proposals", without.mainText(), "Rescheduling proposals", "This run proposes no rescheduling.")
	if with, none := len(r.page(t).all("form", "")), len(without.all("form", "")); with != none {
		t.Errorf("a run with proposals: got %d forms on the page, want the %d of a run without (proposals inform only)", with, none)
	}
	if got := plain.get(mrpRunPath(x.queued)).page(t).mainText(); strings.Contains(got, "Rescheduling proposals") {
		t.Error("a queued run: got the proposals' card before it has planned")
	}
}
