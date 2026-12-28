package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The payables forms' pick lists (lookup roll-out, Finance, lane lf2;
// ADR-0087) in a browser against the real API: an invoice entered by
// hand and a supplier requested without typing a code, by a person who
// holds the lookup's two permissions and no read of the suppliers', the
// accounts' or the cost centers' own.

// pickPayables is the fixture's company 2000 with a cost center, for an
// AP clerk who captures invoices and requests suppliers and reads the
// lists through the lookup alone.
func pickPayables(t *testing.T) fixture.Env {
	t.Helper()
	f := fixture.New(t, "tenancy.org.read", "payables.invoice.read", "payables.invoice.capture", "partner.supplier.create",
		"lookup.code.read", "lookup.party.read")
	f.CostCenterFrom(t, f.DE, "CC-TRAVEL", "2026-01-01", nil)
	return f
}

// wordsOf is how a field's list shows the entry with the code among
// those the API's lookup answers at the path: the code and the name.
func wordsOf(t *testing.T, s stack, f fixture.Env, path, code string) string {
	t.Helper()
	for _, e := range apiItems(t, s, f.Tenant.Human, path) {
		if e["code"] == code {
			if e["name"] == e["code"] {
				return code
			}
			return fmt.Sprintf("%s %v", code, e["name"])
		}
	}
	t.Fatalf("%s: the API answers no entry %s", path, code)
	return ""
}

// take takes the option with the value in the drop-down with the id, as
// a person does: one change, which a list of the company chosen asks the
// lookup on (a second change would replace the first's request, and
// htmx says an abort), settled before the next step.
func take(t *testing.T, ctx context.Context, id, value string) {
	t.Helper()
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`(() => {
		const field = document.getElementById(%q);
		field.value = %q;
		field.dispatchEvent(new Event("change", {bubbles: true}));
	})()`, id, value)), htmxSettled); err != nil {
		t.Fatal(err)
	}
	holdsValue(t, ctx, id, value)
}

// picksOnly holds every field with an id to a list or a search: none of
// them is a code typed.
func picksOnly(t *testing.T, ctx context.Context, ids ...string) {
	t.Helper()
	for _, id := range ids {
		mode, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(`document.getElementById(%q).dataset.erpPick || ""`, id)))
		if err != nil || (mode != "search" && mode != "list") {
			t.Errorf("%s: got the field's pick %q (%v), want a list or a search: no code is typed here", id, mode, err)
		}
	}
}

// send presses the form's submit button.
func send(t *testing.T, ctx context.Context, form string) {
	t.Helper()
	button := "#" + form + ` button[type="submit"]`
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`document.querySelector(%q).scrollIntoView({block: "center"})`, button)),
		chromedp.Click(chromedp.CSS(button))); err != nil {
		t.Fatal(err)
	}
}

