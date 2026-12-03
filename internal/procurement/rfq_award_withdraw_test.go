package procurement_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// An award withdrawn (T82j, ADR-0069 As built): the document the award
// created is cancelled with it, the RFQ is published again, its
// quotations recorded again, and the award is kept in its history.

// withdrawal is the body of :withdrawAward.
func withdrawal(reason string) string { return fmt.Sprintf(`{"reason": %q}`, reason) }

// withdrawn are an RFQ's withdrawn awards as "supplier number (name) to
// document: award reason / reason".
func withdrawn(t *testing.T, r map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range apitest.List(t, r, "withdrawn_awards") {
		w := it.(map[string]any)
		doc := w["contract_document_number"]
		if w["award_to"] == "purchase_order" {
			doc = w["purchase_order_document_number"]
		}
		out = append(out, fmt.Sprintf("%v (%v) to %v %v: %v / %v", w["supplier_number"], w["supplier_name"], w["award_to"], doc, w["award_reason"], w["reason"]))
	}
	return strings.Join(out, ", ")
}

// TestWithdrawAwardToContract: Tyrell's award is withdrawn, its draft
// contract cancelled; the RFQ is published again with the quotations
// recorded, awarded to Cabot's, and the history holds both awards. The
// contract released, its award is no longer withdrawn.
func TestWithdrawAwardToContract(t *testing.T) {
	e := setupIn2026(t)
	e.nameSuppliers(t)
	path, tyrells, cabots := e.quoted(t)
	first, tag := e.Must(200, "POST", path+":award", awardBody(tyrells), "*")
	r, _ := e.Must(200, "POST", path+":withdrawAward", withdrawal("Tyrell cannot deliver after all"), tag)
	for field, want := range map[string]any{"status": "published", "version": float64(4), "contract_id": nil, "award_reason": nil} {
		if r[field] != want {
			t.Errorf("RFQ %s: got %v, want %v", field, r[field], want)
		}
	}
	if got, want := withdrawn(t, r), "BP90000001 ("+tyrell+") to contract CT100000: Delivers by the need date / Tyrell cannot deliver after all"; got != want {
		t.Errorf("withdrawn awards: got %s, want %s", got, want)
	}
	w := apitest.List(t, r, "withdrawn_awards")[0].(map[string]any)
	for field, want := range map[string]any{"supplier_quotation_id": tyrells, "supplier_id": e.Supplier.String(), "contract_id": first["contract_id"],
		"withdrawn_by": e.Tenant.Human.ID.String()} {
		if w[field] != want {
			t.Errorf("withdrawn award %s: got %v, want %v", field, w[field], want)
		}
	}
	if c := mustGet(t, e, "/v1/contracts/"+fmt.Sprint(first["contract_id"])); c["status"] != "cancelled" {
		t.Errorf("the award's contract: got %v, want cancelled", c["status"])
	}
	if got, want := e.outcomes(t, path), "Q-457 recorded 3, ANG-9 recorded 3"; got != want {
		t.Errorf("quotations: got %s, want %s", got, want)
	}
	withdrawnEvents(t, e, id(r), first)
	again, tag := e.Must(200, "POST", path+":award", fmt.Sprintf(`{"quotation_id": %q, "valid_from": "2026-07-01", "valid_to": "2027-06-30"}`, cabots), "*")
	for field, want := range map[string]any{"status": "awarded", "contract_document_number": "CT100001", "version": float64(5)} {
		if again[field] != want {
			t.Errorf("awarded again %s: got %v, want %v", field, again[field], want)
		}
	}
	if got, want := withdrawn(t, again), "BP90000001 ("+tyrell+") to contract CT100000: Delivers by the need date / Tyrell cannot deliver after all"; got != want {
		t.Errorf("awarded again, withdrawn awards: got %s, want %s", got, want)
	}
	if got, want := e.outcomes(t, path), "Q-457 not_awarded 4, ANG-9 awarded 4"; got != want {
		t.Errorf("awarded again, quotations: got %s, want %s", got, want)
	}
	e.act(t, "/v1/contracts/"+fmt.Sprint(again["contract_id"]), "release", "")
	p := e.Problem(409, "procurement.award_not_withdrawable", "POST", path+":withdrawAward", withdrawal("R"), tag)
	if detail := fmt.Sprint(p["detail"]); !strings.Contains(detail, "Contract CT100001") || !strings.Contains(detail, "is active") {
		t.Errorf("refusal: got %q, want it to name contract CT100001, active", detail)
	}
	if got := mustGet(t, e, path); got["status"] != "awarded" || got["version"] != float64(5) {
		t.Errorf("after the refusal: got %v %v, want awarded 5", got["status"], got["version"])
	}
}

