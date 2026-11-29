package store_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/app"
	identityctx "github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// TestSettledOrderVariance (batch 100F, settlement runs beside the plans by
// cost center): an internal order charged 80.00 on 610000 in April and
// settled by a settlement run (ADR-0064 As built T60l) to CC100 moves its
// cost to the center once. After the extract, the store and the database
// both give CC100's actual on 610000 as 80.00, not 160.00 (the order's
// line and the settlement's both counted) nor 0.00 (the settlement's
// line missed), its variance against FC's 45.00 as 35.00, and the
// company's expenses on the account as the charge's 80.00 alone, the
// settlement moving the cost between assignments on one account.
func TestSettledOrderVariance(t *testing.T) {
	p := parity{Env: fixture.NewWith(t, nil, parityLedgers, slices.Concat(parityPerms, []string{"controlling.order.read", "controlling.order.write",
		"controlling.order.release", "controlling.order.settle"})...)}
	p.Controller(t)
	c := p.Centers(t)
	expense, bank := p.Account(t, "2000", "610000"), p.Account(t, "2000", "100000")
	p.Plan(t, "FC", p.DE, 2026, "f1", fixture.PlanLine(c.Cost, false, expense, 4, "45.00", "EUR"))
	o, _ := p.Must(201, "POST", "/v1/internal-orders", fmt.Sprintf(`{"legal_entity_id": %q, "code": "FAIR", "name": "Trade fair", "responsible_cost_center_id": %q}`,
		p.DE, c.Cost), "")
	order := o["id"].(string)
	p.Must(200, "POST", "/v1/internal-orders/"+order+":release", "", `"1"`)
	p.Must(200, "PATCH", "/v1/internal-orders/"+order+"/settlement-rule", fmt.Sprintf(`{"receiver_cost_center_id": %q}`, c.Cost), `"2"`)
	p.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-04-10", "posting_date": "2026-04-10", "currency": "EUR",
		"lines": [{"account_id": %q, "amount": {"amount": "80.00", "currency": "EUR"}, "internal_order_id": %q},
		{"account_id": %q, "amount": {"amount": "-80.00", "currency": "EUR"}}]}`, p.DE, expense, order, bank), "")
	settleByRun(t, p)

	srv := httptest.NewServer(p.API.Handler)
	t.Cleanup(srv.Close)
	p.db = analytics.Source{API: &apitools.Client{BaseURL: srv.URL, Token: p.API.Issuer.Token(t, p.Tenant.ID, p.Tenant.Human.Subject, nil), HTTP: srv.Client()},
		Cash: cashPort(t), Centers: true}
	p.extract(t)
	m := model(t)
	dbFacts := p.dbFacts(t, m)
	pr := analytics.Principal{ID: "a", Companies: []string{"2000"}}
	for name, c := range map[string]struct {
		q    analytics.Query
		want string
	}{
		"CC100's actual and variance against FC": {analytics.Query{Measures: []string{"cost_center_actual_amount", "plan_amount", "plan_variance"},
			By: []string{"cost_center", "account", "fiscal_month"}, Where: []analytics.Filter{{Dim: "cost_center", Op: "in", Values: []string{"CC100"}}},
			PlanCategory: "FC"}, "[[CC100 610000 4 80.00 45.00 35.00]]"},
		"the expenses on the account": {analytics.Query{Measures: []string{"expenses"}, By: []string{"account"}}, "[[610000 80.00]]"},
	} {
		t.Run(name, func(t *testing.T) {
			p.same(t, m, dbFacts, pr, c.q)
			res, err := analytics.Execute(m, dbFacts, pr, c.q)
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("rows: got %s, want %s", got, c.want)
			}
		})
	}
}

// settleByRun starts a settlement run of company 2000 up to April 2026
// and carries it out as its workflow does (plan, each batch, finish), as
// the tenant's person, and checks it settled the one order.
func settleByRun(t *testing.T, p parity) {
	t.Helper()
	const runs = "/v1/internal-order-settlement-runs"
	op, _ := p.Must(202, "POST", runs, fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "fiscal_period": 4}`, p.DE), "")
	in := workflows.SettlementInput{TenantID: p.Tenant.ID, RunID: uuid.MustParse(strings.TrimPrefix(op["resource"].(string), runs+"/")),
		OperationID: uuid.MustParse(op["id"].(string))}
	w := &workflows.Settlements{Pool: pgtest.Pool(t), AppRole: "erp_app", WorkerRole: "erp_worker", Runs: app.Controlling(app.Config{}), Actors: identityctx.Actors{}}
	ctx := context.Background()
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
	run, _ := p.Must(200, "GET", fmt.Sprint(runs, "/", in.RunID), "", "")
	if got := fmt.Sprint(run["status"], " ", run["orders_settled"], " ", run["amount_settled"].(map[string]any)["amount"]); got != "completed 1 80.00" {
		t.Errorf("the run: got %s, want completed, one order settled for 80.00", got)
	}
}