// TestInvoicePickListsInTheBrowser: the AP clerk enters an invoice by
// hand for company 2000: the supplier found by the start of its number,
// the currency, the unit and one of the company's input tax codes taken
// from their drop-downs, the expense account and the cost center found
// by what is typed, each from the list its field offers, which holds
// what the API's lookup answers; the invoice is parked, and the API
// holds it with the supplier, the account and the cost center picked.
// The form passes axe with its lists.
func TestInvoicePickListsInTheBrowser(t *testing.T) {
	f := pickPayables(t)
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+ui.NewInvoicePath), chromedp.WaitVisible(chromedp.CSS("#newinvoice-company"))); err != nil {
		t.Fatal(err)
	}
	de := "legal_entity_id=" + f.DE.String()
	take(t, desk, "newinvoice-company", f.DE.String())
	sameAsTheOperation(t, desk, s, f, "#newinvoice-item_tax_code option", "/v1/lookups/input_tax_code?page_size=500&"+de)
	sameAsTheOperation(t, desk, s, f, "#newinvoice-currency option", "/v1/lookups/currency?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#newinvoice-item_unit option", "/v1/lookups/unit_of_measure?page_size=500")
	audit(t, desk, src, "en", "ltr", 1280)
	pick(t, desk, "newinvoice-supplier", "newinvoice-supplier-list", "bp9000000", "BP90000002",
		wordsOf(t, s, f, "/v1/lookups/supplier?page_size=20&q=bp9000000", "BP90000002"))
	sameAsTheOperation(t, desk, s, f, "#newinvoice-supplier-list option", "/v1/lookups/supplier?page_size=20&q=bp9000000")
	take(t, desk, "newinvoice-currency", "EUR")
	take(t, desk, "newinvoice-item_unit", "EA")
	take(t, desk, "newinvoice-item_tax_code", "V1")
	pick(t, desk, "newinvoice-item_account", "newinvoice-item_account-list", "5200", "520000",
		wordsOf(t, s, f, "/v1/lookups/account?page_size=20&q=5200&"+de, "520000"))
	sameAsTheOperation(t, desk, s, f, "#newinvoice-item_account-list option", "/v1/lookups/account?page_size=20&q=5200&"+de)
	pick(t, desk, "newinvoice-item_cost_center", "newinvoice-item_cost_center-list", "cc-t", "CC-TRAVEL",
		wordsOf(t, s, f, "/v1/lookups/cost_center?page_size=20&q=cc-t&"+de, "CC-TRAVEL"))
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#newinvoice-supplier_reference"), "PICK-7"),
		chromedp.SetValue(chromedp.CSS("#newinvoice-invoice_date"), "2026-03-12"),
		chromedp.SendKeys(chromedp.CSS("#newinvoice-gross"), "59.50"), chromedp.SendKeys(chromedp.CSS("#newinvoice-tax"), "9.50"),
		chromedp.SendKeys(chromedp.CSS("#newinvoice-item_quantity"), "1"), chromedp.SendKeys(chromedp.CSS("#newinvoice-item_amount"), "50.00")); err != nil {
		t.Fatal(err)
	}
	picksOnly(t, desk, "newinvoice-supplier", "newinvoice-currency", "newinvoice-item_unit", "newinvoice-item_tax_code", "newinvoice-item_account",
		"newinvoice-item_cost_center")
	send(t, desk, "newinvoice")
	waitForText(t, desk, "done=", "The invoice is entered and parked")
	var held string
	for _, inv := range apiItems(t, s, f.Tenant.Human, "/v1/supplier-invoices?page_size=100") {
		if inv["supplier_reference"] != "PICK-7" {
			continue
		}
		item := apiFields(t, s, f.Tenant.Human, "/v1/supplier-invoices/"+fmt.Sprint(inv["id"]), "items")
		held = fmt.Sprintf("%v %v %v %s", inv["supplier_id"], inv["status"], inv["gross_amount"], item)
	}
	for _, want := range []string{f.Vendor.String() + " parked map[amount:59.50 currency:EUR]", "account_id:", "cost_center_id:", "unit:EA", "tax_code:V1"} {
		if !strings.Contains(held, want) {
			t.Errorf("the API holds %q, want %q in it", held, want)
		}
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}

// TestSupplierPickListsInTheBrowser: the AP clerk requests a supplier
// for company 2000: the country and the language taken from the lists
// the workspace ships, the payment term from the tenant's, which holds
// what the API's lookup answers, and the reconciliation account found by
// the start of its number among the company's accounts; the supplier is
// requested, and the API holds it with the country, the language, the
// payment term and the account picked. The form passes axe with its
// lists.
func TestSupplierPickListsInTheBrowser(t *testing.T) {
	f := pickPayables(t)
	f.Tenant.Grant(t, "partner.supplier.read", f.Approver) // the page the form goes to shows the supplier requested
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+ui.NewSupplierPath), chromedp.WaitVisible(chromedp.CSS("#supplier-name"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	de := "legal_entity_id=" + f.DE.String()
	sameAsTheOperation(t, desk, s, f, "#supplier-payment_term_code option", "/v1/lookups/payment_term?page_size=500")
	take(t, desk, "supplier-legal_entity_id", f.DE.String())
	take(t, desk, "supplier-country_code", "DE")
	take(t, desk, "supplier-language", "de")
	take(t, desk, "supplier-payment_term_code", "NT30")
	pick(t, desk, "supplier-reconciliation_account", "supplier-reconciliation_account-list", "2110", "211000",
		wordsOf(t, s, f, "/v1/lookups/account?page_size=20&q=2110&"+de, "211000"))
	sameAsTheOperation(t, desk, s, f, "#supplier-reconciliation_account-list option", "/v1/lookups/account?page_size=20&q=2110&"+de)
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#supplier-name"), "Picked Supplies"),
		chromedp.SendKeys(chromedp.CSS("#supplier-reason"), "Onboarding")); err != nil {
		t.Fatal(err)
	}
	picksOnly(t, desk, "supplier-country_code", "supplier-language", "supplier-payment_term_code", "supplier-reconciliation_account")
	send(t, desk, "supplier-form")
	waitForText(t, desk, "done=created", "The supplier was requested.")
	var held string
	for _, p := range apiItems(t, s, f.Tenant.Human, "/v1/business-partners?page_size=100") {
		if p["name"] == "Picked Supplies" {
			held = fmt.Sprintf("%v %v %v %s", p["status"], p["country_code"], p["language"],
				apiFields(t, s, f.Tenant.Human, "/v1/business-partners/"+fmt.Sprint(p["id"]), "supplier_companies"))
		}
	}
	for _, want := range []string{"pending DE de ", "legal_entity_id:" + f.DE.String(), "payment_term_code:NT30", "reconciliation_account_id:"} {
		if !strings.Contains(held, want) {
			t.Errorf("the API holds %q, want %q in it", held, want)
		}
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
