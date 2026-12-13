package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// settlePermissions are those of a controller who reads orders, entries
// and companies and settles.
var settlePermissions = []string{"controlling.order.read", permSettlePost, permReadEntries, permReadCompanies}

// settleStub are the ids the stubbed tenant's order and runs name.
type settleStub struct {
	order, company, settled, reversed, run, queued, by uuid.UUID
}

func newSettleStub() settleStub {
	u := uuid.New
	return settleStub{order: u(), company: u(), settled: u(), reversed: u(), run: u(), queued: u(), by: u()}
}

var settleAt = time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)

// settleOrderJSON is FAIR-26 in the status.
func settleOrderJSON(t *testing.T, x settleStub, status string) string {
	t.Helper()
	return mrpBody(t, &gen.InternalOrder{ID: x.order, Version: 4, CreatedAt: settleAt, CreatedBy: x.by, UpdatedAt: settleAt, LegalEntityID: x.company,
		Code: "FAIR-26", Name: "Trade fair", ResponsibleCostCenterID: uuid.New(), ResponsibleCostCenterCode: "1000", Status: status})
}

// settlementOf is a settlement of FAIR-26 to cost center 2000, reversed
// when reversed.
func settlementOf(x settleStub, id uuid.UUID, reversed bool) gen.InternalOrderSettlement {
	s := gen.InternalOrderSettlement{ID: id, InternalOrderID: x.order, FiscalYear: 2026, FiscalPeriod: 5, PostingDate: settleAt, ReceiverCostCenterID: uuid.New(),
		ReceiverCostCenterCode: "2000", Amount: gen.Money{Amount: "10.00", Currency: "EUR"}, AccountCount: 1, JournalEntryID: uuid.New(),
		JournalEntryNumber: "100000042", CreatedAt: settleAt, CreatedBy: x.by}
	if reversed {
		s.ReversalJournalEntryID, s.ReversalJournalEntryNumber = gen.NewOptUUID(uuid.New()), gen.NewOptString("100000043")
		s.ReversedAt, s.ReversedBy = gen.NewOptDateTime(settleAt), gen.NewOptUUID(x.by)
	}
	return s
}

// settleRunJSON is a run of company 2000 in the status, changed by change.
func settleRunJSON(t *testing.T, x settleStub, id uuid.UUID, status string, change func(*gen.InternalOrderSettlementRun)) string {
	t.Helper()
	r := gen.InternalOrderSettlementRun{ID: id, Version: 2, CreatedAt: settleAt, CreatedBy: x.by, UpdatedAt: settleAt, LegalEntityID: x.company,
		CompanyCode: "2000", FiscalYear: 2026, FiscalPeriod: 5, PostingDate: settleAt, InternalOrderIds: []uuid.UUID{}, Status: status, OperationID: uuid.New()}
	if status == "completed" {
		r.OrdersSelected, r.OrdersSettled, r.OrdersRefused = gen.NewOptInt32(2), gen.NewOptInt32(1), gen.NewOptInt32(1)
		r.AmountSettled = gen.NewOptMoney(gen.Money{Amount: "10.00", Currency: "EUR"})
	}
	if change != nil {
		change(&r)
	}
	return mrpBody(t, &r)
}

// settleReversalOf is a run's reversal in the status.
func settleReversalOf(x settleStub, status string) gen.InternalOrderSettlementRunReversal {
	return gen.InternalOrderSettlementRunReversal{Status: status, OperationID: uuid.New(), RequestedAt: settleAt, RequestedBy: x.by, OrdersToReverse: 1,
		AmountReversed: gen.Money{Amount: "0.00", Currency: "EUR"}}
}

