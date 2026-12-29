package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// accessRoleComponents are the lane roles's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func accessRoleComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"AccessRoles":               AccessRoles(signedIn(), accessRoleListOf(true)),
		"access roles plain":        accessRolesPage(accessRoleListOf(false)),
		"access roles invalid":      accessRolesPage(AccessRoleList{Invalid: true}),
		"access roles refused":      accessRolesPage(AccessRoleList{Refusal: &r}),
		"AccessRole":                AccessRole(signedIn(), accessRolePageOf(true)),
		"access role plain":         accessRoleDocument(accessRolePageOf(false)),
		"access role refused lists": accessRoleDocument(AccessRolePage{GrantsError: &r, HoldersError: &r}),
		"AccessRoleFormPage":        AccessRoleFormPage(signedIn(), accessRoleFormOf(false)),
		"access role form edit":     accessRoleFormPage(accessRoleFormOf(true)),
		"access role form barred":   accessRoleFormPage(AccessRoleForm{Barred: true, Edit: true}),
		"AccessRoleGrantPage":       AccessRoleGrantPage(signedIn(), accessRoleGrantOf()),
		"access role grant barred":  accessRoleGrantPage(AccessRoleGrantForm{Barred: true}),
		"access role grant picked":  accessRoleGrantPage(laGrantPicked(listedOf(LookupPermission))),
		"access role grant unread":  accessRoleGrantPage(laGrantPicked(unreadOf(LookupPermission))),
		"sod rule form picked":      sodRuleFormPage(laSodRulePicked()),
		"AccessRoleEndPage":         AccessRoleEndPage(signedIn(), accessRoleEndOf()),
		"access role end barred":    accessRoleEndPage(AccessRoleEndForm{Barred: true}),
		"SodRules":                  SodRules(signedIn(), sodRuleListOf()),
		"sod rules refused":         sodRulesPage(SodRuleList{Refusal: &r}),
		"SodRule":                   SodRule(signedIn(), sodRulePageOf(true)),
		"sod rule plain":            sodRuleDocument(sodRulePageOf(false)),
		"SodRuleFormPage":           SodRuleFormPage(signedIn(), sodRuleFormOf()),
		"sod rule form barred":      sodRuleFormPage(SodRuleForm{Barred: true}),
	}
}

// accessRoleListOf is the list: an active role and one in a status the
// workspace does not know, with a next page and the way to a new one; or
// one role alone.
func accessRoleListOf(full bool) AccessRoleList {
	row := AccessRoleRow{Path: "/roles/1", Code: "AP_CLERK", Name: "Payables clerk", Permissions: 3, Status: Label{Key: i18n.AccessRoleActive},
		State: "active"}
	if !full {
		return AccessRoleList{Rows: []AccessRoleRow{row}}
	}
	odd := AccessRoleRow{Path: "/roles/2", Code: "OLD", Name: "Old", Status: Label{Raw: "archived"}, State: "archived"}
	return AccessRoleList{Rows: []AccessRoleRow{row, odd}, More: "/roles?page=t", New: NewRolePath,
		Tabs: []StatusTab{{Label: i18n.AccessRoleActive, Path: RolesPath, Current: true}}}
}

// accessRolePageOf is a role with its grants (one open, one ended, one to
// end) and holders (a person, an agent, one unnamed), its forms and what
// was just done; or bare.
func accessRolePageOf(full bool) AccessRolePage {
	rp := AccessRolePage{ID: "r1", Code: "AP_CLERK", Name: "Payables clerk", Status: Label{Key: i18n.AccessRoleActive}, State: "active"}
	if !full {
		return rp
	}
	rp.Description, rp.Done, rp.Edit, rp.Grant, rp.Audit = "Posts invoices", i18n.AccessRoleDoneGranted, RoleEditPath("r1"), RoleGrantPath("r1"), "/audit"
	rp.GrantTabs = []StatusTab{{Label: i18n.AccessRoleGrantsToday, Path: RolePath("r1"), Current: true}}
	rp.Grants = []AccessRoleGrant{{Code: "payables.invoice.post", From: day, End: RoleGrantEndPath("r1", "g1")}, {Code: "ledger.entry.read", From: day, To: day}}
	rp.Holders = []AccessRoleHolder{{Who: Name{Text: "Jane Doe"}, Path: UserPath("u1"), From: day}, {Who: Name{Text: "Capture", Agent: true},
		Path: UserPath("u2"), From: day, To: day}, {Path: UserPath("u3"), From: day}}
	rp.GrantsMore, rp.HoldersMore = RolePath("r1")+"?grants_page=t", RolePath("r1")+"?holders_page=t"
	return rp
}

// accessRoleFormOf is a new role's form, or (edit) an existing one's,
// each with an error and a refusal.
func accessRoleFormOf(edit bool) AccessRoleForm {
	r := refusal()
	return AccessRoleForm{Edit: edit, ID: "r1", Code: "AP_CLERK", CSRF: "c", ETag: `"1"`, Key: "k", Refusal: &r,
		Values: map[string]string{FieldAccessRoleCode: "AP CLERK", FieldAccessRoleName: "Clerk"},
		Errors: map[string]i18n.Key{FieldAccessRoleCode: i18n.SupplierFieldInvalid}}
}

