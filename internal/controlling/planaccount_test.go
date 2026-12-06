package controlling_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Planning on accounts without a center (V169; ADR-0050 §8 As built "Plan
// on accounts without a center").

// TestPlanWithoutACenter: a line without a center plans the account for
// the company as a whole, on a revenue, an expense or a secondary account
// alike; a batch replaces the plan without a center only when it has such
// a line, as it replaces a center's plan only when it names the center;
// the event and the audit record say whether it did; the account and
// period are once without a center in a batch, and a line on both centers
// is still refused.
func TestPlanWithoutACenter(t *testing.T) {
	p := setup(t)
	cat := p.category(t, "PLAN")
	first := p.batch(t, cat, "b1", acctLine(p.revenue, 1, "-500.00"), acctLine(p.office, 1, "70.00"), acctLine(p.assessed, 2, "5.00"),
		line(p.c.Admin, p.office, 1, "100.00"))
	want(t, "first batch's lines", first["line_count"], any(float64(4)))
	wantList(t, "plan after the first batch", sorted(p.lines(t, "")),
		[]string{"-/400000/1 -500.00", "-/520000/1 70.00", "-/695000/2 5.00", "1000/520000/1 100.00"})

	second := p.batch(t, cat, "b2", line(p.c.Admin, p.office, 2, "110.00"))
	want(t, "a center's batch replaces its center's line alone", second["replaced_count"], any(float64(1)))
	wantList(t, "plan after a center's batch", sorted(p.lines(t, "")),
		[]string{"-/400000/1 -500.00", "-/520000/1 70.00", "-/695000/2 5.00", "1000/520000/2 110.00"})

	third := p.batch(t, cat, "b3", acctLine(p.revenue, 2, "-600.00"))
	want(t, "a batch without a center replaces every line without one", third["replaced_count"], any(float64(3)))
	wantList(t, "plan after a batch without a center", sorted(p.lines(t, "")), []string{"-/400000/2 -600.00", "1000/520000/2 110.00"})
	want(t, "the same batch again", p.batch(t, cat, "b3", acctLine(p.revenue, 2, "-600.00"))["replayed"], any(true))
	wantList(t, "the account's lines", p.lines(t, "&account_id="+p.revenue.String()), []string{"-/400000/2 -600.00"})
	wantList(t, "a cost center's lines", p.lines(t, "&cost_center_id="+p.c.Admin.String()), []string{"1000/520000/2 110.00"})

	var applied []string
	for _, ev := range p.events(t, "plan_batch_applied") {
		applied = append(applied, fmt.Sprint(ev["batch_key"], " ", ev["replaced_count"], " ", len(ev["cost_center_ids"].([]any)), " ", ev["account_plan"]))
	}
	wantList(t, "events", applied, []string{"b1 0 1 true", "b2 1 1 false", "b3 3 0 true"})
	var audited string
	pgtest.Scan(t, `SELECT string_agg(detail->>'account_plan', ' ' ORDER BY seq) FROM audit.audit_event
		WHERE tenant_id = $1 AND action = 'controlling.plan_batch.apply'`, []any{p.Tenant.ID}, &audited)
	want(t, "audit records", audited, "true false true")

	for name, c := range map[string]struct {
		body, field string
	}{
		"an account and period twice without a center": {p.batchBody(cat, "k", acctLine(p.revenue, 1, "1.00"), acctLine(p.revenue, 1, "2.00")),
			"lines[1].account_id"},
		"a balance sheet account without a center": {p.batchBody(cat, "k", acctLine(p.bank, 1, "1.00")), "lines[0].account_id"},
		"both centers": {p.batchBody(cat, "k", strings.Replace(line(p.c.Admin, p.revenue, 1, "1.00"), "{", fmt.Sprintf(`{"profit_center_id": %q, `, p.c.Profit), 1)),
			"lines[0].cost_center_id"},
	} {
		t.Run(name, func(t *testing.T) {
			got := p.in(t).Problem(422, "controlling.plan_batch_invalid", "POST", "/v1/plan-batches", c.body, "")
			want(t, "field", got["errors"].([]any)[0].(map[string]any)["field"], any(c.field))
		})
	}
}

// TestPlanCopyWithoutACenter: a copy carries the source's lines without a
// center to the target, scaled, and replaces the target's own when it
// replaces its plan.
func TestPlanCopyWithoutACenter(t *testing.T) {
	p := setup(t)
	source, target := p.category(t, "PLAN"), p.category(t, "REV")
	p.batch(t, source, "b1", acctLine(p.revenue, 1, "-500.00"), line(p.c.Admin, p.office, 1, "100.00"))
	p.batch(t, target, "t1", acctLine(p.revenue, 3, "-1.00"))
	copied, _ := p.Must(200, "POST", "/v1/plan-categories/"+source+":copy", fmt.Sprintf(`{"target_plan_category_id": %q, "legal_entity_id": %q,
		"fiscal_year": 2026, "percentage": "110", "replace": true}`, target, p.DE), `"1"`)
	want(t, "the target's line without a center replaced", copied["replaced_count"], any(float64(1)))
	wantList(t, "the target's plan", sorted(p.lines(t, "&plan_category_id="+target)), []string{"-/400000/1 -550.00", "1000/520000/1 110.00"})
	events := p.events(t, "plan_batch_applied")
	want(t, "the copy's event", events[len(events)-1]["account_plan"], any(true))
}
