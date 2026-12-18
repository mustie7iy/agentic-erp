package e2e

import (
	"testing"

	"github.com/chromedp/chromedp"
)

// TestDefaultCompanyInTheBrowser: a report whose address names no company
// opens on the company of the page the person came from (batch 131, lane
// defaults), not on the first by name. The approver reads Acme GmbH's
// (2000) cost center balances of 2026, which hold the 300.00 posted on
// cost center 1000; then the same report without a company, reached from
// that page as a link would reach it, is Acme GmbH's again, with its
// figures. Opened with no page before, it is the first company's by name,
// Acme Corp US (1000), as before.
func TestDefaultCompanyInTheBrowser(t *testing.T) {
	s := newCoReports(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	ctx, errs := tab(t, browserCtx, "", 1280)
	company := func() string {
		t.Helper()
		v, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector('#co-company').value`))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	unnamed := "/center-balances?fiscal_year=2026"
	if err := chromedp.Do(ctx, chromedp.Navigate(s.url+unnamed)); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, unnamed, "Acme Corp US")
	if got, want := company(), s.f.US.String(); got != want {
		t.Errorf("the company with no page before: got %s, want %s (the first by name)", got, want)
	}
	if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/center-balances"+s.query())); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, "/center-balances?", "300.00")
	// A navigation the page starts sends its address as the Referer, as a
	// link the person follows does.
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`location.assign("`+unnamed+`")`)); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, unnamed, "300.00")
	if got, want := company(), s.f.DE.String(); got != want {
		t.Errorf("the company after Acme GmbH's page: got %s, want %s", got, want)
	}
	for _, e := range errs.errors() {
		t.Errorf("browser: %s", e)
	}
}
