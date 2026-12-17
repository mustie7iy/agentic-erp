package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// recognizing is the stack of a configured tenant whose approver keeps
// the revenue contracts of company 2000, which has the contract asset
// and liability accounts: an order's contract active, over 2026, and
// recognized to May by a run; a second order's contract a draft; and a
// third confirmed order without a contract yet.
type recognizing struct {
	stack
	f                  fixture.Env
	active, draft, run uuid.UUID
	bare               uuid.UUID
}

func newRecognizing(t *testing.T) recognizing {
	t.Helper()
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "125000", Name: "Contract assets", Type: config.Asset},
			config.Account{Number: "245000", Name: "Contract liabilities", Type: config.Liability})
		de.AccountDetermination.ContractAsset, de.AccountDetermination.ContractLiability = "125000", "245000"
	}, "revenue.contract.read", "revenue.contract.write", "revenue.contract.activate", "revenue.recognition.run", "sales.order.read", "ledger.entry.read",
		"tenancy.org.read")
	customer := f.Customer(t, "BP70000001", "Northwind Traders")
	order := func(net int64) uuid.UUID {
		return f.SalesOrder(t, f.DE, customer, "EUR", "2026-01-05", "confirmed", fixture.SalesItem{Net: net}, fixture.SalesItem{Net: 30000})
	}
	contract := func(o uuid.UUID) uuid.UUID {
		c, _ := f.Must(201, "POST", "/v1/revenue-contracts", fmt.Sprintf(`{"sales_order_id": %q}`, o), "")
		return uuid.MustParse(c["id"].(string))
	}
	s := recognizing{f: f, active: contract(order(120000)), draft: contract(order(50000)), bare: order(80000)}
	path := "/v1/revenue-contracts/" + s.active.String()
	f.Must(200, "PATCH", path, `{"obligations": [{"obligation_no": 1, "timing": "over_time", "service_from": "2026-01-01", "service_to": "2026-12-31"},
		{"obligation_no": 2, "timing": "point_in_time", "satisfied_on": "2026-02-10"}]}`, `"1"`)
	f.Must(200, "POST", path+":activate", "", `"2"`)
	run, _ := f.Must(201, "POST", "/v1/revenue-recognition-runs", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "fiscal_period": 5}`, f.DE), "")
	s.run = uuid.MustParse(run["id"].(string))
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// checkRevRecPages checks the contracts' lists, an active contract and
// its schedule, a draft and its form, an order's new contract, the runs,
// a run and the new run's form, in the languages at a desktop's and a
// phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func checkRevRecPages(t *testing.T, s recognizing, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	active, draft := "/revenue-contracts/"+s.active.String(), "/revenue-contracts/"+s.draft.String()
	paths := []string{"/revenue-contracts", "/revenue-contracts?status=active", active, active + "?view=schedule", draft, draft + "/edit",
		"/revenue-contracts/new?order=" + s.bare.String(), "/revenue-runs", "/revenue-runs/" + s.run.String(),
		"/revenue-runs/new?legal_entity_id=" + s.f.DE.String()}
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

// TestRevRecInTheBrowser: the revenue pages in English and French.
func TestRevRecInTheBrowser(t *testing.T) {
	checkRevRecPages(t, newRecognizing(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestRevRecInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestRevRecInPseudoLocalesInTheBrowser(t *testing.T) {
	checkRevRecPages(t, newRecognizing(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestRevRecJobsInTheBrowser: the revenue accountant's jobs as they do
// them, each state checked by axe. At a desktop's width they create the
// third order's contract from its page, set its first obligation over
// 2026 in the form, and activate it. At a phone's, in French, they run
// recognition with a period that is no number and are told so on the
// field; for April of 2026, refused since May has its run; then for June,
// posted.
func TestRevRecJobsInTheBrowser(t *testing.T) {
	s := newRecognizing(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	css := func(selector string) chromedp.CSS { return chromedp.CSS(selector) }
	scroll := func(id string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](`document.querySelector('#` + id + `').scrollIntoView({block: "center"})`)
	}

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/revenue-contracts/new?order="+s.bare.String()),
		chromedp.WaitVisible(css("#revrec-create")),
		scroll("revrec-create"), chromedp.Click(css("#revrec-create")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=created", "is created, as a draft")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "revrec-created-1280")
	if err := chromedp.Do(desk,
		scroll("revrec-edit"), chromedp.Click(css("#revrec-edit")),
		chromedp.WaitVisible(css(`select[name="timing_1"]`)),
		chromedp.SetValue(css(`select[name="timing_1"]`), "over_time"),
		chromedp.SetValue(css(`input[name="service_from_1"]`), "2026-01-01"),
		chromedp.SetValue(css(`input[name="service_to_1"]`), "2026-12-31"),
		scroll("revrec-save"), chromedp.Click(css("#revrec-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=changed", "The obligations are saved.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "revrec-changed-1280")
	if err := chromedp.Do(desk, chromedp.Click(css("details:has(#revrec-activate-button) > summary")), scroll("revrec-activate-button"),
		chromedp.Click(css("#revrec-activate-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=activated", "its transaction price is allocated")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "revrec-activated-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	run := func(period string) {
		t.Helper()
		if err := chromedp.Do(phone,
			chromedp.SetValue(css(`input[name="fiscal_year"]`), "2026"), // the form offers the company's year today, 2027's from January
			chromedp.SetValue(css(`input[name="period"]`), period),
			scroll("revrec-run-submit"), chromedp.Click(css("#revrec-run-submit")),
		); err != nil {
			t.Fatal(err)
		}
	}
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/revenue-runs?legal_entity_id="+s.f.DE.String()),
		chromedp.WaitVisible(css(`a[href^="/revenue-runs/new"]`)),
		chromedp.Click(css(`a[href^="/revenue-runs/new"]`)),
		chromedp.WaitVisible(css(`input[name="period"]`)),
	); err != nil {
		t.Fatal(err)
	}
	run("x")
	waitForText(t, phone, "/revenue-runs/new", "Saisissez la période en chiffres")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "revrec-run-invalid-390")
	run("4")
	waitForText(t, phone, "/revenue-runs/new", "chaque exécution porte sur une période postérieure")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "revrec-run-refused-390")
	run("6")
	waitForText(t, phone, "?done=posted", "L'exécution est comptabilisée.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "revrec-run-posted-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") && !strings.Contains(e, "status of 409") { // the refused forms are the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
