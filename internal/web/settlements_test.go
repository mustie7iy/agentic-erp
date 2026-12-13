package web

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// settleData is what the settlement stack seeded: company 2000's order
// FAIR-26 under cost center 1000, ruled to cost center 2000, and order
// NO-RULE without a rule, each charged EUR 10.00 in May 2026.
type settleData struct {
	f        fixture.Env
	fair     uuid.UUID
	outsider pgtest.Actor
}

// settleStack is the workspace in front of a configured tenant whose
// approver settles orders and starts and reverses runs; an outsider may
// only read orders. The test carries its runs out: at the end their
// Operations still without a workflow are marked as taken.
func settleStack(t *testing.T) (*stack, *settleData) {
	t.Helper()
	d := &settleData{}
	perms := []string{"controlling.order.read", "controlling.order.write", "controlling.order.release", permSettlePost, permReadEntries,
		"ledger.entry.post", "platform.operation.read"}
	s := newStack(t, stackOptions{permissions: perms, seed: func(f fixture.Env) {
		d.f = f
		c := f.CostCenters(t, nil)
		office, bank := f.Account(t, "2000", "520000"), f.Account(t, "2000", "100000")
		for _, code := range []string{"FAIR-26", "NO-RULE"} {
			o, _ := f.Must(201, "POST", "/v1/internal-orders", fmt.Sprintf(`{"legal_entity_id": %q, "code": %q, "name": "Order %s",
				"responsible_cost_center_id": %q}`, f.DE, code, code, c.Admin), "")
			path := "/v1/internal-orders/" + o["id"].(string)
			f.Must(200, "POST", path+":release", "", `"1"`)
			if code == "FAIR-26" {
				d.fair = uuid.MustParse(o["id"].(string))
				f.Must(200, "PATCH", path+"/settlement-rule", fmt.Sprintf(`{"receiver_cost_center_id": %q}`, c.Sales), `"2"`)
			}
			f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-05-10", "posting_date": "2026-05-10",
				"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "10.00", "currency": "EUR"}, "internal_order_id": %q},
				{"account_id": %q, "amount": {"amount": "-10.00", "currency": "EUR"}}]}`, f.DE, office, o["id"], bank), "")
		}
		d.outsider = roleHolder(t, f, "outsider", "controlling.order.read", permReadCompanies)
		t.Cleanup(func() {
			pgtest.Exec(t, `UPDATE platform.operation SET workflow_id = 'carried out by the test', version = version + 1
				WHERE tenant_id = $1 AND kind IN ($2, $3) AND workflow_id IS NULL`, f.Tenant.ID, workflows.SettleKind, workflows.ReverseSettlementKind)
		})
	}})
	return s, d
}

// settler carries the tenant's runs out as the in-process settler does,
// one run at a time: another package's runs in the same database stay
// queued.
func settler(t *testing.T) *workflows.Settler {
	t.Helper()
	return &workflows.Settler{Settlements: &workflows.Settlements{Pool: pgtest.Pool(t), AppRole: "erp_app", WorkerRole: "erp_worker",
		Runs: app.Controlling(app.Config{}), Actors: identity.Actors{}}, Log: slog.New(slog.DiscardHandler)}
}

// settleInput is the run's input for its run, or its reversal's.
func settleInput(t *testing.T, f fixture.Env, run uuid.UUID, column string) workflows.SettlementInput {
	t.Helper()
	var op uuid.UUID
	pgtest.Scan(t, `SELECT `+column+` FROM controlling.settlement_run WHERE tenant_id = $1 AND id = $2`, []any{f.Tenant.ID, run}, &op)
	return workflows.SettlementInput{TenantID: f.Tenant.ID, RunID: run, OperationID: op}
}

// formByID is the page's form of the id.
func formByID(t *testing.T, p page, id string) *html.Node {
	t.Helper()
	for _, f := range p.all("form", "") {
		if attrOf(f, "id") == id {
			return f
		}
	}
	t.Fatalf("no form %s in %s", id, p.raw)
	return nil
}

// settleCount is how many settlements the order holds, and how many of
// them are reversed.
func settleCount(t *testing.T, f fixture.Env, order uuid.UUID) string {
	t.Helper()
	var all, reversed int
	pgtest.Scan(t, `SELECT count(*), count(r.*) FROM controlling.order_settlement s
		LEFT JOIN controlling.order_settlement_reversal r ON r.tenant_id = s.tenant_id AND r.settlement_id = s.id
		WHERE s.tenant_id = $1 AND s.internal_order_id = $2`, []any{f.Tenant.ID, order}, &all, &reversed)
	return fmt.Sprintf("%d settled, %d reversed", all, reversed)
}

// weigh fails a page heavier than 100,000 bytes.
func weigh(t *testing.T, what string, r response) {
	t.Helper()
	if len(r.body) > 100_000 {
		t.Errorf("%s: got a page of %d bytes, want at most 100,000", what, len(r.body))
	}
}

// TestSettlePages: against the real API, a controller settles FAIR-26 up
// to May 2026 through the form, sends the same form again and it posts
// once, finds the settlement on the order's page and reverses it; then
// previews a run of the company, starts it, watches it wait, and once
// carried out sees FAIR-26 settled and NO-RULE refused, reverses the run
// and sees it reversed. Each page calls only the operations its inventory
// lists and stays far below a page's weight. An outsider is barred.
func TestSettlePages(t *testing.T) {
	t.Parallel()
	s, d := settleStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	order := d.fair.String()

	empty := b.get(ui.IntOrderSettlementsPath(order))
	status(t, "no settlement yet", empty, http.StatusOK)
	holds(t, "no settlement yet", empty.page(t).mainText(), "FAIR-26", "Released", "not been settled yet")
	inventoried(t, "GET /internal-orders/{id}/settlements", rec.take())

	form := b.get(ui.IntOrderSettlePath(order))
	status(t, "the form", form, http.StatusOK)
	inventoried(t, "GET /internal-orders/{id}/settle", rec.take())
	v := formValues(form.page(t).form(ui.IntOrderSettlePath(order)))
	v.Set(ui.FieldYear, "2026")
	v.Set(ui.FieldPeriod, "5")
	for _, try := range []string{"settled", "sent again"} {
		r := b.do(http.MethodPost, ui.IntOrderSettlePath(order), v)
		if r.status != http.StatusSeeOther || r.location() != ui.IntOrderSettlementsPath(order)+"?done=settled" {
			t.Fatalf("%s: got %d to %q, want 303 to the settlements", try, r.status, r.location())
		}
	}
	inventoried(t, "POST /internal-orders/{id}/settle", rec.take())
	if got := settleCount(t, d.f, d.fair); got != "1 settled, 0 reversed" {
		t.Errorf("the form sent twice: got %s, want one settlement", got)
	}

	settled := b.get(ui.IntOrderSettlementsPath(order) + "?done=settled")
	holds(t, "settled", settled.page(t).mainText(), "The order is settled", "10.00", "2000")
	inventoried(t, "GET /internal-orders/{id}/settlements", rec.take())
	weigh(t, "the settlements", settled)
	rv := formByID(t, settled.page(t), "settle-reverse")
	reversed := b.do(http.MethodPost, attrOf(rv, "action"), formValues(rv))
	if reversed.status != http.StatusSeeOther || reversed.location() != ui.IntOrderSettlementsPath(order)+"?done=reversed" {
		t.Fatalf("reversed: got %d to %q, want 303 to the settlements", reversed.status, reversed.location())
	}
	inventoried(t, "POST /internal-orders/{id}/settlements/{settlement}/reverse", rec.take())
	if got := settleCount(t, d.f, d.fair); got != "1 settled, 1 reversed" {
		t.Errorf("reversed: got %s, want the settlement reversed", got)
	}

	runPath := settleRunStarted(t, b, rec, d)
	run := uuid.MustParse(strings.TrimPrefix(runPath, ui.SettlementRunsPath+"/"))
	if err := settler(t).Settle(context.Background(), settleInput(t, d.f, run, "operation_id")); err != nil {
		t.Fatalf("carry the run out: %v", err)
	}
	ended := b.get(ui.SettlementRunStatusPath(run.String()), "HX-Request", "true")
	if got := ended.header.Get("HX-Redirect"); got != runPath {
		t.Errorf("polled once ended: got HX-Redirect %q, want %q", got, runPath)
	}
	rec.take()
	done := b.get(runPath)
	holds(t, "the run", done.page(t).mainText(), "Completed", "FAIR-26", "NO-RULE", "The order has no settlement rule")
	inventoried(t, "GET /settlement-runs/{id}", rec.take())
	weigh(t, "the run", done)

	rr := formByID(t, done.page(t), "settle-run-reverse")
	reversing := b.do(http.MethodPost, attrOf(rr, "action"), formValues(rr))
	if reversing.status != http.StatusSeeOther || reversing.location() != runPath+"?done=reversing" {
		t.Fatalf("the run's reversal: got %d to %q, want 303 to the run", reversing.status, reversing.location())
	}
	inventoried(t, "POST /settlement-runs/{id}/reverse", rec.take())
	holds(t, "reversing", b.get(reversing.location()).page(t).mainText(), "The run's reversal is started.", "updates on its own")
	rec.take()
	if err := settler(t).Reverse(context.Background(), settleInput(t, d.f, run, "reversal_operation_id")); err != nil {
		t.Fatalf("carry the reversal out: %v", err)
	}
	holds(t, "the run reversed", b.get(runPath).page(t).mainText(), "Reversed", "Settlements reversed")
	rec.take()

	runs := b.get(ui.SettlementRunsPath + "?status=completed&legal_entity_id=" + d.f.DE.String())
	status(t, "the runs", runs, http.StatusOK)
	holds(t, "the runs", runs.page(t).mainText(), "2000", "Completed", "Reversed")
	inventoried(t, "GET /settlement-runs", rec.take())
	weigh(t, "the runs", runs)

	outsider := s.as(d.outsider)
	for _, path := range []string{ui.IntOrderSettlePath(order), ui.NewSettlementRunPath} {
		status(t, "the outsider at "+path, outsider.get(path), http.StatusForbidden)
	}
	status(t, "the outsider's run sent", outsider.do(http.MethodPost, ui.NewSettlementRunPath, url.Values{"csrf_token": {outsider.csrf()},
		"idempotency_key": {uuid.NewString()}}), http.StatusForbidden)
}

// settleRunStarted previews the company's run up to May 2026, starts it
// and sees it wait, and returns the run's page.
func settleRunStarted(t *testing.T, b *browser, rec *recorded, d *settleData) string {
	t.Helper()
	preview := b.get(ui.NewSettlementRunFor(url.Values{ui.FieldCompany: {d.f.DE.String()}, ui.FieldYear: {"2026"}, ui.FieldPeriod: {"5"}}))
	status(t, "the preview", preview, http.StatusOK)
	holds(t, "the preview", preview.page(t).mainText(), "What the run would settle", "FAIR-26", "NO-RULE", "To settle", "Refused")
	inventoried(t, "GET /settlement-runs/new", rec.take())
	weigh(t, "the preview", preview)
	start := formValues(formByID(t, preview.page(t), "settle-run-start"))
	started := b.do(http.MethodPost, ui.NewSettlementRunPath, start)
	if started.status != http.StatusSeeOther || !strings.HasSuffix(started.location(), "?done=started") {
		t.Fatalf("started: got %d to %q, want 303 to the run", started.status, started.location())
	}
	inventoried(t, "POST /settlement-runs/new", rec.take())
	again := b.do(http.MethodPost, ui.NewSettlementRunPath, start)
	if again.location() != started.location() {
		t.Errorf("the start sent again: got to %q, want the same run %q", again.location(), started.location())
	}
	rec.take()
	runPath := strings.TrimSuffix(started.location(), "?done=started")
	waiting := b.get(started.location())
	holds(t, "the run waiting", waiting.page(t).mainText(), "The settlement run is started.", "updates on its own")
	inventoried(t, "GET /settlement-runs/{id}", rec.take())
	poll := b.get(ui.SettlementRunStatusPath(strings.TrimPrefix(runPath, ui.SettlementRunsPath+"/")), "HX-Request", "true")
	status(t, "polled while it waits", poll, http.StatusNoContent)
	rec.take()
	return runPath
}
