package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"
)

// The collections' pick lists (ADR-0087; the roll-out to Finance, lane
// lf3) in a browser against the real API: a contact with a customer
// recorded by a collector who holds the lookup's two permissions and no
// read of the partners.

// TestContactPickListsInTheBrowser: the collector opens a contact's form
// for company 2000, picks the customer by the start of its name from the
// list the field offers, chooses the outcome among the outcomes the API's
// lookup answers, and records the contact, which the API holds with that
// customer and that outcome. The form passes axe with its lists.
func TestContactPickListsInTheBrowser(t *testing.T) {
	s := newCollections(t, "collections.worklist.write", "lookup.code.read", "lookup.party.read")
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/customer-contacts/new?legal_entity_id="+s.f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS("#coll-submit"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	sameAsTheOperation(t, desk, s.stack, s.f, "#coll-outcome option", "/v1/lookups/contact_outcome?page_size=500")
	pick(t, desk, "coll-customer", "coll-customer-list", "south", "BP70000001", "BP70000001 Southwind")
	sameAsTheOperation(t, desk, s.stack, s.f, "#coll-customer-list option", "/v1/lookups/customer?page_size=20&q=south")
	if err := chromedp.Do(desk, chromedp.SetValue(chromedp.CSS("#coll-contact-date"), daysFromNow(-1)),
		chromedp.SetValue(chromedp.CSS("#coll-contact-time"), "09:30"), chromedp.SetValue(chromedp.CSS("#coll-outcome"), "reached"),
		chromedp.SendKeys(chromedp.CSS("#coll-note"), "Pays on Friday")); err != nil {
		t.Fatal(err)
	}
	holdsValue(t, desk, "coll-outcome", "reached")
	picksOnly(t, desk, "coll-customer", "coll-outcome")
	if err := chromedp.Do(desk, chromedp.Evaluate[chromedp.Void](`document.querySelector('#coll-submit').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#coll-submit"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/customer-contacts/", "It is recorded.")
	var held []string
	for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/customer-contacts?page_size=100") {
		held = append(held, fmt.Sprintf("%v %v %v", c["customer_number"], c["outcome"], c["note"]))
	}
	if want := "BP70000001 reached Pays on Friday"; len(held) != 1 || held[0] != want {
		t.Errorf("the API holds %q, want %q alone", held, want)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
