package controlling_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/controlling"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// Settlement runs (ADR-0064 As built T60l): a company's orders settled up
// to a period in one run, each through the single order's settlement.

const runsPath = "/v1/internal-order-settlement-runs"

func runBody(le uuid.UUID, year, period int, orders ...string) string {
	named := ""
	if len(orders) > 0 {
		named = fmt.Sprintf(`, "internal_order_ids": ["%s"]`, strings.Join(orders, `", "`))
	}
	return fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": %d, "fiscal_period": %d%s}`, le, year, period, named)
}

// startRun starts a run and returns the workflow's input for it.
func (p plan) startRun(t *testing.T, body string) workflows.SettlementInput {
	t.Helper()
	o, _ := p.Must(202, "POST", runsPath, body, "")
	return workflows.SettlementInput{TenantID: p.Tenant.ID, RunID: uuid.MustParse(strings.TrimPrefix(o["resource"].(string), runsPath+"/")),
		OperationID: uuid.MustParse(o["id"].(string))}
}

// work is the run's activities, each committing a step as its requester.
func work(t *testing.T) *workflows.Settlements {
	t.Helper()
	return &workflows.Settlements{Pool: pgtest.Pool(t), AppRole: "erp_app", WorkerRole: "erp_worker", Runs: app.Controlling(app.Config{}),
		Actors: identity.Actors{}}
}

// step runs one step of a run's work in a transaction rolled back after
// it, as the tenant's person.
func (p plan) step(t *testing.T, fn func(ctx context.Context, e *controlling.Endpoints) error) error {
	t.Helper()
	return apitest.InRequest(t, p.Tenant, p.Tenant.Human, func(ctx context.Context) error { return fn(ctx, app.Controlling(app.Config{})) })
}

// carryOut carries a run out as its workflow does: plan, each batch,
// finish.
func (p plan) carryOut(t *testing.T, in workflows.SettlementInput) {
	t.Helper()
	ctx, w := context.Background(), work(t)
	batches, err := w.PlanSettlementRun(ctx, in)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	for _, b := range batches {
		if err := w.SettleSettlementBatch(ctx, in, b); err != nil {
			t.Fatalf("batch %d: %v", b, err)
		}
	}
	if err := w.FinishSettlementRun(ctx, in); err != nil {
		t.Fatalf("finish: %v", err)
	}
}

// settlementRunLine is a run as "status selected/settled/nothing/refused/pending
// amount".
func settlementRunLine(m map[string]any) string {
	amount := "none"
	if a, ok := m["amount_settled"].(map[string]any); ok {
		amount = fmt.Sprint(a["amount"], " ", a["currency"])
	}
	return fmt.Sprintf("%v %v/%v/%v/%v/%v %s", m["status"], m["orders_selected"], m["orders_settled"], m["orders_nothing_to_settle"],
		m["orders_refused"], m["orders_pending"], amount)
}

// runOrders lists a run's orders as "code outcome detail".
func (p plan) runOrders(t *testing.T, run uuid.UUID, query string) []string {
	t.Helper()
	page, _ := p.Must(200, "GET", fmt.Sprint(runsPath, "/", run, "/orders", query), "", "")
	var out []string
	for _, it := range apitest.List(t, page, "items") {
		m := it.(map[string]any)
		detail := ""
		if s, ok := m["settlement"].(map[string]any); ok {
			detail = settlementLine(s)
		}
		if r, ok := m["refusal"].(map[string]any); ok {
			detail = fmt.Sprint(r["code"])
		}
		out = append(out, fmt.Sprint(m["internal_order_code"], " ", m["outcome"], " ", detail))
	}
	if _, ok := page["next_page_token"]; ok {
		out = append(out, "next")
	}
	return out
}

// previewLines reads a preview page as its totals, then "code outcome
// receiver amount accounts refusal" per order, then "next" with the token.
func (p plan) previewLines(t *testing.T, body, query string) ([]string, string) {
	t.Helper()
	m, _ := p.Must(200, "POST", runsPath+"/preview"+query, body, "")
	a := m["amount"].(map[string]any)
	out := []string{fmt.Sprintf("%v/%v on %v: %v selected, %v to settle, %v refused, %v %v", m["fiscal_year"], m["fiscal_period"], m["posting_date"],
		m["orders_selected"], m["orders_to_settle"], m["orders_refused"], a["amount"], a["currency"])}
	for _, it := range apitest.List(t, m, "items") {
		o := it.(map[string]any)
		amount, refusal := "-", "-"
		if v, ok := o["amount"].(map[string]any); ok {
			amount = fmt.Sprint(v["amount"])
		}
		if r, ok := o["refusal"].(map[string]any); ok {
			refusal = fmt.Sprint(r["code"])
		}
		out = append(out, fmt.Sprintf("%v %v %v %s %v %s", o["internal_order_code"], o["outcome"], o["receiver_cost_center_code"], amount, o["account_count"], refusal))
	}
	next, _ := m["next_page_token"].(string)
	if next != "" {
		out = append(out, "next")
	}
	return out, next
}

