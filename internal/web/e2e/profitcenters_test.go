package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// profitCtrs is the stack of a configured tenant whose approver changes
// centers: segment SEG1 and profit center PC10 of company 2000 in it.
type profitCtrs struct {
	stack
	center, segment string
}

func newProfitCtrs(t *testing.T) profitCtrs {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, append([]string{"tenancy.org.read"}, fixture.JournalPermissions...)...)
	c := f.Centers(t)
	return profitCtrs{stack: stackFor(t, f.Tenant, f.Approver), center: c.Profit.String(), segment: c.Segment.String()}
}

// checkProfitCtrPages checks the profit centers' list, a search finding
// none, a profit center's page, its forms, the segments' list, a
// segment's page and the new segment's form, in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkProfitCtrPages(t *testing.T, v profitCtrs, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, v.stack)
	pc := "/profit-centers/" + v.center
	paths := []string{"/profit-centers", "/profit-centers?code=NOPE", pc, "/profit-centers/new", pc + "/lock", pc + "/assign", "/segments",
		"/segments/" + v.segment, "/segments/new"}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, v.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestProfitCtrPagesInTheBrowser: the profit centers' and segments'
// pages in English and French.
func TestProfitCtrPagesInTheBrowser(t *testing.T) {
	checkProfitCtrPages(t, newProfitCtrs(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestProfitCtrPseudoLocalesInTheBrowser: the profit centers' and
// segments' pages in both pseudo-locales.
func TestProfitCtrPseudoLocalesInTheBrowser(t *testing.T) {
	checkProfitCtrPages(t, newProfitCtrs(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestProfitCtrJobsInTheBrowser: the controller's jobs as they do them,
// each state checked by axe. At a desktop's width they request a profit
// center with the code PC10, which another has, are told so with what
// they typed kept, then with PC20, and land on its page waiting for
// approval. At a phone's width, in French, they create a segment.
func TestProfitCtrJobsInTheBrowser(t *testing.T) {
	v := newProfitCtrs(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, v.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(v.url+"/profit-centers/new"),
		chromedp.WaitVisible(chromedp.CSS("#profitctr-form")),
		chromedp.SendKeys(chromedp.CSS("#profitctr-code"), "PC10"),
		chromedp.SendKeys(chromedp.CSS("#profitctr-name"), "South"),
		chromedp.SendKeys(chromedp.CSS("#profitctr-responsible"), "Joe Bloggs"),
		chromedp.SetValue(chromedp.CSS("#profitctr-from"), "2026-01-01"),
		chromedp.SendKeys(chromedp.CSS("#profitctr-reason"), "New region"),
		chromedp.Click(chromedp.CSS("#profitctr-company-0")),
		chromedp.Click(chromedp.CSS("#profitctr-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/profit-centers/new", "Another profit center already has this code.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.SetValue(chromedp.CSS("#profitctr-code"), "PC20"),
		chromedp.Click(chromedp.CSS("#profitctr-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=created", "The profit center was requested.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(v.url+"/segments/new"),
		chromedp.WaitVisible(chromedp.CSS("#segment-form")),
		chromedp.SendKeys(chromedp.CSS("#segment-code"), "SEG2"),
		chromedp.SendKeys(chromedp.CSS("#segment-name"), "Détail"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#segment-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#segment-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "Le segment a été créé.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The form refused by the API is answered 409, the browser's to log.
		if strings.Contains(e, "status of 409") && strings.HasSuffix(e, v.url+"/profit-centers/new") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