// settleRunOrdersJSON are a run's orders: FAIR-26 settled and its
// settlement reversed, NO-RULE refused by a code the catalog holds
// elsewhere, and OTHER whose reversal was refused for a reason it does
// not hold, with a next page.
func settleRunOrdersJSON(t *testing.T, x settleStub) string {
	t.Helper()
	why := func(code string) gen.OptInternalOrderSettlementRunRefusal {
		return gen.NewOptInternalOrderSettlementRunRefusal(gen.InternalOrderSettlementRunRefusal{Code: code, Detail: "Detail of " + code})
	}
	return mrpBody(t, &gen.InternalOrderSettlementRunOrderPage{Items: []gen.InternalOrderSettlementRunOrder{
		{InternalOrderID: x.order, InternalOrderCode: "FAIR-26", InternalOrderName: "Trade fair", Outcome: "settled",
			Settlement: gen.NewOptInternalOrderSettlement(settlementOf(x, x.settled, true)), ReversalOutcome: gen.NewOptString("reversed")},
		{InternalOrderID: uuid.New(), InternalOrderCode: "NO-RULE", InternalOrderName: "No rule", Outcome: "refused", Refusal: why("identity.permission_missing")},
		{InternalOrderID: uuid.New(), InternalOrderCode: "OTHER", InternalOrderName: "Other", Outcome: "settled",
			Settlement: gen.NewOptInternalOrderSettlement(settlementOf(x, uuid.New(), false)), ReversalOutcome: gen.NewOptString("refused"),
			ReversalRefusal: why("controlling.unknown_reason")}}, NextPageToken: gen.NewOptString("o2")})
}

// settlePreviewJSON is what a run of company 2000 up to May would do.
func settlePreviewJSON(t *testing.T, x settleStub, toSettle int32) string {
	t.Helper()
	return mrpBody(t, &gen.InternalOrderSettlementRunPreview{LegalEntityID: x.company, CompanyCode: "2000", FiscalYear: 2026, FiscalPeriod: 5,
		PostingDate: settleAt, OrdersSelected: 2, OrdersToSettle: toSettle, OrdersRefused: 1, Amount: gen.Money{Amount: "10.00", Currency: "EUR"},
		Items: []gen.InternalOrderSettlementRunPreviewOrder{{InternalOrderID: x.order, InternalOrderCode: "FAIR-26", InternalOrderName: "Trade fair",
			Outcome: "settle", ReceiverCostCenterCode: gen.NewOptString("2000"), Amount: gen.NewOptMoney(gen.Money{Amount: "10.00", Currency: "EUR"}),
			AccountCount: gen.NewOptInt32(1)},
			{InternalOrderID: uuid.New(), InternalOrderCode: "NO-RULE", InternalOrderName: "No rule", Outcome: "refused",
				Refusal: gen.NewOptInternalOrderSettlementRunRefusal(gen.InternalOrderSettlementRunRefusal{Code: "controlling.settlement_rule_missing",
					Detail: "No rule."})}},
		NextPageToken: gen.NewOptString("p2")})
}

// settleStubbed is the API of the tenant: company 2000, FAIR-26 released
// with a settlement in force and one reversed and a next page, a run
// completed and one queued in a list with a next page, the run's orders
// and its starter's name.
func settleStubbed(t *testing.T, x settleStub, permissions ...string) *stubbed {
	t.Helper()
	runs := `{"items":[` + settleRunJSON(t, x, x.run, "completed", func(r *gen.InternalOrderSettlementRun) {
		rv := settleReversalOf(x, "running")
		r.Reversal = gen.NewOptInternalOrderSettlementRunReversal(rv)
	}) + `,` + settleRunJSON(t, x, x.queued, "paused", nil) + `],"next_page_token":"r2"}`
	settlements := mrpBody(t, &gen.InternalOrderSettlementPage{Items: []gen.InternalOrderSettlement{settlementOf(x, x.settled, false),
		settlementOf(x, x.reversed, true)}, NextPageToken: gen.NewOptString("s2")})
	order := "/v1/internal-orders/" + x.order.String()
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+masterEntityJSON(x.company, "2000", "active")+`]}`),
		"GET /v1/legal-entities/" + x.company.String() + "/today": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"Europe/Berlin"}`,
			x.company)),
		"GET /v1/internal-orders/":                                             answer(200, settleOrderJSON(t, x, "released")),
		"GET " + order + "/settlements":                                        answer(200, settlements),
		"GET /v1/internal-order-settlement-runs":                               answer(200, runs),
		"GET /v1/internal-order-settlement-runs/":                              answer(200, settleRunJSON(t, x, x.run, "completed", nil)),
		"GET /v1/internal-order-settlement-runs/" + x.queued.String():          answer(200, settleRunJSON(t, x, x.queued, "queued", nil)),
		"GET /v1/internal-order-settlement-runs/" + x.run.String() + "/orders": answer(200, settleRunOrdersJSON(t, x)),
		"POST /v1/internal-order-settlement-runs/preview":                      answer(200, settlePreviewJSON(t, x, 1)),
		"GET /v1/principal-names":                                              answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery","kind":"human"}]}`, x.by)),
	}}
}

