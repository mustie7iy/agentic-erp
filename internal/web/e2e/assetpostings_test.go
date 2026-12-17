package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// assetPosting is the stack of a configured tenant whose approver posts
// asset acquisitions and impairments: company 2000's lathe, a manual
// entry of EUR 1,200.00 onto the asset clearing account, 1,000.00 of it
// acquired onto the lathe, and the lathe impaired by 100.00.
type assetPosting struct {
	stack
	f                         fixture.Env
	asset, number, entry, acq string
	impairment                string
}

// assetPostingDoc is the fixture's asset classes with MACHINES's
// impairment accounts.
func assetPostingDoc(doc *config.Config) {
	fixture.AssetClasses(doc)
	for i := range doc.Companies {
		for j := range doc.Companies[i].AssetAccounts {
			a := &doc.Companies[i].AssetAccounts[j]
			a.ImpairmentLoss, a.ImpairmentReversal = "690000", "490000"
		}
	}
}

func newAssetPosting(t *testing.T) assetPosting {
	t.Helper()
	f := fixture.NewWith(t, nil, assetPostingDoc, "assets.asset.read", "assets.asset.change", "assets.asset.post", "ledger.entry.read",
		"ledger.entry.post", "ledger.account.read", "tenancy.org.read")
	c := f.CostCenters(t, assetPostingDoc)
	s := assetPosting{f: f}
	a, _ := f.Must(201, "POST", "/v1/assets", fmt.Sprintf(`{"legal_entity_id": %q, "class_code": "MACHINES", "description": "Lathe",
		"cost_center_id": %q}`, f.DE, c.Admin), "")
	s.asset, s.number = a["id"].(string), a["asset_number"].(string)
	e, _ := f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-05-10", "posting_date": "2026-05-10",
		"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "1200.00", "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-1200.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "169000"), f.Account(t, "2000", "100000")), "")
	s.entry = e["id"].(string)
	q, _ := f.Must(201, "POST", "/v1/asset-acquisitions", fmt.Sprintf(`{"asset_id": %q, "source": {"entry_id": %q, "line_no": 1},
		"amount": {"amount": "1000.00", "currency": "EUR"}}`, s.asset, s.entry), "")
	s.acq = q["id"].(string)
	_, tag := f.Must(200, "GET", "/v1/assets/"+s.asset, "", "")
	imp, _ := f.Must(201, "POST", "/v1/assets/"+s.asset+":impair", `{"kind": "loss", "amount": {"amount": "100.00", "currency": "EUR"}}`, tag)
	s.impairment = imp["id"].(string)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// checkAssetPostPages checks the worklist, the acquisitions, an
// acquisition, the acquisition's form from the line, the impairments, an
// impairment and the impairment's form, in the languages at a desktop's
// and a phone's width, with every check of TestPagesInTheBrowser and axe
// at zero.
func checkAssetPostPages(t *testing.T, s assetPosting, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	company := s.f.DE.String()
	paths := []string{"/asset-clearing-items?legal_entity_id=" + company + "&show=all&fiscal_year=2026", "/asset-acquisitions", "/asset-acquisitions/" + s.acq,
		"/asset-acquisitions/new?source=" + s.entry + "%3A1&legal_entity_id=" + company + "&currency=EUR", "/asset-impairments",
		"/asset-impairments/" + s.impairment, "/asset-impairments/new?asset=" + s.asset}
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

// TestAssetPostingsInTheBrowser: the asset posting pages in English and
// French.
func TestAssetPostingsInTheBrowser(t *testing.T) {
	checkAssetPostPages(t, newAssetPosting(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestAssetPostingsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestAssetPostingsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkAssetPostPages(t, newAssetPosting(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestAssetPostJobsInTheBrowser: the asset accountant's jobs as they do
// them, each state checked by axe. At a desktop's width they open the
// worklist, acquire what is left of the line onto the lathe by its
// number, and the acquisition's page says it is posted. At a phone's, in
// French, they open the reversal, send it without a reason and are told
// so on the field, the fold open; with one, the page says it is reversed.
func TestAssetPostJobsInTheBrowser(t *testing.T) {
	s := newAssetPosting(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	input := func(name string) chromedp.CSS { return chromedp.CSS(`input[name="` + name + `"]`) }
	scroll := func(id string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](`document.querySelector('#` + id + `').scrollIntoView({block: "center"})`)
	}

	desk, dc := tab(t, browserCtx, "", 1280)
	acquire := chromedp.CSS(`a[href^="/asset-acquisitions/new"]`)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/asset-clearing-items?legal_entity_id="+s.f.DE.String()+"&fiscal_year=2026"), // the line's year, not today's
		chromedp.WaitVisible(acquire),
		chromedp.Click(acquire),
		chromedp.WaitVisible(input("asset_number")),
		chromedp.SetValue(input("asset_number"), s.number),
		scroll("assetpost-acq-submit"), chromedp.Click(chromedp.CSS("#assetpost-acq-submit")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=posted", "The acquisition is posted")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "assetpost-acquired-1280")
	at, err := chromedp.Run(desk, chromedp.Evaluate[string](`location.pathname`))
	if err != nil {
		t.Fatal(err)
	}

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+at),
		chromedp.WaitVisible(chromedp.CSS("details:has(#assetpost-reverse-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#assetpost-reverse-button) > summary")),
		chromedp.WaitVisible(chromedp.CSS("#assetpost-reverse-button")),
		scroll("assetpost-reverse-button"), chromedp.Click(chromedp.CSS("#assetpost-reverse-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/reverse", "Entrez le motif.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "assetpost-reverse-refused-390")
	if err := chromedp.Do(phone, chromedp.SetValue(chromedp.CSS(`textarea[name="reason"]`), "Mauvaise immobilisation"),
		scroll("assetpost-reverse-button"), chromedp.Click(chromedp.CSS("#assetpost-reverse-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=reversed", "L'acquisition est contrepassée")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "assetpost-reversed-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused form is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
