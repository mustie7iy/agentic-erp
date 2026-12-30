package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// taxNumbersView are three lines sent, one with nothing wrong, one whose
// scheme and one whose number is, and an empty one.
func taxNumbersView() TaxNumbers {
	schemes := listedOf(LookupTaxScheme, ds.Entry{Code: "CA_GST_HST", Name: "GST/HST number", Country: "CA", Default: true},
		ds.Entry{Code: "CA_QST", Name: "QST number", Country: "CA"})
	line := func(scheme string) TaxNumberLine {
		return TaxNumberLine{Country: "CA", Scheme: scheme, Schemes: schemes}
	}
	t := TaxNumbers{Countries: listedOf(LookupCountry, ds.Entry{Code: "CA", Name: "Canada"}), Empty: line("CA_GST_HST"),
		Lines: []TaxNumberLine{line("CA_QST"), line(""), line("CA_GST_HST")}}
	t.Lines[1].SchemeError = ds.M(i18n.TaxNumberSchemeNeeded)
	t.Lines[2].ValueError = ds.Raw("A GST/HST number is 9 digits, RT and 4 digits, for example 123456789RT0001.")
	return t
}

// heldTaxNumbersView are a change's: two numbers held, more lines asked
// for.
func heldTaxNumbersView() TaxNumbers {
	t := taxNumbersView()
	t.Lines, t.More = nil, true
	t.Held = []SupplierTaxID{{Scheme: "CA_GST_HST", Last4: "9999", NonResident: true}, {Scheme: "CA_TAX", Last4: "0001"}}
	return t
}

// taxSchemeComponents are the scheme pages with the variants their
// branches need: components() takes them in.
func taxSchemeComponents() map[string]templ.Component {
	r := refusal()
	countries := listedOf(LookupCountry, ds.Entry{Code: "CA", Name: "Canada"}, ds.Entry{Code: "DE", Name: "Germany"})
	first := TaxSchemeRow{Path: TaxSchemePath("s"), Code: "CA_GST_HST", Country: "CA", Name: "GST/HST number", Pattern: `^\d{9}RT\d{4}$`,
		Mismatch: Label{Key: i18n.TaxSchemeError}, Default: true, Active: true}
	other := TaxSchemeRow{Path: TaxSchemePath("q"), Code: "CA_QST", Country: "CA", Region: "QC", Name: "QST number", Mismatch: Label{Raw: "new"}}
	values := map[string]string{FieldTaxSchemeName: "GST/HST number", FieldTaxSchemeMismatch: TaxMismatchError, FieldTaxSchemeDefault: "true", FieldTaxSchemeActive: "true"}
	return map[string]templ.Component{
		"TaxSchemes": TaxSchemes(signedIn(), TaxSchemeList{Country: "CA", State: TaxSchemeInUse, New: NewTaxSchemePath, Unlisted: UnlistedTaxPath, More: "/m",
			Countries: countries, Rows: []TaxSchemeRow{first, other}}),
		"schemes invalid": TaxSchemes(signedIn(), TaxSchemeList{Countries: countries, Invalid: true}),
		"schemes refused": TaxSchemes(signedIn(), TaxSchemeList{Countries: countries, Refusal: &r}),
		"NewTaxScheme": NewTaxScheme(signedIn(), TaxSchemeForm{Countries: countries, CSRF: "c", Key: "k", Values: map[string]string{FieldTaxSchemeCountry: "DE"},
			Errors: map[string]FormSaid{FieldTaxSchemeCode: {Key: i18n.TaxSchemeCodeInvalid}}, Refusal: &r}),
		"scheme barred":    NewTaxScheme(signedIn(), TaxSchemeForm{Barred: true}),
		"TaxScheme":        TaxScheme(signedIn(), TaxSchemeForm{Row: &first, CSRF: "c", Key: "k", ETag: `"1"`, Values: values, Done: i18n.TaxSchemeDoneChanged}),
		"scheme read only": TaxScheme(signedIn(), TaxSchemeForm{Row: &other, Barred: true}),
		"UnlistedTax": UnlistedTax(signedIn(), UnlistedTaxList{More: "/m", Rows: []UnlistedTaxRow{{Path: SupplierPagePath("p"), Number: "BP7", Name: "Northwind",
			Country: "CA", Taxes: []SupplierTaxID{{Scheme: "CA_TAX", Last4: "0001"}, {Scheme: "X", Last4: "12"}}}}}),
		"unlisted invalid": UnlistedTax(signedIn(), UnlistedTaxList{Scheme: "?", SchemeError: i18n.TaxSchemeCodeInvalid}),
		"unlisted refused": UnlistedTax(signedIn(), UnlistedTaxList{Refusal: &r}),
	}
}

// TestTaxNumberLines: a form has three lines or one more than was sent,
// three more when they are asked for; the summary leads to each wrong
// line's own field; what is wrong is said at it; the button for more
// lines stands after the one that sends the form, which Enter presses.
func TestTaxNumberLines(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		sent int
		more bool
		want int
	}{"fresh": {0, false, 3}, "two sent": {2, false, 3}, "three sent": {3, false, 4}, "more": {4, true, 7}} {
		t.Run(name, func(t *testing.T) {
			if got := len((TaxNumbers{Lines: make([]TaxNumberLine, tc.sent), More: tc.more}).shown()); got != tc.want {
				t.Errorf("got %d lines, want %d", got, tc.want)
			}
		})
	}
	page := drawn(t, newSupplierPage(supplierFormView(true)))
	for _, want := range []string{`href="#supplier-tax_scheme-2"`, `href="#supplier-tax_value-3"`, "9 digits, RT and 4 digits", "Choose the scheme this number is given under."} {
		if !strings.Contains(page, want) {
			t.Errorf("the form: got no %s", want)
		}
	}
	if send, more := strings.Index(page, "Request the supplier</"), strings.Index(page, `id="partner-tax-more"`); send < 0 || more < send {
		t.Errorf("the buttons: got the form's at %d and the one for more lines at %d, want them in that order", send, more)
	}
	change := drawn(t, MasterDataChange(signedIn(), PartnerChangeForm{Number: "BP7", Partner: "p1", SupplierForm: SupplierForm{TaxNumbers: heldTaxNumbersView()}}))
	for _, want := range []string{"Tax numbers now", "•••• 9999", "Non-resident simplified registration", "CA_TAX"} {
		if !strings.Contains(change, want) {
			t.Errorf("a partner's change: got no %s", want)
		}
	}
}