// runScene is company 2000 with orders A and B ruled to Sales and charged
// in May (B on two accounts), C released without a rule and charged, D
// ruled without costs and E only created.
type runScene struct {
	plan
	a, b, c, d, e string
}

func runSetup(t *testing.T) runScene {
	t.Helper()
	p := setup(t)
	s := runScene{plan: p}
	it := p.Account(t, "2000", "530000")
	s.a, _ = p.ruledOrder(t, "A", p.c.Sales)
	s.b, _ = p.ruledOrder(t, "B", p.c.Sales)
	s.c = p.releasedOrder(t, "C")
	s.d, _ = p.ruledOrder(t, "D", p.c.Sales)
	s.e = p.order(t, "E")
	p.charge(t, s.a, "2026-05-10", p.office, "100.00")
	p.charge(t, s.b, "2026-05-11", p.office, "30.00")
	p.charge(t, s.b, "2026-05-12", it, "20.00")
	p.charge(t, s.c, "2026-05-13", p.office, "30.00")
	return s
}

func TestSettlementRunPreview(t *testing.T) {
	s := runSetup(t)
	body := runBody(s.DE, 2026, 5)
	t.Run("every released order with a balance", func(t *testing.T) {
		got, _ := s.in(t).previewLines(t, body, "")
		want(t, "the preview", strings.Join(got, "; "), "2026/5 on 2026-05-31: 3 selected, 2 to settle, 1 refused, 150.00 EUR; "+
			"A settle 2000 100.00 1 -; B settle 2000 50.00 2 -; C refused <nil> 30.00 1 controlling.settlement_rule_missing")
	})
	t.Run("a page after the first", func(t *testing.T) {
		p := s.in(t)
		first, next := p.previewLines(t, body, "?page_size=2")
		want(t, "the first page", strings.Join(first[1:], "; "), "A settle 2000 100.00 1 -; B settle 2000 50.00 2 -; next")
		second, _ := p.previewLines(t, body, "?page_size=2&page_token="+next)
		want(t, "the second page", strings.Join(second, "; "), "2026/5 on 2026-05-31: 3 selected, 2 to settle, 1 refused, 150.00 EUR; "+
			"C refused <nil> 30.00 1 controlling.settlement_rule_missing")
		p.Problem(400, "request.invalid_page_token", "POST", runsPath+"/preview?page_token="+next, runBody(s.DE, 2026, 6), "")
	})
	t.Run("the orders named, whatever their status or balance", func(t *testing.T) {
		got, _ := s.in(t).previewLines(t, runBody(s.DE, 2026, 5, s.e, s.d), "")
		want(t, "the named orders", strings.Join(got, "; "), "2026/5 on 2026-05-31: 2 selected, 0 to settle, 1 refused, 0.00 EUR; "+
			"D nothing_to_settle 2000 - 0 -; E refused <nil> - 0 controlling.internal_order_not_released")
	})
	t.Run("an order settled up to a later period, and a receiver not valid on the period's last day", func(t *testing.T) {
		p := s.in(t)
		late, latePath := p.ruledOrder(t, "LATE", p.c.Sales)
		p.charge(t, late, "2026-06-10", p.office, "5.00")
		p.Must(200, "POST", latePath+":settle", settleBody(2026, 6), `"3"`)
		got, _ := p.previewLines(t, runBody(s.DE, 2026, 5, late), "")
		want(t, "an order settled up to June", got[1], "LATE refused 2000 - 0 controlling.settlement_period_before_last")
		later := p.center(t, "9100", "2026-06-01")
		ended, _ := p.ruledOrder(t, "ENDED", later)
		p.charge(t, ended, "2026-05-10", p.office, "5.00")
		got, _ = p.previewLines(t, runBody(s.DE, 2026, 5, ended), "")
		want(t, "a receiver valid from June", got[1], "ENDED refused 9100 5.00 1 controlling.settlement_receiver_not_valid")
	})
	t.Run("refusals", func(t *testing.T) {
		p := s.in(t)
		m := p.Problem(422, "request.reference_not_found", "POST", runsPath+"/preview", runBody(uuid.New(), 2026, 5), "")
		want(t, "the unknown company's field", reason(t, m), "legal_entity_id not_found")
		m = p.Problem(422, "controlling.settlement_run_orders_invalid", "POST", runsPath+"/preview", runBody(s.DE, 2026, 5, s.a, uuid.NewString()), "")
		want(t, "the unknown order's field", reason(t, m), "internal_order_ids[1] unknown")
		p.Problem(422, "controlling.period_not_regular", "POST", runsPath+"/preview", runBody(s.DE, 2026, 13), "")
		p.Problem(400, "request.invalid_body", "POST", runsPath+"/preview", runBody(s.DE, 2026, 5, s.a, s.a), "")
		p.Problem(422, "ledger.no_fiscal_period", "POST", runsPath+"/preview", runBody(s.DE, 1999, 5), "")
	})
}