// TestWithdrawAwardOfACancelledContract: the award's draft contract
// cancelled on its own leaves the RFQ awarded; its award is withdrawn
// without a second cancellation and the RFQ is published again.
func TestWithdrawAwardOfACancelledContract(t *testing.T) {
	e := setupIn2026(t)
	path, tyrells, _ := e.quoted(t)
	awarded, _ := e.Must(200, "POST", path+":award", awardBody(tyrells), "*")
	e.act(t, "/v1/contracts/"+fmt.Sprint(awarded["contract_id"]), "cancel", "")
	r, _ := e.Must(200, "POST", path+":withdrawAward", withdrawal("Contract cancelled"), "*")
	if got := fmt.Sprintf("%v %v", r["status"], len(apitest.List(t, r, "withdrawn_awards"))); got != "published 1" {
		t.Errorf("RFQ: got %s, want published 1", got)
	}
	if n := len(events(t, e, "contract_cancelled")); n != 1 {
		t.Errorf("contract_cancelled events: got %d, want 1, the buyer's alone", n)
	}
}

// withdrawnEvents checks what the withdrawal of the contract award first
// of RFQ rfq published: RfqAwardWithdrawn naming the quotation, supplier
// and contract, RfqChanged published again, no second RfqPublished, the
// contract's cancellation, and the audit records.
func withdrawnEvents(t *testing.T, e env, rfq string, first map[string]any) {
	t.Helper()
	ev := apitest.CompanyNamed(t, events(t, e, "rfq_award_withdrawn"))
	if len(ev) != 1 {
		t.Fatalf("rfq_award_withdrawn events: got %d, want 1", len(ev))
	}
	for field, want := range map[string]any{"rfq_id": rfq, "status": "published", "supplier_id": e.Supplier.String(), "supplier_number": "BP90000001",
		"contract_id": first["contract_id"], "contract_document_number": "CT100000", "reason": "Tyrell cannot deliver after all"} {
		if ev[0][field] != want {
			t.Errorf("rfq_award_withdrawn %s: got %v, want %v", field, ev[0][field], want)
		}
	}
	if _, named := ev[0]["supplier_name"]; named {
		t.Errorf("rfq_award_withdrawn names the supplier: %v", ev[0])
	}
	changed := lastChange(t, e, rfq)
	if got := fmt.Sprintf("%v %v", changed["change"], changed["status"]); got != "award_withdrawn published" {
		t.Errorf("rfq_changed: got %s, want award_withdrawn published", got)
	}
	if n := len(events(t, e, "rfq_published")); n != 1 {
		t.Errorf("rfq_published events: got %d, want 1, the publication's alone", n)
	}
	if n := len(events(t, e, "contract_cancelled")); n != 1 {
		t.Errorf("contract_cancelled events: got %d, want 1", n)
	}
	for action, object := range map[string]string{"procurement.rfq.withdraw_award": rfq, "procurement.contract.cancel": fmt.Sprint(first["contract_id"])} {
		if n := audits(t, e, action, object); n != 1 {
			t.Errorf("%s audit records: got %d, want 1", action, n)
		}
	}
}

