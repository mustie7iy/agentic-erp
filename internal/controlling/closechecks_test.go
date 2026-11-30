package controlling_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/controlling"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// unsettled is what the close's port reads of company 2000's orders
// holding costs unsettled up to 2026's period, as the actor, naming at
// most limit: "<count>:" then " <code> <cents>" per order named.
func (s runScene) unsettled(t *testing.T, as pgtest.Actor, period, limit int) (string, error) {
	t.Helper()
	var u controlling.Unsettled
	err := apitest.InRequest(t, s.Tenant, as, func(ctx context.Context) error {
		var err error
		u, err = controlling.CloseChecks{}.Unsettled(ctx, s.DE, 2026, int16(period), limit)
		return err
	})
	out := fmt.Sprintf("%d:", u.Count)
	for _, o := range u.Orders {
		out += fmt.Sprintf(" %s %s %d", o.Code, o.Name, o.Amount)
	}
	return out, err
}

// mustUnsettled is unsettled as the tenant's person naming at most 20,
// failing the test on an error.
func (s runScene) mustUnsettled(t *testing.T, period int) string {
	t.Helper()
	got, err := s.unsettled(t, s.Tenant.Human, period, 20)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TestCloseChecksUnsettled (ADR-0064 As built T60o): the close's port
// finds nothing unsettled before the orders' costs; then the released
// orders holding a balance up to the period, by code, with what each
// holds (B's two accounts together), neither the order with no costs nor
// the one only created; at most limit named, all counted. A run of the
// period leaves only the order it refused; the run's reversal opens the
// others again. An order settled up to a later period (C by itself, then
// A and B by a run of June) is left out of the earlier period's. A
// company the caller may not act in is an error.
func TestCloseChecksUnsettled(t *testing.T) {
	s := runSetup(t)
	all := "3: A Order A 10000 B Order B 5000 C Order C 3000"
	want(t, "before the costs", s.mustUnsettled(t, 4), "0:")
	want(t, "the orders holding costs", s.mustUnsettled(t, 5), all)
	for name, tc := range map[string]struct {
		limit int
		want  string
	}{"one named": {1, "3: A Order A 10000"}, "none named": {0, "3:"}} {
		t.Run(name, func(t *testing.T) {
			got, err := s.unsettled(t, s.Tenant.Human, 5, tc.limit)
			if err != nil {
				t.Fatal(err)
			}
			want(t, "named at most the limit", got, tc.want)
		})
	}

	in := s.completedRun(t)
	want(t, "after May's run", s.mustUnsettled(t, 5), "1: C Order C 3000")
	want(t, "June after May's run", s.mustUnsettled(t, 6), "1: C Order C 3000")
	reverseRun(t, s.askReversal(t, in.RunID))
	want(t, "after the run's reversal", s.mustUnsettled(t, 5), all)

	c := "/v1/internal-orders/" + s.c
	s.Must(200, "PATCH", c+"/settlement-rule", ruleBody(s.plan.c.Sales), `"2"`)
	s.Must(200, "POST", c+":settle", settleBody(2026, 6), `"3"`)
	want(t, "C settled up to June", s.mustUnsettled(t, 5), "2: A Order A 10000 B Order B 5000")
	want(t, "June after C's settlement", s.mustUnsettled(t, 6), "2: A Order A 10000 B Order B 5000")
	s.carryOut(t, s.startRun(t, runBody(s.DE, 2026, 6)))
	want(t, "A and B settled up to June", s.mustUnsettled(t, 5), "0:")
	want(t, "June after its run", s.mustUnsettled(t, 6), "0:")

	if _, err := s.unsettled(t, s.Reader(t, "reader", s.US), 5, 20); err == nil || !strings.Contains(err.Error(), "not a company the caller may act in") {
		t.Errorf("a company the caller cannot act in: got %v, want an error", err)
	}
}

// TestCloseChecksUnsettledDatabaseFailures fails each of the port's
// statements in turn, and calls it outside a unit of work.
func TestCloseChecksUnsettledDatabaseFailures(t *testing.T) {
	s := runSetup(t)
	apitest.EveryFailure(t, s.Tenant, s.Tenant.Human, "unsettled orders", func(ctx context.Context) error {
		_, err := controlling.CloseChecks{}.Unsettled(ctx, s.DE, 2026, 5, 20)
		return err
	})
	if _, err := (controlling.CloseChecks{}).Unsettled(context.Background(), s.DE, 2026, 5, 20); err == nil {
		t.Error("outside a unit of work: got no error, want one")
	}
}
