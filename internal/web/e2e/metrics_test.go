package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// metrics is the stack of a configured tenant whose approver watches
// metrics: company 2000 has 500.00 EUR of revenue in March 2026, and the
// approver's watcher on it above 100.00 EUR has raised its alert.
type metrics struct {
	stack
	watcher, alert string
}

func newMetrics(t *testing.T) metrics {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "partner.supplier.read", "ledger.entry.post", "ledger.entry.read", "ledger.account.read", "analytics.query.run",
		"analytics.watcher.read", "analytics.watcher.write", "analytics.alert.read", "analytics.alert.acknowledge")
	f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-15", "posting_date": "2026-03-15",
		"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "500.00", "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-500.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "100000"), f.Account(t, "2000", "400000")), "")
	as := f.As(f.Approver)
	w, _ := as.Must(201, "POST", "/v1/metric-watchers", `{"name": "Revenue above 100", "metric": "revenue", "company": "2000", "grain": "month",
		"condition": {"kind": "above", "value": "100.00", "currency": "EUR"}}`, "")
	id := apitest.String(t, w, "id")
	ev, _ := as.Must(200, "POST", "/v1/metric-watchers/"+id+":evaluate", "", fmt.Sprintf(`"%v"`, w["version"]))
	alert := apitest.String(t, ev["alert"].(map[string]any), "id")
	return metrics{stack: stackFor(t, f.Tenant, f.Approver), watcher: id, alert: alert}
}

// checkMetricPages checks the watchers' list, a watcher's page, the new
// watcher's form, the alerts' list and an alert's page, in the languages
// at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkMetricPages(t *testing.T, c metrics, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	paths := []string{"/metric-watchers", "/metric-watchers/" + c.watcher, "/metric-watchers/new", "/metric-alerts", "/metric-alerts/" + c.alert}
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

// TestMetricsInTheBrowser: the metric pages in English and French.
func TestMetricsInTheBrowser(t *testing.T) {
	checkMetricPages(t, newMetrics(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestMetricsInPseudoLocalesInTheBrowser: the metric pages in both
// pseudo-locales.
func TestMetricsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkMetricPages(t, newMetrics(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestMetricJobsInTheBrowser: the analyst's jobs as they do them, each
// state checked by axe. At a desktop's width they set a watcher on
// company 2000's revenue above 50.00 EUR, forgetting the value first, are
// told so with what they typed kept, then set it, evaluate it and see
// its alert raised. At a phone's width, in French, they acknowledge the
// alert raised before.
func TestMetricJobsInTheBrowser(t *testing.T) {
	c := newMetrics(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, c.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(c.url+"/metric-watchers/new"),
		chromedp.WaitVisible(chromedp.CSS("#metric-form")),
		chromedp.SendKeys(chromedp.CSS("#metric-name"), "Revenue above 50"),
		chromedp.SetValue(chromedp.CSS("#metric-metric"), "revenue"),
		chromedp.SetValue(chromedp.CSS("#metric-company"), "2000"),
		chromedp.SendKeys(chromedp.CSS("#metric-currency"), "EUR"),
		chromedp.Click(chromedp.CSS("#metric-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/metric-watchers/new", "Type the value as a number")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.SendKeys(chromedp.CSS("#metric-value"), "50.00"),
		chromedp.Click(chromedp.CSS("#metric-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "done=created", "The watcher was set")
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("#metric-evaluate-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/evaluate", "an alert was raised")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(c.url+"/metric-alerts/"+c.alert),
		chromedp.WaitVisible(chromedp.CSS("#metric-acknowledge-button")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#metric-acknowledge-button').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#metric-acknowledge-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=acknowledge", "L'alerte a été prise en compte.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The form refused before the API is asked is answered 422, the
		// browser's to log.
		if strings.Contains(e, "status of 422") && strings.HasSuffix(e, c.url+"/metric-watchers/new") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