// TestWithdrawAwardToOrder: an RFQ from a requisition awarded to Tyrell's
// dearer quotation as a purchase order, released; the award is withdrawn,
// the order cancelled, the requisition in sourcing again without being
// reopened, and the RFQ is awarded to the cheapest as a new order.
func TestWithdrawAwardToOrder(t *testing.T) {
	e, req, path, _, cheapest := sourcedQuoted(t)
	awarded := awardedToOrderIn(t, e, path)
	order := "/v1/purchase-orders/" + fmt.Sprint(awarded["purchase_order_id"])
	e.act(t, order, "release", "")
	r, _ := e.Must(200, "POST", path+":withdrawAward", withdrawal("The need date moved"), "*")
	if got := fmt.Sprintf("%v %v %v", r["status"], r["purchase_order_id"], r["requisition_document_number"] != nil); got != "published <nil> true" {
		t.Errorf("RFQ: got %s, want published <nil> true", got)
	}
	if got, want := withdrawn(t, r), fmt.Sprintf("BP90000001 (%v) to purchase_order %v: Delivers by the need date / The need date moved",
		mustGet(t, e.env, "/v1/business-partners/"+e.Supplier.String())["name"], awarded["purchase_order_document_number"]); got != want {
		t.Errorf("withdrawn awards: got %s, want %s", got, want)
	}
	if got := mustGet(t, e.env, order); got["status"] != "cancelled" {
		t.Errorf("order: got %v, want cancelled", got["status"])
	}
	if got := mustGet(t, e.env, "/v1/requisitions/"+req); got["status"] != "in_sourcing" {
		t.Errorf("requisition: got %v, want in_sourcing", got["status"])
	}
	if n := len(reopened(t, e.env)); n != 0 {
		t.Errorf("requisition_reopened events: got %d, want 0", n)
	}
	if n := audits(t, e.env, "procurement.requisition.in_sourcing", req); n != 2 {
		t.Errorf("requisition in_sourcing audit records: got %d, want 2, the RFQ's creation and the withdrawal", n)
	}
	ev := events(t, e.env, "rfq_award_withdrawn")
	if len(ev) != 1 || ev[0]["purchase_order_id"] != awarded["purchase_order_id"] || ev[0]["requisition_id"] != req {
		t.Errorf("rfq_award_withdrawn: got %v, want one naming the order and the requisition", ev)
	}
	again, _ := e.Must(200, "POST", path+":award", orderAward(cheapest, ""), "*")
	if again["status"] != "awarded" || again["purchase_order_id"] == awarded["purchase_order_id"] {
		t.Errorf("awarded again: got %v %v, want awarded to a new order", again["status"], again["purchase_order_id"])
	}
	if got := mustGet(t, e.env, "/v1/requisitions/"+req); got["status"] != "ordered" {
		t.Errorf("requisition awarded again: got %v, want ordered", got["status"])
	}
	twice, _ := e.Must(200, "POST", path+":withdrawAward", withdrawal("The budget moved"), "*")
	var orders []string
	for _, it := range apitest.List(t, twice, "withdrawn_awards") {
		orders = append(orders, fmt.Sprint(it.(map[string]any)["purchase_order_id"]))
	}
	if got, want := strings.Join(orders, " "), fmt.Sprintf("%v %v", awarded["purchase_order_id"], again["purchase_order_id"]); got != want {
		t.Errorf("withdrawn twice, the awards' orders: got %s, want %s, both in the order withdrawn", got, want)
	}
}

// awardedToOrderIn awards sourcedQuoted's RFQ at path to Tyrell's
// quotation, the dearer, as a purchase order with a reason, and returns
// the RFQ.
func awardedToOrderIn(t *testing.T, e assignedEnv, path string) map[string]any {
	t.Helper()
	tyrells := ""
	page, _ := e.Must(200, "GET", path+"/quotations", "", "")
	for _, it := range apitest.List(t, page, "items") {
		if q := it.(map[string]any); q["supplier_reference"] == "Q-1" {
			tyrells = id(q)
		}
	}
	rfq, _ := e.Must(200, "POST", path+":award", orderAward(tyrells, `, "reason": "Delivers by the need date"`), "*")
	return rfq
}

