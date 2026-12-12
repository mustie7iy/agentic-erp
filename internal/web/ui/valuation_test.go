package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// valuationComponents are the lane valuation's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func valuationComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Valuations":                 Valuations(signedIn(), valuationList(true)),
		"valuations plain":           valuationsPage(valuationList(false)),
		"valuations invalid":         valuationsPage(ValuationList{Invalid: true}),
		"valuations refused":         valuationsPage(ValuationList{Refusal: &r}),
		"valuations unknown":         valuationsPage(ValuationList{Material: "M9", Unknown: true}),
		"valuations lookup":          valuationsPage(ValuationList{Material: "M9", MaterialError: i18n.EntryLookupRefused}),
		"ValuationDocument":          ValuationDocument(signedIn(), valuationPage(true)),
		"valuation plain":            valuationDocumentPage(valuationPage(false)),
		"valuation nothing revalued": valuationLast(ValuationChange{Old: Money{Amount: "1.00", Currency: "EUR"}}),
		"valuation refused lists":    valuationDocumentPage(ValuationPage{DocumentsShown: true, RevaluationsError: &r, DocumentsError: &r}),
		"ValuationFormPage":          ValuationFormPage(signedIn(), valuationFormOf(true)),
		"valuation form plain":       valuationFormPage(valuationFormOf(false)),
		"valuation form barred":      valuationFormPage(ValuationForm{Barred: true}),
		"valuation form no plant":    valuationFormPage(ValuationForm{NoPlant: true, Refusal: &r}),
		"valuation form choice":      valuationFormPage(ValuationForm{Plants: []Option{{Value: "p1", Text: "1000 Hamburg"}}, Values: map[string]string{FieldMaterial: "M1"}}),
		"valuation form no currency": valuationFormPage(ValuationForm{Plant: "p1", NoCurrency: true, Values: map[string]string{}}),
	}
}

// valuationList is the list: two rows with a next page, the plants and
// the way to a new valuation, or one row alone.
func valuationList(full bool) ValuationList {
	row := ValuationRow{Path: "/valuations/1", Material: "M1", Description: "Bracket", Plant: "1000 Hamburg", Company: "2000", Class: "3000",
		Control: Label{Key: i18n.ValuationStandard}, Price: Money{Amount: "12.50", Currency: "EUR"}, PriceUnit: 1, Quantity: "40", Unit: "EA",
		Value: Money{Amount: "500.00", Currency: "EUR"}}
	if !full {
		return ValuationList{Rows: []ValuationRow{row}}
	}
	odd := row
	odd.Control = Label{Raw: "fifo"}
	return ValuationList{Material: "M1", Plants: []Option{{Value: "p1", Text: "1000 Hamburg", Selected: true}}, Rows: []ValuationRow{row, odd},
		More: "/valuations?page=t", New: "/valuations/new?material=M1"}
}

// valuationPage is a valuation: with its price change, revaluations,
// documents, links and both forms holding errors, or bare.
func valuationPage(full bool) ValuationPage {
	vp := ValuationPage{Material: "M1", Description: "Bracket", Plant: "1000 Hamburg", Company: "2000", Class: "3000",
		Control: Label{Key: i18n.ValuationMoving}, Price: Money{Amount: "12.50", Currency: "EUR"}, PriceUnit: 1, Quantity: "40", Unit: "EA",
		Value: Money{Amount: "500.00", Currency: "EUR"}, Why: i18n.ValuationNotYours}
	if !full {
		return vp
	}
	r := refusal()
	amount := Money{Amount: "-25.00", Currency: "EUR"}
	vp.Why, vp.Done, vp.Refusal = "", i18n.ValuationDonePriced, &r
	vp.Last = &ValuationChange{Old: Money{Amount: "13.125", Currency: "EUR"}, New: vp.Price, Revalued: amount, Posting: day, Entry: "1800000001",
		EntryPath: "/journal/entries/1", EntryYear: 2026, By: Name{Text: "Carla"}, At: day}
	vp.Revaluations = []ValuationRevaluation{{Kind: Label{Key: i18n.ValuationKindPrice}, Posting: day, Amount: amount, Entry: "1800000001",
		EntryPath: "/journal/entries/1", EntryYear: 2026, By: Name{Text: "Carla"}},
		{Kind: Label{Raw: "write_down"}, Posting: day, Amount: amount, Entry: "1800000002", EntryYear: 2026, Invoice: "/invoices/9"}}
	vp.RevaluationsMore, vp.DocumentsShown, vp.DocumentsMore = "/valuations/1?revaluations_page=t", true, "/valuations/1?documents_page=t"
	vp.Documents = []ValuationMovement{{Path: "/stock-movements/1", Number: "4900000001", Line: 1, Type: "561", TypeName: "Initial entry", Posting: day,
		Quantity: "40", Unit: "EA", Amount: &Money{Amount: "500.00", Currency: "EUR"}}, {Number: "4900000002", Line: 2, Type: "201", Posting: day,
		Quantity: "-1", Unit: "EA"}}
	vp.Links = ValuationLinks{Material: "/materials/1", Stock: "/stock?material=M1", Movements: "/stock-movements?material=M1", Audit: "/audit?object=1"}
	vp.PriceForm = &ValuationAction{Action: "/valuations/1/price", CSRF: "c", ETag: `"3"`, Key: "k", Currency: "EUR", Value: "x",
		Error: i18n.ValuationPriceInvalid}
	vp.ClassForm = &ValuationAction{Action: "/valuations/1/class", CSRF: "c", ETag: `"3"`, Key: "k", Value: "3000", Error: i18n.ValuationClassInvalid}
	return vp
}

