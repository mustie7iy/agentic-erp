package replenishmentagent_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
	"github.com/mustie7iy/agentic-erp/internal/replenishmentagent"
)

// TestReviewOrderBy (S2l2; ADR-0084 As built S2l2): an order of a
// proposal whose run line has a planned delivery time names the day it
// must be ordered by, the order's day less the days (rr: 2026-11-30 less
// 7), or the run's day too late for its day when that is earlier (rs:
// 2026-11-21 less 5 is before the run's 2026-11-20); an order of one
// without (ra) names none. Anything else is refused before the check
// reads the supplier's measures, telling the line wanted.
func TestReviewOrderBy(t *testing.T) {
	order := func(by string) string {
		return "Order 30 EA from supplier " + s2 + " by " + by + ": contract " + con1 + " item 1\n"
	}
	tail := measures + "\nWhy: the contract's 1.05 CAD."
	inTime := "Order by 2026-11-23: planned delivery 7 days"
	late := "Order by 2026-11-20: planned delivery 5 days, too late for 2026-11-21"
	for name, c := range map[string]struct {
		on, content string
		want        error  // nil: made
		tells       string // the line a refusal wants
	}{
		"in time":                         {rr, order("2026-11-30") + inTime + "\n" + tail, nil, ""},
		"indented":                        {rr, order("2026-11-30") + "  " + inTime + "\n" + tail, nil, ""},
		"too late":                        {rs, order("2026-11-21") + late + "\n" + tail, nil, ""},
		"none without a delivery time":    {ra, order("2026-11-21") + tail, nil, ""},
		"not named":                       {rr, order("2026-11-30") + tail, replenishmentagent.ErrOrderBy, inTime},
		"another day":                     {rr, order("2026-11-30") + "Order by 2026-11-24: planned delivery 7 days\n" + tail, replenishmentagent.ErrOrderBy, inTime},
		"before the run's day":            {rs, order("2026-11-21") + "Order by 2026-11-16: planned delivery 5 days\n" + tail, replenishmentagent.ErrOrderBy, late},
		"late not said":                   {rs, order("2026-11-21") + "Order by 2026-11-20: planned delivery 5 days\n" + tail, replenishmentagent.ErrOrderBy, late},
		"named twice":                     {rr, order("2026-11-30") + inTime + "\n" + inTime + "\n" + tail, replenishmentagent.ErrOrderBy, inTime},
		"named without a delivery time":   {ra, order("2026-11-21") + "Order by 2026-11-21: planned delivery 0 days\n" + tail, replenishmentagent.ErrOrderBy, ""},
		"a number of its own in the days": {rr, order("2026-11-30") + "Order by 2026-11-23: planned delivery 8 days\n" + tail, replenishmentagent.ErrOrderBy, inTime},
	} {
		t.Run(name, func(t *testing.T) {
			a := &fakeAPI{}
			model := llmtest.New(t, llmtest.Tool("getRequisition", map[string]any{"id": c.on}), llmtest.Tool("getContract", map[string]any{"id": con1}),
				llmtest.Tool("getBusinessPartner", map[string]any{"id": s2}), rec(c.on, "order", c.content), llmtest.Final("Done."))
			res, err := (&replenishmentagent.Agent{LLM: model.Runner(), API: client(t, a)}).Review(context.Background(), run)
			if err != nil {
				t.Fatal(err)
			}
			if c.want == nil {
				made(t, res, a, c.on)
				return
			}
			if c.tells == "" {
				if len(res.Recommendations) != 0 || res.Refused != 1 {
					t.Errorf("got %v, refused %d, want none made and one refused", res.Recommendations, res.Refused)
				}
				return
			}
			refusedFirst(t, res, a, model.Requests, c.want, c.tells)
		})
	}
}

// TestReviewOrderByRequisitionDay: the day an order must be placed by is
// worked out from the requisition's day, and a requisition whose day is
// no date refuses the order rather than passing it unchecked.
func TestReviewOrderByRequisitionDay(t *testing.T) {
	a := &fakeAPI{}
	model := llmtest.New(t, llmtest.Tool("getRequisition", map[string]any{"id": rt}), llmtest.Tool("getContract", map[string]any{"id": con1}),
		llmtest.Tool("getBusinessPartner", map[string]any{"id": s2}),
		rec(rt, "order", "Order 30 EA from supplier "+s2+" by 2026-02-30: contract "+con1+" item 1\nOrder by 2026-11-20: planned delivery 5 days\n"+
			measures+"\nWhy: the contract."), llmtest.Final("Done."))
	res, err := (&replenishmentagent.Agent{LLM: model.Runner(), API: client(t, a)}).Review(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Recommendations) != 0 || res.Refused != 1 {
		t.Errorf("got %v, refused %d, want none made and one refused", res.Recommendations, res.Refused)
	}
	if last := model.Requests[len(model.Requests)-1]; !strings.Contains(last, "2026-02-30") {
		t.Errorf("the refusal: got %s, want it to name the day that is no date", last)
	}
}