func TestSettlementRun(t *testing.T) {
	s := runSetup(t)
	body := runBody(s.DE, 2026, 5)
	in := s.startRun(t, body)
	runURL := fmt.Sprint(runsPath, "/", in.RunID)
	t.Run("one run of a company at a time", func(t *testing.T) {
		m := s.in(t).Problem(409, "controlling.settlement_run_in_progress", "POST", runsPath, body, "")
		want(t, "the run in progress named", strings.Contains(m["detail"].(string), in.RunID.String()), true)
	})
	t.Run("queued", func(t *testing.T) {
		p := s.in(t)
		m, tag := p.Must(200, "GET", runURL, "", "")
		want(t, "the queued run", settlementRunLine(m), "queued <nil>/<nil>/<nil>/<nil>/<nil> none")
		want(t, "its ETag", tag, `"1"`)
		want(t, "its orders before it starts", strings.Join(p.runOrders(t, in.RunID, ""), "; "), "")
	})
	s.carryOut(t, in)
	t.Run("two orders settled, the one without a rule refused", func(t *testing.T) {
		p := s.in(t)
		m, _ := p.Must(200, "GET", runURL, "", "")
		want(t, "the completed run", settlementRunLine(m), "completed 3/2/0/1/0 150.00 EUR")
		want(t, "its period's end", fmt.Sprint(m["posting_date"], " ", m["company_code"], " ", m["operation_id"]), "2026-05-31 2000 "+in.OperationID.String())
		want(t, "its orders", strings.Join(p.runOrders(t, in.RunID, ""), "; "), "A settled 2026/5 on 2026-05-31 to 2000: 100.00 EUR on 1 account(s); "+
			"B settled 2026/5 on 2026-05-31 to 2000: 50.00 EUR on 2 account(s); C refused controlling.settlement_rule_missing")
		want(t, "its refused order", strings.Join(p.runOrders(t, in.RunID, "?outcome=refused"), "; "), "C refused controlling.settlement_rule_missing")
		want(t, "a page of its orders", strings.Join(p.runOrders(t, in.RunID, "?page_size=1"), "; "),
			"A settled 2026/5 on 2026-05-31 to 2000: 100.00 EUR on 1 account(s); next")
		o, _ := p.Must(200, "GET", "/v1/operations/"+in.OperationID.String(), "", "")
		want(t, "its Operation", o["status"], any("succeeded"))
		want(t, "A's balance", strings.Join(balancesOf(t, p, s.a), "; "), "totals 100.00 100.00 0.00 EUR")
	})
	again := s.startRun(t, body)
	s.carryOut(t, again)
	t.Run("the period run again settles nothing twice", func(t *testing.T) {
		p := s.in(t)
		m, _ := p.Must(200, "GET", fmt.Sprint(runsPath, "/", again.RunID), "", "")
		want(t, "the second run", settlementRunLine(m), "completed 1/0/0/1/0 0.00 EUR")
		var settlements int
		pgtest.Scan(t, `SELECT count(*) FROM controlling.order_settlement WHERE tenant_id = $1`, []any{p.Tenant.ID}, &settlements)
		want(t, "settlements in all", settlements, 2)
	})
	t.Run("listed", func(t *testing.T) {
		p := s.in(t)
		query := runsPath + "?status=completed&legal_entity_id=" + s.DE.String()
		page, _ := p.Must(200, "GET", query+"&page_size=1", "", "")
		want(t, "the first run listed", apitest.List(t, page, "items")[0].(map[string]any)["id"], any(in.RunID.String()))
		next, _ := p.Must(200, "GET", query+"&page_size=1&page_token="+page["next_page_token"].(string), "", "")
		want(t, "the second run listed", apitest.List(t, next, "items")[0].(map[string]any)["id"], any(again.RunID.String()))
		none, _ := p.Must(200, "GET", runsPath+"?status=queued", "", "")
		want(t, "queued runs", len(apitest.List(t, none, "items")), 0)
		p.Problem(400, "request.invalid_order_by", "GET", runsPath+"?order_by=status", "", "")
		p.Problem(400, "request.invalid_order_by", "GET", fmt.Sprint(runsPath, "/", in.RunID, "/orders?order_by=outcome"), "", "")
		p.Problem(404, "request.not_found", "GET", fmt.Sprint(runsPath, "/", uuid.New()), "", "")
		p.Problem(404, "request.not_found", "GET", fmt.Sprint(runsPath, "/", uuid.New(), "/orders"), "", "")
	})
}

