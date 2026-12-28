package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The pick lists of the ledger and close screens (lookup roll-out,
// Finance; ADR-0087) in a browser against the real API, on the lane's
// two busiest forms: a journal entry entered and a period's close
// started without typing a code.

// lookupPermissions are the lookup's two permissions.
var lookupPermissions = []string{"lookup.code.read", "lookup.party.read"}

// pickCode types the text in the field as a person does, waits for the
// field's list to offer the code and takes the offer as the browser's
// own list does when a person chooses it there (pick, for a list whose
// words the test does not fix).
func pickCode(t *testing.T, ctx context.Context, id, typed, code string) {
	t.Helper()
	if err := chromedp.Do(ctx, chromedp.Focus(chromedp.CSS("#"+id)), chromedp.SendKeys(chromedp.CSS("#"+id), typed)); err != nil {
		t.Fatal(err)
	}
	var got string
	pgtest.Eventually(t, 20*time.Second, func() bool {
		listed, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(
			`Array.from(document.getElementById(%q).list.options).map(o => o.value).join('|')`, id)))
		got = listed
		return err == nil && strings.Contains("|"+got+"|", "|"+code+"|")
	}, "the list of %s did not offer %s: %s", id, code, lastSeen{&got})
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`(() => {
		const field = document.getElementById(%q);
		field.value = %q;
		field.dispatchEvent(new InputEvent("input", {bubbles: true, inputType: "insertReplacementText"}));
	})()`, id, code))); err != nil {
		t.Fatal(err)
	}
	holdsValue(t, ctx, id, code)
}

// picksOnly holds each field to be a list or a search: no code is typed
// in it.
func picksOnly(t *testing.T, ctx context.Context, ids ...string) {
	t.Helper()
	for _, id := range ids {
		mode, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(`document.getElementById(%q).dataset.erpPick || ""`, id)))
		if err != nil || (mode != "search" && mode != "list") {
			t.Errorf("%s: got the field's pick %q (%v), want a list or a search: no code is typed in it", id, mode, err)
		}
	}
}

