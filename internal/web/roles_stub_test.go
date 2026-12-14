package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// accessRoleIDs are a stubbed tenant's ids: the person, a role, its
// grant, a holder and a rule.
type accessRoleStubIDs struct{ me, role, grant, holder, rule uuid.UUID }

func newAccessRoleStubIDs() accessRoleStubIDs {
	return accessRoleStubIDs{me: uuid.New(), role: uuid.New(), grant: uuid.New(), holder: uuid.New(), rule: uuid.New()}
}

// accessRoleJSON is the role, active, granting two permissions today.
func accessRoleJSON(id accessRoleStubIDs) *gen.Role {
	return &gen.Role{ID: id.role, Version: 4, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, Code: "AP_CLERK", Name: "Payables clerk",
		Description: gen.NewOptString("Posts invoices"), Status: "active", PermissionCodes: []string{"payables.invoice.post", "zz.only.here"}}
}

// accessRoleGrantJSON is the role's grant, from the day, open-ended.
func accessRoleGrantJSON(id accessRoleStubIDs, from time.Time) *gen.RolePermission {
	return &gen.RolePermission{ID: id.grant, ValidFrom: from, CreatedAt: stubDay, CreatedBy: id.me, RoleID: id.role, PermissionCode: "payables.invoice.post"}
}

// accessRoleSodJSON is the rule, ended by the person.
func accessRoleSodJSON(id accessRoleStubIDs) *gen.SodRule {
	return &gen.SodRule{ID: id.rule, ValidFrom: stubDay, ValidTo: gen.NewOptDate(stubDay), EndedAt: gen.NewOptDateTime(stubDay),
		EndedBy: gen.NewOptUUID(id.me), CreatedAt: stubDay, CreatedBy: id.me, PermissionA: "payables.invoice.post", PermissionB: "payments.run.release",
		Description: "Who posts does not pay"}
}

// accessRoleTagged answers 200 with v and the ETag.
func accessRoleTagged(t *testing.T, v interface{ MarshalJSON() ([]byte, error) }, tag string) http.HandlerFunc {
	t.Helper()
	body := string(must(t, v))
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", tag)
		answer(200, body)(w, r)
	}
}

// accessRoleStubs are the API's answers to the roles' pages for a person
// holding the permissions.
func accessRoleStubs(t *testing.T, id accessRoleStubIDs, perms ...string) *stubbed {
	t.Helper()
	role := accessRoleJSON(id)
	other := *role
	other.ID, other.Code, other.Status, other.PermissionCodes = uuid.New(), "OLD", "retired", nil
	ended := *accessRoleGrantJSON(id, stubDay)
	ended.ID, ended.ValidTo = uuid.New(), gen.NewOptDate(stubDay)
	grants := gen.RolePermissionPage{Items: []gen.RolePermission{*accessRoleGrantJSON(id, stubDay), ended}, NextPageToken: gen.NewOptString("g2")}
	holders := gen.RoleAssignmentPage{Items: []gen.RoleAssignment{{ID: uuid.New(), ValidFrom: stubDay, CreatedAt: stubDay, CreatedBy: id.me,
		PrincipalID: id.holder, RoleID: id.role}, {ID: uuid.New(), ValidFrom: stubDay, ValidTo: gen.NewOptDate(stubDay.AddDate(0, 1, 0)),
		CreatedAt: stubDay, CreatedBy: id.me, PrincipalID: uuid.New(), RoleID: id.role}}, NextPageToken: gen.NewOptString("h2")}
	open := *accessRoleSodJSON(id)
	open.ValidTo, open.EndedAt, open.EndedBy = gen.OptDate{}, gen.OptDateTime{}, gen.OptUUID{}
	rules := gen.SodRulePage{Items: []gen.SodRule{open, *accessRoleSodJSON(id)}, NextPageToken: gen.NewOptString("s2")}
	roles := "/v1/roles/" + id.role.String()
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                      answer(200, materialMeJSON(id.me, perms...)),
		"GET /v1/principal-names":         answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: id.holder, DisplayName: "Jane Doe", Kind: "human"}, {ID: id.me, DisplayName: "Ada Admin", Kind: "human"}}}),
		"GET /v1/roles":                   answerOf(t, &gen.RolePage{Items: []gen.Role{*role, other}, NextPageToken: gen.NewOptString("r2")}),
		"GET /v1/roles/":                  accessRoleTagged(t, role, `"4"`),
		"GET " + roles + "/permissions":   answerOf(t, &grants),
		"GET " + roles + "/permissions/":  accessRoleTagged(t, accessRoleGrantJSON(id, stubDay), `"g"`),
		"GET /v1/role-assignments":        answerOf(t, &holders),
		"POST /v1/roles":                  answer(201, string(must(t, role))),
		"PATCH /v1/roles/":                answerOf(t, role),
		"POST " + roles + "/permissions":  answer(201, string(must(t, accessRoleGrantJSON(id, stubDay)))),
		"POST " + roles + "/permissions/": answerOf(t, &ended),
		"GET /v1/sod-rules":               answerOf(t, &rules),
		"GET /v1/sod-rules/":              accessRoleTagged(t, &open, `"s"`),
		"POST /v1/sod-rules":              answer(201, string(must(t, &open))),
		"POST /v1/sod-rules/":             answerOf(t, accessRoleSodJSON(id)),
	}}
}