// balancesOf is an order's 2026 totals as "totals debit credit balance
// currency".
func balancesOf(t *testing.T, c plan, order string) []string {
	t.Helper()
	page, _ := c.Must(200, "GET", "/v1/internal-order-balances?fiscal_year=2026&internal_order_id="+order, "", "")
	tot := page["totals"].(map[string]any)
	amount := func(k string) any { return tot[k].(map[string]any)["amount"] }
	return []string{fmt.Sprint("totals ", amount("debit"), " ", amount("credit"), " ", amount("balance"), " ", tot["balance"].(map[string]any)["currency"])}
}

// TestSettlementRunPeriodNotOpen (batch 100F, the run beside the period
// lock and the close): a run of a period closed, or locked as a signed-off
// period is (ADR-0058), after it started refuses each order the ledger
// refuses with the ledger's own problem (409 ledger.period_not_open),
// reports it as the order's outcome and completes; it posts nothing into
// the period.
func TestSettlementRunPeriodNotOpen(t *testing.T) {
	for _, status := range []string{"closed", "locked"} {
		t.Run(status, func(t *testing.T) {
			s := runSetup(t)
			in := s.startRun(t, runBody(s.DE, 2026, 5))
			periods, _ := s.Must(200, "GET", fmt.Sprintf("/v1/fiscal-periods?legal_entity_id=%s&fiscal_year=2026&order_by=period&page_size=5", s.DE), "", "")
			may := apitest.List(t, periods, "items")[4].(map[string]any)
			path := "/v1/fiscal-periods/" + may["id"].(string)
			_, tag := s.Must(200, "POST", path+":close", "", fmt.Sprintf(`"%v"`, may["version"]))
			if status == "locked" {
				s.Tenant.Grant(t, "ledger.period.lock", s.Tenant.Human)
				s.Must(200, "POST", path+":lock", "", tag)
			}
			s.carryOut(t, in)
			m, _ := s.Must(200, "GET", fmt.Sprint(runsPath, "/", in.RunID), "", "")
			want(t, "the run", settlementRunLine(m), "completed 3/0/0/3/0 0.00 EUR")
			want(t, "its orders", strings.Join(s.runOrders(t, in.RunID, ""), "; "),
				"A refused ledger.period_not_open; B refused ledger.period_not_open; C refused controlling.settlement_rule_missing")
			var posted int
			pgtest.Scan(t, `SELECT count(*) FROM ledger.journal_entry WHERE tenant_id = $1 AND posting_date >= '2026-05-01' AND posting_date <= '2026-05-31'
				AND source_context = 'controlling'`, []any{s.Tenant.ID}, &posted)
			want(t, "the settlements posted into May", posted, 0)
		})
	}
}

