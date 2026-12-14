package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// numbering is the stack of a configured tenant whose approver reads the
// number ranges, the configuration versions, the change requests and the
// purchase orders' custom fields: company 2000's first range and the
// active version, read from the API.
type numbering struct {
	stack
	f                fixture.Env
	rangeID, version string
}

func newNumbering(t *testing.T) numbering {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.CostObjectFields, "tenancy.org.read", "config.version.read", "config.change.read", "procurement.order.read")
	first := func(path string) string {
		t.Helper()
		page, _ := f.As(f.Approver).Must(200, "GET", path, "", "")
		items, _ := page["items"].([]any) // checked just below
		if len(items) == 0 {
			t.Fatalf("%s: got no item, want one", path)
		}
		return fmt.Sprint(items[0].(map[string]any)["id"])
	}
	s := numbering{f: f, rangeID: first("/v1/number-ranges?legal_entity_id=" + f.DE.String()), version: first("/v1/config-versions?is_active=true")}
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// checkNumberingPages checks the lane's every page, a section of the
// active version's document chosen, in the languages at a desktop's and
// a phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func checkNumberingPages(t *testing.T, s numbering, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/number-ranges", "/number-ranges/" + s.rangeID, "/config-versions", "/config-versions/" + s.version,
		"/config-versions/" + s.version + "?section=companies", "/custom-fields/purchase_order", "/country-packs", "/country-packs/AE/2026.6"}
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

// TestNumberingInTheBrowser: the lane's pages in English and French.
func TestNumberingInTheBrowser(t *testing.T) {
	checkNumberingPages(t, newNumbering(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestNumberingInPseudoLocalesInTheBrowser: the lane's pages in both
// pseudo-locales.
func TestNumberingInPseudoLocalesInTheBrowser(t *testing.T) {
	checkNumberingPages(t, newNumbering(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestNumberingJobsInTheBrowser: the administrator's job as they do it,
// each state checked by axe, at a phone's and a desktop's width: the
// number ranges from the navigation, a range by its row, the active
// configuration version, a section of its document by its row, and the
// purchase orders' custom fields from the version.
func TestNumberingJobsInTheBrowser(t *testing.T) {
	s := newNumbering(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	for _, width := range []int64{390, 1280} {
		ctx, errs := tab(t, browserCtx, "", width)
		steps := []struct {
			do         chromedp.Action[chromedp.Void]
			part, text string
		}{
			{chromedp.Navigate(s.url + "/number-ranges"), "/number-ranges", "Without gaps"},
			{chromedp.Click(chromedp.CSS(`a[href^="/number-ranges/"]`)), "/number-ranges/", "Set up by"},
			{chromedp.Navigate(s.url + "/config-versions?active=true"), "/config-versions?", "Initial set-up"},
			{chromedp.Click(chromedp.CSS(`a[href^="/config-versions/"]`)), "/config-versions/", "Sections of the configuration"},
			{chromedp.Click(chromedp.CSS(`a[href$="?section=companies"]`)), "section=companies", "companies[0]"},
			{chromedp.Click(chromedp.CSS(`a[href="/custom-fields/purchase_order"]`)), "/custom-fields/purchase_order", "cost_object"},
		}
		for _, st := range steps {
			if err := chromedp.Do(ctx, st.do); err != nil {
				t.Fatal(err)
			}
			waitForText(t, ctx, st.part, st.text)
			audit(t, ctx, src, "en", "ltr", width)
		}
		for _, e := range errs.errors() {
			t.Errorf("browser at %d: %s", width, e)
		}
	}
}