// settleForm is a form's fields with the token, a version and a key.
func settleForm(token string, more ...string) url.Values {
	v := url.Values{"csrf_token": {token}, "if_match": {`"4"`}, "idempotency_key": {uuid.NewString()}}
	for i := 0; i+1 < len(more); i += 2 {
		v.Set(more[i], more[i+1])
	}
	return v
}

// TestSettleOrderStubbed: an order's settlements from a stub: the latest
// in force offered for reversal, a reversed one with its reversal's
// entry, a next page that offers no reversal; the form, a settlement that
// found nothing, one refused said with a fresh key and the order's
// version read again, one whose year and period are not ones said on
// their fields with the key kept; a reversal refused; a person who may
// only read is offered nothing and barred from the form; a closed order
// is offered nothing.
func TestSettleOrderStubbed(t *testing.T) {
	t.Parallel()
	x := newSettleStub()
	st := settleStubbed(t, x, settlePermissions...)
	order := x.order.String()
	var sent sentCall
	_, b, token := stubStack(t, st)

	list := b.get(ui.IntOrderSettlementsPath(order) + "?done=nothing")
	status(t, "the settlements", list, http.StatusOK)
	holds(t, "the settlements", list.page(t).mainText(), "Nothing was left to settle", "100000043", "Reverses entry 100000042", "Avery")
	if !strings.Contains(list.body, ui.SettlementReversePath(order, x.settled.String())) || !strings.Contains(list.body, "page=s2") {
		t.Error("the settlements: got no reversal of the latest in force or no next page")
	}
	next := b.get(ui.IntOrderSettlementsPath(order) + "?page=s2")
	if strings.Contains(next.body, "settle-reverse") {
		t.Error("a next page: got the reversal offered, want it on the first page only")
	}

	st.routes["POST /v1/internal-orders/"] = receive(&sent, 200, mrpBody(t, &gen.InternalOrderSettlementResult{InternalOrderID: x.order,
		InternalOrderCode: "FAIR-26", LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriod: 5}))
	nothing := b.do(http.MethodPost, ui.IntOrderSettlePath(order), settleForm(token, ui.FieldYear, "2026", ui.FieldPeriod, "5"))
	if nothing.location() != ui.IntOrderSettlementsPath(order)+"?done=nothing" {
		t.Errorf("nothing settled: got to %q, want the settlements saying so", nothing.location())
	}
	if sent.body != `{"fiscal_year":2026,"fiscal_period":5}` || sent.ifMatch != `"4"` {
		t.Errorf("settleInternalOrder: got %s at %s, want the period at the form's version", sent.body, sent.ifMatch)
	}

	v := settleForm(token, ui.FieldYear, "", ui.FieldPeriod, "17")
	invalid := b.do(http.MethodPost, ui.IntOrderSettlePath(order), v)
	status(t, "invalid", invalid, http.StatusUnprocessableEntity)
	holds(t, "invalid", invalid.page(t).mainText(), "Enter the fiscal year.", "Enter a period from 1 to 16.")
	if got := field(invalid.page(t).form(ui.IntOrderSettlePath(order)), "idempotency_key"); got != v.Get("idempotency_key") {
		t.Errorf("invalid: got key %q, want the form's kept", got)
	}

	st.routes["POST /v1/internal-orders/"] = answer(409, problemJSON(409, "controlling.settlement_rule_missing"))
	v = settleForm(token, ui.FieldYear, "2026", ui.FieldPeriod, "5")
	refused := b.do(http.MethodPost, ui.IntOrderSettlePath(order), v)
	status(t, "refused", refused, http.StatusConflict)
	holds(t, "refused", refused.page(t).mainText(), "The order was not settled", "The order has no settlement rule")
	if got := field(refused.page(t).form(ui.IntOrderSettlePath(order)), "idempotency_key"); got == v.Get("idempotency_key") || got == "" {
		t.Errorf("refused: got key %q, want a fresh one", got)
	}

	st.routes["POST /v1/internal-orders/"] = answer(409, problemJSON(409, "controlling.settlement_not_latest"))
	rr := b.do(http.MethodPost, ui.SettlementReversePath(order, x.reversed.String()), settleForm(token))
	status(t, "a reversal refused", rr, http.StatusConflict)
	holds(t, "a reversal refused", rr.page(t).mainText(), "The settlement was not reversed", "A later settlement of the order is in force")

	_, reader, _ := stubStack(t, settleStubbed(t, x, "controlling.order.read"))
	ro := reader.get(ui.IntOrderSettlementsPath(order))
	if strings.Contains(ro.body, ui.IntOrderSettlePath(order)+`"`) || strings.Contains(ro.body, "settle-reverse") {
		t.Error("a reader: got the ways to settle or reverse offered")
	}
	barred := reader.get(ui.IntOrderSettlePath(order))
	status(t, "a reader at the form", barred, http.StatusForbidden)
	holds(t, "a reader at the form", barred.page(t).mainText(), "You may not settle internal orders.")
	status(t, "a reader's settlement", reader.do(http.MethodPost, ui.IntOrderSettlePath(order), settleForm(reader.csrf())), http.StatusForbidden)

	closed := settleStubbed(t, x, settlePermissions...)
	closed.routes["GET /v1/internal-orders/"] = answer(200, settleOrderJSON(t, x, "closed"))
	_, cb, _ := stubStack(t, closed)
	if c := cb.get(ui.IntOrderSettlementsPath(order)); strings.Contains(c.body, "settle-reverse") {
		t.Error("a closed order: got its reversal offered")
	}
}

