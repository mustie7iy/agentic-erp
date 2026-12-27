package identity_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestPermissionList (ADR-0087 §4): the permission catalog as a pick
// list: each permission's code with its description, searched by the
// start of either, case aside and with no wildcard, by code, continued
// after the last code of the page before and cut to the limit.
func TestPermissionList(t *testing.T) {
	ten := pgtest.NewTenant(t)
	const code, party = "lookup.code.read=Read the pick lists of codes and non-personal master data, by code and name only",
		"lookup.party.read=Read the pick lists of customers, suppliers, employees and users, by code and name only"
	for _, c := range []struct {
		name string
		q    lookup.Query
		want string
	}{
		{"the start of the code", lookup.Query{Prefix: "lookup.", Limit: 10}, code + "; " + party},
		{"the start of the code, case aside", lookup.Query{Prefix: "LOOKUP.P", Limit: 10}, party},
		{"the start of the description", lookup.Query{Prefix: "read the pick lists of codes", Limit: 10}, code},
		{"after the page before", lookup.Query{Prefix: "lookup.", After: "lookup.code.read", Limit: 10}, party},
		{"cut to the limit", lookup.Query{Prefix: "lookup.", Limit: 1}, code},
		{"a wildcard is a character", lookup.Query{Prefix: "lookup_", Limit: 10}, ""},
		{"another wildcard is a character", lookup.Query{Prefix: "%", Limit: 10}, ""},
		{"a company changes nothing", lookup.Query{Company: "0192a000-0000-7000-8000-000000000001", Prefix: "lookup.code", Limit: 10}, code},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []lookup.Entry
			if err := apitest.InRequest(t, ten, ten.Human, func(ctx context.Context) (err error) {
				got, err = identity.Catalog{}.PermissionList(ctx, c.q)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			shown := make([]string, len(got))
			for i, e := range got {
				shown[i] = e.Code + "=" + e.Name
			}
			if s := strings.Join(shown, "; "); s != c.want {
				t.Errorf("entries: got %q, want %q", s, c.want)
			}
		})
	}
	t.Run("the whole catalog by code", func(t *testing.T) {
		var got []lookup.Entry
		if err := apitest.InRequest(t, ten, ten.Human, func(ctx context.Context) (err error) {
			got, err = identity.Catalog{}.PermissionList(ctx, lookup.Query{Limit: 5000})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if len(got) < 200 {
			t.Fatalf("permissions: got %d, want the catalog's several hundred", len(got))
		}
		for i := 1; i < len(got); i++ {
			if got[i-1].Code >= got[i].Code {
				t.Fatalf("order: got %s before %s, want ascending codes", got[i-1].Code, got[i].Code)
			}
		}
	})
	if _, err := (identity.Catalog{}).PermissionList(context.Background(), lookup.Query{Limit: 1}); err == nil {
		t.Error("outside a unit of work: got no error, want one")
	}
	apitest.EveryFailure(t, ten, ten.Human, "the permission pick list", func(ctx context.Context) error {
		_, err := identity.Catalog{}.PermissionList(ctx, lookup.Query{Limit: 1})
		return err
	})
}