// accessRoleGrantOf is a grant's form with suggestions, an error and a
// refusal.
func accessRoleGrantOf() AccessRoleGrantForm {
	r := refusal()
	return AccessRoleGrantForm{ID: "r1", Code: "AP_CLERK", Name: "Payables clerk", CSRF: "c", Key: "k", Refusal: &r,
		Suggested: []string{"payables.invoice.post", "ledger.entry.read"}, Values: map[string]string{FieldAccessRolePerm: "Payables"},
		Errors: map[string]i18n.Key{FieldAccessRolePerm: i18n.SupplierFieldInvalid}}
}

// accessRoleEndOf is a grant's end with an error and a refusal.
func accessRoleEndOf() AccessRoleEndForm {
	r := refusal()
	return AccessRoleEndForm{ID: "r1", Code: "AP_CLERK", Name: "Payables clerk", Grant: "g1", Permission: "payables.invoice.post", From: day,
		CSRF: "c", ETag: `"e"`, Key: "k", Refusal: &r, Values: map[string]string{FieldValidTo: "2026-13-01"},
		Errors: map[string]i18n.Key{FieldValidTo: i18n.ActionDateInvalid}}
}

// sodRuleListOf is the list: an open rule and an ended one, with a next
// page and the way to a new one.
func sodRuleListOf() SodRuleList {
	return SodRuleList{Rows: []SodRuleRow{{Path: "/sod-rules/1", A: "payables.invoice.post", B: "payments.run.release", Description: "Pay what you post",
		From: day}, {Path: "/sod-rules/2", A: "a.b", B: "c.d", Description: "Old", From: day, To: day}}, More: "/sod-rules?page=t", New: NewSodRulePath,
		Tabs: []StatusTab{{Label: i18n.SodRuleInForce, Path: SodRulesPath, Current: true}}}
}

// sodRulePageOf is a rule: ended, by name, with what was just done and
// its end refused with a wrong day; or open with no end offered.
func sodRulePageOf(full bool) SodRulePage {
	rp := SodRulePage{ID: "s1", A: "payables.invoice.post", B: "payments.run.release", Description: "Pay what you post", From: day, Created: day,
		CreatedBy: Name{Text: "Jane Doe"}}
	if !full {
		return rp
	}
	r := refusal()
	rp.To, rp.Ended, rp.EndedBy, rp.Done, rp.Refusal, rp.Audit = day, day, Name{Text: "Joe"}, i18n.SodRuleDoneEnded, &r, "/audit"
	rp.End = &SodRuleEnd{Action: SodRuleEndPath("s1"), CSRF: "c", ETag: `"e"`, Key: "k", To: "x", Error: i18n.ActionDateInvalid}
	return rp
}

// sodRuleFormOf is a new rule's form with suggestions, an error and a
// refusal.
func sodRuleFormOf() SodRuleForm {
	r := refusal()
	return SodRuleForm{CSRF: "c", Key: "k", Suggested: []string{"a.b"}, Refusal: &r, Values: map[string]string{FieldSodRuleA: "a.b"},
		Errors: map[string]i18n.Key{FieldSodRuleB: i18n.SupplierFieldNeeded}}
}

// TestAccessRoleForms: each form posts its token, key and (to change) the
// ETag; the grant's field offers the suggestions, a grant's end and a
// rule's end are the dangerous kind; a barred form draws no form; the
// list addresses keep their query.
func TestAccessRoleForms(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		c     templ.Component
		wants []string
	}{
		"new role":   {accessRoleFormPage(accessRoleFormOf(false)), []string{`action="/roles/new"`, `value="k"`, `name="code"`}},
		"edit role":  {accessRoleFormPage(accessRoleFormOf(true)), []string{`action="/roles/r1/edit"`, `value="&#34;1&#34;"`, `href="/roles/r1"`}},
		"grant":      {accessRoleGrantPage(accessRoleGrantOf()), []string{`action="/roles/r1/permissions/new"`, `list="accessrole-permissions"`, `value="ledger.entry.read"`}},
		"end":        {accessRoleEndPage(accessRoleEndOf()), []string{`action="/roles/r1/permissions/g1/end"`, "danger", `value="2026-13-01"`}},
		"sod new":    {sodRuleFormPage(sodRuleFormOf()), []string{`action="/sod-rules/new"`, `name="permission_b"`, `list="accessrole-permissions"`}},
		"sod end":    {sodRuleDocument(sodRulePageOf(true)), []string{`action="/sod-rules/s1/end"`, "danger", `id="sodrule-end-save"`}},
		"role links": {accessRoleDocument(accessRolePageOf(true)), []string{`href="/roles/r1/permissions/g1/end"`, `href="/users/u1"`, `href="/roles/r1/edit"`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			html := markup(t, tc.c)
			for _, want := range tc.wants {
				if !strings.Contains(html, want) {
					t.Errorf("got no %q in %s", want, html)
				}
			}
		})
	}
	if html := markup(t, accessRoleFormPage(AccessRoleForm{Barred: true})); strings.Contains(html, "<form") {
		t.Error("barred: got a form, want none")
	}
	if got, want := RolesFor(url.Values{"status": {"all"}, "page": {""}}), "/roles?status=all"; got != want {
		t.Errorf("RolesFor: got %q, want %q", got, want)
	}
	if got, want := SodRulesFor(url.Values{}), "/sod-rules"; got != want {
		t.Errorf("SodRulesFor: got %q, want %q", got, want)
	}
}
