package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestTaxNumbersInTheBrowser: a person requests a supplier in Québec
// with its GST/HST and QST numbers. A line's country narrows its schemes,
// the country's own taken first; a number of another form is said at its
// field in plain English and is asked for again; the button for another
// number draws the form again and sends nothing; the API holds the two
// numbers, a non-resident simplified registration marked, and the
// supplier's page says so. The form passes axe with its lines.
func TestTaxNumbersInTheBrowser(t *testing.T) {
	f := pickPayables(t)
	f.Tenant.Grant(t, "partner.supplier.read", f.Approver)
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+ui.NewSupplierPath)); err != nil {
		t.Fatal(err)
	}
	country, scheme, number := "supplier-tax_country-", "supplier-tax_scheme-", "supplier-tax_value-"
	shownField(t, desk, scheme+"1")
	picksOnly(t, desk, country+"1", scheme+"1", country+"3", scheme+"3")
	typedIn(t, desk, "supplier-name", "Sirop du Nord")
	typedIn(t, desk, "supplier-reason", "Onboarding")
	take(t, desk, "supplier-country_code", "CA")
	take(t, desk, country+"1", "CA")
	holdsValue(t, desk, scheme+"1", "CA_GST_HST")
	offers := func(id string) string {
		t.Helper()
		got, err := chromedp.Run(desk, chromedp.Evaluate[string](fmt.Sprintf(`Array.from(document.getElementById(%q).options).map(o => o.value).join(" ")`, id)))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got, want := offers(scheme+"1"), " CA_BN CA_GST_HST CA_PST_BC CA_PST_SK CA_QST CA_RST_MB"; got != want {
		t.Errorf("Canada's schemes: got %q, want %q", got, want)
	}
	typedIn(t, desk, number+"1", "123")
	send(t, desk, "supplier-form")
	waitForText(t, desk, ui.NewSupplierPath, "9 digits, RT and 4 digits, for example 123456789RT0001.")
	audit(t, desk, src, "en", "ltr", 1280)
	holdsValue(t, desk, number+"1", "")
	pressButton(t, desk, "partner-tax-more")
	shownField(t, desk, scheme+"3")
	holdsValue(t, desk, scheme+"2", "CA_GST_HST") // the supplier's own country now
	typedIn(t, desk, number+"1", "123456789 RT9999")
	take(t, desk, scheme+"2", "CA_QST")
	typedIn(t, desk, number+"2", "1234567890TQ0001")
	send(t, desk, "supplier-form")
	waitForText(t, desk, "done=created", "Non-resident simplified registration")
	var held []string
	for _, p := range apiItems(t, s, f.Tenant.Human, "/v1/business-partners?page_size=100") {
		if p["name"] == "Sirop du Nord" {
			held = append(held, apiFields(t, s, f.Tenant.Human, "/v1/business-partners/"+fmt.Sprint(p["id"]), "tax_identifiers"))
		}
	}
	if want := "tax_identifiers=[map[non_resident_registration:true scheme:CA_GST_HST value_last4:9999] map[scheme:CA_QST value_last4:0001]]"; len(held) != 1 || held[0] != want {
		t.Errorf("the API holds %q, want one supplier with %q", held, want)
	}
	for _, e := range console.errors() {
		if !strings.Contains(e, "status of 422") { // the refused form is the browser's to log
			t.Errorf("console: %s", e)
		}
	}
}

// TestTaxSchemesInTheBrowser: the tax number schemes' pages in English,
// French and both pseudo-locales at a desktop's and a phone's width, with
// every check of TestPagesInTheBrowser and axe at zero; then an
// administrator adds a scheme and takes it out of use.
func TestTaxSchemesInTheBrowser(t *testing.T) {
	f := fixture.NewWith(t, nil, fixture.Inventory, "config.version.read", "partner.tax_scheme.manage", "partner.supplier.read", "lookup.code.read")
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	first := fmt.Sprint(apiItems(t, s, f.Tenant.Human, "/v1/tax-number-schemes")[0]["id"])
	for _, l := range []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}, {"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}} {
		for _, width := range []int64{1280, 390} {
			for _, path := range []string{ui.TaxSchemesPath, ui.NewTaxSchemePath, ui.UnlistedTaxPath, ui.TaxSchemePath(first)} {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+ui.NewTaxSchemePath)); err != nil {
		t.Fatal(err)
	}
	shownField(t, desk, "tax-scheme-code")
	take(t, desk, "tax-scheme-country", "DE")
	typedIn(t, desk, "tax-scheme-code", "DE_VAT")
	typedIn(t, desk, "tax-scheme-name", "VAT number")
	send(t, desk, "tax-scheme-form")
	waitForText(t, desk, "done=created", "The scheme is added.")
	pressButton(t, desk, "tax-scheme-active")
	send(t, desk, "tax-scheme-form")
	waitForText(t, desk, "done=changed", "Out of use")
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}

// TestRoundTripsOfTaxSchemes: a scheme added (refused first for a pattern
// that is no expression) and its name changed (refused first without one).
func TestRoundTripsOfTaxSchemes(t *testing.T) {
	endToEnd(t)
	f := fixture.NewWith(t, nil, fixture.Inventory, "config.version.read", "partner.tax_scheme.manage", "lookup.code.read")
	s := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, s)
	german := func(t *testing.T) map[string]any {
		t.Helper()
		for _, x := range apiItems(t, s, f.Tenant.Human, "/v1/tax-number-schemes") {
			if x["code"] == "DE_VAT" {
				return x
			}
		}
		return nil
	}
	held := func(t *testing.T) string {
		t.Helper()
		x := german(t)
		if x == nil {
			return "none"
		}
		return fmt.Sprintf("%v %v %v %v", x["country_code"], x["name"], x["pattern"], x["is_active"])
	}
	pattern := `^DE\d{9}$`
	roundTrip(t, v, trip{route: "POST /tax-number-schemes/new", page: ui.NewTaxSchemePath, form: "tax-scheme-form",
		wrong: map[string]string{"country_code": "DE", "code": "DE_VAT", "name": "VAT number", "pattern": "("}, field: "pattern",
		right: map[string]string{"pattern": pattern},
		read:  held, want: "DE VAT number " + pattern + " true", done: "The scheme is added.",
		shown: []string{"DE_VAT", "VAT number"}, list: ui.TaxSchemesPath})
	roundTrip(t, v, trip{route: "POST /tax-number-schemes/{id}", page: ui.TaxSchemePath(fmt.Sprint(german(t)["id"])), form: "tax-scheme-form",
		wrong: map[string]string{"name": ""}, field: "name", right: map[string]string{"name": "VAT identification number"},
		read: held, want: "DE VAT identification number " + pattern + " true", done: "The scheme is changed.",
		shown: []string{"DE_VAT", "VAT identification number"}, list: ui.TaxSchemesPath})
}
