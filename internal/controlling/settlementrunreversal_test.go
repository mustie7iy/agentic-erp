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
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// A settlement run reversed as a whole (ADR-0064 As built T60n): every
// settlement the run posted reversed through the single settlement's
// reversal, an order it refuses reported, the others reversed.

// completedRun starts a run of May 2026 and carries it out.
func (s runScene) completedRun(t *testing.T) workflows.SettlementInput {
	t.Helper()
	in := s.startRun(t, runBody(s.DE, 2026, 5))
	s.carryOut(t, in)
	return in
}

// askReversal asks for the run's reversal at the run's version and
// returns the workflow's input for it.
func (s runScene) askReversal(t *testing.T, run uuid.UUID) workflows.SettlementInput {
	t.Helper()
	path := fmt.Sprint(runsPath, "/", run)
	_, tag := s.Must(200, "GET", path, "", "")
	o, _ := s.Must(202, "POST", path+":reverse", "", tag)
	want(t, "the reversal's Operation", fmt.Sprint(o["kind"], " ", o["resource"]), "controlling.reverse_settlement "+path)
	return workflows.SettlementInput{TenantID: s.Tenant.ID, RunID: run, OperationID: uuid.MustParse(o["id"].(string))}
}

// reverseRun carries a reversal out as its workflow does: plan, each
// batch, finish.
func reverseRun(t *testing.T, in workflows.SettlementInput) {
	t.Helper()
	ctx, w := context.Background(), work(t)
	batches, err := w.PlanSettlementRunReversal(ctx, in)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	for _, b := range batches {
		if err := w.ReverseSettlementBatch(ctx, in, b); err != nil {
			t.Fatalf("batch %d: %v", b, err)
		}
	}
	if err := w.FinishSettlementRunReversal(ctx, in); err != nil {
		t.Fatalf("finish: %v", err)
	}
}

// reversalLine is a run's reversal as "status outcome to/reversed/refused/pending amount".
func reversalLine(t *testing.T, c apitest.Client, run uuid.UUID) string {
	t.Helper()
	m, _ := c.Must(200, "GET", fmt.Sprint(runsPath, "/", run), "", "")
	r, ok := m["reversal"].(map[string]any)
	if !ok {
		return "none"
	}
	a := r["amount_reversed"].(map[string]any)
	return fmt.Sprintf("%v %v %v/%v/%v/%v %v %v", r["status"], r["outcome"], r["orders_to_reverse"], r["orders_reversed"], r["orders_refused"],
		r["orders_pending"], a["amount"], a["currency"])
}

// reversalOrders lists a run's orders as "code outcome reversal_outcome
// detail", the detail the reversal's refusal or whether the settlement
// shows a reversal.
func (p plan) reversalOrders(t *testing.T, run uuid.UUID, query string) []string {
	t.Helper()
	page, _ := p.Must(200, "GET", fmt.Sprint(runsPath, "/", run, "/orders", query), "", "")
	var out []string
	for _, it := range apitest.List(t, page, "items") {
		m := it.(map[string]any)
		detail := "-"
		if s, ok := m["settlement"].(map[string]any); ok {
			_, reversed := s["reversal_journal_entry_number"]
			detail = fmt.Sprint("reversed ", reversed)
		}
		if r, ok := m["reversal_refusal"].(map[string]any); ok {
			detail = fmt.Sprint(r["code"])
		}
		out = append(out, fmt.Sprint(m["internal_order_code"], " ", m["outcome"], " ", m["reversal_outcome"], " ", detail))
	}
	return out
}

