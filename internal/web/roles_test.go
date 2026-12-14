package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// accessRolePermissions are what the roles' tests give the approver:
// reading and managing access.
var accessRolePermissions = []string{permReadAccess, permManageAccess}

// accessRoleSend posts form's own fields (its token, key and version)
// with more to action.
func accessRoleSend(b *browser, form *html.Node, action string, more url.Values) response {
	v := url.Values{}
	for _, name := range []string{"csrf_token", ui.FieldIdempotency, ui.FieldIfMatch} {
		if got := field(form, name); got != "" {
			v.Set(name, got)
		}
	}
	for name, vs := range more {
		v[name] = vs
	}
	return b.do(http.MethodPost, action, v)
}

// accessRoleDoneAt wants a redirect saying done, and is where it leads.
func accessRoleDoneAt(t *testing.T, what string, r response, done string) string {
	t.Helper()
	if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done="+done) {
		t.Fatalf("%s: got %d to %q, want 303 to ?done=%s: %s", what, r.status, r.location(), done, r.body)
	}
	return r.location()
}

// TestAccessRoles: against the real API, the administrator creates a
// role, which the list shows; changes its texts; grants it a permission,
// which a resubmit with the same key does not grant twice and a code the
// catalog does not hold is refused in the form's words; ends the grant
// from tomorrow; and sees on a role the tenant's requester holds who
// holds it. Each route calls only what its inventory lists.
func TestAccessRoles(t *testing.T) {
	t.Parallel()
	var held string
	s := newStack(t, stackOptions{permissions: accessRolePermissions, seed: func(f fixture.Env) {
		admin := f.Client
		admin.As = f.Approver
		role, _ := admin.Must(201, "POST", "/v1/roles", `{"code": "Z_HELD", "name": "Held role"}`, "")
		held = role["id"].(string)
		admin.Must(201, "POST", "/v1/role-assignments", `{"principal_id": "`+f.Tenant.Human.ID.String()+`", "role_id": "`+held+`"}`, "")
	}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, want int, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, path, r, want)
		p := r.page(t)
		holds(t, path, p.mainText(), wants...)
		inventoried(t, route, rec.take())
		return p
	}
	form := get("GET /roles/new", ui.NewRolePath, http.StatusOK, "New role").form(ui.NewRolePath)
	page := accessRoleDoneAt(t, "created", accessRoleSend(b, form, ui.NewRolePath, url.Values{"code": {"Z_CLERK"}, "name": {"Clerk"}}), "created")
	inventoried(t, "POST /roles/new", rec.take())
	id := strings.TrimSuffix(strings.TrimPrefix(page, ui.RolesPath+"/"), "?done=created")
	get("GET /roles/{id}", page, http.StatusOK, "The role was created.", "Z_CLERK", "Clerk", "Edit")
	get("GET /roles", ui.RolesPath, http.StatusOK, "Z_CLERK", "Z_HELD", "New role")

	edit := ui.RoleEditPath(id)
	form = get("GET /roles/{id}/edit", edit, http.StatusOK, "Z_CLERK").form(edit)
	page = accessRoleDoneAt(t, "edited", accessRoleSend(b, form, edit, url.Values{"name": {"Payables clerk"}, "description": {"Posts invoices"}}), "edited")
	inventoried(t, "POST /roles/{id}/edit", rec.take())
	get("GET /roles/{id}", page, http.StatusOK, "Payables clerk", "Posts invoices")

	grant := ui.RoleGrantPath(id)
	form = get("GET /roles/{id}/permissions/new", grant, http.StatusOK, "Z_CLERK").form(grant)
	unknown := accessRoleSend(b, form, grant, url.Values{"permission_code": {"no_such.permission"}})
	status(t, "an unknown code", unknown, http.StatusUnprocessableEntity)
	inventoried(t, "POST /roles/{id}/permissions/new", rec.take())
	refusedForm := unknown.page(t).form(grant)
	if got, sent := field(refusedForm, ui.FieldIdempotency), field(form, ui.FieldIdempotency); got == sent {
		t.Errorf("refused by the API: got the key %q again, want a new one", got)
	}
	ok := url.Values{"permission_code": {"grc.risk.read"}}
	page = accessRoleDoneAt(t, "granted", accessRoleSend(b, refusedForm, grant, ok), "granted")
	again := accessRoleSend(b, refusedForm, grant, ok)
	accessRoleDoneAt(t, "granted again", again, "granted")
	rec.take()
	doc := get("GET /roles/{id}", page, http.StatusOK, "The permission was granted.", "grc.risk.read")
	if n := strings.Count(doc.mainText(), "End grc.risk.read"); n != 1 {
		t.Errorf("the grant sent again: got %d grants, want the first replayed", n)
	}
	var end string
	for _, a := range doc.all("a", "") {
		if h := attrOf(a, "href"); strings.HasSuffix(h, "/"+ui.AccessRoleEnd) {
			end = h
		}
	}
	form = get("GET /roles/{id}/permissions/{grant}/end", end, http.StatusOK, "grc.risk.read").form(end)
	tomorrow := s.clock.now.UTC().AddDate(0, 0, 1).Format("2006-01-02")
	page = accessRoleDoneAt(t, "ended", accessRoleSend(b, form, end, url.Values{"valid_to": {tomorrow}}), "ended")
	inventoried(t, "POST /roles/{id}/permissions/{grant}/end", rec.take())
	get("GET /roles/{id}", page, http.StatusOK, "The grant was ended.", "grc.risk.read")

	get("GET /roles/{id}", ui.RolePath(held), http.StatusOK, "Z_HELD", "Held today by")
}

