package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// The pick lists of the fields that waited for a kind (ADR-0087 As
// built, lane lks) in a browser against the real API: the sales order's
// item key is picked in TestSalesOrderPickListsInTheBrowser
// (lookups_sales_test.go); here a material's language.

// TestMaterialLanguagePickListInTheBrowser: a person who writes
// materials and holds the lookup's permission opens a new material for
// company 2000 and picks the description's language by the start of its
// tag from the language tags, named in the person's language; no code of
// the form is typed. The material is saved in that language, as the API
// then holds it, and the form passes axe with its lists.
func TestMaterialLanguagePickListInTheBrowser(t *testing.T) {
	f := fixture.NewWith(t, nil, fixture.Inventory, append([]string{"tenancy.org.read", "lookup.code.read"}, fixture.InventoryPermissions...)...)
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+newMaterial+"?legal_entity_id="+f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS("#materialform-language"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	picksOnly(t, desk, "materialform-language", "line-1-text_language", "materialform-base-unit")
	pick(t, desk, "materialform-language", "materialform-language-list", "fr-C", "fr-CA", "fr-CA Canadian French")
	take(t, desk, "materialform-base-unit", "EA")
	// The material group is a list where the tenant has groups, typed where it has none.
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#materialform-description"), "Écrou hexagonal M6"),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const group = document.getElementById("materialform-group");
			group.value = group.tagName === "SELECT" ? Array.from(group.options).map(o => o.value).find(v => v !== "") : "NUTS";
		})()`),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#materialform-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#materialform-save"))); err != nil {
		t.Fatal(err)
	}
	leftForm(t, desk, newMaterial)
	waitForText(t, desk, "done=saved", "The material was saved as this change")
	var held []string
	for _, m := range apiItems(t, s, f.Tenant.Human, "/v1/materials?page_size=100&status=pending") {
		held = append(held, fmt.Sprintf("%v in %v", m["description"], m["description_language"]))
	}
	if len(held) != 1 || held[0] != "Écrou hexagonal M6 in fr-CA" {
		t.Errorf("the API holds %q, want the material in the language picked", held)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