// TestSettlementRunReversed: a run's reversal is refused without the
// run's version, at another one, for a run not completed or with nothing
// to reverse; it is queued once, carries every settlement back, and
// leaves the orders to a new run of the period, which selects them again
// as the close's settlement check counts them again (runSelection, T60p).
func TestSettlementRunReversed(t *testing.T) {
	s := runSetup(t)
	in := s.completedRun(t)
	path := fmt.Sprint(runsPath, "/", in.RunID)
	_, tag := s.Must(200, "GET", path, "", "")
	t.Run("refusals", func(t *testing.T) {
		p := s.in(t)
		p.Problem(428, "request.precondition_required", "POST", path+":reverse", "", "")
		p.Problem(412, "request.version_mismatch", "POST", path+":reverse", "", `"1"`)
		p.Problem(404, "request.not_found", "POST", fmt.Sprint(runsPath, "/", uuid.New(), ":reverse"), "", `"1"`)
		again := p.startRun(t, runBody(p.DE, 2026, 5))
		againPath := fmt.Sprint(runsPath, "/", again.RunID)
		p.Problem(409, "controlling.settlement_run_not_completed", "POST", againPath+":reverse", "", `"1"`)
		p.carryOut(t, again)
		_, againTag := p.Must(200, "GET", againPath, "", "")
		p.Problem(409, "controlling.settlement_run_nothing_to_reverse", "POST", againPath+":reverse", "", againTag)
	})
	want(t, "the run before its reversal", reversalLine(t, s.Client, in.RunID), "none")
	rev := s.askReversal(t, in.RunID)
	t.Run("queued, once", func(t *testing.T) {
		p := s.in(t)
		want(t, "the queued reversal", reversalLine(t, p.Client, in.RunID), "queued <nil> 2/0/0/2 0.00 EUR")
		m, newTag := p.Must(200, "GET", path, "", "")
		want(t, "the run's version moved", newTag != tag, true)
		r := m["reversal"].(map[string]any)
		want(t, "its Operation and requester", fmt.Sprint(r["operation_id"], " ", r["requested_by"]), fmt.Sprint(rev.OperationID, " ", p.Tenant.Human.ID))
		d := p.Problem(409, "controlling.settlement_run_reversed", "POST", path+":reverse", "", newTag)
		want(t, "the reversal named", strings.Contains(d["detail"].(string), rev.OperationID.String()), true)
		want(t, "its orders before the reversal ran", strings.Join(p.reversalOrders(t, in.RunID, ""), "; "),
			"A settled pending reversed false; B settled pending reversed false; C refused <nil> -")
	})
	reverseRun(t, rev)
	t.Run("every settlement reversed", func(t *testing.T) {
		p := s.in(t)
		want(t, "the reversal", reversalLine(t, p.Client, in.RunID), "completed reversed 2/2/0/0 150.00 EUR")
		want(t, "its orders", strings.Join(p.reversalOrders(t, in.RunID, ""), "; "),
			"A settled reversed reversed true; B settled reversed reversed true; C refused <nil> -")
		want(t, "its reversed orders", strings.Join(p.reversalOrders(t, in.RunID, "?reversal_outcome=reversed&page_size=1"), "; "),
			"A settled reversed reversed true")
		want(t, "its refused orders", len(p.reversalOrders(t, in.RunID, "?reversal_outcome=refused")), 0)
		want(t, "A's balance back", strings.Join(balancesOf(t, p, s.a), "; "), "totals 200.00 100.00 100.00 EUR")
		want(t, "B's balance back", strings.Join(balancesOf(t, p, s.b), "; "), "totals 100.00 50.00 50.00 EUR")
		o, _ := p.Must(200, "GET", "/v1/operations/"+rev.OperationID.String(), "", "")
		want(t, "its Operation", fmt.Sprint(o["status"], " ", o["resource"]), "succeeded "+path)
		want(t, "the reversals published", len(p.events(t, "internal_order_settlement_reversed")), 2)
		want(t, "the run's audit trail", strings.Contains(p.audited(t), "controlling.settlement_run.reverse controlling.settlement_run.plan_reversal"), true)
		want(t, "the run's audit trail's end", strings.HasSuffix(p.audited(t), "controlling.settlement_run.complete_reversal"), true)
	})
	t.Run("a settlement the run reversed is reversed once", func(t *testing.T) {
		p := s.in(t)
		var settlement string
		pgtest.Scan(t, `SELECT settlement_id::text FROM controlling.settlement_run_order WHERE tenant_id = $1 AND run_id = $2 AND internal_order_id = $3`,
			[]any{p.Tenant.ID, in.RunID, s.a}, &settlement)
		p.Problem(409, "controlling.settlement_reversed", "POST", "/v1/internal-orders/"+s.a+"/settlements/"+settlement+":reverse", "", `"3"`)
		_, newTag := p.Must(200, "GET", path, "", "")
		p.Problem(409, "controlling.settlement_run_reversed", "POST", path+":reverse", "", newTag)
	})
	t.Run("the orders settled again", func(t *testing.T) {
		p := s.in(t)
		// The run's reversal opened the orders again for the close's check
		// (T60p) as for a new run, which shares its selection (runSelection).
		want(t, "the close's check after the reversal", s.mustUnsettled(t, 5), "3: A Order A 10000 B Order B 5000 C Order C 3000")
		again := p.startRun(t, runBody(p.DE, 2026, 5))
		p.carryOut(t, again)
		m, _ := p.Must(200, "GET", fmt.Sprint(runsPath, "/", again.RunID), "", "")
		want(t, "a new run after the reversal", settlementRunLine(m), "completed 3/2/0/1/0 150.00 EUR")
		want(t, "the close's check after the new run", s.mustUnsettled(t, 5), "1: C Order C 3000")
	})
}

