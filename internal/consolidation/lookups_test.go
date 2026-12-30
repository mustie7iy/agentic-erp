package consolidation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestLookupOfParent (ADR-0087 As built, lane lkk): a pick list kept per
// consolidation group is its parent's list, asked with the query's
// search, cursor and limit; a query without a group, a group the active
// document does not have and one whose companies the caller may not all
// act in are refused, the last two alike, before the list is read.
func TestLookupOfParent(t *testing.T) {
	e := groupEnv(t)
	var asked []lookup.Query
	answer := []lookup.Entry{{Code: "2026", Name: "2026-01-01/2026-12-31"}}
	ofGroup := app.Consolidation(app.Config{}).LookupOfParent(func(_ context.Context, q lookup.Query) ([]lookup.Entry, error) {
		asked = append(asked, q)
		return answer, nil
	})
	read := func(as pgtest.Actor, q lookup.Query) ([]lookup.Entry, error) {
		var got []lookup.Entry
		err := apitest.InRequest(t, e.Tenant, as, func(ctx context.Context) (err error) {
			got, err = ofGroup(ctx, q)
			return err
		})
		return got, err
	}
	t.Run("the parent's list", func(t *testing.T) {
		asked = nil
		got, err := read(e.Tenant.Human, lookup.Query{Group: "ACME", Prefix: "20", After: "2025", Limit: 7})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0] != answer[0] {
			t.Errorf("entries: got %+v, want the parent's list %+v", got, answer)
		}
		if want := (lookup.Query{Company: e.DE.String(), Group: "ACME", Prefix: "20", After: "2025", Limit: 7}); len(asked) != 1 || asked[0] != want {
			t.Errorf("the parent's query: got %+v, want %+v (company 2000, the parent of ACME)", asked, want)
		}
	})
	// A clerk of the parent alone: ACME's members are not theirs.
	clerk := e.Reader(t, "German clerk", e.DE)
	for _, c := range []struct {
		name string
		as   pgtest.Actor
		q    lookup.Query
		code string
	}{
		{"no group", e.Tenant.Human, lookup.Query{Limit: 10}, "lookup.group_required"},
		{"a group the document does not have", e.Tenant.Human, lookup.Query{Group: "NOPE", Limit: 10}, "request.reference_not_found"},
		{"a group whose members the caller may not all act in", clerk, lookup.Query{Group: "ACME", Limit: 10}, "request.reference_not_found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			asked = nil
			_, err := read(c.as, c.q)
			p := problem.From(err)
			if err == nil || p.Code != c.code || len(p.Errors) != 1 || p.Errors[0].Field != "group_code" {
				t.Errorf("got %v, want %s naming group_code", err, c.code)
			}
			if len(asked) != 0 {
				t.Errorf("the parent's list: asked %+v, want it unread for a refused group", asked)
			}
		})
	}
	t.Run("the two refusals of a group read alike", func(t *testing.T) {
		_, missing := read(e.Tenant.Human, lookup.Query{Group: "NOPE", Limit: 10})
		_, hidden := read(clerk, lookup.Query{Group: "ACME", Limit: 10})
		if a, b := problem.From(missing), problem.From(hidden); a.Detail != b.Detail || a.Errors[0] != b.Errors[0] {
			t.Errorf("a missing group %v and a hidden one %v: want the same answer", missing, hidden)
		}
	})
	t.Run("the list's error", func(t *testing.T) {
		unread := errors.New("unread")
		broken := app.Consolidation(app.Config{}).LookupOfParent(func(context.Context, lookup.Query) ([]lookup.Entry, error) { return nil, unread })
		err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			_, err := broken(ctx, lookup.Query{Group: "ACME", Limit: 10})
			return err
		})
		if !errors.Is(err, unread) {
			t.Errorf("got %v, want the list's error", err)
		}
	})
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "a group's pick list", func(ctx context.Context) error {
		_, err := ofGroup(ctx, lookup.Query{Group: "ACME", Limit: 10})
		return err
	})
}
