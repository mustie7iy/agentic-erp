package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// fixedAssets is the stack of a tenant whose asset accountant keeps the
// assets of company 2000 (batch 122, fixture.AssetClasses): a press,
// capitalised for 1,200.00 EUR against the bank account on 10 January
// 2026, and a lathe, planned.
type fixedAssets struct {
	stack
	press, lathe string
}

func newFixedAssets(t *testing.T) fixedAssets {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.AssetClasses, "tenancy.org.read", "ledger.entry.read", "ledger.entry.post", "assets.asset.read",
		"assets.asset.change", "assets.asset.post")
	asset := func(description string) string {
		a, _ := f.Must(201, "POST", "/v1/assets", fmt.Sprintf(`{"legal_entity_id": %q, "class_code": "MACHINES", "description": %q}`, f.DE,
			description), "")
		return fmt.Sprint(a["id"])
	}
	press, lathe := asset("Press"), asset("Lathe")
	f.Must(201, "POST", "/v1/asset-acquisitions", fmt.Sprintf(`{"asset_id": %q, "offset_account_id": %q, "amount": {"amount": "1200.00",
		"currency": "EUR"}, "posting_date": "2026-01-10"}`, press, f.Account(t, "2000", "100000")), "")
	return fixedAssets{stack: stackFor(t, f.Tenant, f.Tenant.Human), press: "/fixed-assets/" + press, lathe: "/fixed-assets/" + lathe}
}

// checkFixedAssetPages checks the fixed assets' list, the new asset's
// form, the press's three views, the lathe's page and its change form
// in the languages at a desktop's and a phone's width, with every check
// of TestPagesInTheBrowser and axe at zero.
func checkFixedAssetPages(t *testing.T, s fixedAssets, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/fixed-assets", "/fixed-assets/new", s.press, s.press + "?view=schedule&fiscal_year=2026", s.press + "?view=movements", s.lathe,
		s.lathe + "/edit"}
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

// TestFixedAssetsInTheBrowser: the fixed assets' pages in English and
// French.
func TestFixedAssetsInTheBrowser(t *testing.T) {
	checkFixedAssetPages(t, newFixedAssets(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestFixedAssetsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestFixedAssetsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkFixedAssetPages(t, newFixedAssets(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestFixedAssetJobsInTheBrowser: the asset accountant's jobs as they do
// them, each state checked by axe. At a phone's width, in French, they
// open the active assets, go to the press and change its useful life,
// landing on its page that says so; at a desktop's they cancel the lathe
// created in error, the page saying so, with no cancellation offered
// once cancelled.
func TestFixedAssetJobsInTheBrowser(t *testing.T) {
	s := newFixedAssets(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	link := fmt.Sprintf(`a[href=%q]`, s.press)
	edit := fmt.Sprintf(`a[href=%q]`, s.press+"/edit")
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/fixed-assets"), chromedp.WaitVisible(chromedp.CSS(link)), chromedp.Click(chromedp.CSS(link)),
		chromedp.WaitVisible(chromedp.CSS(edit)), chromedp.Click(chromedp.CSS(edit)), chromedp.WaitVisible(chromedp.CSS("#fixedasset-life-1")),
		chromedp.SetValue(chromedp.CSS("#fixedasset-life-1"), "96"), chromedp.Click(chromedp.CSS("#fixedasset-save"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=changed", "L'immobilisation est modifiée.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "fixedasset-changed-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+s.lathe), chromedp.WaitVisible(chromedp.CSS("details:has(#fixedasset-cancel-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#fixedasset-cancel-button) > summary")), chromedp.Click(chromedp.CSS("#fixedasset-cancel-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=cancelled", "The asset is cancelled.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "fixedasset-cancelled-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#fixedasset-cancel').length`)); err != nil || forms != 0 {
		t.Errorf("a cancelled asset: got %d cancellations offered (%v), want none", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