// TestSettlementRunPartlyReversed: an order whose settlement was reversed
// on its own is refused with controlling.settlement_reversed, one settled
// again since with controlling.settlement_not_latest, each reported, and
// the others reversed: the run partly reversed. A run whose period was
// closed since is refused order by order with ledger.period_not_open, and
// not reversed.
func TestSettlementRunPartlyReversed(t *testing.T) {
	t.Run("partly", func(t *testing.T) {
		s := runSetup(t)
		f, _ := s.ruledOrder(t, "F", s.plan.c.Sales)
		s.charge(t, f, "2026-05-14", s.office, "7.00")
		in := s.completedRun(t)
		var aSettlement string
		pgtest.Scan(t, `SELECT settlement_id::text FROM controlling.settlement_run_order WHERE tenant_id = $1 AND run_id = $2 AND internal_order_id = $3`,
			[]any{s.Tenant.ID, in.RunID, s.a}, &aSettlement)
		s.Must(200, "POST", "/v1/internal-orders/"+s.a+"/settlements/"+aSettlement+":reverse", "", `"3"`)
		s.charge(t, s.b, "2026-06-10", s.office, "5.00")
		s.Must(200, "POST", "/v1/internal-orders/"+s.b+":settle", settleBody(2026, 6), `"3"`)
		reverseRun(t, s.askReversal(t, in.RunID))
		want(t, "the reversal", reversalLine(t, s.Client, in.RunID), "completed partly_reversed 3/1/2/0 7.00 EUR")
		want(t, "its orders", strings.Join(s.reversalOrders(t, in.RunID, ""), "; "), "A settled refused controlling.settlement_reversed; "+
			"B settled refused controlling.settlement_not_latest; C refused <nil> -; F settled reversed reversed true")
		want(t, "its refused orders", len(s.reversalOrders(t, in.RunID, "?reversal_outcome=refused")), 2)
		want(t, "the reversals published, A's own and F's", len(s.events(t, "internal_order_settlement_reversed")), 2)
	})
	// A run settles one period, all its settlements on its last day, so a
	// run's reversal never spans an open and a closed period; a period
	// closed, or locked as a signed-off period or a closed year's are
	// (ADR-0058), refuses every order and posts nothing (batch 102F).
	for _, status := range []string{"closed", "locked"} {
		t.Run("the period "+status+" since", func(t *testing.T) {
			s := runSetup(t)
			in := s.completedRun(t)
			periods, _ := s.Must(200, "GET", fmt.Sprintf("/v1/fiscal-periods?legal_entity_id=%s&fiscal_year=2026&order_by=period&page_size=5", s.DE), "", "")
			may := apitest.List(t, periods, "items")[4].(map[string]any)
			_, tag := s.Must(200, "POST", "/v1/fiscal-periods/"+may["id"].(string)+":close", "", fmt.Sprintf(`"%v"`, may["version"]))
			if status == "locked" {
				s.Tenant.Grant(t, "ledger.period.lock", s.Tenant.Human)
				s.Must(200, "POST", "/v1/fiscal-periods/"+may["id"].(string)+":lock", "", tag)
			}
			reverseRun(t, s.askReversal(t, in.RunID))
			want(t, "the reversal", reversalLine(t, s.Client, in.RunID), "completed not_reversed 2/0/2/0 0.00 EUR")
			want(t, "its orders", strings.Join(s.reversalOrders(t, in.RunID, ""), "; "), "A settled refused ledger.period_not_open; "+
				"B settled refused ledger.period_not_open; C refused <nil> -")
			want(t, "A's balance, settled still", strings.Join(balancesOf(t, s.plan, s.a), "; "), "totals 100.00 100.00 0.00 EUR")
			want(t, "the reversals published", len(s.events(t, "internal_order_settlement_reversed")), 0)
			var reversals int
			pgtest.Scan(t, `SELECT count(*) FROM controlling.order_settlement_reversal WHERE tenant_id = $1`, []any{s.Tenant.ID}, &reversals)
			want(t, "the reversals kept", reversals, 0)
		})
	}
}

