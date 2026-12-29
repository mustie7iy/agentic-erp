package identity_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/modelalias"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

func TestLookupRoles(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(2)
	pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by)
		VALUES ($1, $3, 'AP_Clerk', 'Accounts payable 100%', 'active', $2, $2), ($1, $4, 'zz_old', 'machine room', 'inactive', $2, $2)`,
		ten.ID, ten.Human.ID, id[0], id[1])
	// Every tenant of the tests has the roles all and machine (pgtest.NewTenant).
	all, machine := lookup.Entry{Code: "all", Name: "All"}, lookup.Entry{Code: "machine", Name: "Machine"}
	apitest.Lookup(t, ten.Tenant, identity.LookupRoles, apitest.LookupFixture{Shared: []lookup.Entry{all, machine},
		Want: []lookup.Entry{all, {ID: id[0], Code: "AP_Clerk", Name: "Accounts payable 100%"}, machine, {ID: id[1], Code: "zz_old", Name: "machine room", Inactive: true}}})
}

// TestLookupUsers: the tenant's people in id order, its agent and its
// service left out.
func TestLookupUsers(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(2)
	pgtest.Exec(t, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, status, created_by, updated_by)
		VALUES ($1, $2, 'human', 'https://idp.example', 'ada', 'Ada Lovelace', 'active', $2, $2),
			($1, $3, 'human', 'https://idp.example', 'old', 'ada Old 100%', 'deprovisioned', $2, $2)`, ten.ID, id[0], id[1])
	want := []lookup.Entry{{ID: ten.Human.ID.String(), Code: ten.Human.ID.String(), Name: "human"}, {ID: id[0], Code: id[0], Name: "Ada Lovelace"},
		{ID: id[1], Code: id[1], Name: "ada Old 100%", Inactive: true}}
	slices.SortFunc(want, func(a, b lookup.Entry) int { return strings.Compare(a.Code, b.Code) })
	apitest.Lookup(t, ten.Tenant, identity.LookupUsers, apitest.LookupFixture{Want: want})
}

// TestLookupModelAliases (ADR-0087 As built, lane lkk): the pick list of
// an agent's model is the list a profile's model is checked against,
// each alias named by itself, searched and paged as any pick list.
func TestLookupModelAliases(t *testing.T) {
	for _, c := range []struct {
		name string
		q    lookup.Query
		want []string
	}{
		{"every alias by code", lookup.Query{Limit: 10}, []string{"erp-analytics", "erp-close", "erp-default", "erp-extraction"}},
		{"searched, whatever the case", lookup.Query{Prefix: "ERP-D", Limit: 10}, []string{"erp-default"}},
		{"a page after a code", lookup.Query{After: "erp-close", Limit: 1}, []string{"erp-default"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := identity.LookupModelAliases(context.Background(), c.q)
			if err != nil {
				t.Fatal(err)
			}
			var codes []string
			for _, e := range got {
				codes = append(codes, e.Code)
				if e.Name != e.Code {
					t.Errorf("%s: name got %q, want the code", e.Code, e.Name)
				}
				if !modelalias.Known(e.Code) {
					t.Errorf("%s: listed, but no alias a profile may name", e.Code)
				}
			}
			if !slices.Equal(codes, c.want) {
				t.Errorf("codes: got %v, want %v", codes, c.want)
			}
		})
	}
}
