package controlling_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// Annual budgets beside the settlement run and the reversal (batch 101F,
// ADR-0064 As built T60m): every posting counts in the order's actual
// overall and in its own posting's fiscal year, so a settlement's credit
// and a reversal give back budget in the year they are posted in.

// TestAnnualBudgetSettlementRun: a settlement run over an order whose
// year is above its refusal limit settles it, its credit taking the
// year's actual to zero, reports each order as it does for an order
// without them, and leaves the order's actual at zero overall and in the
// settlement's fiscal year. Each activity run twice settles once and
// publishes each order's settlement once and no budget warning.
func TestAnnualBudgetSettlementRun(t *testing.T) {
	s := runSetup(t)
	path := "/v1/internal-orders/" + s.a + "/budget"
	s.Must(200, "PATCH", path, `{"budget": {"amount": "200.00", "currency": "EUR"}, "availability_control": {"warn_percent": 50, "refuse_percent": 100},
		"annual_budgets": [{"fiscal_year": 2026, "budget": {"amount": "50.00", "currency": "EUR"}}]}`, `"0"`)
	before, _ := s.Must(200, "GET", path, "", "")
	wantList(t, "A's year before the run", annualLines(t, before), []string{"2026 50.00 100.00 -50.00 200.00% above_refusal true"})

	in := s.startRun(t, runBody(s.DE, 2026, 5))
	ctx, w := context.Background(), work(t)
	for range 2 {
		if _, err := w.PlanSettlementRun(ctx, in); err != nil {
			t.Fatal(err)
		}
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
	m, _ := s.Must(200, "GET", fmt.Sprint(runsPath, "/", in.RunID), "", "")
	want(t, "the run", settlementRunLine(m), "completed 3/2/0/1/0 150.00 EUR")
	want(t, "A's outcome", s.runOrders(t, in.RunID, "")[0], "A settled 2026/5 on 2026-05-31 to 2000: 100.00 EUR on 1 account(s)")
	after, _ := s.Must(200, "GET", path, "", "")
	want(t, "A's overall after the run", availabilityLine(after), "budget 200.00 actual 0.00 consumed 0.00 limits 50/100 within")
	wantList(t, "A's year after the run", annualLines(t, after), []string{"2026 50.00 0.00 50.00 0.00% within false"})
	want(t, "settlements published", len(s.events(t, "internal_order_settled")), 2)
	want(t, "budget warnings published", len(s.events(t, "internal_order_budget_warned")), 0)
}

// TestAnnualBudgetReversalInALaterYear: with fiscal years starting in
// April, a posting on 1 April 2026 is held to fiscal year 2027's budget
// (its 50.00 is accepted, which fiscal year 2026's spent 80.00 would
// refuse), and a reversal of a March 2026 posting dated in May 2026 gives
// the budget back in fiscal year 2027, the reversal's own: fiscal year
// 2026 keeps its actual, as the overall actual counts the reversal when it
// is posted.
func TestAnnualBudgetReversalInALaterYear(t *testing.T) {
	e := fixture.NewWith(t, nil, shiftedYears, perms...)
	p := plan{Env: e, c: e.CostCenters(t, shiftedYears), office: e.Account(t, "2000", "520000"), bank: e.Account(t, "2000", "100000")}
	id := p.releasedOrder(t, "FAIR-26")
	path := "/v1/internal-orders/" + id + "/budget"
	march, tag := p.charge(t, id, "2026-03-10", p.office, "80.00")
	p.Must(200, "PATCH", path, `{"budget": {"amount": "1000.00", "currency": "EUR"}, "availability_control": {"refuse_percent": 100},
		"annual_budgets": [{"fiscal_year": 2026, "budget": {"amount": "80.00", "currency": "EUR"}}, {"fiscal_year": 2027, "budget": {"amount": "50.00", "currency": "EUR"}}]}`, `"0"`)
	april, _ := p.charge(t, id, "2026-04-01", p.office, "50.00")
	want(t, "1 April 2026's fiscal year and period", fmt.Sprint(april["fiscal_year"], "/", april["fiscal_period"]), "2027/1")
	refused := p.Problem(422, "ledger.internal_order_invalid", "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q,
		"document_date": "2026-04-01", "posting_date": "2026-04-01", "currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "0.01", "currency": "EUR"},
		"internal_order_id": %q}, {"account_id": %q, "amount": {"amount": "-0.01", "currency": "EUR"}}]}`, p.DE, p.office, id, p.bank), "")
	want(t, "a posting above fiscal year 2027's budget", reason(t, refused), "lines[0].internal_order_id budget_exceeded")

	reversal, _ := p.Must(200, "POST", fmt.Sprint("/v1/journal-entries/", march["id"], ":reverse"), `{"posting_date": "2026-05-10"}`, tag)
	want(t, "the reversal's fiscal year", reversal["fiscal_year"], any(float64(2027)))
	got, _ := p.Must(200, "GET", path, "", "")
	want(t, "the overall", availabilityLine(got), "budget 1000.00 actual 50.00 consumed 5.00 limits <nil>/100 within")
	wantList(t, "the years", annualLines(t, got), []string{"2026 80.00 80.00 0.00 100.00% within false", "2027 50.00 -30.00 80.00 -60.00% within false"})
	p.charge(t, id, "2026-05-11", p.office, "80.00")
	got, _ = p.Must(200, "GET", path, "", "")
	wantList(t, "fiscal year 2027 after a posting the reversal made room for", annualLines(t, got)[1:], []string{"2027 50.00 50.00 0.00 100.00% within false"})
}