// TestSodRules: against the real API, the administrator makes a rule
// that no one may both archive records and manage legal holds, which the
// list shows; a rule of one code twice is refused in the form's words;
// and ends the rule from tomorrow on its page.
func TestSodRules(t *testing.T) {
	t.Parallel()
	s := newStack(t, stackOptions{permissions: accessRolePermissions, seed: func(fixture.Env) {}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, want int, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, path, r, want)
		p := r.page(t)
		holds(t, path, p.mainText(), wants...)
		inventoried(t, route, rec.take())
		return p
	}
	form := get("GET /sod-rules/new", ui.NewSodRulePath, http.StatusOK, "Make the rule").form(ui.NewSodRulePath)
	same := accessRoleSend(b, form, ui.NewSodRulePath, url.Values{"permission_a": {"records.archive.run"}, "permission_b": {"records.archive.run"},
		"description": {"Same"}})
	status(t, "one code twice", same, http.StatusUnprocessableEntity)
	inventoried(t, "POST /sod-rules/new", rec.take())
	page := accessRoleDoneAt(t, "created", accessRoleSend(b, same.page(t).form(ui.NewSodRulePath), ui.NewSodRulePath,
		url.Values{"permission_a": {"records.archive.run"}, "permission_b": {"records.legal_hold.manage"}, "description": {"Who archives does not hold"}}),
		"created")
	rec.take()
	id := strings.TrimSuffix(strings.TrimPrefix(page, ui.SodRulesPath+"/"), "?done=created")
	doc := get("GET /sod-rules/{id}", page, http.StatusOK, "The rule was made.", "records.archive.run", "records.legal_hold.manage")
	get("GET /sod-rules", ui.SodRulesPath, http.StatusOK, "records.archive.run", "Who archives does not hold")

	end := ui.SodRuleEndPath(id)
	tomorrow := s.clock.now.UTC().AddDate(0, 0, 1).Format("2006-01-02")
	page = accessRoleDoneAt(t, "ended", accessRoleSend(b, doc.form(end), end, url.Values{"valid_to": {tomorrow}}), "ended")
	inventoried(t, "POST /sod-rules/{id}/end", rec.take())
	get("GET /sod-rules/{id}", page, http.StatusOK, "The rule was ended.")
	get("GET /sod-rules", ui.SodRulesFor(url.Values{ui.FieldStatus: {ui.AccessRoleAll}}), http.StatusOK, "Who archives does not hold")
}
