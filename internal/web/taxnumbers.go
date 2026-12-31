package web

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A partner's tax numbers in the forms of a new supplier, a new customer
// and a partner's change (lane tns, ADR-0088): a line a number, its
// scheme chosen among those of the country that issued it. The numbers go
// to the API and nowhere else: a form shown again asks for them again.

// taxNumberTyped is a line as the person sent it, and what is wrong with it.
type taxNumberTyped struct {
	country, scheme, value string
	schemeErr, valueErr    ds.Msg
}

// readTaxNumbers reads the form's lines that hold a number: a line
// without one names nothing, whatever scheme the form chose for it.
func readTaxNumbers(f url.Values) []taxNumberTyped {
	var out []taxNumberTyped
	countries, schemes, values := f[ui.FieldSupplierTaxCountry], f[ui.FieldSupplierTaxScheme], f[ui.FieldSupplierTaxValue]
	for i, v := range values {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		t := taxNumberTyped{value: v}
		if i < len(countries) {
			t.country = strings.ToUpper(strings.TrimSpace(countries[i]))
		}
		if i < len(schemes) {
			t.scheme = strings.ToUpper(strings.TrimSpace(schemes[i]))
		}
		out = append(out, t)
	}
	return out
}

// maxTaxNumber is the longest tax number the API takes.
const maxTaxNumber = 50

// checkTaxNumbers says what is wrong with each line before anything is
// sent: no scheme chosen or a text that is none, one of another country
// than the line's (its code starts with its country's), one named twice,
// a number that is too long. Everything else is the API's to refuse.
func (d *supplierDraft) checkTaxNumbers() {
	seen := map[string]bool{}
	for i := range d.taxes {
		t := &d.taxes[i]
		switch {
		case t.scheme == "":
			t.schemeErr = ds.M(i18n.TaxNumberSchemeNeeded)
		case !taxScheme.MatchString(t.scheme):
			t.schemeErr = ds.M(i18n.SupplierFieldInvalid)
		case t.country != "" && !strings.HasPrefix(t.scheme, t.country+"_"):
			t.schemeErr = ds.M(i18n.TaxNumberSchemeCountry)
		case seen[t.scheme]:
			t.schemeErr = ds.M(i18n.TaxNumberSchemeTwice)
		}
		seen[t.scheme] = true
		if utf8.RuneCountInString(t.value) > maxTaxNumber {
			t.valueErr = ds.M(i18n.SupplierFieldInvalid)
		}
	}
}

// taxesWrong reports whether something is said of a line.
func (d supplierDraft) taxesWrong() bool {
	return slices.ContainsFunc(d.taxes, func(t taxNumberTyped) bool { return !t.schemeErr.Empty() || !t.valueErr.Empty() })
}

// taxFieldRefused is a field of a tax number as the API names it.
var taxFieldRefused = regexp.MustCompile(`^(?:payload\.)?tax_identifiers\[(\d+)\]\.(scheme|value)$`)

// taxRefused says the API's refusal of a number at its field. A number
// its scheme's pattern refuses is said in the API's own words, which
// name what the scheme takes: the pattern is the tenant's, so no
// translation of the workspace's holds it.
func (d *supplierDraft) taxRefused(fe gen.FieldError, code string) {
	at := taxFieldRefused.FindStringSubmatch(fe.Field)
	if at == nil {
		return
	}
	i, err := strconv.Atoi(at[1])
	if err != nil || i >= len(d.taxes) {
		return
	}
	switch {
	case at[2] == "scheme":
		d.taxes[i].schemeErr = ds.M(i18n.TaxNumberSchemeUnknown)
	case code == "partner.tax_number_mismatch":
		d.taxes[i].valueErr = ds.Raw(fe.Message)
	default:
		d.taxes[i].valueErr = ds.M(i18n.SupplierFieldRefused)
	}
}

// taxInputs are the numbers as the API takes them.
func (d supplierDraft) taxInputs() []gen.TaxIdentifierInput {
	var out []gen.TaxIdentifierInput
	for _, t := range d.taxes {
		out = append(out, gen.TaxIdentifierInput{Scheme: t.scheme, Value: t.value})
	}
	return out
}

// taxNumbers are the draft's lines as the form shows them: each with its
// country's schemes, the number asked for again where the line has
// nothing else wrong with it, and the empty lines in the partner's own
// country when it has schemes. more is a form sent by its button for more
// lines. The schemes are read once for all of them.
func (s *Server) taxNumbers(ctx context.Context, m me, d supplierDraft, country string, more bool) ui.TaxNumbers {
	all := s.lookupList(ctx, m, ui.LookupTaxScheme, uuid.Nil)
	out := ui.TaxNumbers{Countries: s.lookupOf(m, ui.LookupCountry), More: more}
	for _, e := range countries(ctx) {
		if all.Unread || slices.ContainsFunc(all.Entries, func(s ds.Entry) bool { return s.Country == e.Code }) {
			out.Countries.Entries = append(out.Countries.Entries, e)
		}
	}
	line := func(country, scheme string) ui.TaxNumberLine {
		l := ui.TaxNumberLine{Country: country, Scheme: scheme, Schemes: all}
		l.Schemes.Entries = ofCountry(all.Entries, country)
		return l
	}
	for _, t := range d.taxes {
		l := line(t.country, t.scheme)
		if l.SchemeError, l.ValueError = t.schemeErr, t.valueErr; t.schemeErr.Empty() && t.valueErr.Empty() {
			l.ValueError = ds.M(i18n.TaxNumberAgain)
		}
		out.Lines = append(out.Lines, l)
	}
	out.Empty = line("", "")
	if own := ofCountry(all.Entries, country); country != "" && len(own) > 0 {
		out.Empty = line(country, defaultOf(own))
	}
	return out
}

// ofCountry are the entries of the country, every one for none.
func ofCountry(entries []ds.Entry, country string) []ds.Entry {
	if country == "" {
		return entries
	}
	var out []ds.Entry
	for _, e := range entries {
		if e.Country == country {
			out = append(out, e)
		}
	}
	return out
}

// defaultOf is the code of the entry a form offers first, "" for none.
func defaultOf(entries []ds.Entry) string {
	for _, e := range entries {
		if e.Default {
			return e.Code
		}
	}
	return ""
}