// TestSettleRunsStubbed: the runs' list with its tabs, a next page, a
// reversal still running and a status unknown; a run's page with its
// orders, their refusals in the person's words or the API's, its failure
// and its reversal's; the poll of a run still running; a run reversed
// refused said on its page; a preview refused, one with nothing to
// start, a run's start refused with a fresh key, an Operation that names
// no run.
func TestSettleRunsStubbed(t *testing.T) {
	t.Parallel()
	x := newSettleStub()
	st := settleStubbed(t, x, settlePermissions...)
	_, b, token := stubStack(t, st)

	runs := b.get(ui.SettlementRunsPath + "?status=completed&legal_entity_id=" + x.company.String())
	status(t, "the runs", runs, http.StatusOK)
	holds(t, "the runs", runs.page(t).mainText(), "2000", "Completed", "Running", "paused")
	if !strings.Contains(runs.body, "page=r2") || !strings.Contains(runs.body, `href="/settlement-runs/new?legal_entity_id=`) {
		t.Error("the runs: got no next page or no new run")
	}

	run := b.get(ui.SettlementRunPath(x.run.String()))
	status(t, "the run", run, http.StatusOK)
	holds(t, "the run", run.page(t).mainText(), "FAIR-26", "100000043", "NO-RULE", "You do not have the permission this needs.", "Detail of controlling.unknown_reason")
	if !strings.Contains(run.body, "settle-run-reverse") || !strings.Contains(run.body, "page=o2") {
		t.Error("the run: got no reversal or no next page of orders")
	}

	failed := settleStubbed(t, x, settlePermissions...)
	failed.routes["GET /v1/internal-order-settlement-runs/"] = answer(200, settleRunJSON(t, x, x.run, "failed", func(r *gen.InternalOrderSettlementRun) {
		r.Error = gen.NewOptInternalOrderSettlementRunRefusal(gen.InternalOrderSettlementRunRefusal{Code: "platform.internal", Detail: "boom"})
		rv := settleReversalOf(x, "failed")
		rv.Outcome = gen.NewOptString("partly_reversed")
		rv.Error = gen.NewOptInternalOrderSettlementRunRefusal(gen.InternalOrderSettlementRunRefusal{Code: "x.unknown", Detail: "Something odd."})
		r.Reversal = gen.NewOptInternalOrderSettlementRunReversal(rv)
	}))
	_, fb, _ := stubStack(t, failed)
	f := fb.get(ui.SettlementRunPath(x.run.String()))
	holds(t, "a run failed", f.page(t).mainText(), "The run failed", "An error outlasted its retries", "The reversal failed", "Something odd.",
		"Partly reversed")
	poll := fb.get(ui.SettlementRunStatusPath(x.queued.String()), "HX-Request", "true")
	status(t, "polled while it waits", poll, http.StatusNoContent)

	st.routes["POST /v1/internal-order-settlement-runs/"] = answer(409, problemJSON(409, "controlling.settlement_run_reversed"))
	rr := b.do(http.MethodPost, ui.SettlementRunReversePath(x.run.String()), settleForm(token))
	status(t, "a run's reversal refused", rr, http.StatusConflict)
	holds(t, "a run's reversal refused", rr.page(t).mainText(), "The run was not reversed", "The run's reversal was asked for already.")

	preview := ui.NewSettlementRunFor(url.Values{ui.FieldCompany: {x.company.String()}, ui.FieldYear: {"2026"}, ui.FieldPeriod: {"5"}})
	st.routes["POST /v1/internal-order-settlement-runs"] = answer(409, problemJSON(409, "controlling.settlement_run_in_progress"))
	start := settleForm(token, ui.FieldCompany, x.company.String(), ui.FieldYear, "2026", ui.FieldPeriod, "5")
	refused := b.do(http.MethodPost, ui.NewSettlementRunPath, start)
	status(t, "a start refused", refused, http.StatusConflict)
	holds(t, "a start refused", refused.page(t).mainText(), "The run was not started", "queued or running", "What the run would settle")
	if got := field(formByID(t, refused.page(t), "settle-run-start"), "idempotency_key"); got == start.Get("idempotency_key") {
		t.Error("a start refused: got the key sent, want a fresh one")
	}
	st.routes["POST /v1/internal-order-settlement-runs"] = answer(202, operationJSON(uuid.New(), "controlling.settlement_run", "queued", `null`, ""))
	if lost := b.do(http.MethodPost, ui.NewSettlementRunPath, start); lost.location() != ui.SettlementRunsPath {
		t.Errorf("an Operation without its run: got to %q, want the list", lost.location())
	}
	invalid := b.do(http.MethodPost, ui.NewSettlementRunPath, settleForm(token, ui.FieldCompany, "x", ui.FieldYear, "26"))
	status(t, "a start invalid", invalid, http.StatusUnprocessableEntity)
	holds(t, "a start invalid", invalid.page(t).mainText(), "Choose the company.", "Enter a fiscal year from 1900 to 2999.", "Enter the period.")

	st.routes["POST /v1/internal-order-settlement-runs/preview"] = answer(200, settlePreviewJSON(t, x, 0))
	none := b.get(preview)
	holds(t, "nothing to start", none.page(t).mainText(), "there is no run to start")
	st.routes["POST /v1/internal-order-settlement-runs/preview"] = answer(422, problemJSON(422, "controlling.period_not_regular"))
	pr := b.get(preview)
	status(t, "a preview refused", pr, http.StatusUnprocessableEntity)
	holds(t, "a preview refused", pr.page(t).mainText(), "The run could not be previewed", "no regular posting period")
	form := b.get(ui.NewSettlementRunPath)
	status(t, "the form", form, http.StatusOK)
	if got := field(form.page(t).form(ui.NewSettlementRunPath), ui.FieldYear); got != "2026" {
		t.Errorf("the form: got year %q, want the only company's", got)
	}
	asked := b.get(ui.NewSettlementRunPath + "?fiscal_year=2026&period=")
	status(t, "a preview without its period", asked, http.StatusUnprocessableEntity)
	holds(t, "a preview without its period", asked.page(t).mainText(), "Enter the period.")
}