// TestWithdrawAwardRefusals: what refuses a withdrawal, naming the order
// where it is the reason; each leaves the RFQ as it was.
func TestWithdrawAwardRefusals(t *testing.T) {
	refused := func(t *testing.T, e assignedEnv, path string, status int, code, names string) {
		t.Helper()
		before := mustGet(t, e.env, path)
		p := e.Problem(status, code, "POST", path+":withdrawAward", withdrawal("Not needed"), "*")
		if !strings.Contains(fmt.Sprint(p["detail"]), names) {
			t.Errorf("detail: got %v, want it to name %s", p["detail"], names)
		}
		if after := mustGet(t, e.env, path); after["version"] != before["version"] || after["status"] != before["status"] {
			t.Errorf("RFQ after the refusal: got %v %v, want %v %v", after["status"], after["version"], before["status"], before["version"])
		}
	}
	t.Run("goods received", func(t *testing.T) {
		e, _, path, _, _ := sourcedQuoted(t)
		r := awardedToOrderIn(t, e, path)
		order := fmt.Sprint(r["purchase_order_id"])
		e.act(t, "/v1/purchase-orders/"+order, "release", "")
		e.Must(201, "POST", "/v1/goods-receipts", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-06-15", "posting_date": "2026-06-15",
			"items": [{"purchase_order_id": %q, "po_item_no": 1, "quantity": {"value": "1", "unit": "EA"}}]}`, e.DE, order), "")
		refused(t, e, path, 409, "procurement.order_received", "purchase order "+fmt.Sprint(r["purchase_order_document_number"]))
	})
	t.Run("order closed", func(t *testing.T) {
		e, _, path, _, _ := sourcedQuoted(t)
		r := awardedToOrderIn(t, e, path)
		order := "/v1/purchase-orders/" + fmt.Sprint(r["purchase_order_id"])
		e.act(t, order, "release", "")
		e.act(t, order, "close", "")
		refused(t, e, path, 409, "procurement.award_not_withdrawable", "Purchase order "+fmt.Sprint(r["purchase_order_document_number"])+", which the award created, is closed")
	})
	t.Run("order cancelled", func(t *testing.T) {
		e, _, path, _, _ := sourcedQuoted(t)
		r := awardedToOrderIn(t, e, path)
		e.act(t, "/v1/purchase-orders/"+fmt.Sprint(r["purchase_order_id"]), "cancel", "")
		refused(t, e, path, 409, "procurement.invalid_status", "order_cancelled")
	})
	t.Run("without procurement.order.create", func(t *testing.T) {
		e, _, path, _, _ := sourcedQuoted(t)
		awardedToOrderIn(t, e, path)
		pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = 'procurement.order.create'`, e.Tenant.ID)
		refused(t, e, path, 403, "identity.permission_missing", "procurement.order.create")
	})
	t.Run("not awarded", func(t *testing.T) {
		e, _, path, _, _ := sourcedQuoted(t)
		refused(t, e, path, 409, "procurement.invalid_status", "published")
	})
	t.Run("stale If-Match", func(t *testing.T) {
		e, _, path, _, _ := sourcedQuoted(t)
		_, stale := e.Must(200, "GET", path, "", "")
		awardedToOrderIn(t, e, path)
		e.Problem(412, "request.version_mismatch", "POST", path+":withdrawAward", withdrawal("Not needed"), stale)
		if got := mustGet(t, e.env, path)["status"]; got != "awarded" {
			t.Errorf("RFQ after the refusal: got %v, want awarded", got)
		}
	})
	t.Run("no reason", func(t *testing.T) {
		e, _, path, _, _ := sourcedQuoted(t)
		awardedToOrderIn(t, e, path)
		p := e.Problem(422, "request.validation_failed", "POST", path+":withdrawAward", withdrawal("  "), "*")
		wantField(t, p, "reason", "invalid")
	})
}

