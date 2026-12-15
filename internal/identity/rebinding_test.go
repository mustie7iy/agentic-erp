package identity_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// binder is a tenant whose administrator may bind people
// (identity.principal.bind, ADR-0031 As built (idpbind)), with the
// tenant's registry to register its providers in.
type binder struct {
	c   apitest.Client
	ten pgtest.Tenant
	reg registry
}

func newBinder(t *testing.T, extra ...string) binder {
	t.Helper()
	c, ten := admin(t, append([]string{"identity.principal.bind"}, extra...)...)
	return binder{c: c, ten: ten, reg: registry{t: t, pool: pgtest.Pool(t), tenant: ten.ID, actor: ten.Human.ID}}
}

// person creates a person with the subject at the administrator's issuer
// and returns their id and ETag.
func (b binder) person(t *testing.T, subject string) (string, string) {
	t.Helper()
	p, tag := b.c.In(t).Must(201, "POST", "/v1/principals", fmt.Sprintf(`{"kind": "human", "external_subject": %q, "display_name": %q}`, subject, subject), "")
	return id(p), tag
}

func bindBody(provider uuid.UUID, subject string) string {
	return fmt.Sprintf(`{"identity_provider_id": %q, "subject": %q}`, provider, subject)
}

func audited(t *testing.T, ten pgtest.Tenant, action, object string) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = $2 AND object_id = $3`, []any{ten.ID, action, object}, &n)
	return n
}

// TestBindPerson: an administrator binds a person to one of the tenant's
// active providers, replaces the binding and removes it; the person's
// tokens of the issuer they were made at sign in no more, and every change
// is audited and published.
func TestBindPerson(t *testing.T) {
	b := newBinder(t)
	c := b.c.In(t)
	first, second := b.reg.mustRegister(issuer("first"), "erp-api"), b.reg.mustRegister(issuer("second"), "erp-api")
	retired := b.reg.mustRegister(issuer("retired"), "erp-api")
	if _, err := b.reg.retire(retired.ID, "*"); err != nil {
		t.Fatal(err)
	}
	page, _ := c.Must(200, "GET", "/v1/identity-providers", "", "")
	if got, want := ids(page), []string{first.ID.String(), second.ID.String()}; !slices.Equal(got, want) {
		t.Errorf("active providers: got %v, want %v, oldest first", got, want)
	}
	one, _ := c.Must(200, "GET", "/v1/identity-providers?page_size=1", "", "")
	next, _ := c.Must(200, "GET", "/v1/identity-providers?page_size=1&page_token="+url.QueryEscape(fmt.Sprint(one["next_page_token"])), "", "")
	if got, want := append(ids(one), ids(next)...), []string{first.ID.String(), second.ID.String()}; !slices.Equal(got, want) {
		t.Errorf("active providers one a page: got %v, want %v", got, want)
	}
	if next["next_page_token"] != nil {
		t.Errorf("the second page: got a next page token %v, want none (the last page)", next["next_page_token"])
	}
	pid, tag := b.person(t, "dana")
	dana := apitest.Client{T: t, API: b.c.API, Tenant: b.ten, As: pgtest.Actor{ID: uuid.MustParse(pid), Kind: "human", Subject: "dana"}}
	dana.Must(200, "GET", "/v1/me", "", "")

	bound, tag := c.Must(200, "POST", "/v1/principals/"+pid+":bind", bindBody(first.ID, "00u-dana"), tag)
	if bound["external_issuer"] != first.Issuer || bound["external_subject"] != "00u-dana" {
		t.Errorf("binding: got %v at %v, want 00u-dana at %s", bound["external_subject"], bound["external_issuer"], first.Issuer)
	}
	dana.Problem(http.StatusForbidden, "identity.principal_unknown", "GET", "/v1/me", "", "")
	if got := audited(t, b.ten, "identity.principal.bind", pid); got != 1 {
		t.Errorf("bind audit entries: got %d, want 1", got)
	}
	c.Problem(http.StatusPreconditionFailed, "request.version_mismatch", "POST", "/v1/principals/"+pid+":bind", bindBody(second.ID, "00u-dana"), `"1"`)
	replaced, tag := c.Must(200, "POST", "/v1/principals/"+pid+":bind", bindBody(second.ID, "dana@second"), tag)
	if replaced["external_issuer"] != second.Issuer {
		t.Errorf("replaced binding: got %v, want %s", replaced["external_issuer"], second.Issuer)
	}
	ev := events(t, b.ten, "principal_bound")
	if len(ev) != 2 || ev[1]["previous_issuer"] != first.Issuer || ev[1]["external_issuer"] != second.Issuer || ev[1]["subject"] != nil {
		t.Errorf("principal_bound events: got %v, want 2, the second from %s to %s without a subject", ev, first.Issuer, second.Issuer)
	}

	unbound, tag := c.Must(200, "POST", "/v1/principals/"+pid+":unbind", `{"reason": "Left the company"}`, tag)
	if unbound["external_issuer"] != nil || unbound["external_subject"] != nil {
		t.Errorf("after unbind: got %v at %v, want neither", unbound["external_subject"], unbound["external_issuer"])
	}
	c.Problem(http.StatusConflict, "identity.not_bound", "POST", "/v1/principals/"+pid+":unbind", `{"reason": "Again"}`, tag)
	ev = events(t, b.ten, "principal_unbound")
	if len(ev) != 1 || ev[0]["previous_issuer"] != second.Issuer || ev[0]["principal_id"] != pid {
		t.Errorf("principal_unbound events: got %v, want one from %s", ev, second.Issuer)
	}
	if got := audited(t, b.ten, "identity.principal.unbind", pid); got != 1 {
		t.Errorf("unbind audit entries: got %d, want 1", got)
	}
	again, _ := c.Must(200, "POST", "/v1/principals/"+pid+":bind", bindBody(first.ID, "00u-dana"), tag)
	if again["external_issuer"] != first.Issuer {
		t.Errorf("bound again: got %v, want %s", again["external_issuer"], first.Issuer)
	}
}

// TestBindPersonRefusals: the binding's rules and BindPrincipal's.
func TestBindPersonRefusals(t *testing.T) {
	b := newBinder(t)
	c := b.c.In(t)
	idp := b.reg.mustRegister(issuer("refusals"), "erp-api")
	retired := b.reg.mustRegister(issuer("refusals-retired"), "erp-api")
	if _, err := b.reg.retire(retired.ID, "*"); err != nil {
		t.Fatal(err)
	}
	pid, tag := b.person(t, "erin")
	other, otherTag := b.person(t, "finn")
	c.Must(200, "POST", "/v1/principals/"+pid+":bind", bindBody(idp.ID, "taken"), tag)
	for name, tc := range map[string]struct {
		status      int
		code, path  string
		body, match string
	}{
		"oneself":           {409, "identity.cannot_bind_self", b.ten.Human.ID.String() + ":bind", bindBody(idp.ID, "me"), "*"},
		"oneself unbound":   {409, "identity.cannot_bind_self", b.ten.Human.ID.String() + ":unbind", `{"reason": "r"}`, "*"},
		"an agent":          {422, "identity.not_a_person", b.ten.Agent.ID.String() + ":bind", bindBody(idp.ID, "agent"), "*"},
		"a service unbound": {422, "identity.not_a_person", b.ten.Service.ID.String() + ":unbind", `{"reason": "r"}`, "*"},
		"subject taken":     {409, "identity.subject_taken", other + ":bind", bindBody(idp.ID, "taken"), otherTag},
		"retired provider":  {422, "identity.provider_retired", other + ":bind", bindBody(retired.ID, "finn"), otherTag},
		"unknown provider":  {422, "request.reference_not_found", other + ":bind", bindBody(uuid.Must(uuid.NewV7()), "finn"), otherTag},
		"empty subject":     {400, "request.invalid_body", other + ":bind", bindBody(idp.ID, ""), otherTag},
		"unknown person":    {404, "request.not_found", uuid.NewString() + ":bind", bindBody(idp.ID, "nobody"), "*"},
		"unknown unbound":   {404, "request.not_found", uuid.NewString() + ":unbind", `{"reason": "r"}`, "*"},
		"stale unbind":      {412, "request.version_mismatch", other + ":unbind", `{"reason": "r"}`, `"99"`},
	} {
		t.Run(name, func(t *testing.T) {
			c.In(t).Problem(tc.status, tc.code, "POST", "/v1/principals/"+tc.path, tc.body, tc.match)
		})
	}
}

// TestBindPersonAccess: the permission is needed, agents never bind, and
// nobody binds a person holding access they do not hold.
func TestBindPersonAccess(t *testing.T) {
	b := newBinder(t)
	c := b.c.In(t)
	idp := b.reg.mustRegister(issuer("access"), "erp-api")
	pid, _ := b.person(t, "gale")
	bind := func(t *testing.T, cl apitest.Client, status int, code string) {
		t.Helper()
		_, _, tag := c.In(t).Do("GET", "/v1/principals/"+pid, "", "")
		if status == http.StatusOK {
			cl.In(t).Must(200, "POST", "/v1/principals/"+pid+":bind", bindBody(idp.ID, "gale-"+uuid.NewString()), tag)
			return
		}
		cl.In(t).Problem(status, code, "POST", "/v1/principals/"+pid+":bind", bindBody(idp.ID, "gale"), tag)
		// Removing the binding is refused alike: a weaker administrator
		// cannot stop a stronger person's sign-ins either.
		cl.In(t).Problem(status, code, "POST", "/v1/principals/"+pid+":unbind", `{"reason": "r"}`, tag)
	}
	t.Run("agent", func(t *testing.T) {
		b.ten.Grant(t, "identity.principal.bind", b.ten.Agent)
		bind(t, apitest.Client{API: b.c.API, Tenant: b.ten, As: b.ten.Agent}, 403, "identity.agent_not_allowed")
	})
	t.Run("without the permission", func(t *testing.T) {
		manager, _ := admin(t)
		manager.In(t).Problem(403, "identity.permission_missing", "POST", "/v1/principals/"+uuid.NewString()+":bind", bindBody(idp.ID, "x"), "*")
		manager.In(t).Problem(403, "identity.permission_missing", "POST", "/v1/principals/"+uuid.NewString()+":unbind", `{"reason": "r"}`, "*")
	})
	t.Run("a permission the administrator holds", func(t *testing.T) {
		grantRole(t, b.ten, pid, "access_read", "identity.access.read", "current_date - 1", "active")
		bind(t, c, 200, "")
	})
	held := []struct{ name, start, status string }{
		{"a permission the administrator lacks", "current_date - 1", "active"},
		{"a permission from a later day", "current_date + 5", "active"},
		{"a permission of an inactive role", "current_date - 1", "inactive"},
	}
	for _, tc := range held {
		t.Run(tc.name, func(t *testing.T) {
			r := grantRole(t, b.ten, pid, "post_"+uuid.NewString()[:8], "ledger.entry.post", tc.start, tc.status)
			bind(t, c, 403, "identity.bind_exceeds_access")
			pgtest.Exec(t, `DELETE FROM identity.principal_role WHERE tenant_id = $1 AND role_id = $2`, b.ten.ID, r)
		})
	}
	t.Run("a permission segregation of duties bars the administrator from", func(t *testing.T) {
		// The administrator holds both sides of a rule in force (granted
		// before the rule), so authorization refuses them both; the person
		// holding one side alone may use it.
		mine := grantRole(t, b.ten, b.ten.Human.ID.String(), "both_"+uuid.NewString()[:8], "ledger.entry.post", "current_date - 1", "active")
		pgtest.Exec(t, `INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), $2, 'ledger.entry.approve', current_date - 1, $3)`, b.ten.ID, mine, b.ten.Human.ID)
		theirs := grantRole(t, b.ten, pid, "post_"+uuid.NewString()[:8], "ledger.entry.post", "current_date - 1", "active")
		bind(t, c, 200, "")
		rule := uuid.New()
		pgtest.Exec(t, `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
			VALUES ($1, $2, 'ledger.entry.approve', 'ledger.entry.post', 'Post or approve', current_date, $3)`, b.ten.ID, rule, b.ten.Human.ID)
		bind(t, c, 403, "identity.bind_exceeds_access")
		pgtest.Exec(t, `DELETE FROM identity.sod_rule WHERE tenant_id = $1 AND id = $2`, b.ten.ID, rule)
		pgtest.Exec(t, `DELETE FROM identity.principal_role WHERE tenant_id = $1 AND role_id = ANY($2)`, b.ten.ID, []uuid.UUID{mine, theirs})
	})
	t.Run("a permission deciding approvals", func(t *testing.T) {
		mine := grantRole(t, b.ten, b.ten.Human.ID.String(), "appr_"+uuid.NewString()[:8], "ledger.entry.approve", "current_date - 1", "active")
		theirs := grantRole(t, b.ten, pid, "appr_"+uuid.NewString()[:8], "ledger.entry.approve", "current_date + 5", "active")
		bind(t, c, 403, "identity.bind_approver")
		pgtest.Exec(t, `DELETE FROM identity.principal_role WHERE tenant_id = $1 AND role_id = ANY($2)`, b.ten.ID, []uuid.UUID{mine, theirs})
	})
	t.Run("every company", func(t *testing.T) {
		b.ten.AllCompanies(t, pgtest.Actor{ID: uuid.MustParse(pid)})
		bind(t, c, 403, "identity.bind_exceeds_access")
		b.ten.AllCompanies(t, b.ten.Human)
		bind(t, c, 200, "")
		pgtest.Exec(t, `UPDATE identity.principal SET all_companies = false, version = version + 1 WHERE tenant_id = $1 AND id = ANY($2)`,
			b.ten.ID, []uuid.UUID{uuid.MustParse(pid), b.ten.Human.ID})
	})
	t.Run("a company", func(t *testing.T) {
		le := legalEntity(t, b.ten)
		pgtest.Exec(t, `INSERT INTO identity.company_access (tenant_id, id, principal_id, legal_entity_id, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), $2, $3, current_date + 3, $2)`, b.ten.ID, uuid.MustParse(pid), le)
		bind(t, c, 403, "identity.bind_exceeds_access")
		pgtest.Exec(t, `INSERT INTO identity.company_access (tenant_id, id, principal_id, legal_entity_id, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), $2, $3, current_date - 1, $2)`, b.ten.ID, b.ten.Human.ID, le)
		bind(t, c, 200, "")
	})
}

// grantRole gives the person a role of the status holding the permission,
// assigned from start, and returns the role.
func grantRole(t *testing.T, ten pgtest.Tenant, person, code, permission, start, status string) uuid.UUID {
	t.Helper()
	r := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, $3, $3, $4, $5, $5)`,
		ten.ID, r, code, status, ten.Human.ID)
	pgtest.Exec(t, `INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, current_date - 1, $4)`, ten.ID, r, permission, ten.Human.ID)
	pgtest.Exec(t, `INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, `+start+`, $4)`, ten.ID, uuid.MustParse(person), r, ten.Human.ID)
	return r
}