// TestSettlementRunReversalBudget: a run's reversal debits each order
// again without asking its budget, as no reversal is asked (the ledger's
// holdOrders, ADR-0064 As built T60h): an order whose budget the debit
// takes above its warning and refusal limits, overall and in the fiscal
// year, is reversed all the same, and a posting to it afterwards is
// refused. What the budget counts as assigned moves the same way in the
// overall and the annual check (batch 102F): the settlement's credit took
// it to nothing, its reversal back to the order's costs, both posted on
// the settlement's day in fiscal year 2026; and a batch run twice
// publishes no budget warning, either time. A year's supplement and
// return afterwards (T60o, batch 103F) are held to the same actual: the
// return's floor is the year's actual the availability check reads after
// the reversal, the order's costs again.
func TestSettlementRunReversalBudget(t *testing.T) {
	s := runSetup(t)
	in := s.completedRun(t)
	path := "/v1/internal-orders/" + s.a + "/budget"
	s.Must(200, "PATCH", path, `{"budget": {"amount": "50.00", "currency": "EUR"}, "availability_control": {"warn_percent": 80, "refuse_percent": 100},
		"annual_budgets": [{"fiscal_year": 2026, "budget": {"amount": "50.00", "currency": "EUR"}}]}`, `"0"`)
	got, _ := s.Must(200, "GET", path, "", "")
	want(t, "A's overall after the settlement", availabilityLine(got), "budget 50.00 actual 0.00 consumed 0.00 limits 80/100 within")
	wantList(t, "A's year after the settlement", annualLines(t, got), []string{"2026 50.00 0.00 50.00 0.00% within false"})
	rev := s.askReversal(t, in.RunID)
	ctx, w := context.Background(), work(t)
	if _, err := w.PlanSettlementRunReversal(ctx, rev); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := w.ReverseSettlementBatch(ctx, rev, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.FinishSettlementRunReversal(ctx, rev); err != nil {
		t.Fatal(err)
	}
	want(t, "the reversal", reversalLine(t, s.Client, in.RunID), "completed reversed 2/2/0/0 150.00 EUR")
	want(t, "the budget warnings published", len(s.events(t, "internal_order_budget_warned")), 0)
	got, tag := s.Must(200, "GET", path, "", "")
	want(t, "A's overall after the reversal", availabilityLine(got), "budget 50.00 actual 100.00 consumed 200.00 limits 80/100 above_refusal")
	wantList(t, "A's year after the reversal", annualLines(t, got), []string{"2026 50.00 100.00 -50.00 200.00% above_refusal true"})
	refused := s.Problem(422, "ledger.internal_order_invalid", "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q,
		"document_date": "2026-05-20", "posting_date": "2026-05-20", "currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "0.01", "currency": "EUR"},
		"internal_order_id": %q}, {"account_id": %q, "amount": {"amount": "-0.01", "currency": "EUR"}}]}`, s.DE, s.office, s.a, s.bank), "")
	want(t, "a posting to A after the reversal", reason(t, refused), "lines[0].internal_order_id budget_exceeded")

	changes := "/v1/internal-orders/" + s.a + "/budget-changes"
	_, tag = s.Must(201, "POST", changes, yearChangeBody("supplement", 2026, "60.00"), tag)
	m := s.Problem(409, "controlling.order_budget_return_too_large", "POST", changes, yearChangeBody("return", 2026, "10.01"), tag)
	want(t, "what the year may return after the reversal", m["detail"],
		any("At most 10.00 EUR of fiscal year 2026's budget may be returned: the year's budget less the order's actual costs in that fiscal year."))
	s.Must(201, "POST", changes, yearChangeBody("return", 2026, "10.00"), tag)
	got, _ = s.Must(200, "GET", path, "", "")
	want(t, "A's overall after the year's supplement and return", availabilityLine(got), "budget 100.00 actual 100.00 consumed 100.00 limits 80/100 above_warning")
	wantList(t, "A's year after them", annualLines(t, got), []string{"2026 100.00 100.00 0.00 100.00% above_warning false"})
}

// TestSettlementRunReversalTwice: each step of a reversal run again after
// a commit whose completion was lost finds its work done: the plan
// returns the same batches, a batch reverses no settlement twice, a
// finish or failure of a reversal that ended changes nothing, and each
// reversal is published once.
func TestSettlementRunReversalTwice(t *testing.T) {
	s := runSetup(t)
	in := s.completedRun(t)
	rev := s.askReversal(t, in.RunID)
	ctx, w := context.Background(), work(t)
	for range 2 {
		b, err := w.PlanSettlementRunReversal(ctx, rev)
		if err != nil {
			t.Fatal(err)
		}
		want(t, "the reversal's batches", fmt.Sprint(b), "[0]")
	}
	for range 2 {
		if err := w.ReverseSettlementBatch(ctx, rev, 0); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := w.FinishSettlementRunReversal(ctx, rev); err != nil {
			t.Fatal(err)
		}
	}
	want(t, "the reversal carried out twice", reversalLine(t, s.Client, in.RunID), "completed reversed 2/2/0/0 150.00 EUR")
	want(t, "the reversals published", len(s.events(t, "internal_order_settlement_reversed")), 2)
	if err := w.FailSettlementRunReversal(ctx, rev, *problem.Conflict("test.late", "Late.")); err != nil {
		t.Fatal(err)
	}
	b, err := w.PlanSettlementRunReversal(ctx, rev)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "an ended reversal's batches", len(b), 0)
	want(t, "the completed reversal after a late failure", reversalLine(t, s.Client, in.RunID), "completed reversed 2/2/0/0 150.00 EUR")
	t.Run("a run without a reversal", func(t *testing.T) {
		plain := s.completedRun(t).RunID
		for name, fn := range map[string]func(ctx context.Context, e *controlling.Endpoints) error{
			"plan": func(ctx context.Context, e *controlling.Endpoints) error {
				b, err := e.PlanSettlementRunReversal(ctx, plain)
				want(t, "its batches", len(b), 0)
				return err
			},
			"batch": func(ctx context.Context, e *controlling.Endpoints) error {
				return e.ReverseSettlementBatch(ctx, plain, 0)
			},
			"finish": func(ctx context.Context, e *controlling.Endpoints) error {
				return e.FinishSettlementRunReversal(ctx, plain)
			},
			"fail": func(ctx context.Context, e *controlling.Endpoints) error {
				return e.FailSettlementRunReversal(ctx, plain, problem.Conflict("test.x", "X."))
			},
		} {
			t.Run(name, func(t *testing.T) {
				if err := s.step(t, fn); err != nil {
					t.Errorf("%s: got %v, want nothing done", name, err)
				}
			})
		}
		want(t, "the run left alone", reversalLine(t, s.Client, plain), "none")
	})
	t.Run("a run that is none", func(t *testing.T) {
		err := s.step(t, func(ctx context.Context, e *controlling.Endpoints) error {
			_, err := e.PlanSettlementRunReversal(ctx, uuid.New())
			return err
		})
		want(t, "an unknown run", problem.From(err).Code, "request.not_found")
	})
}

// TestSettlementRunReversalStopped: a reversal whose Operation is
// cancelled is refused at its next step and failed, its Operation staying
// cancelled and the run completed; one that fails otherwise fails its
// Operation; a finish before every order has an outcome is an error; and
// a reversal read as its requester who may no longer act in the run's
// company fails.
func TestSettlementRunReversalStopped(t *testing.T) {
	s := runSetup(t)
	in := s.completedRun(t)
	rev := s.askReversal(t, in.RunID)
	run := in.RunID
	t.Run("finished early", func(t *testing.T) {
		if err := s.step(t, func(ctx context.Context, e *controlling.Endpoints) error {
			if _, err := e.PlanSettlementRunReversal(ctx, run); err != nil {
				return err
			}
			return e.FinishSettlementRunReversal(ctx, run)
		}); err == nil || !strings.Contains(err.Error(), "2 orders without an outcome") {
			t.Errorf("a finish before the batches: got %v, want the orders without an outcome", err)
		}
	})
	path := "/v1/operations/" + rev.OperationID.String()
	_, tag := s.Must(200, "GET", path, "", "")
	s.Must(200, "POST", path+":cancel", "", tag)
	for name, fn := range map[string]func(ctx context.Context, e *controlling.Endpoints) error{
		"plan": func(ctx context.Context, e *controlling.Endpoints) error {
			_, err := e.PlanSettlementRunReversal(ctx, run)
			return err
		},
		"batch": func(ctx context.Context, e *controlling.Endpoints) error {
			return e.ReverseSettlementBatch(ctx, run, 0)
		},
		"finish": func(ctx context.Context, e *controlling.Endpoints) error {
			return e.FinishSettlementRunReversal(ctx, run)
		},
	} {
		t.Run(name+" of a cancelled reversal", func(t *testing.T) {
			if name != "plan" {
				pgtest.Exec(t, `UPDATE controlling.settlement_run SET reversal_status = 'running', version = version + 1 WHERE tenant_id = $1 AND id = $2
					AND reversal_status = 'queued'`, s.Tenant.ID, run)
			}
			err := s.step(t, fn)
			want(t, "the refusal", problem.From(err).Code, "controlling.settlement_run_reversal_cancelled")
		})
	}
	ctx, w := context.Background(), work(t)
	if err := w.FailSettlementRunReversal(ctx, rev, *problem.Conflict("controlling.settlement_run_reversal_cancelled", "Cancelled.")); err != nil {
		t.Fatal(err)
	}
	m, _ := s.Must(200, "GET", fmt.Sprint(runsPath, "/", run), "", "")
	r := m["reversal"].(map[string]any)
	want(t, "the cancelled reversal", fmt.Sprint(m["status"], " ", r["status"], " ", r["outcome"], " ", r["error"].(map[string]any)["code"]),
		"completed failed <nil> controlling.settlement_run_reversal_cancelled")
	o, _ := s.Must(200, "GET", path, "", "")
	want(t, "its Operation", o["status"], any("cancelled"))
	// What the failed reversal left is read, and reversed one order at a
	// time, from the run's orders (the lane's default: a run is reversed
	// once; batch 102F).
	want(t, "the orders it left", strings.Join(s.reversalOrders(t, run, "?reversal_outcome=pending"), "; "),
		"A settled pending reversed false; B settled pending reversed false")
	left, _ := s.Must(200, "GET", fmt.Sprint(runsPath, "/", run, "/orders?reversal_outcome=pending&page_size=1"), "", "")
	first := apitest.List(t, left, "items")[0].(map[string]any)
	s.Must(200, "POST", fmt.Sprint("/v1/internal-orders/", first["internal_order_id"], "/settlements/", first["settlement"].(map[string]any)["id"], ":reverse"),
		"", `"3"`)
	want(t, "the orders it left after A's own reversal", strings.Join(s.reversalOrders(t, run, "?reversal_outcome=pending"), "; "),
		"A settled pending reversed true; B settled pending reversed false")
	_, runTag := s.Must(200, "GET", fmt.Sprint(runsPath, "/", run), "", "")
	s.Problem(409, "controlling.settlement_run_reversed", "POST", fmt.Sprint(runsPath, "/", run, ":reverse"), "", runTag)

	s.charge(t, s.a, "2026-06-10", s.office, "5.00")
	june := s.startRun(t, runBody(s.DE, 2026, 6))
	s.carryOut(t, june)
	other := s.askReversal(t, june.RunID)
	if err := w.FailSettlementRunReversal(ctx, other, *problem.Conflict("test.stopped", "Stopped.")); err != nil {
		t.Fatal(err)
	}
	o, _ = s.Must(200, "GET", "/v1/operations/"+other.OperationID.String(), "", "")
	want(t, "a failed reversal's Operation", fmt.Sprint(o["status"], " ", o["error"].(map[string]any)["code"]), "failed test.stopped")

	t.Run("a company the requester may no longer act in", func(t *testing.T) {
		withdrawn := uuid.New()
		pgtest.Exec(t, `INSERT INTO controlling.settlement_run (tenant_id, id, legal_entity_id, fiscal_year, fiscal_period, posting_date, operation_id, status,
			selected_order_ids, reversal_status, reversal_operation_id, reversal_requested_by, reversal_requested_at, created_by, updated_by)
			VALUES ($1, $2, $3, 2026, 5, '2026-05-31', $4, 'completed', '{}', $5, $4, $6, now(), $6, $6)`,
			s.Tenant.ID, withdrawn, uuid.New(), s.startRun(t, runBody(s.DE, 2026, 6)).OperationID, "queued", s.Tenant.Human.ID)
		err := s.step(t, func(ctx context.Context, e *controlling.Endpoints) error {
			_, err := e.PlanSettlementRunReversal(ctx, withdrawn)
			return err
		})
		want(t, "the plan's refusal", problem.From(err).Code, "controlling.settlement_run_company")
		pgtest.Exec(t, `UPDATE controlling.settlement_run SET reversal_status = 'running', version = version + 1 WHERE tenant_id = $1 AND id = $2`,
			s.Tenant.ID, withdrawn)
		for name, fn := range map[string]func(ctx context.Context, e *controlling.Endpoints) error{
			"batch": func(ctx context.Context, e *controlling.Endpoints) error {
				return e.ReverseSettlementBatch(ctx, withdrawn, 0)
			},
			"finish": func(ctx context.Context, e *controlling.Endpoints) error {
				return e.FinishSettlementRunReversal(ctx, withdrawn)
			},
		} {
			t.Run(name, func(t *testing.T) {
				want(t, "the refusal", problem.From(s.step(t, fn)).Code, "controlling.settlement_run_company")
			})
		}
	})
}

// TestSettlementRunReversalBatches: the reversal of a run of 52 settled
// orders reverses them in two batches, the first of 50, reporting its
// progress on its Operation after each; an order whose settlement was
// reversed on its own is refused alone, the others reversed.
func TestSettlementRunReversalBatches(t *testing.T) {
	p := setup(t)
	var lines []string
	ids := map[string]string{}
	for i := range 52 {
		code := fmt.Sprintf("R%02d", i)
		id, _ := p.ruledOrder(t, code, p.c.Sales)
		ids[code] = id
		lines = append(lines, fmt.Sprintf(`{"account_id": %q, "amount": {"amount": "1.00", "currency": "EUR"}, "internal_order_id": %q}`, p.office, id))
	}
	lines = append(lines, fmt.Sprintf(`{"account_id": %q, "amount": {"amount": "-52.00", "currency": "EUR"}}`, p.bank))
	p.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-05-10", "posting_date": "2026-05-10",
		"currency": "EUR", "lines": [%s]}`, p.DE, strings.Join(lines, ", ")), "")
	s := runScene{plan: p}
	in := s.completedRun(t)
	page, _ := p.Must(200, "GET", "/v1/internal-orders/"+ids["R07"]+"/settlements", "", "")
	p.Must(200, "POST", "/v1/internal-orders/"+ids["R07"]+"/settlements/"+apitest.List(t, page, "items")[0].(map[string]any)["id"].(string)+":reverse", "", `"3"`)
	rev := s.askReversal(t, in.RunID)
	ctx, w := context.Background(), work(t)
	batches, err := w.PlanSettlementRunReversal(ctx, rev)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the batches", fmt.Sprint(batches), "[0 1]")
	progress := func() string {
		var done, total any
		pgtest.Scan(t, `SELECT progress_done, progress_total FROM platform.operation WHERE tenant_id = $1 AND id = $2`, []any{p.Tenant.ID, rev.OperationID},
			&done, &total)
		return fmt.Sprint(done, "/", total)
	}
	want(t, "the progress before the batches", progress(), "0/52")
	for i, b := range batches {
		if err := w.ReverseSettlementBatch(ctx, rev, b); err != nil {
			t.Fatal(err)
		}
		want(t, fmt.Sprint("the progress after batch ", b), progress(), []string{"50/52", "52/52"}[i])
	}
	if err := w.FinishSettlementRunReversal(ctx, rev); err != nil {
		t.Fatal(err)
	}
	want(t, "the reversal", reversalLine(t, p.Client, in.RunID), "completed partly_reversed 52/51/1/0 51.00 EUR")
	want(t, "the refused order", strings.Join(p.reversalOrders(t, in.RunID, "?reversal_outcome=refused"), "; "),
		"R07 settled refused controlling.settlement_reversed")
}

