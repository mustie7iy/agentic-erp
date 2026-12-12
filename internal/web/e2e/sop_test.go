package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// sop is the stack of a configured tenant whose planner reviews company
// 2000's sales and operations plan (batch 120), all of it made through
// the API: plant P1 with the bracket kept there (36 EA of group
// FASTENERS) planned by its reorder point, and a draft review of two
// months. The company's plans need no approval.
type sop struct {
	stack
	f     fixture.Env
	draft string
}

func newSop(t *testing.T) sop {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.Inventory, append([]string{"tenancy.org.read", "mrp.sop.read", "mrp.sop.write", "mrp.plan.read", "mrp.plan.write"},
		fixture.InventoryPermissions...)...)
	plant, location := f.Plant(t, f.DE, "P1")
	material, _ := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Machined bracket", Unit: "EA", Group: "FASTENERS",
		Control: "moving_average", Price: "2.00", Currency: "EUR", Quantity: "36"})
	f.Must(201, "POST", "/v1/material-plans", fmt.Sprintf(`{"plant_id": %q, "material_id": %q, "mrp_type": "reorder_point", "reorder_point": "10",
		"account_id": %q}`, plant, material, f.Account(t, "2000", "150000")), "")
	review, _ := f.Must(201, "POST", "/v1/sop-plans", fmt.Sprintf(`{"legal_entity_id": %q, "months": 2}`, f.DE), "")
	s := sop{f: f, draft: "/planning/sop/" + review["id"].(string)}
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// checkSopPages checks the plans' list, a draft, its consensus form and
// a new review's form, in the languages at a desktop's and a phone's
// width, with every check of TestPagesInTheBrowser and axe at zero.
func checkSopPages(t *testing.T, s sop, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range []string{"/planning/sop", s.draft, s.draft + "/edit", "/planning/sop/new"} {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestSopInTheBrowser: the S&OP pages in English and French.
func TestSopInTheBrowser(t *testing.T) {
	checkSopPages(t, newSop(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestSopInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestSopInPseudoLocalesInTheBrowser(t *testing.T) {
	checkSopPages(t, newSop(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestSopJobsInTheBrowser: the planner's jobs as they do them, each state
// checked by axe. At a phone's width, in French, they start a review of
// thirteen months and are told the horizon's bounds, then of two and land
// on its page. At a desktop's they change the draft's first consensus,
// save it, and submit the draft, which is fixed at once and offers nothing
// more.
func TestSopJobsInTheBrowser(t *testing.T) {
	s := newSop(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/planning/sop/new"), chromedp.WaitVisible(chromedp.CSS("#sop-months")),
		chromedp.SetValue(chromedp.CSS("#sop-company"), s.f.DE.String()), chromedp.SetValue(chromedp.CSS("#sop-months"), "13"),
		chromedp.Click(chromedp.CSS("#sop-create-button"))); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, "/planning/sop/new", "Saisissez un nombre de mois")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "sop-refused-390")
	if err := chromedp.Do(phone, chromedp.SetValue(chromedp.CSS("#sop-months"), "2"), chromedp.Click(chromedp.CSS("#sop-create-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "La revue a été lancée")
	audit(t, phone, src, "fr-CA", "ltr", 390)

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+s.draft+"/edit"), chromedp.WaitVisible(chromedp.CSS("#sop-consensus-1")),
		chromedp.SetValue(chromedp.CSS("#sop-consensus-1"), "120.5"), chromedp.Click(chromedp.CSS("#sop-edit-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=updated", "The consensus was saved.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("#sop-submit-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=fixed", "The plan was fixed as the company's consensus.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "sop-fixed-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#sop-submit-button, #sop-fix-button, #sop-edit-link').length`)); err != nil || forms != 0 {
		t.Errorf("a fixed version: got %d decisions offered (%v), want none", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused review is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