// TestEntryPickListsInTheBrowser: the accountant opens a new entry of
// company 2000, whose document types and currencies are drop-downs of
// what the API's lookup answers, the company's currency chosen; picks
// each line's account by the start of its number from the list the
// field offers, which is the lookup's answer for what was typed, the
// segments offered from the list drawn once for the column; and posts
// the entry, typing no code. The form passes axe with its
// lists.
func TestEntryPickListsInTheBrowser(t *testing.T) {
	f := fixture.NewWith(t, nil, nil, append(append([]string{"tenancy.org.read", "partner.supplier.read"}, fixture.JournalPermissions...), lookupPermissions...)...)
	f.Centers(t)
	s := stackWith(t, f.Tenant, f.Person(t, "accountant"), nil)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/journal/new?legal_entity_id="+f.DE.String()), chromedp.WaitVisible(chromedp.CSS("#entry-company"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	de := "legal_entity_id=" + f.DE.String()
	holdsValue(t, desk, "entry-currency", "EUR")
	sameAsTheOperation(t, desk, s, f, "#entry-currency option", "/v1/lookups/currency?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#entry-doctype option", "/v1/lookups/journal_document_type?page_size=500&"+de)
	sameAsTheOperation(t, desk, s, f, "#entry-segments option", "/v1/lookups/segment?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#entry-tax-codes option", "/v1/lookups/tax_code?page_size=500&"+de)
	picksOnly(t, desk, "entry-doctype", "entry-currency", "line-1-line_account", "line-1-line_cost_center", "line-1-line_profit_center", "line-1-line_segment",
		"line-1-line_partner", "line-1-line_tax_code", "line-1-line_tax_jurisdiction", "line-1-line_unit")
	if err := chromedp.Do(desk, chromedp.SetValue(chromedp.CSS("#entry-postingdate"), "2026-03-15"),
		chromedp.SetValue(chromedp.CSS("#entry-docdate"), "2026-03-15")); err != nil {
		t.Fatal(err)
	}
	pickCode(t, desk, "line-1-line_account", "5200", "520000")
	sameAsTheOperation(t, desk, s, f, "#line-1-line_account-list option", "/v1/lookups/account?page_size=20&q=5200&"+de)
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#line-1-line_amount"), "40.00\t")); err != nil {
		t.Fatal(err)
	}
	totalsShow(t, desk, "Difference 40.00EUR")
	offered(t, desk, "entry-segments", "SEG1", "SEG1 Segment one")
	pickCode(t, desk, "line-2-line_account", "1000", "100000")
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#line-2-line_amount"), "-40.00\t")); err != nil {
		t.Fatal(err)
	}
	totalsShow(t, desk, "Difference 0.00EUR")
	refocus(t, desk)
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.Evaluate[chromedp.Void](`document.querySelector('#entry-post-button').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#entry-post-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=posted", "The entry is posted: this is it.")
	waitForText(t, desk, "?done=posted", "520000")
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}

// company chooses the start form's company as a person does: the
// option chosen and one change sent, which the years' drop-down asks
// its list again on.
func company(t *testing.T, ctx context.Context, id fmt.Stringer) {
	t.Helper()
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`(() => {
		const field = document.getElementById("start-company");
		field.value = %q;
		field.dispatchEvent(new Event("change", {bubbles: true}));
	})()`, id.String())), htmxSettled); err != nil {
		t.Fatal(err)
	}
}

// TestCloseStartPickListsInTheBrowser: the closer starts a period's
// close from the list of closes without typing its year or period: the
// fiscal years are a drop-down of what the API's lookup answers for the
// form's company, asked for again when another company is chosen, and
// the periods a drop-down of the numbers the company's years hold. The
// year's filter of the list is a drop-down too, on the bar's one line
// (TestFilterBarsInTheBrowser). The page passes axe
// with its lists, and the close of the year and period chosen starts.
func TestCloseStartPickListsInTheBrowser(t *testing.T) {
	f := fixture.NewWith(t, nil, fixture.CloseCockpit, append([]string{"tenancy.org.read", "closing.close.read", "closing.close.manage", "ledger.entry.read",
		"ledger.period.read", "ledger.account.read"}, lookupPermissions...)...)
	s := stackWith(t, f.Tenant, f.Person(t, "closer"), nil)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/closing?legal_entity_id="+f.DE.String()), chromedp.WaitVisible(chromedp.CSS("#close-start-button"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	picksOnly(t, desk, "closes-year", "start-year", "start-period")
	bars, err := chromedp.Run(desk, chromedp.Evaluate[[][]filterRow](filterRows))
	if err != nil || len(bars) == 0 {
		t.Fatalf("the list's filter bar: got %d (%v), want one", len(bars), err)
	}
	checkFilterBar(t, 0, bars[0])
	years := func(company fmt.Stringer) string {
		return "/v1/lookups/fiscal_year?page_size=500&legal_entity_id=" + company.String()
	}
	sameAsTheOperation(t, desk, s, f, "#start-year option", years(f.DE))
	sameAsTheOperation(t, desk, s, f, "#closes-year option", years(f.DE))
	company(t, desk, f.US)
	sameAsTheOperation(t, desk, s, f, "#start-year option", years(f.US))
	company(t, desk, f.DE)
	sameAsTheOperation(t, desk, s, f, "#start-year option", years(f.DE))
	periods, err := chromedp.Run(desk, chromedp.Evaluate[string](`Array.from(document.querySelectorAll("#start-period option")).map(o => o.value).join("|")`))
	if err != nil || !strings.HasPrefix(periods, "|1|2|3|4|5|6|7|8|9|10|11|12") {
		t.Errorf("the periods: got %q (%v), want the numbers the company's years hold after the empty choice", periods, err)
	}
	if err := chromedp.Do(desk, chromedp.SetValue(chromedp.CSS("#start-year"), "2026"), chromedp.SetValue(chromedp.CSS("#start-period"), "2")); err != nil {
		t.Fatal(err)
	}
	holdsValue(t, desk, "start-year", "2026")
	holdsValue(t, desk, "start-period", "2")
	refocus(t, desk)
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("#close-start-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=started", "The close is started. Its tasks are below.")
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
