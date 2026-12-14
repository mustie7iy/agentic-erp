package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// orgUnits is the stack of a configured tenant whose approver may manage
// the organisation: company 2000's active plant P100 and storage location
// P100S under it, as fixture's Plant makes them.
type orgUnits struct {
	stack
	company, plant, location string
}

func newOrgUnits(t *testing.T) orgUnits {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "tenancy.org.manage")
	plant, location := f.Plant(t, f.DE, "P100")
	return orgUnits{stack: stackFor(t, f.Tenant, f.Approver), company: f.DE.String(), plant: plant.String(), location: location.String()}
}

// checkOrgUnitPages checks the org units' list, a plant's and a storage
// location's pages, the new unit's and the change forms, the companies'
// list and a company's page with its writes and the new company's and
// the change forms, in the languages at a desktop's and a phone's width,
// with every check of TestPagesInTheBrowser and axe at zero.
func checkOrgUnitPages(t *testing.T, o orgUnits, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, o.stack)
	plant, company := "/org-units/"+o.plant, "/companies/"+o.company
	paths := []string{"/org-units", plant, "/org-units/" + o.location, "/org-units/new", plant + "/edit", "/companies", company, "/companies/new",
		company + "/edit"}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, o.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestOrgUnitPagesInTheBrowser: the org unit and company pages in English
// and French.
func TestOrgUnitPagesInTheBrowser(t *testing.T) {
	checkOrgUnitPages(t, newOrgUnits(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestOrgUnitPagesInPseudoLocalesInTheBrowser: the org unit and company
// pages in both pseudo-locales.
func TestOrgUnitPagesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkOrgUnitPages(t, newOrgUnits(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestOrgUnitJobsInTheBrowser: the administrator's jobs as they do them,
// each state checked by axe. At a desktop's width they block storage
// location P100S with a reason, confirmed in its fold, and land on its
// page, which says so. At a phone's width, in French, they create a
// storage location under the plant with a code the plant's storage
// location already has, are told so with what they typed kept, then with
// another code, and land on its page.
func TestOrgUnitJobsInTheBrowser(t *testing.T) {
	o := newOrgUnits(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, o.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(o.url+"/org-units/"+o.location),
		chromedp.WaitVisible(chromedp.CSS("details:has(#orgunit-block-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#orgunit-block-button) > summary")),
		chromedp.WaitVisible(chromedp.CSS("#orgunit-block-text")),
		chromedp.SendKeys(chromedp.CSS("#orgunit-block-text"), "Stocktake"),
		chromedp.Click(chromedp.CSS("#orgunit-block-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=block", "The org unit is blocked.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(o.url+"/org-units/new?legal_entity_id="+o.company),
		chromedp.WaitVisible(chromedp.CSS("#orgunit-new")),
		chromedp.SetValue(chromedp.CSS("#orgunit-new-kind"), "storage_location"),
		chromedp.SendKeys(chromedp.CSS("#orgunit-new-code"), "P100S"),
		chromedp.SendKeys(chromedp.CSS("#orgunit-new-name"), "Entrepôt froid"),
		chromedp.SetValue(chromedp.CSS("#orgunit-new-parent"), o.plant),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#orgunit-create').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#orgunit-create")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/org-units/new", "L'unité organisationnelle n'a pas été créée")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.SetValue(chromedp.CSS("#orgunit-new-code"), "COLD"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#orgunit-create').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#orgunit-create")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "L'unité organisationnelle est créée, inactive.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The form refused by the API is answered 409, the browser's to log.
		if strings.Contains(e, "status of 409") && strings.HasSuffix(e, o.url+"/org-units/new") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
