package e2e

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// The pick lists of the Administration screens in a browser (lookup
// roll-out, wave 3, lane la; ADR-0087): a role's grant, whose permission
// is searched in the API's catalog, and a legal hold, whose fiscal year
// is the company's.

// TestRoleGrantPickListInTheBrowser: an administrator who reads the
// lists through the lookup grants a role a permission found by the
// start of its code among those the API's catalog answers, typing no
// whole code; the API holds the grant. The form passes axe with its
// list.
func TestRoleGrantPickListInTheBrowser(t *testing.T) {
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "identity.access.read", "identity.access.manage", "lookup.code.read")
	admin := f.Client
	admin.As = f.Approver
	role, _ := admin.Must(201, "POST", "/v1/roles", `{"code": "Z_PICKS", "name": "Picked grants", "description": "Granted from the list"}`, "")
	id := fmt.Sprint(role["id"])
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/roles/"+id+"/permissions/new"),
		chromedp.WaitVisible(chromedp.CSS("#accessrole-permission"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	asked := "/v1/lookups/permission?page_size=20&q=payables.invoice.p"
	pick(t, desk, "accessrole-permission", "accessrole-permission-list", "payables.invoice.p", "payables.invoice.post",
		wordsOf(t, s, f, asked, "payables.invoice.post"))
	sameAsTheOperation(t, desk, s, f, "#accessrole-permission-list option", asked)
	picksOnly(t, desk, "accessrole-permission")
	send(t, desk, "accessrole-grant-form")
	waitForText(t, desk, "done=granted", "The permission was granted.")
	var held []string
	for _, g := range apiItems(t, s, f.Approver, "/v1/roles/"+id+"/permissions") {
		held = append(held, fmt.Sprint(g["permission_code"]))
	}
	if got := strings.Join(held, ","); got != "payables.invoice.post" {
		t.Errorf("the API holds the grants %q, want payables.invoice.post", got)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}

// TestLegalHoldPickListsInTheBrowser: a records officer places a hold on
// a fiscal year of company 2000: the company taken from its drop-down,
// the year from the company's years, which the list asks the lookup for
// when the company changes, and no year typed; the partner's field is a
// search of the business partners. The API holds the hold on that year.
// The form passes axe with its lists.
func TestLegalHoldPickListsInTheBrowser(t *testing.T) {
	f := fixture.New(t, "tenancy.org.read", "records.retention.read", "records.legal_hold.manage", "lookup.code.read", "lookup.party.read")
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/legal-holds/new"), chromedp.WaitVisible(chromedp.CSS("#records-hold-reason"))); err != nil {
		t.Fatal(err)
	}
	year := strconv.Itoa(fixture.Years()[0])
	take(t, desk, "records-hold-company", f.DE.String())
	sameAsTheOperation(t, desk, s, f, "#records-hold-year option", "/v1/lookups/fiscal_year?page_size=500&legal_entity_id="+f.DE.String())
	take(t, desk, "records-hold-year", year)
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#records-hold-reason"), "Tax audit, picked")); err != nil {
		t.Fatal(err)
	}
	picksOnly(t, desk, "records-hold-year", "records-hold-partner")
	send(t, desk, "records-hold-form")
	waitForText(t, desk, "done=placed", "The legal hold was placed.")
	var held []string
	for _, h := range apiItems(t, s, f.Approver, "/v1/legal-holds") {
		held = append(held, fmt.Sprintf("%v %v %v %v", h["status"], h["legal_entity_id"], h["fiscal_year"], h["reason"]))
	}
	if got, want := strings.Join(held, ","), "active "+f.DE.String()+" "+year+" Tax audit, picked"; got != want {
		t.Errorf("the API holds %q, want %q", got, want)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
