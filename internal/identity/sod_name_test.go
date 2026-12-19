package identity_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// sodConflictSetup is a tenant whose person holds perms, whose agent holds
// a role that captures invoices, a role that posts them and the rule that
// keeps the two apart; it returns the posting role.
func sodConflictSetup(t *testing.T, perms ...string) (apitest.Client, pgtest.Tenant, string) {
	t.Helper()
	ten := pgtest.NewTenant(t, perms...)
	c := apitest.Client{T: t, API: apitest.New(t), Tenant: ten, As: ten.Human}
	capture := role(t, c, "CAPTURE", "payables.invoice.capture")
	post := role(t, c, "POST", "payables.invoice.post")
	c.Must(201, "POST", "/v1/sod-rules", `{"permission_a": "payables.invoice.capture", "permission_b": "payables.invoice.post", "description": "d"}`, "")
	if code, m, _ := assign(c, ten.Agent.ID, capture, ""); code != 201 {
		t.Fatalf("capture: got %d %v, want 201", code, m)
	}
	return c, ten, post
}

// TestSodConflictNamesThePrincipal: the refusal names the principal who
// would break the rule by id and, for a caller who may read principals,
// by name; a caller who may only manage access learns no name it could
// not read (identity.access.manage does not imply identity.access.read).
func TestSodConflictNamesThePrincipal(t *testing.T) {
	for name, tc := range map[string]struct {
		perms []string
		named bool
	}{
		"a caller who may read principals":    {perms, true},
		"a caller who may only manage access": {[]string{"identity.access.manage"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			c, ten, post := sodConflictSetup(t, tc.perms...)
			who := ten.Agent.ID.String()
			if tc.named {
				who = "agent (" + who + ")" // pgtest names its principals by kind
			}
			code, m, _ := assign(c, ten.Agent.ID, post, "")
			if code != 409 || m["code"] != "identity.sod_conflict" {
				t.Fatalf("the conflicting assignment: got %d %v, want 409 identity.sod_conflict", code, m)
			}
			want := "Segregation of duties: principal " + who + " would hold both payables.invoice.capture and payables.invoice.post."
			if m["detail"] != want {
				t.Errorf("detail: got %q, want %q", m["detail"], want)
			}
		})
	}
}

// TestSodConflictDatabaseFailures: every statement of a refused
// assignment, the caller's permissions read for the name included, fails
// it with the database's error rather than a refusal without it.
func TestSodConflictDatabaseFailures(t *testing.T) {
	_, ten, post := sodConflictSetup(t, perms...)
	role := uuid.MustParse(post)
	pool := pgtest.Pool(t)
	for n := 1; ; n++ {
		err := func() error {
			ctx := context.Background()
			tx, err := pool.Begin(ctx, database.Scope{Role: "erp_app", TenantID: ten.ID})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }() // rolled back: the test writes nothing
			if err := database.SetActor(ctx, tx, ten.Human.ID); err != nil {
				t.Fatal(err)
			}
			ctx = reqctx.WithPrincipal(reqctx.WithTx(ctx, &pgtest.FailingTx{Tx: tx, FailAt: n}),
				reqctx.Principal{ID: ten.Human.ID, Kind: ten.Human.Kind, TenantID: ten.ID})
			ctx, _ = audit.WithBuffer(ctx)
			_, err = identity.AssignRole(ctx, ten.Agent.ID, role, nil, nil)
			return err
		}()
		if problem.From(err).Code == "identity.sod_conflict" {
			if n == 1 {
				t.Error("refused without a statement to fail")
			}
			return
		}
		if !errors.Is(err, pgtest.ErrInjected) {
			t.Fatalf("statement %d failed: got %v, want the injected failure", n, err)
		}
		if n > 100 {
			t.Fatal("still failing after 100 statements")
		}
	}
}