// TestSettleUnavailable: an API that cannot answer makes each page
// unavailable, never a half page; its 401 signs the person in again; an
// order or a run refused is said on a page of its own, one it does not
// know is not found; a list refused is said in its place; an address or
// a form that is not the page's is refused.
func TestSettleUnavailable(t *testing.T) {
	t.Parallel()
	x := newSettleStub()
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	challenge := answer(401, problemJSON(401, "identity.unauthenticated"))
	order, runP := x.order.String(), ui.SettlementRunPath(x.run.String())
	settlements, settle, reverse := ui.IntOrderSettlementsPath(order), ui.IntOrderSettlePath(order), ui.SettlementReversePath(order, x.settled.String())
	preview := ui.NewSettlementRunFor(url.Values{ui.FieldCompany: {x.company.String()}, ui.FieldYear: {"2026"}, ui.FieldPeriod: {"5"}})
	runOrders := "GET /v1/internal-order-settlement-runs/" + x.run.String() + "/orders"
	for name, tc := range map[string]struct {
		route, method, path string
		status              int
	}{
		"settlements: who am I":       {"GET /v1/me", http.MethodGet, settlements, http.StatusSeeOther},
		"settlements: order":          {"GET /v1/internal-orders/", http.MethodGet, settlements, http.StatusServiceUnavailable},
		"settlements":                 {"GET /v1/internal-orders/" + order + "/settlements", http.MethodGet, settlements, http.StatusServiceUnavailable},
		"reverse: who am I":           {"GET /v1/me", http.MethodPost, reverse, http.StatusSeeOther},
		"reverse":                     {"POST /v1/internal-orders/", http.MethodPost, reverse, http.StatusServiceUnavailable},
		"form: who am I":              {"GET /v1/me", http.MethodGet, settle, http.StatusSeeOther},
		"form: order":                 {"GET /v1/internal-orders/", http.MethodGet, settle, http.StatusServiceUnavailable},
		"settle: who am I":            {"GET /v1/me", http.MethodPost, settle, http.StatusSeeOther},
		"settle":                      {"POST /v1/internal-orders/", http.MethodPost, settle, http.StatusServiceUnavailable},
		"runs: who am I":              {"GET /v1/me", http.MethodGet, ui.SettlementRunsPath, http.StatusSeeOther},
		"runs":                        {"GET /v1/internal-order-settlement-runs", http.MethodGet, ui.SettlementRunsPath, http.StatusServiceUnavailable},
		"run: who am I":               {"GET /v1/me", http.MethodGet, runP, http.StatusSeeOther},
		"run":                         {"GET /v1/internal-order-settlement-runs/", http.MethodGet, runP, http.StatusServiceUnavailable},
		"run: orders":                 {runOrders, http.MethodGet, runP, http.StatusServiceUnavailable},
		"run reverse: who am I":       {"GET /v1/me", http.MethodPost, ui.SettlementRunReversePath(x.run.String()), http.StatusSeeOther},
		"run reverse":                 {"POST /v1/internal-order-settlement-runs/", http.MethodPost, ui.SettlementRunReversePath(x.run.String()), http.StatusServiceUnavailable},
		"new run: who am I":           {"GET /v1/me", http.MethodGet, preview, http.StatusSeeOther},
		"new run: preview":            {"POST /v1/internal-order-settlement-runs/preview", http.MethodGet, preview, http.StatusServiceUnavailable},
		"start: who am I":             {"GET /v1/me", http.MethodPost, ui.NewSettlementRunPath, http.StatusSeeOther},
		"start":                       {"POST /v1/internal-order-settlement-runs", http.MethodPost, ui.NewSettlementRunPath, http.StatusServiceUnavailable},
		"run reverse refused: run":    {"GET /v1/internal-order-settlement-runs/", http.MethodPost, ui.SettlementRunReversePath(x.run.String()), http.StatusServiceUnavailable},
		"settle refused: order":       {"GET /v1/internal-orders/", http.MethodPost, settle, http.StatusServiceUnavailable},
		"settle invalid: order":       {"GET /v1/internal-orders/", http.MethodPost, settle + "#invalid", http.StatusServiceUnavailable},
		"start refused: preview":      {"POST /v1/internal-order-settlement-runs/preview", http.MethodPost, ui.NewSettlementRunPath, http.StatusServiceUnavailable},
		"reverse refused: order read": {"GET /v1/internal-orders/", http.MethodPost, reverse, http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := settleStubbed(t, x, settlePermissions...)
			refused := answer(409, problemJSON(409, "controlling.settlement_reversed"))
			st.routes["POST /v1/internal-orders/"], st.routes["POST /v1/internal-order-settlement-runs/"] = refused, refused
			st.routes["POST /v1/internal-order-settlement-runs"] = refused
			st.routes[tc.route] = unavailable
			if strings.HasSuffix(name, "who am I") {
				st.routes[tc.route] = challenge
			}
			_, b, token := stubStack(t, st)
			var r response
			if tc.method == http.MethodGet {
				r = b.get(tc.path)
			} else {
				path, year := tc.path, "2026"
				if p, ok := strings.CutSuffix(path, "#invalid"); ok {
					path, year = p, ""
				}
				r = b.do(tc.method, path, settleForm(token, ui.FieldCompany, x.company.String(), ui.FieldYear, year, ui.FieldPeriod, "5"))
			}
			status(t, name, r, tc.status)
		})
	}
	settleRefusedPages(t, x)
}