// TestSettlementRunReversalLockOrder: a batch holds its settlements'
// entries and then all of its orders before it posts, so a person holding
// its second order who then takes the company's number range, as a
// posting naming the order does, is not waited for in a cycle: the batch
// waits for the order and reverses once the person commits.
func TestSettlementRunReversalLockOrder(t *testing.T) {
	s := runSetup(t)
	in := s.completedRun(t)
	rev := s.askReversal(t, in.RunID)
	ctx, w := context.Background(), work(t)
	if _, err := w.PlanSettlementRunReversal(ctx, rev); err != nil {
		t.Fatal(err)
	}
	var second uuid.UUID
	pgtest.Scan(t, `SELECT internal_order_id FROM controlling.settlement_run_order WHERE tenant_id = $1 AND run_id = $2 AND outcome = 'settled'
		ORDER BY internal_order_id OFFSET 1 LIMIT 1`, []any{s.Tenant.ID, in.RunID}, &second)
	person, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: s.Tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer person.Rollback(context.WithoutCancel(ctx))
	if _, err := person.Exec(ctx, `SELECT FROM controlling.internal_order WHERE id = $1 FOR UPDATE`, second); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- w.ReverseSettlementBatch(ctx, rev, 0) }()
	pgtest.Eventually(t, 10*time.Second, func() bool {
		var waiting bool
		pgtest.Scan(t, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'
			AND query LIKE '%ORDER BY o.id FOR UPDATE OF o%')`, nil, &waiting)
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
	if err := w.FinishSettlementRunReversal(ctx, rev); err != nil {
		t.Fatal(err)
	}
	want(t, "the reversal", reversalLine(t, s.Client, in.RunID), "completed reversed 2/2/0/0 150.00 EUR")
}

// TestSettlementRunReversalBesideANewRun (batch 102F; the lane's default:
// a run's reversal and a new run of the company are not exclusive): the
// reversal's batch over A and B and a June run's batch settling A again
// run at once, both held at A by a person's lock and let go together.
// Each holds its run, then its orders FOR UPDATE in id order (the
// reversal its settlements' entry locks before them, which a settlement
// never takes), then the number range, so neither waits for the other in
// a cycle: both batches end without an error, each order has one outcome
// in each run, and A ends settled whichever took it first: reversed and
// settled again with its June costs, or settled in June and its May
// settlement then refused as no longer its latest. Which batch takes A
// first is up to PostgreSQL, so a lock-order regression on one side
// (a settlement taking an entry lock after its order) shows only in the
// runs where that side goes first: run it with -count to make the race
// matter.
func TestSettlementRunReversalBesideANewRun(t *testing.T) {
	s := runSetup(t)
	may := s.completedRun(t)
	s.charge(t, s.a, "2026-06-10", s.office, "5.00")
	june := s.startRun(t, runBody(s.DE, 2026, 6, s.a))
	rev := s.askReversal(t, may.RunID)
	ctx, w := context.Background(), work(t)
	if _, err := w.PlanSettlementRun(ctx, june); err != nil {
		t.Fatal(err)
	}
	if _, err := w.PlanSettlementRunReversal(ctx, rev); err != nil {
		t.Fatal(err)
	}
	person, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: s.Tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer person.Rollback(context.WithoutCancel(ctx))
	if _, err := person.Exec(ctx, `SELECT FROM controlling.internal_order WHERE id = $1 FOR UPDATE`, s.a); err != nil {
		t.Fatal(err)
	}
	reversed, settled := make(chan error, 1), make(chan error, 1)
	go func() { reversed <- w.ReverseSettlementBatch(ctx, rev, 0) }()
	go func() { settled <- w.SettleSettlementBatch(ctx, june, 0) }()
	pgtest.Eventually(t, 10*time.Second, func() bool {
		var waiting int
		pgtest.Scan(t, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'
			AND query LIKE '%ORDER BY o.id FOR UPDATE OF o%'`, nil, &waiting)
		return waiting == 2
	}, "the two batches never both waited for A")
	if err := person.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-reversed; err != nil {
		t.Fatalf("the reversal's batch: %v", err)
	}
	if err := <-settled; err != nil {
		t.Fatalf("the June run's batch: %v", err)
	}
	if err := w.FinishSettlementRunReversal(ctx, rev); err != nil {
		t.Fatal(err)
	}
	if err := w.FinishSettlementRun(ctx, june); err != nil {
		t.Fatal(err)
	}
	m, _ := s.Must(200, "GET", fmt.Sprint(runsPath, "/", june.RunID), "", "")
	juneLine, aReversal := settlementRunLine(m), s.reversalOrders(t, may.RunID, "")[0]
	t.Logf("A in the reversal: %s", aReversal)
	switch aReversal {
	case "A settled reversed reversed true":
		want(t, "June after A's reversal", juneLine, "completed 1/1/0/0/0 105.00 EUR")
		want(t, "the reversal", reversalLine(t, s.Client, may.RunID), "completed reversed 2/2/0/0 150.00 EUR")
	case "A settled refused controlling.settlement_not_latest":
		want(t, "June before A's reversal", juneLine, "completed 1/1/0/0/0 5.00 EUR")
		want(t, "the reversal", reversalLine(t, s.Client, may.RunID), "completed partly_reversed 2/1/1/0 50.00 EUR")
	default:
		t.Fatalf("A in the reversal: got %s, want reversed, or refused as settled again", aReversal)
	}
	want(t, "A's balance, settled", strings.Split(strings.Join(balancesOf(t, s.plan, s.a), ""), " ")[3], "0.00")
	var reversals int
	pgtest.Scan(t, `SELECT count(*) FROM ledger.journal_entry e JOIN controlling.order_settlement s ON s.tenant_id = e.tenant_id
		AND s.journal_entry_id = e.reversal_of_id WHERE s.tenant_id = $1 AND s.internal_order_id = $2 AND s.posting_date = '2026-05-31'`,
		[]any{s.Tenant.ID, s.a}, &reversals)
	want(t, "the ledger's reversals of A's May settlement", reversals, map[bool]int{true: 1, false: 0}[aReversal == "A settled reversed reversed true"])
}