// The API's refusals the pages explain, and its failure.
var (
	accessRoleDenied  = answer(403, problemJSON(403, "identity.permission_missing"))
	accessRoleMissing = answer(404, problemJSON(404, "request.not_found"))
	accessRoleDown    = answer(503, problemJSON(503, "platform.unavailable"))
)

// accessRolePost posts the fields with the session's token, a key and
// an ETag unless given.
func accessRolePost(b *browser, token, path string, fields url.Values) response {
	v := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldIfMatch: {`"4"`}}
	for k, vs := range fields {
		v[k] = vs
	}
	return b.do(http.MethodPost, path, v)
}

// TestAccessRoleListsStubbed: the roles' list shows a status the
// workspace does not know as it is, with the next page and a new role
// for a person who may manage access; its tabs ask the API for the
// status; a status of no valid length is refused before the API; the
// API's refusal is said in the table's place. The rules' list does the
// same with its tabs.
func TestAccessRoleListsStubbed(t *testing.T) {
	t.Parallel()
	id := newAccessRoleStubIDs()
	st := accessRoleStubs(t, id, permReadAccess, permManageAccess)
	_, b, _ := stubStack(t, st)
	l := b.get(ui.RolesPath).page(t)
	holds(t, "the list", l.mainText(), "AP_CLERK Payables clerk 2 Active", "OLD", "retired", "New role")
	invalid := b.get(ui.RolesFor(url.Values{ui.FieldStatus: {strings.Repeat("x", 21)}}))
	status(t, "a status too long", invalid, http.StatusBadRequest)
	sod := b.get(ui.SodRulesFor(url.Values{ui.FieldStatus: {ui.AccessRoleAll}, ui.FieldPage: {"s1"}})).page(t)
	holds(t, "the rules", sod.mainText(), "payables.invoice.post", "payments.run.release", "Who posts does not pay", "Open-ended", "New rule")

	st.routes["GET /v1/roles"], st.routes["GET /v1/sod-rules"] = accessRoleDenied, accessRoleDenied
	refused := b.get(ui.RolesPath)
	status(t, "roles refused", refused, http.StatusForbidden)
	holds(t, "roles refused", refused.page(t).mainText(), "The roles could not be listed", "identity.permission_missing")
	refused = b.get(ui.SodRulesPath)
	status(t, "rules refused", refused, http.StatusForbidden)
	holds(t, "rules refused", refused.page(t).mainText(), "The rules could not be listed")
	st.routes["GET /v1/roles"], st.routes["GET /v1/sod-rules"] = accessRoleDown, accessRoleDown
	status(t, "roles down", b.get(ui.RolesPath), http.StatusServiceUnavailable)
	status(t, "rules down", b.get(ui.SodRulesPath), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = accessRoleDown
	for _, path := range []string{ui.RolesPath, ui.SodRulesPath, ui.RolePath(id.role.String()), ui.SodRulePath(id.rule.String())} {
		status(t, path+" me down", b.get(path), http.StatusServiceUnavailable)
	}
}

// TestAccessRoleTabsAskTheAPI: each tab of the roles' list asks the API
// for its status, the default the active roles, all none; the rules'
// default asks for those valid today, all for none.
func TestAccessRoleTabsAskTheAPI(t *testing.T) {
	t.Parallel()
	st := accessRoleStubs(t, newAccessRoleStubIDs(), permReadAccess)
	_, b, _ := stubStack(t, st)
	for _, tc := range []struct{ name, path, param, want string }{
		{"roles default", ui.RolesPath, "status", "active"},
		{"roles inactive", ui.RolesFor(url.Values{ui.FieldStatus: {"inactive"}}), "status", "inactive"},
		{"roles all", ui.RolesFor(url.Values{ui.FieldStatus: {ui.AccessRoleAll}}), "status", ""},
		{"rules default", ui.SodRulesPath, "valid_on", time.Now().UTC().Format(time.DateOnly)},
		{"rules all", ui.SodRulesFor(url.Values{ui.FieldStatus: {ui.AccessRoleAll}}), "valid_on", ""},
	} {
		status(t, tc.name, b.get(tc.path), http.StatusOK)
		st.mu.Lock()
		q := st.queries[len(st.queries)-1]
		st.mu.Unlock()
		if got := q.Get(tc.param); got != tc.want {
			t.Errorf("%s: got %s=%q, want %q", tc.name, tc.param, got, tc.want)
		}
	}
}

// TestAccessRolePageStubbed: a role's page shows its grants (the ended
// one without the way to its end) and its holders by name, an unnamed
// one as unknown, with each list's next page; a person who may not
// manage access sees no way to change it; a role the API does not find
// is not found, one it refuses is said on a page of its own; a list the
// API refuses is said in its place, a failure is the API's.
func TestAccessRolePageStubbed(t *testing.T) {
	t.Parallel()
	id := newAccessRoleStubIDs()
	st := accessRoleStubs(t, id, permReadAccess, permManageAccess)
	_, b, _ := stubStack(t, st)
	path := ui.RolePath(id.role.String())
	p := b.get(path + "?done=granted").page(t)
	holds(t, "the role", p.mainText(), "The permission was granted.", "Posts invoices", "Jane Doe", "A principal you may not see", "Edit name and description")
	if n := strings.Count(p.raw, "/"+ui.AccessRoleEnd+`"`); n != 1 {
		t.Errorf("ends offered: got %d, want 1 (the ended grant has none)", n)
	}
	holds(t, "the next pages", p.raw, "grants_page=g2", "holders_page=h2")
	if strings.Contains(p.raw, "grants_page=g2&amp;done") || strings.Contains(p.raw, "done=granted&amp;grants_page") {
		t.Error("the next page: got the notice carried on, want it left out")
	}
	all := b.get(path + "?grants=all").page(t)
	holds(t, "all grants", all.mainText(), "All, ended ones too")
	status(t, "not an id", b.get(ui.RolesPath+"/x"), http.StatusNotFound)

	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadAccess))
	holds(t, "a reader", b.get(path).page(t).mainText(), "Changing roles needs the permission identity.access.manage.")
	if p := b.get(ui.RolesPath).page(t); strings.Contains(p.raw, ui.NewRolePath) {
		t.Error("a reader's list: got the new role's way, want none")
	}
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadAccess, permManageAccess))

	st.routes["GET /v1/roles/"+id.role.String()+"/permissions"], st.routes["GET /v1/role-assignments"] = accessRoleDenied, accessRoleDenied
	refused := b.get(path).page(t)
	holds(t, "lists refused", refused.mainText(), "The permissions could not be shown", "The role's holders could not be shown")
	st.routes["GET /v1/role-assignments"] = accessRoleDown
	status(t, "holders down", b.get(path), http.StatusServiceUnavailable)
	st.routes["GET /v1/roles/"+id.role.String()+"/permissions"] = accessRoleDown
	status(t, "grants down", b.get(path), http.StatusServiceUnavailable)
	st.routes["GET /v1/roles/"] = accessRoleMissing
	status(t, "not found", b.get(path), http.StatusNotFound)
	st.routes["GET /v1/roles/"] = accessRoleDenied
	r := b.get(path)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The role could not be shown", "Back to the roles")
	st.routes["GET /v1/roles/"] = accessRoleDown
	status(t, "down", b.get(path), http.StatusServiceUnavailable)
}