// valuationFormOf is the form of a plant: holding errors and a refusal,
// or fresh.
func valuationFormOf(full bool) ValuationForm {
	f := ValuationForm{CSRF: "c", Key: "k", Plant: "p1", PlantName: "1000 Hamburg", Company: "2000", Currency: "EUR", Values: map[string]string{}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.Values = &r, map[string]string{FieldMaterial: "M1", FieldValuationClass: "x", FieldValuationControl: "standard"}
	f.Errors = map[string]FormSaid{FieldValuationClass: {Key: i18n.ValuationClassInvalid}, FieldValuationPrice: {Code: "request.invalid_amount"}}
	return f
}

// TestValuationForms: each form posts what its operation needs: the CSRF
// token first, the valuation's ETag as If-Match and the form's own
// idempotency key, the plant a new valuation is of, and the fields the
// person fills.
func TestValuationForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	a := ValuationAction{Action: "/valuations/1/x", CSRF: "c", ETag: `"3"`, Key: "k"}
	for name, tc := range map[string]struct {
		form   templ.Component
		fields string
		button string
	}{
		"price": {valuationPriceForm(a), decide + " price", "valuation-price-button"},
		"class": {valuationClassForm(a), decide + " valuation_class", "valuation-class-button"},
		"new": {valuationFormPage(valuationFormOf(false)), "csrf_token idempotency_key plant_id material valuation_class price_control price price_unit",
			"valuation-save"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			if got, has := values[FieldPlant]; has && got != "p1" {
				t.Errorf("plant: got %q, want the plant chosen", got)
			}
			if got, _ := attr(find(form, "button"), "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
		})
	}
}

// TestValuationDocumentShows: a valuation's page has no primary button,
// its price change is the dangerous kind saying what it posts, and it
// leads to the material, its stock and movements, its entries and the
// invoice; a description is data; a bare page has no form and no link.
func TestValuationDocumentShows(t *testing.T) {
	got := markup(t, valuationDocumentPage(valuationPage(true)))
	if n := strings.Count(got, "erp-btn--primary"); n != 0 {
		t.Errorf("primary buttons: got %d, want none (the price change is dangerous)", n)
	}
	for _, want := range []string{`id="valuation-price-button"`, "erp-btn--danger", "Revalues the stock on hand", `href="/materials/1"`,
		`href="/stock?material=M1"`, `href="/stock-movements?material=M1"`, `href="/journal/entries/1"`, `href="/invoices/9"`,
		`href="/stock-movements/1"`, `href="/valuations/1?revaluations_page=t"`, "write_down", "(25.00)", "of fiscal year 2026",
		`<bdi class="erp-data" translate="no" hx-disable>Initial entry</bdi>`} {
		if !strings.Contains(got, want) {
			t.Errorf("the valuation's page: got no %q in %s", want, got)
		}
	}
	plain := markup(t, valuationDocumentPage(valuationPage(false)))
	if strings.Contains(plain, "<form") || strings.Contains(plain, `href="/materials/`) || !strings.Contains(plain, "You may read valuations") {
		t.Errorf("a reader's valuation: got %s", plain)
	}
}

// TestValuationFormShows: the form names the plant, its company and the
// currency the price is typed in, and its one primary button; without a
// plant it asks for one with a GET form that keeps the material.
func TestValuationFormShows(t *testing.T) {
	got := markup(t, valuationFormPage(valuationFormOf(true)))
	if n := strings.Count(got, "erp-btn--primary"); n != 1 {
		t.Errorf("primary buttons: got %d, want 1", n)
	}
	for _, want := range []string{"1000 Hamburg", "EUR", `id="valuation-errors"`, `href="#valuation-class"`, "request.invalid_amount",
		`href="/valuations/new?material=M1"`, `<option selected value="standard">`} {
		if !strings.Contains(got, want) {
			t.Errorf("the form: got no %q in %s", want, got)
		}
	}
	choice := find(parse(t, locale(t), valuationFormPage(ValuationForm{Plants: []Option{{Value: "p1", Text: "1000 Hamburg"}},
		Values: map[string]string{FieldMaterial: "M1"}})), "form")
	if got, _ := attr(choice, "method"); got != "get" {
		t.Errorf("the choice of a plant: method %q, want get", got)
	}
	if names, values := formFields(choice); strings.Join(names, " ") != "plant_id material" || values[FieldMaterial] != "M1" {
		t.Errorf("the choice of a plant: got %v %v, want the plant and the material kept", names, values)
	}
}

// TestValuationPaths: a valuation's page, the list filtered and the form
// of a material at a plant are their addresses, empty filters left out.
func TestValuationPaths(t *testing.T) {
	for got, want := range map[string]string{
		ValuationPath("1"): "/valuations/1",
		ValuationsFor(url.Values{FieldMaterial: {"M1"}, FieldPlant: {""}}): "/valuations?material=M1",
		NewValuationFor("", "p1"): "/valuations/new?plant_id=p1",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