// TestSettlementRunReversalDatabaseFailures calls the reversal's request
// and steps outside a unit of work and with each of its database
// statements failing in turn, in the order a reversal takes them: each
// step commits before the next is tried.
func TestSettlementRunReversalDatabaseFailures(t *testing.T) {
	s := runSetup(t)
	h := app.Controlling(app.Config{Pages: endpoints(t).Pages})
	run := s.completedRun(t).RunID
	var version string
	check := func(t *testing.T, name string, call func(ctx context.Context) error) {
		t.Helper()
		if err := call(context.Background()); err == nil {
			t.Errorf("%s outside a unit of work: got no error, want one", name)
		}
		apitest.EveryFailure(t, s.Tenant, s.Tenant.Human, name, call)
	}
	next := func(t *testing.T, step func(ctx context.Context, w *workflows.Settlements, in workflows.SettlementInput) error) {
		t.Helper()
		if err := step(context.Background(), work(t), s.input(t, run)); err != nil {
			t.Fatal(err)
		}
	}
	reversalOf := func(in workflows.SettlementInput) workflows.SettlementInput {
		pgtest.Scan(t, `SELECT reversal_operation_id FROM controlling.settlement_run WHERE tenant_id = $1 AND id = $2`, []any{s.Tenant.ID, in.RunID}, &in.OperationID)
		return in
	}
	steps := []struct {
		name string
		call func(ctx context.Context) error
		then func(t *testing.T)
	}{
		{"reverse a run", func(ctx context.Context) error {
			_, err := h.ReverseInternalOrderSettlementRun(ctx, gen.ReverseInternalOrderSettlementRunParams{ID: run, IfMatch: version})
			return err
		}, func(t *testing.T) {
			t.Helper()
			s.askReversal(t, run)
		}},
		{"plan a reversal", func(ctx context.Context) error { _, err := h.PlanSettlementRunReversal(ctx, run); return err },
			func(t *testing.T) {
				t.Helper()
				next(t, func(ctx context.Context, w *workflows.Settlements, in workflows.SettlementInput) error {
					_, err := w.PlanSettlementRunReversal(ctx, reversalOf(in))
					return err
				})
			}},
		{"reverse a batch", func(ctx context.Context) error { return h.ReverseSettlementBatch(ctx, run, 0) },
			func(t *testing.T) {
				t.Helper()
				next(t, func(ctx context.Context, w *workflows.Settlements, in workflows.SettlementInput) error {
					return w.ReverseSettlementBatch(ctx, reversalOf(in), 0)
				})
			}},
		{"finish a reversal", func(ctx context.Context) error { return h.FinishSettlementRunReversal(ctx, run) }, nil},
		{"fail a reversal", func(ctx context.Context) error {
			return h.FailSettlementRunReversal(ctx, run, problem.Conflict("test.x", "X."))
		}, nil},
		{"get a reversed run", func(ctx context.Context) error {
			_, err := h.GetInternalOrderSettlementRun(ctx, gen.GetInternalOrderSettlementRunParams{ID: run})
			return err
		}, nil},
		{"list a reversed run's orders", func(ctx context.Context) error {
			_, err := h.ListInternalOrderSettlementRunOrders(ctx, gen.ListInternalOrderSettlementRunOrdersParams{ID: run,
				ReversalOutcome: gen.NewOptString("reversed")})
			return err
		}, nil},
		{"the unfinished reversals", func(ctx context.Context) error {
			tx, _, err := reqctx.Request(ctx)
			if err != nil {
				return err
			}
			_, err = h.UnfinishedSettlementRunReversals(ctx, tx)
			return err
		}, nil},
	}
	_, tag := s.Must(200, "GET", fmt.Sprint(runsPath, "/", run), "", "")
	version = tag
	for _, st := range steps {
		t.Run(st.name, func(t *testing.T) { check(t, st.name, st.call) })
		if st.then != nil {
			st.then(t)
		}
	}
}