// TestAccessRoleFormsStubbed: a role's forms. A person who may not
// manage access is told so with 403 and nothing sent; a form the screen
// refuses keeps what was typed and its key; one the API refuses says why
// in its words with a fresh key; one the API takes leads to the role's
// page saying so; an empty description is cleared.
func TestAccessRoleFormsStubbed(t *testing.T) {
	t.Parallel()
	id := newAccessRoleStubIDs()
	role := id.role.String()
	st := accessRoleStubs(t, id, permReadAccess, permManageAccess)
	_, b, token := stubStack(t, st)
	holds(t, "new", b.get(ui.NewRolePath).page(t).mainText(), "New role", "Save the role")
	holds(t, "edit", b.get(ui.RoleEditPath(role)).page(t).mainText(), "AP_CLERK", "Posts invoices")
	status(t, "edit not an id", b.get(ui.RolesPath+"/x/edit"), http.StatusNotFound)
	status(t, "update not an id", accessRolePost(b, token, ui.RolesPath+"/x/edit", nil), http.StatusNotFound)

	bad := accessRolePost(b, token, ui.NewRolePath, url.Values{ui.FieldIdempotency: {"k-not-uuid"}})
	status(t, "no key", bad, http.StatusBadRequest)
	key := uuid.NewString()
	typo := accessRolePost(b, token, ui.NewRolePath, url.Values{ui.FieldIdempotency: {key}, "code": {"AP CLERK"}, "name": {"Clerk"}})
	status(t, "a code of no valid form", typo, http.StatusUnprocessableEntity)
	if got := field(typo.page(t).form(ui.NewRolePath), ui.FieldIdempotency); got != key {
		t.Errorf("the screen's refusal: got the key %q, want %q kept", got, key)
	}
	created := accessRolePost(b, token, ui.NewRolePath, url.Values{"code": {"AP_CLERK"}, "name": {"Clerk"}})
	status(t, "created", created, http.StatusSeeOther)
	if got, want := created.location(), ui.RolePath(role)+"?done=created"; got != want {
		t.Errorf("created: got %q, want %q", got, want)
	}
	noTag := accessRolePost(b, token, ui.RoleEditPath(role), url.Values{ui.FieldIfMatch: {""}, "name": {"Clerk"}})
	status(t, "no ETag", noTag, http.StatusBadRequest)
	empty := accessRolePost(b, token, ui.RoleEditPath(role), url.Values{"name": {""}})
	status(t, "no name", empty, http.StatusUnprocessableEntity)
	var sent string
	st.routes["PATCH /v1/roles/"] = func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		sent = string(body)
		answerOf(t, accessRoleJSON(id))(w, r)
	}
	edited := accessRolePost(b, token, ui.RoleEditPath(role), url.Values{"name": {"Clerk"}, "description": {""}})
	status(t, "edited", edited, http.StatusSeeOther)
	if !strings.Contains(sent, `"description":null`) {
		t.Errorf("an empty description: got %s, want it cleared with null", sent)
	}

	st.routes["POST /v1/roles"] = answer(409, problemJSON(409, "identity.role_code_taken"))
	st.routes["PATCH /v1/roles/"] = answer(412, problemJSON(412, "request.version_mismatch"))
	taken := accessRolePost(b, token, ui.NewRolePath, url.Values{ui.FieldIdempotency: {key}, "code": {"AP_CLERK"}, "name": {"Clerk"}})
	status(t, "a code taken", taken, http.StatusConflict)
	holds(t, "a code taken", taken.page(t).mainText(), "The role was not created", "Another role already has this code.")
	if got := field(taken.page(t).form(ui.NewRolePath), ui.FieldIdempotency); got == key {
		t.Error("the API's refusal: got the key kept, want a new one")
	}
	stale := accessRolePost(b, token, ui.RoleEditPath(role), url.Values{"name": {"Clerk"}})
	status(t, "stale", stale, http.StatusPreconditionFailed)
	holds(t, "stale", stale.page(t).mainText(), "The role was not changed", "It was changed since you opened it.")
	st.routes["POST /v1/roles"], st.routes["PATCH /v1/roles/"] = accessRoleDown, accessRoleDown
	status(t, "create down", accessRolePost(b, token, ui.NewRolePath, url.Values{"code": {"AP_CLERK"}, "name": {"Clerk"}}), http.StatusServiceUnavailable)
	status(t, "update down", accessRolePost(b, token, ui.RoleEditPath(role), url.Values{"name": {"Clerk"}}), http.StatusServiceUnavailable)
	st.routes["GET /v1/roles/"] = accessRoleMissing
	status(t, "edit gone", b.get(ui.RoleEditPath(role)), http.StatusNotFound)
	status(t, "update gone", accessRolePost(b, token, ui.RoleEditPath(role), url.Values{"name": {"Clerk"}}), http.StatusNotFound)

	st.routes["GET /v1/roles/"] = accessRoleTagged(t, accessRoleJSON(id), `"4"`)
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadAccess))
	for _, path := range []string{ui.NewRolePath, ui.RoleEditPath(role), ui.RoleGrantPath(role), ui.RoleGrantEndPath(role, id.grant.String()),
		ui.NewSodRulePath} {
		r := b.get(path)
		status(t, path+" barred", r, http.StatusForbidden)
		holds(t, path+" barred", r.page(t).mainText(), "You may not change access")
		status(t, path+" barred post", accessRolePost(b, token, path, url.Values{"name": {"x"}}), http.StatusForbidden)
	}
	st.routes["GET /v1/me"] = accessRoleDown
	for _, path := range []string{ui.NewRolePath, ui.RoleGrantPath(role), ui.RoleGrantEndPath(role, id.grant.String()), ui.NewSodRulePath} {
		status(t, path+" me down", b.get(path), http.StatusServiceUnavailable)
	}
}