// legalEntity is a company of the tenant.
func legalEntity(t *testing.T, ten pgtest.Tenant) uuid.UUID {
	t.Helper()
	le := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO tenancy.legal_entity (tenant_id, id, code, name, country_code, local_currency, fiscal_calendar_id, status, created_by, updated_by)
		VALUES ($1, $2, $3, 'Muster GmbH', 'DE', 'EUR', gen_random_uuid(), 'active', $4, $4)`, ten.ID, le, "C"+strings.ToUpper(le.String()[30:]), ten.Human.ID)
	return le
}

// TestBindPersonTenantIsolation: a tenant neither sees nor binds with
// another tenant's provider, nor binds another tenant's person.
func TestBindPersonTenantIsolation(t *testing.T) {
	a, other := newBinder(t), newBinder(t)
	theirs := other.reg.mustRegister(issuer("theirs"), "erp-api")
	ours := a.reg.mustRegister(issuer("ours"), "erp-api")
	page, _ := a.c.In(t).Must(200, "GET", "/v1/identity-providers", "", "")
	if got := ids(page); len(got) != 1 || got[0] != ours.ID.String() {
		t.Errorf("providers seen: got %v, want only %s", got, ours.ID)
	}
	pid, tag := a.person(t, "hana")
	a.c.In(t).Problem(422, "request.reference_not_found", "POST", "/v1/principals/"+pid+":bind", bindBody(theirs.ID, "hana"), tag)
	stranger, strangerTag := other.person(t, "ivo")
	a.c.In(t).Problem(404, "request.not_found", "POST", "/v1/principals/"+stranger+":bind", bindBody(ours.ID, "ivo"), strangerTag)
	a.c.In(t).Problem(404, "request.not_found", "POST", "/v1/principals/"+stranger+":unbind", `{"reason": "r"}`, strangerTag)
	// The same subject at the same issuer in two tenants: each tenant's
	// own, so neither answer says the other has it.
	shared := issuer("shared")
	mine, yours := a.reg.mustRegister(shared, "erp-a"), other.reg.mustRegister(shared, "erp-b")
	other.c.In(t).Must(200, "POST", "/v1/principals/"+stranger+":bind", bindBody(yours.ID, "same"), strangerTag)
	a.c.In(t).Must(200, "POST", "/v1/principals/"+pid+":bind", bindBody(mine.ID, "same"), tag)
}

// TestConcurrentBinds: two people bound to one subject at once, one
// wins and the other is told the subject is taken; one person bound twice
// at the version read, one wins and the other is told the version moved.
func TestConcurrentBinds(t *testing.T) {
	b := newBinder(t)
	idp := b.reg.mustRegister(issuer("concurrent"), "erp-api")
	p1, t1 := b.person(t, "jo")
	p2, t2 := b.person(t, "kai")
	race := func(calls ...func() (int, map[string]any, string)) []string {
		var wg sync.WaitGroup
		got := make([]string, len(calls))
		for i, call := range calls {
			wg.Go(func() {
				status, body, _ := call()
				got[i] = fmt.Sprint(status, " ", body["code"])
			})
		}
		wg.Wait()
		return got
	}
	got := race(
		func() (int, map[string]any, string) {
			return b.c.Do("POST", "/v1/principals/"+p1+":bind", bindBody(idp.ID, "one"), t1)
		},
		func() (int, map[string]any, string) {
			return b.c.Do("POST", "/v1/principals/"+p2+":bind", bindBody(idp.ID, "one"), t2)
		})
	if !oneEach(got, "200 <nil>", "409 identity.subject_taken") {
		t.Errorf("one subject twice: got %v, want one 200 and one 409 identity.subject_taken", got)
	}
	_, _, tag := b.c.Do("GET", "/v1/principals/"+p1, "", "")
	got = race(
		func() (int, map[string]any, string) {
			return b.c.Do("POST", "/v1/principals/"+p1+":bind", bindBody(idp.ID, "a"), tag)
		},
		func() (int, map[string]any, string) {
			return b.c.Do("POST", "/v1/principals/"+p1+":unbind", `{"reason": "r"}`, tag)
		})
	if !oneEach(got, "200 <nil>", "412 request.version_mismatch") {
		t.Errorf("one person twice: got %v, want one 200 and one 412", got)
	}
}

// oneEach reports whether got is a and b in either order.
func oneEach(got []string, a, b string) bool {
	return len(got) == 2 && (got[0] == a && got[1] == b || got[0] == b && got[1] == a)
}

// TestListedAsUnbound: the control plane lists a person whose binding was
// removed among the unbound, an agent without a subject among the bound.
func TestListedAsUnbound(t *testing.T) {
	b := newBinder(t)
	pid, tag := b.person(t, "lea")
	b.c.In(t).Must(200, "POST", "/v1/principals/"+pid+":unbind", `{"reason": "r"}`, tag)
	agent, _ := b.c.In(t).Must(201, "POST", "/v1/principals", `{"kind": "agent", "display_name": "A", "agent_profile": {"autonomy_level": 0, "model": "erp-default", "description": "d"}}`, "")
	var unbound []string
	if err := b.reg.in(func(ctx context.Context, tx pgx.Tx) error {
		ps, err := identity.ListTenantPrincipals(ctx, tx, false, pageOf(t))
		for _, p := range ps {
			unbound = append(unbound, p.ID.String())
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(unbound, pid) || slices.Contains(unbound, id(agent)) {
		t.Errorf("unbound: got %v, want %s and not the agent %s", unbound, pid, id(agent))
	}
}

// pageOf is the first page of the control plane's listing, large enough
// for any test's tenant.
func pageOf(t *testing.T) *pagination.Keyset {
	t.Helper()
	pages, _ := pagination.NewCodec([]byte(strings.Repeat("p", 32))) // a 32-byte key is valid
	ks, err := pages.Keyset(identity.PrincipalSort, "test", pagination.Request{PageSize: 500, PageSizeSet: true})
	if err != nil {
		t.Fatal(err)
	}
	return ks
}