// TestSettlementRunTwice: each step run again after a commit whose
// completion was lost finds its work done: the plan returns the same
// batches, a batch settles no order twice, a finish or failure of a run
// that ended changes nothing.
func TestSettlementRunTwice(t *testing.T) {
	s := runSetup(t)
	in := s.startRun(t, runBody(s.DE, 2026, 5))
	ctx, w := context.Background(), work(t)
	for range 2 {
		b, err := w.PlanSettlementRun(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		want(t, "the run's batches", fmt.Sprint(b), "[0]")
	}
	for range 2 {
		if err := w.SettleSettlementBatch(ctx, in, 0); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := w.FinishSettlementRun(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	runURL := fmt.Sprint(runsPath, "/", in.RunID)
	m, _ := s.Must(200, "GET", runURL, "", "")
	want(t, "the run carried out twice", settlementRunLine(m), "completed 3/2/0/1/0 150.00 EUR")
	if err := w.FailSettlementRun(ctx, in, *problem.Conflict("test.late", "Late.")); err != nil {
		t.Fatal(err)
	}
	b, err := w.PlanSettlementRun(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "an ended run's batches", len(b), 0)
	m, _ = s.Must(200, "GET", runURL, "", "")
	want(t, "the completed run after a late failure", settlementRunLine(m), "completed 3/2/0/1/0 150.00 EUR")
}

// TestSettlementRunStopped: a run whose Operation is cancelled is refused
// at its next step and failed, its Operation staying cancelled; one that
// fails otherwise fails its Operation; a finish before every order has an
// outcome is an error; and a run read as its requester who may no longer
// act in its company, or of a year no longer set up, fails.
func TestSettlementRunStopped(t *testing.T) {
	s := runSetup(t)
	in := s.startRun(t, runBody(s.DE, 2026, 5))
	run := in.RunID
	t.Run("finished early", func(t *testing.T) {
		if err := s.step(t, func(ctx context.Context, e *controlling.Endpoints) error {
			if _, err := e.PlanSettlementRun(ctx, run); err != nil {
				return err
			}
			return e.FinishSettlementRun(ctx, run)
		}); err == nil || !strings.Contains(err.Error(), "3 orders without an outcome") {
			t.Errorf("a finish before the batches: got %v, want the orders without an outcome", err)
		}
	})
	path := "/v1/operations/" + in.OperationID.String()
	_, tag := s.Must(200, "GET", path, "", "")
	s.Must(200, "POST", path+":cancel", "", tag)
	for name, fn := range map[string]func(ctx context.Context, e *controlling.Endpoints) error{
		"plan": func(ctx context.Context, e *controlling.Endpoints) error {
			_, err := e.PlanSettlementRun(ctx, run)
			return err
		},
		"batch":  func(ctx context.Context, e *controlling.Endpoints) error { return e.SettleSettlementBatch(ctx, run, 0) },
		"finish": func(ctx context.Context, e *controlling.Endpoints) error { return e.FinishSettlementRun(ctx, run) },
	} {
		t.Run(name+" of a cancelled run", func(t *testing.T) {
			if name != "plan" {
				pgtest.Exec(t, `UPDATE controlling.settlement_run SET status = 'running', selected_order_ids = '{}', version = version + 1 WHERE tenant_id = $1 AND id = $2
					AND status = 'queued'`, s.Tenant.ID, run)
			}
			err := s.step(t, fn)
			want(t, "the refusal", problem.From(err).Code, "controlling.settlement_run_cancelled")
		})
	}
	ctx, w := context.Background(), work(t)
	if err := w.FailSettlementRun(ctx, in, *problem.Conflict("controlling.settlement_run_cancelled", "Cancelled.")); err != nil {
		t.Fatal(err)
	}
	m, _ := s.Must(200, "GET", fmt.Sprint(runsPath, "/", run), "", "")
	want(t, "the cancelled run", fmt.Sprint(m["status"], " ", m["error"].(map[string]any)["code"]), "failed controlling.settlement_run_cancelled")
	o, _ := s.Must(200, "GET", path, "", "")
	want(t, "its Operation", o["status"], any("cancelled"))
	other := s.startRun(t, runBody(s.DE, 2026, 5))
	if err := w.FailSettlementRun(ctx, other, *problem.Conflict("test.stopped", "Stopped.")); err != nil {
		t.Fatal(err)
	}
	o, _ = s.Must(200, "GET", "/v1/operations/"+other.OperationID.String(), "", "")
	want(t, "a failed run's Operation", fmt.Sprint(o["status"], " ", o["error"].(map[string]any)["code"]), "failed test.stopped")
	t.Run("a company the requester may no longer act in, and a year no longer set up", func(t *testing.T) {
		for name, c := range map[string]struct {
			company uuid.UUID
			year    int
			code    string
		}{"company": {uuid.New(), 2026, "controlling.settlement_run_company"}, "year": {s.DE, 1999, "ledger.no_fiscal_period"}} {
			id := uuid.New()
			pgtest.Exec(t, `INSERT INTO controlling.settlement_run (tenant_id, id, legal_entity_id, fiscal_year, fiscal_period, posting_date, operation_id,
				created_by, updated_by) VALUES ($1, $2, $3, $4, 5, '2026-05-31', $5, $6, $6)`, s.Tenant.ID, id, c.company, c.year, other.OperationID, s.Tenant.Human.ID)
			err := s.step(t, func(ctx context.Context, e *controlling.Endpoints) error {
				_, err := e.PlanSettlementRun(ctx, id)
				return err
			})
			want(t, name+": the plan's refusal", problem.From(err).Code, c.code)
			pgtest.Exec(t, `UPDATE controlling.settlement_run SET status = 'failed', error = '{}', version = version + 1 WHERE tenant_id = $1 AND id = $2`, s.Tenant.ID, id)
		}
	})
	t.Run("a run that is none", func(t *testing.T) {
		err := s.step(t, func(ctx context.Context, e *controlling.Endpoints) error {
			_, err := e.PlanSettlementRun(ctx, uuid.New())
			return err
		})
		want(t, "an unknown run", problem.From(err).Code, "request.not_found")
	})
}

// TestSettlementRunDatabaseFailures calls each of the run's operations and
// steps outside a unit of work and with each of its database statements
// failing in turn, in the order a run takes them: each step commits
// before the next is tried.
func TestSettlementRunDatabaseFailures(t *testing.T) {
	s := runSetup(t)
	h := app.Controlling(app.Config{Pages: endpoints(t).Pages})
	req := &gen.InternalOrderSettlementRunRequest{LegalEntityID: s.DE, FiscalYear: 2026, FiscalPeriod: 5}
	named := &gen.InternalOrderSettlementRunRequest{LegalEntityID: s.DE, FiscalYear: 2026, FiscalPeriod: 5,
		InternalOrderIds: []uuid.UUID{uuid.MustParse(s.a), uuid.MustParse(s.e)}}
	var run uuid.UUID
	check := func(t *testing.T, name string, call func(ctx context.Context) error) {
		t.Helper()
		if err := call(context.Background()); err == nil {
			t.Errorf("%s outside a unit of work: got no error, want one", name)
		}
		apitest.EveryFailure(t, s.Tenant, s.Tenant.Human, name, call)
	}
	steps := []struct {
		name string
		call func(ctx context.Context) error
		then func(t *testing.T)
	}{
		{"preview a run, a page after the first", func(ctx context.Context) error {
			res, err := h.PreviewInternalOrderSettlementRun(ctx, req, gen.PreviewInternalOrderSettlementRunParams{PageSize: gen.NewOptInt32(1)})
			if err != nil {
				return err
			}
			next := res.(*gen.InternalOrderSettlementRunPreviewHeaders).Response.NextPageToken.Or("none")
			_, err = h.PreviewInternalOrderSettlementRun(ctx, named, gen.PreviewInternalOrderSettlementRunParams{PageToken: gen.NewOptString(next)})
			if err != nil && problem.From(err).Code == "request.invalid_page_token" {
				_, err = h.PreviewInternalOrderSettlementRun(ctx, named, gen.PreviewInternalOrderSettlementRunParams{})
			}
			return err
		}, nil},
		{"start a run", func(ctx context.Context) error {
			_, err := h.StartInternalOrderSettlementRun(ctx, named, gen.StartInternalOrderSettlementRunParams{})
			return err
		}, func(t *testing.T) {
			t.Helper()
			run = s.startRun(t, runBody(s.DE, 2026, 5)).RunID
		}},
		{"plan a run", func(ctx context.Context) error { _, err := h.PlanSettlementRun(ctx, run); return err },
			func(t *testing.T) {
				t.Helper()
				if _, err := work(t).PlanSettlementRun(context.Background(), s.input(t, run)); err != nil {
					t.Fatal(err)
				}
			}},
		{"settle a run's batch", func(ctx context.Context) error { return h.SettleSettlementBatch(ctx, run, 0) },
			func(t *testing.T) {
				t.Helper()
				if err := work(t).SettleSettlementBatch(context.Background(), s.input(t, run), 0); err != nil {
					t.Fatal(err)
				}
			}},
		{"finish a run", func(ctx context.Context) error { return h.FinishSettlementRun(ctx, run) }, nil},
		{"fail a run", func(ctx context.Context) error {
			return h.FailSettlementRun(ctx, run, problem.Conflict("test.x", "X."))
		}, nil},
		{"get a run", func(ctx context.Context) error {
			_, err := h.GetInternalOrderSettlementRun(ctx, gen.GetInternalOrderSettlementRunParams{ID: run})
			return err
		}, nil},
		{"list runs", func(ctx context.Context) error {
			_, err := h.ListInternalOrderSettlementRuns(ctx, gen.ListInternalOrderSettlementRunsParams{})
			return err
		}, nil},
		{"list a run's orders", func(ctx context.Context) error {
			_, err := h.ListInternalOrderSettlementRunOrders(ctx, gen.ListInternalOrderSettlementRunOrdersParams{ID: run})
			return err
		}, nil},
		{"the unfinished runs", func(ctx context.Context) error {
			tx, _, err := reqctx.Request(ctx)
			if err != nil {
				return err
			}
			_, err = h.UnfinishedSettlementRuns(ctx, tx)
			return err
		}, nil},
		{"the ledger's unsettled orders", func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.UnsettledOrders(ctx, s.DE, []uuid.UUID{uuid.MustParse(s.a)}, ledger.PeriodKey{FiscalYear: 2026, Period: 5})
			return err
		}, nil},
	}
	for _, st := range steps {
		t.Run(st.name, func(t *testing.T) { check(t, st.name, st.call) })
		if st.then != nil {
			st.then(t)
		}
	}
	t.Run("a page size the contract refuses", func(t *testing.T) {
		err := apitest.InRequest(t, s.Tenant, s.Tenant.Human, func(ctx context.Context) error {
			_, err := h.PreviewInternalOrderSettlementRun(ctx, req, gen.PreviewInternalOrderSettlementRunParams{PageSize: gen.NewOptInt32(0)})
			return err
		})
		want(t, "a page of none", problem.From(err).Code, "request.invalid_page_size")
	})
}

// input is the workflow's input for a run of the scene.
func (s runScene) input(t *testing.T, run uuid.UUID) workflows.SettlementInput {
	t.Helper()
	var op uuid.UUID
	pgtest.Scan(t, `SELECT operation_id FROM controlling.settlement_run WHERE tenant_id = $1 AND id = $2`, []any{s.Tenant.ID, run}, &op)
	return workflows.SettlementInput{TenantID: s.Tenant.ID, RunID: run, OperationID: op}
}

// TestSettlementRunBatches: a run of 52 orders settles them in two
// batches, the first of 50, reporting its progress on its Operation after
// each; an order whose posting the ledger refuses (its receiver locked
// for actual costs) is refused alone, its entry, settlement, audit record
// and event rolled back, the others settled.
func TestSettlementRunBatches(t *testing.T) {
	p := setup(t)
	var lines []string
	for i := range 52 {
		receiver := p.c.Sales
		if i == 7 {
			receiver = p.c.Locked
		}
		id, _ := p.ruledOrder(t, fmt.Sprintf("R%02d", i), receiver)
		lines = append(lines, fmt.Sprintf(`{"account_id": %q, "amount": {"amount": "1.00", "currency": "EUR"}, "internal_order_id": %q}`, p.office, id))
	}
	lines = append(lines, fmt.Sprintf(`{"account_id": %q, "amount": {"amount": "-52.00", "currency": "EUR"}}`, p.bank))
	p.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-05-10", "posting_date": "2026-05-10",
		"currency": "EUR", "lines": [%s]}`, p.DE, strings.Join(lines, ", ")), "")
	in := p.startRun(t, runBody(p.DE, 2026, 5))
	ctx, w := context.Background(), work(t)
	batches, err := w.PlanSettlementRun(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the batches", fmt.Sprint(batches), "[0 1]")
	progress := func() string {
		var done, total any
		pgtest.Scan(t, `SELECT progress_done, progress_total FROM platform.operation WHERE tenant_id = $1 AND id = $2`, []any{p.Tenant.ID, in.OperationID},
			&done, &total)
		return fmt.Sprint(done, "/", total)
	}
	for i, b := range batches {
		if err := w.SettleSettlementBatch(ctx, in, b); err != nil {
			t.Fatal(err)
		}
		want(t, fmt.Sprint("the progress after batch ", b), progress(), []string{"50/52", "52/52"}[i])
	}
	if err := w.FinishSettlementRun(ctx, in); err != nil {
		t.Fatal(err)
	}
	m, _ := p.Must(200, "GET", fmt.Sprint(runsPath, "/", in.RunID), "", "")
	want(t, "the run", settlementRunLine(m), "completed 52/51/0/1/0 51.00 EUR")
	want(t, "the refused order", strings.Join(p.runOrders(t, in.RunID, "?outcome=refused"), "; "), "R07 refused ledger.cost_center_invalid")
	var settled, audited, events int
	pgtest.Scan(t, `SELECT (SELECT count(*) FROM controlling.order_settlement s JOIN controlling.internal_order o ON o.tenant_id = s.tenant_id
			AND o.id = s.internal_order_id WHERE s.tenant_id = $1 AND o.code = 'R07'),
		(SELECT count(*) FROM audit.audit_event a JOIN controlling.internal_order o ON o.tenant_id = a.tenant_id AND o.id = a.object_id
			WHERE a.tenant_id = $1 AND a.action = 'controlling.internal_order.settle' AND o.code = 'R07' AND a.outcome = 'succeeded'),
		(SELECT count(*) FROM controlling.outbox x JOIN controlling.internal_order o ON o.tenant_id = x.tenant_id AND o.id = x.aggregate_id
			WHERE x.tenant_id = $1 AND x.event_type LIKE '%internal_order_settled%' AND o.code = 'R07')`, []any{p.Tenant.ID}, &settled, &audited, &events)
	want(t, "the refused order's settlement, audit record and event", fmt.Sprint(settled, " ", audited, " ", events), "0 0 0")
}

// TestSettlementRunCompanyWithdrawn: a run whose requester may no longer
// act in its company is stopped at its batch and its finish
// (controlling.settlement_run_company), its orders not recorded as not
// found.
func TestSettlementRunCompanyWithdrawn(t *testing.T) {
	p := setup(t)
	// A run of a company the requester cannot act in (one that is none),
	// with a real Operation, not cancelled.
	op := p.startRun(t, runBody(p.DE, 2026, 5)).OperationID
	id := uuid.New()
	pgtest.Exec(t, `INSERT INTO controlling.settlement_run (tenant_id, id, legal_entity_id, fiscal_year, fiscal_period, posting_date, operation_id, status,
		selected_order_ids, created_by, updated_by) VALUES ($1, $2, $3, 2026, 5, '2026-05-31', $4, 'running', '{}', $5, $5)`,
		p.Tenant.ID, id, uuid.New(), op, p.Tenant.Human.ID)
	for name, fn := range map[string]func(ctx context.Context, e *controlling.Endpoints) error{
		"batch":  func(ctx context.Context, e *controlling.Endpoints) error { return e.SettleSettlementBatch(ctx, id, 0) },
		"finish": func(ctx context.Context, e *controlling.Endpoints) error { return e.FinishSettlementRun(ctx, id) },
	} {
		t.Run(name, func(t *testing.T) {
			err := p.step(t, fn)
			want(t, "the refusal", problem.From(err).Code, "controlling.settlement_run_company")
		})
	}
}

// TestSettlementRunLockOrder: a batch holds all of its orders before it
// posts, so a person holding its second order who then takes the
// company's number range, as a :settle or a posting naming the order
// does, is not waited for in a cycle: the batch waits for the order and
// settles once the person commits.
func TestSettlementRunLockOrder(t *testing.T) {
	s := runSetup(t)
	in := s.startRun(t, runBody(s.DE, 2026, 5))
	ctx, w := context.Background(), work(t)
	if _, err := w.PlanSettlementRun(ctx, in); err != nil {
		t.Fatal(err)
	}
	var second uuid.UUID
	pgtest.Scan(t, `SELECT selected_order_ids[2] FROM controlling.settlement_run WHERE tenant_id = $1 AND id = $2`, []any{s.Tenant.ID, in.RunID}, &second)
	person, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: s.Tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer person.Rollback(context.WithoutCancel(ctx))
	if _, err := person.Exec(ctx, `SELECT FROM controlling.internal_order WHERE id = $1 FOR UPDATE`, second); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- w.SettleSettlementBatch(ctx, in, 0) }()
	pgtest.Eventually(t, 10*time.Second, func() bool {
		var waiting bool
		pgtest.Scan(t, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%FOR UPDATE OF o%')`, nil, &waiting)
		return waiting
	}, "the batch never waited for the person's order")
	if _, err := person.Exec(ctx, `SELECT FROM config.number_range WHERE legal_entity_id = $1 AND document_type = 'SA' AND fiscal_year = 2026 FOR UPDATE`,
		s.DE); err != nil {
		t.Fatalf("the person taking the number range: %v", err)
	}
	if err := person.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the batch after the person: %v", err)
	}
	if err := w.FinishSettlementRun(ctx, in); err != nil {
		t.Fatal(err)
	}
	m, _ := s.Must(200, "GET", fmt.Sprint(runsPath, "/", in.RunID), "", "")
	want(t, "the run", settlementRunLine(m), "completed 3/2/0/1/0 150.00 EUR")
}