// TestAccessRoleGrantsStubbed: a role's grant and a grant's end. The
// grant's form suggests the role's own codes first; a code of no valid
// form is refused before the API, with the key kept; the API's refusal is
// said in its words with a fresh key; a grant taken leads to the role's
// page. The end's day starts today, or the day after a grant that starts
// later; the end is sent at the grant's ETag; a grant the API does not
// find is not found, one it refuses is said on a page of its own.
func TestAccessRoleGrantsStubbed(t *testing.T) {
	t.Parallel()
	id := newAccessRoleStubIDs()
	role, grant := id.role.String(), id.grant.String()
	st := accessRoleStubs(t, id, permReadAccess, permManageAccess)
	_, b, token := stubStack(t, st)
	form := b.get(ui.RoleGrantPath(role)).page(t)
	if own, other := strings.Index(form.raw, `value="zz.only.here"`), strings.Index(form.raw, `value="`+permReadAccess+`"`); own < 0 || other < 0 || own > other {
		t.Errorf("suggestions: got the role's own at %d and the workspace's at %d, want the role's first", own, other)
	}
	for _, path := range []string{ui.RolesPath + "/x/permissions/new", ui.RolesPath + "/" + role + "/permissions/x/end"} {
		status(t, path, b.get(path), http.StatusNotFound)
		status(t, path+" post", accessRolePost(b, token, path, nil), http.StatusNotFound)
	}
	status(t, "grant no key", accessRolePost(b, token, ui.RoleGrantPath(role), url.Values{ui.FieldIdempotency: {""}}), http.StatusBadRequest)
	key := uuid.NewString()
	typo := accessRolePost(b, token, ui.RoleGrantPath(role), url.Values{ui.FieldIdempotency: {key}, "permission_code": {"Payables"}})
	status(t, "a code of no valid form", typo, http.StatusUnprocessableEntity)
	if got := field(typo.page(t).form(ui.RoleGrantPath(role)), ui.FieldIdempotency); got != key {
		t.Errorf("the screen's refusal: got the key %q, want %q kept", got, key)
	}
	granted := accessRolePost(b, token, ui.RoleGrantPath(role), url.Values{"permission_code": {"payables.invoice.post"}, "valid_from": {"2027-01-01"}})
	status(t, "granted", granted, http.StatusSeeOther)

	end := ui.RoleGrantEndPath(role, grant)
	holds(t, "the end", b.get(end).page(t).mainText(), "End a grant", "payables.invoice.post")
	if got := field(b.get(end).page(t).form(end), "valid_to"); got != time.Now().UTC().Format(time.DateOnly) {
		t.Errorf("the end's day: got %q, want today", got)
	}
	later := time.Now().UTC().AddDate(0, 0, 10).Truncate(24 * time.Hour)
	st.routes["GET /v1/roles/"+role+"/permissions/"] = accessRoleTagged(t, accessRoleGrantJSON(id, later), `"g"`)
	if got, want := field(b.get(end).page(t).form(end), "valid_to"), later.AddDate(0, 0, 1).Format(time.DateOnly); got != want {
		t.Errorf("the end of a later grant: got %q, want %q", got, want)
	}
	status(t, "end no ETag", accessRolePost(b, token, end, url.Values{ui.FieldIfMatch: {""}}), http.StatusBadRequest)
	status(t, "end no day", accessRolePost(b, token, end, url.Values{"valid_to": {"soon"}}), http.StatusUnprocessableEntity)
	var tag string
	st.routes["POST /v1/roles/"+role+"/permissions/"] = func(w http.ResponseWriter, r *http.Request) {
		tag = r.Header.Get("If-Match")
		answerOf(t, accessRoleGrantJSON(id, stubDay))(w, r)
	}
	ended := accessRolePost(b, token, end, url.Values{ui.FieldIfMatch: {`"g"`}, "valid_to": {"2027-01-01"}})
	status(t, "ended", ended, http.StatusSeeOther)
	if tag != `"g"` {
		t.Errorf("the end: got If-Match %q, want the grant's ETag", tag)
	}

	st.routes["POST /v1/roles/"+role+"/permissions"] = answer(422, problemJSON(422, "identity.unknown_permission"))
	st.routes["POST /v1/roles/"+role+"/permissions/"] = answer(422, problemJSON(422, "identity.invalid_end"))
	unknown := accessRolePost(b, token, ui.RoleGrantPath(role), url.Values{ui.FieldIdempotency: {key}, "permission_code": {"no.such"}})
	status(t, "unknown", unknown, http.StatusUnprocessableEntity)
	holds(t, "unknown", unknown.page(t).mainText(), "The permission was not granted", "The ERP holds no permission of this code.")
	if got := field(unknown.page(t).form(ui.RoleGrantPath(role)), ui.FieldIdempotency); got == key {
		t.Error("the API's refusal: got the key kept, want a new one")
	}
	past := accessRolePost(b, token, end, url.Values{"valid_to": {"2020-01-01"}})
	status(t, "an end in the past", past, http.StatusUnprocessableEntity)
	holds(t, "an end in the past", past.page(t).mainText(), "The grant was not ended", "This end cannot be set")
	st.routes["POST /v1/roles/"+role+"/permissions"], st.routes["POST /v1/roles/"+role+"/permissions/"] = accessRoleDown, accessRoleDown
	status(t, "grant down", accessRolePost(b, token, ui.RoleGrantPath(role), url.Values{"permission_code": {"a.b"}}), http.StatusServiceUnavailable)
	status(t, "end down", accessRolePost(b, token, end, url.Values{"valid_to": {"2027-01-01"}}), http.StatusServiceUnavailable)

	st.routes["GET /v1/roles/"+role+"/permissions/"] = accessRoleMissing
	status(t, "grant gone", b.get(end), http.StatusNotFound)
	status(t, "grant gone post", accessRolePost(b, token, end, url.Values{"valid_to": {"2027-01-01"}}), http.StatusNotFound)
	st.routes["GET /v1/roles/"+role+"/permissions/"] = accessRoleDenied
	r := b.get(end)
	status(t, "grant refused", r, http.StatusForbidden)
	holds(t, "grant refused", r.page(t).mainText(), "The grant could not be shown", "Back to the role")
	st.routes["GET /v1/roles/"+role+"/permissions/"] = accessRoleDown
	status(t, "grant down", b.get(end), http.StatusServiceUnavailable)
	st.routes["GET /v1/roles/"] = accessRoleMissing
	for _, path := range []string{ui.RoleGrantPath(role), end} {
		status(t, path+" role gone", b.get(path), http.StatusNotFound)
	}
	status(t, "grant role gone", accessRolePost(b, token, ui.RoleGrantPath(role), url.Values{"permission_code": {"a.b"}}), http.StatusNotFound)
}

