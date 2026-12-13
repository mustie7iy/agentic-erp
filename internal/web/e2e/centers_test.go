package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// costCenters is the stack of a configured tenant whose approver may
// request cost center changes: company 2000's cost centers 1000 (ADMIN,
// profit center PC1), 2000 (SALES) and 3000 (locked, with a new validity
// waiting for approval), as fixture.CostCenters approves them.
type costCenters struct {
	stack
	company, admin, sales, waiting string
}

func newCostCenters(t *testing.T) costCenters {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read")
	c := f.CostCenters(t, nil)
	path := "/v1/cost-centers/" + c.Locked.String()
	_, tag := f.Must(200, "GET", path, "", "")
	f.Must(200, "POST", path+":redate", `{"valid_to": "2028-01-01", "reason": "Closes"}`, tag)
	return costCenters{stack: stackFor(t, f.Tenant, f.Approver), company: f.DE.String(), admin: c.Admin.String(), sales: c.Sales.String(),
		waiting: c.Locked.String()}
}

// checkCenterPages checks the cost centers' list, every status, a cost
// center's page and one with a change waiting, the form of a new one and the four forms of a center, in
// the languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkCenterPages(t *testing.T, c costCenters, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	admin := "/cost-centers/" + c.admin
	paths := []string{"/cost-centers", "/cost-centers?status=all", admin, "/cost-centers/new", admin + "/edit", admin + "/redate", admin + "/lock",
		admin + "/move", "/cost-centers/" + c.waiting}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, c.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestCenterPagesInTheBrowser: the cost center pages in English and
// French.
func TestCenterPagesInTheBrowser(t *testing.T) {
	checkCenterPages(t, newCostCenters(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestCenterPagesInPseudoLocalesInTheBrowser: the cost center pages in
// both pseudo-locales.
func TestCenterPagesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkCenterPages(t, newCostCenters(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestCenterJobsInTheBrowser: the controller's jobs as they do them, each
// state checked by axe. At a desktop's width they request a lock of cost
// center 2000's actual costs and land on its page, which says the request
// waits for approval. At a phone's width, in French, they request a new
// cost center with a category the configuration does not hold, are told
// so with what they typed kept, then with ADMIN, and land on its page.
func TestCenterJobsInTheBrowser(t *testing.T) {
	c := newCostCenters(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, c.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(c.url+"/cost-centers/"+c.sales+"/lock"),
		chromedp.WaitVisible(chromedp.CSS("#center-request")),
		chromedp.SetValue(chromedp.CSS("#center-lock-cost"), "lock"),
		chromedp.SendKeys(chromedp.CSS("#center-reason"), "Wound down"),
		chromedp.Click(chromedp.CSS("#center-request-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=lock", "Your request was sent for approval.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(c.url+"/cost-centers/new?legal_entity_id="+c.company),
		chromedp.WaitVisible(chromedp.CSS("#center-form")),
		chromedp.SendKeys(chromedp.CSS("#center-code"), "4000"),
		chromedp.SendKeys(chromedp.CSS("#center-name"), "Recherche"),
		chromedp.SendKeys(chromedp.CSS("#center-responsible"), "Joe"),
		chromedp.SendKeys(chromedp.CSS("#center-category"), "LAB"),
		chromedp.SendKeys(chromedp.CSS("#center-reason"), "Nouveau labo"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#center-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#center-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/cost-centers/new", "Le centre de coûts n'a pas été demandé")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.SetValue(chromedp.CSS("#center-category"), "ADMIN"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#center-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#center-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "Il devient actif lorsqu'un contrôleur l'approuve.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The form refused by the API is answered 422, the browser's to log.
		if strings.Contains(e, "status of 422") && strings.HasSuffix(e, c.url+"/cost-centers/new") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