// TestWithdrawAwardAndCancelOrderRace: a withdrawal of the award and the
// cancellation of its order at once take the order, then the RFQ, so one
// waits for the other and neither deadlocks: the RFQ ends either
// published (withdrawn) or order_cancelled, never both.
func TestWithdrawAwardAndCancelOrderRace(t *testing.T) {
	e, _, path, _, _ := sourcedQuoted(t)
	r := awardedToOrderIn(t, e, path)
	order := "/v1/purchase-orders/" + fmt.Sprint(r["purchase_order_id"])
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, c := range []struct{ path, body string }{{path + ":withdrawAward", withdrawal("R")}, {order + ":cancel", ""}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _, _ = e.in(t).Do("POST", c.path, c.body, "*")
		}()
	}
	wg.Wait()
	status := mustGet(t, e.env, path)["status"]
	switch {
	case codes[0] == 200 && codes[1] == 409 && status == "published":
	case codes[0] == 409 && codes[1] == 200 && status == "order_cancelled":
	default:
		t.Errorf("withdrawal %d, cancellation %d, RFQ %v: want one through and the other refused 409", codes[0], codes[1], status)
	}
}

// TestWithdrawAwardChangedMeanwhile: the RFQ changes while the withdrawal
// waits for the award's contract, which another transaction holds; read
// again under its lock it is at another version, which the withdrawal
// answers 412 rather than cancelling a contract no longer its award's.
func TestWithdrawAwardChangedMeanwhile(t *testing.T) {
	e := setupIn2026(t)
	path, tyrells, _ := e.quoted(t)
	r, _ := e.Must(200, "POST", path+":award", awardBody(tyrells), "*")
	ctx := context.Background()
	holder, err := pgtest.Admin(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }() // after the commit below, a no-op
	var pid int
	if err := holder.QueryRow(ctx, `SELECT pg_backend_pid() FROM procurement.contract WHERE id = $1 FOR UPDATE`, r["contract_id"]).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	done := make(chan int)
	go func() {
		code, _, _ := e.in(t).Do("POST", path+":withdrawAward", withdrawal("R"), "*")
		done <- code
	}()
	pgtest.Eventually(t, 10*time.Second, func() bool {
		var waiting int
		pgtest.Scan(t, `SELECT count(*) FROM pg_stat_activity WHERE $1::int = ANY(pg_blocking_pids(pid))`, []any{pid}, &waiting)
		return waiting > 0
	}, "the withdrawal did not wait for the contract's lock")
	if _, err := holder.Exec(ctx, `UPDATE procurement.rfq SET version = version + 1 WHERE id = $1`, id(r)); err != nil {
		t.Fatal(err)
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != 412 {
		t.Errorf("withdrawal: got %d, want 412", code)
	}
	if c := mustGet(t, e, "/v1/contracts/"+fmt.Sprint(r["contract_id"])); c["status"] != "draft" {
		t.Errorf("contract: got %v, want draft", c["status"])
	}
}

// TestWithdrawAwardDatabaseFailures withdraws an award to a contract and
// one to an order from a requisition with each of their database
// statements failing in turn, the cancellations' among them.
func TestWithdrawAwardDatabaseFailures(t *testing.T) {
	h := endpoints()
	h.Now = func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	call := func(path string) func(ctx context.Context) error {
		rfq := uuid.MustParse(strings.TrimPrefix(path, "/v1/rfqs/"))
		return func(ctx context.Context) error {
			_, err := h.WithdrawRfqAward(ctx, &gen.RfqAwardWithdrawal{Reason: "Not needed"}, gen.WithdrawRfqAwardParams{ID: rfq, IfMatch: "*"})
			return err
		}
	}
	t.Run("contract", func(t *testing.T) {
		e := setupIn2026(t)
		path, tyrells, _ := e.quoted(t)
		e.Must(200, "POST", path+":award", awardBody(tyrells), "*")
		if err := call(path)(context.Background()); err == nil {
			t.Error("outside a unit of work: got nil error, want an error")
		}
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "withdraw an award to a contract", call(path))
	})
	t.Run("order", func(t *testing.T) {
		e, _, path, _, _ := sourcedQuoted(t)
		awardedToOrderIn(t, e, path)
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "withdraw an award to an order", call(path))
	})
}