// TestSodRulesStubbed: a rule's form and page. A rule the screen refuses
// keeps what was typed and its key; one the API refuses says why with a
// fresh key; one it takes leads to its page. The page names who made and
// who ended the rule; an ended rule offers no end; an open one offers its
// end at its ETag, a wrong day kept with its key, the API's refusal said
// on the page; a rule the API does not find is not found, one it refuses
// is said on a page of its own.
func TestSodRulesStubbed(t *testing.T) {
	t.Parallel()
	id := newAccessRoleStubIDs()
	st := accessRoleStubs(t, id, permReadAccess, permManageAccess)
	_, b, token := stubStack(t, st)
	rule := ui.SodRulePath(id.rule.String())
	end := ui.SodRuleEndPath(id.rule.String())
	holds(t, "new", b.get(ui.NewSodRulePath).page(t).mainText(), "New segregation-of-duties rule", "Make the rule")
	status(t, "no key", accessRolePost(b, token, ui.NewSodRulePath, url.Values{ui.FieldIdempotency: {""}}), http.StatusBadRequest)
	key := uuid.NewString()
	typo := accessRolePost(b, token, ui.NewSodRulePath, url.Values{ui.FieldIdempotency: {key}, "permission_a": {"a.b"}})
	status(t, "no second code", typo, http.StatusUnprocessableEntity)
	if got := field(typo.page(t).form(ui.NewSodRulePath), ui.FieldIdempotency); got != key {
		t.Errorf("the screen's refusal: got the key %q, want %q kept", got, key)
	}
	fields := url.Values{"permission_a": {"a.b"}, "permission_b": {"c.d"}, "description": {"Why"}}
	created := accessRolePost(b, token, ui.NewSodRulePath, fields)
	status(t, "created", created, http.StatusSeeOther)
	if got, want := created.location(), rule+"?done=created"; got != want {
		t.Errorf("created: got %q, want %q", got, want)
	}
	page := b.get(rule + "?done=created").page(t)
	holds(t, "the rule", page.mainText(), "The rule was made.", "Ada Admin", "Who posts does not pay", "End the rule")
	if got := field(page.form(end), ui.FieldIfMatch); got != `"s"` {
		t.Errorf("the end: got If-Match %q, want the rule's ETag", got)
	}
	status(t, "not an id", b.get(ui.SodRulesPath+"/x"), http.StatusNotFound)
	status(t, "end not an id", accessRolePost(b, token, ui.SodRulesPath+"/x/end", nil), http.StatusNotFound)
	status(t, "end no ETag", accessRolePost(b, token, end, url.Values{ui.FieldIfMatch: {""}}), http.StatusBadRequest)
	wrong := accessRolePost(b, token, end, url.Values{ui.FieldIdempotency: {key}, "valid_to": {"soon"}})
	status(t, "a wrong day", wrong, http.StatusUnprocessableEntity)
	if got := field(wrong.page(t).form(end), ui.FieldIdempotency); got != key {
		t.Errorf("a wrong day: got the key %q, want %q kept", got, key)
	}
	ended := accessRolePost(b, token, end, url.Values{"valid_to": {"2027-01-01"}})
	status(t, "ended", ended, http.StatusSeeOther)

	st.routes["POST /v1/sod-rules"] = answer(422, problemJSON(422, "identity.invalid_sod_rule"))
	st.routes["POST /v1/sod-rules/"] = answer(412, problemJSON(412, "request.version_mismatch"))
	same := accessRolePost(b, token, ui.NewSodRulePath, url.Values{ui.FieldIdempotency: {key}, "permission_a": {"a.b"}, "permission_b": {"a.b"},
		"description": {"Why"}})
	status(t, "one code twice", same, http.StatusUnprocessableEntity)
	holds(t, "one code twice", same.page(t).mainText(), "The rule was not made", "A rule needs two different permissions")
	if got := field(same.page(t).form(ui.NewSodRulePath), ui.FieldIdempotency); got == key {
		t.Error("the API's refusal: got the key kept, want a new one")
	}
	stale := accessRolePost(b, token, end, url.Values{ui.FieldIdempotency: {key}, "valid_to": {"2027-01-01"}})
	status(t, "stale", stale, http.StatusPreconditionFailed)
	holds(t, "stale", stale.page(t).mainText(), "The rule was not ended", "It was changed since you opened it.")
	if got := field(stale.page(t).form(end), ui.FieldIdempotency); got == key {
		t.Error("the API's refusal of the end: got the key kept, want a new one")
	}
	st.routes["POST /v1/sod-rules"], st.routes["POST /v1/sod-rules/"] = accessRoleDown, accessRoleDown
	status(t, "create down", accessRolePost(b, token, ui.NewSodRulePath, fields), http.StatusServiceUnavailable)
	status(t, "end down", accessRolePost(b, token, end, url.Values{"valid_to": {"2027-01-01"}}), http.StatusServiceUnavailable)

	st.routes["GET /v1/sod-rules/"] = accessRoleTagged(t, accessRoleSodJSON(id), `"s"`)
	gone := b.get(rule).page(t)
	holds(t, "an ended rule", gone.mainText(), "Ended by")
	if strings.Contains(gone.raw, `action="`+end+`"`) {
		t.Error("an ended rule: got its end offered, want none")
	}
	st.routes["GET /v1/sod-rules/"] = accessRoleMissing
	status(t, "gone", b.get(rule), http.StatusNotFound)
	st.routes["GET /v1/sod-rules/"] = accessRoleDenied
	r := b.get(rule)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The rule could not be shown", "Back to the rules")
	st.routes["GET /v1/sod-rules/"] = accessRoleDown
	status(t, "down", b.get(rule), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = accessRoleDown
	status(t, "end me down", accessRolePost(b, token, end, url.Values{"valid_to": {"2027-01-01"}}), http.StatusServiceUnavailable)
}
