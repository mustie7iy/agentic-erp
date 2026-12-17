package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// accessRoleData is the stack of a configured tenant whose approver
// administers access (batch 123), all of it made through the API: a role
// granting one permission, held by the tenant's requester, and a
// segregation-of-duties rule.
type accessRoleData struct {
	stack
	role, grant, rule string
}

func newAccessRoles(t *testing.T) accessRoleData {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "identity.access.read", "identity.access.manage")
	admin := f.Client
	admin.As = f.Approver
	role, _ := admin.Must(201, "POST", "/v1/roles", `{"code": "Z_CLERK", "name": "Payables clerk", "description": "Posts invoices"}`, "")
	d := accessRoleData{role: role["id"].(string)}
	grant, _ := admin.Must(201, "POST", "/v1/roles/"+d.role+"/permissions", `{"permission_code": "grc.risk.read"}`, "")
	d.grant = grant["id"].(string)
	admin.Must(201, "POST", "/v1/role-assignments", fmt.Sprintf(`{"principal_id": %q, "role_id": %q}`, f.Tenant.Human.ID, d.role), "")
	rule, _ := admin.Must(201, "POST", "/v1/sod-rules", `{"permission_a": "records.archive.run", "permission_b": "records.legal_hold.manage",
		"description": "Who archives records does not hold them"}`, "")
	d.rule = rule["id"].(string)
	d.stack = stackFor(t, f.Tenant, f.Approver)
	return d
}

// checkAccessRoles checks the roles' and the rules' lists, a role's page
// and its forms, and a rule's page and form, in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkAccessRoles(t *testing.T, s accessRoleData, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	role := "/roles/" + s.role
	paths := []string{"/roles", "/roles?status=all", "/roles/new", role, role + "?grants=all", role + "/edit", role + "/permissions/new",
		role + "/permissions/" + s.grant + "/end", "/sod-rules", "/sod-rules/new", "/sod-rules/" + s.rule}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestAccessRolesInTheBrowser: the roles' pages in English and French.
func TestAccessRolesInTheBrowser(t *testing.T) {
	checkAccessRoles(t, newAccessRoles(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestAccessRolesInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestAccessRolesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkAccessRoles(t, newAccessRoles(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestAccessRoleJobsInTheBrowser: the administrator's job as they do it,
// each state checked by axe. At a desktop's width they open the clerk's
// role from the list and grant it a permission, typed, and are told on
// the role's page that it was granted; at a phone's width, in French,
// they make a segregation-of-duties rule and are told on its page that
// it was made. Neither touches the signed-in person's own access. Both
// writes ask for a step-up since 2026-12-17; they pass here because the
// stack's sign-in is minutes old and its provider proves no factor under
// the tests' optional rule, so the step-up's own round trips are
// TestRoundTripsOfAccessBehindStepUp's and TestStepUpInTheBrowser's.
func TestAccessRoleJobsInTheBrowser(t *testing.T) {
	s := newAccessRoles(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	role := `main table a[href="/roles/` + s.role + `"]`
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/roles"), chromedp.WaitReady(chromedp.CSS(role)), chromedp.Click(chromedp.CSS(role)),
		chromedp.WaitVisible(chromedp.CSS("#accessrole-grant")), chromedp.Click(chromedp.CSS("#accessrole-grant")),
		chromedp.WaitVisible(chromedp.CSS("#accessrole-permission")),
		chromedp.SendKeys(chromedp.CSS("#accessrole-permission"), "grc.control.read"),
		chromedp.Click(chromedp.CSS("#accessrole-grant-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=granted", "The permission was granted.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "access-role-granted-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/sod-rules/new"),
		chromedp.WaitVisible(chromedp.CSS("#sodrule-a")),
		chromedp.SendKeys(chromedp.CSS("#sodrule-a"), "grc.control.test"),
		chromedp.SendKeys(chromedp.CSS("#sodrule-b"), "grc.control.sign_off"),
		chromedp.SendKeys(chromedp.CSS("#sodrule-why"), "Qui teste un contrôle ne le valide pas"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#sodrule-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#sodrule-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "La règle a été créée.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "access-sod-rule-created-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
