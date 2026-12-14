package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// assetRetiring is the stack of a configured tenant whose approver
// retires and transfers assets: company 2000's press and mill, each
// acquired for EUR 1,200.00 on 10 June 2026 under cost center 1000; half
// the press sold in July, the mill moved to cost center 2000 in August.
type assetRetiring struct {
	stack
	press, mill, retirement, transfer uuid.UUID
}

func newAssetRetiring(t *testing.T) assetRetiring {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.AssetClasses, "assets.asset.read", "assets.asset.change", "assets.asset.post", "ledger.entry.read",
		"ledger.entry.post", "tenancy.org.read")
	c := f.CostCenters(t, fixture.AssetClasses)
	capital := f.Account(t, "2000", "100000")
	var s assetRetiring
	for _, id := range []*uuid.UUID{&s.press, &s.mill} {
		a, _ := f.Must(201, "POST", "/v1/assets", fmt.Sprintf(`{"legal_entity_id": %q, "class_code": "MACHINES", "description": "Hydraulic press",
			"cost_center_id": %q}`, f.DE, c.Admin), "")
		*id = uuid.MustParse(a["id"].(string))
		f.Must(201, "POST", "/v1/asset-acquisitions", fmt.Sprintf(`{"asset_id": %q, "offset_account_id": %q,
			"amount": {"amount": "1200.00", "currency": "EUR"}, "posting_date": "2026-06-10"}`, *id, capital), "")
	}
	q, _ := f.Must(201, "POST", "/v1/asset-retirements", fmt.Sprintf(`{"asset_id": %q, "kind": "sale", "proceeds": {"amount": "700.00",
		"currency": "EUR"}, "share": {"percent": "50"}, "posting_date": "2026-07-15", "text": "Half the press sold"}`, s.press), "")
	m, _ := f.Must(201, "POST", "/v1/asset-transfers", fmt.Sprintf(`{"asset_id": %q, "kind": "center", "cost_center_id": %q,
		"posting_date": "2026-08-10"}`, s.mill, c.Sales), "")
	s.retirement, s.transfer = uuid.MustParse(q["id"].(string)), uuid.MustParse(m["id"].(string))
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// checkAssetRetPages checks both lists, both documents, both forms and
// the question which asset, in the languages at a desktop's and a
// phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func checkAssetRetPages(t *testing.T, s assetRetiring, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/asset-retirements", "/asset-transfers", "/asset-retirements/" + s.retirement.String(),
		"/asset-transfers/" + s.transfer.String(), "/asset-retirements/new?asset=" + s.press.String(),
		"/asset-transfers/new?asset=" + s.mill.String(), "/asset-retirements/new"}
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

// TestAssetRetInTheBrowser: the asset retirement and transfer pages in
// English and French.
func TestAssetRetInTheBrowser(t *testing.T) {
	checkAssetRetPages(t, newAssetRetiring(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestAssetRetInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestAssetRetInPseudoLocalesInTheBrowser(t *testing.T) {
	checkAssetRetPages(t, newAssetRetiring(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestAssetRetJobsInTheBrowser: the accountant's jobs as they do them,
// each state checked by axe. At a desktop's width they reverse the
// press's sale from its page, opening the reversal and giving the reason. At a phone's, in
// French, they retire the press again from its form: a percentage above
// 100 is refused on its field; a quarter sold for 500,00 in September is
// posted.
func TestAssetRetJobsInTheBrowser(t *testing.T) {
	s := newAssetRetiring(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	input := func(name string) chromedp.CSS { return chromedp.CSS(`[name="` + name + `"]`) }
	scroll := func(id string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](`document.querySelector('#` + id + `').scrollIntoView({block: "center"})`)
	}

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/asset-retirements/"+s.retirement.String()),
		chromedp.WaitVisible(chromedp.CSS("details:has(#assetret-reverse-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#assetret-reverse-button) > summary")),
		chromedp.WaitVisible(chromedp.CSS("#assetret-reverse-reason")),
		chromedp.SetValue(chromedp.CSS("#assetret-reverse-reason"), "The buyer withdrew"),
		scroll("assetret-reverse-button"), chromedp.Click(chromedp.CSS("#assetret-reverse-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=reversed", "It is reversed")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "assetret-reversed-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/asset-retirements/new?asset="+s.press.String()),
		chromedp.WaitVisible(input("proceeds")),
		chromedp.SetValue(input("proceeds"), "500,00"),
		chromedp.SetValue(input("share_percent"), "150"),
		chromedp.SetValue(input("posting_date"), "2026-09-15"),
		scroll("assetret-retire-submit"), chromedp.Click(chromedp.CSS("#assetret-retire-submit")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/asset-retirements/new", "Saisissez un pourcentage")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "assetret-refused-390")
	if err := chromedp.Do(phone, chromedp.SetValue(input("share_percent"), "25"), scroll("assetret-retire-submit"),
		chromedp.Click(chromedp.CSS("#assetret-retire-submit"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=posted", "Elle est comptabilisée")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "assetret-posted-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused form is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