// settleRefusedPages: an order or a run refused or not found, a list
// refused, an address or a form that is not the page's.
func settleRefusedPages(t *testing.T, x settleStub) {
	t.Helper()
	order := x.order.String()
	for name, tc := range map[string]struct {
		route, path string
		status      int
	}{
		"order refused":   {"GET /v1/internal-orders/", ui.IntOrderSettlementsPath(order), http.StatusForbidden},
		"order not found": {"GET /v1/internal-orders/", ui.IntOrderSettlePath(order), http.StatusNotFound},
		"list refused":    {"GET /v1/internal-orders/" + order + "/settlements", ui.IntOrderSettlementsPath(order), http.StatusForbidden},
		"run refused":     {"GET /v1/internal-order-settlement-runs/", ui.SettlementRunPath(x.run.String()), http.StatusForbidden},
		"run not found":   {"GET /v1/internal-order-settlement-runs/", ui.SettlementRunPath(x.run.String()), http.StatusNotFound},
		"orders refused": {"GET /v1/internal-order-settlement-runs/" + x.run.String() + "/orders", ui.SettlementRunPath(x.run.String()),
			http.StatusForbidden},
		"runs refused":    {"GET /v1/internal-order-settlement-runs", ui.SettlementRunsPath, http.StatusForbidden},
		"runs company":    {"", ui.SettlementRunsPath + "?legal_entity_id=x", http.StatusBadRequest},
		"settlements id":  {"", "/internal-orders/x/settlements", http.StatusNotFound},
		"form id":         {"", "/internal-orders/x/settle", http.StatusNotFound},
		"run id":          {"", "/settlement-runs/x", http.StatusNotFound},
		"a reader's runs": {"reader", ui.NewSettlementRunPath, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			perms := settlePermissions
			if tc.route == "reader" {
				perms, tc.route = []string{"controlling.order.read"}, ""
			}
			st := settleStubbed(t, x, perms...)
			if tc.route != "" {
				st.routes[tc.route] = answer(tc.status, problemJSON(tc.status, "identity.permission_missing"))
			}
			_, b, _ := stubStack(t, st)
			status(t, name, b.get(tc.path), tc.status)
		})
	}
	_, b, token := stubStack(t, settleStubbed(t, x, settlePermissions...))
	for _, path := range []string{ui.IntOrderSettlePath(order), ui.SettlementReversePath(order, x.settled.String()), ui.NewSettlementRunPath,
		ui.SettlementRunReversePath(x.run.String())} {
		status(t, "a form without its key at "+path, b.do(http.MethodPost, path, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	}
	for _, path := range []string{"/internal-orders/x/settle", "/internal-orders/x/settlements/y/reverse", "/settlement-runs/x/reverse"} {
		status(t, "a form of no id at "+path, b.do(http.MethodPost, path, url.Values{"csrf_token": {token}}), http.StatusNotFound)
	}
}
