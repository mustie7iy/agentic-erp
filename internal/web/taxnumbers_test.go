package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// taxLines are a form's tax numbers: country, scheme and number of each
// line.
func taxLines(v url.Values, cells ...string) url.Values {
	v.Del(ui.FieldSupplierTaxCountry)
	v.Del(ui.FieldSupplierTaxScheme)
	v.Del(ui.FieldSupplierTaxValue)
	for i := 0; i < len(cells); i += 3 {
		v.Add(ui.FieldSupplierTaxCountry, cells[i])
		v.Add(ui.FieldSupplierTaxScheme, cells[i+1])
		v.Add(ui.FieldSupplierTaxValue, cells[i+2])
	}
	return v
}

// taxStub is the API of a person who requests partners, with the
// schemes' list; what is requested is kept in got.
func taxStub(t *testing.T, got *sentCall) (*stubbed, *browser, string, uuid.UUID) {
	t.Helper()
	created := uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(permReadSuppliers, permCreateSuppliers, permLookupCodes)),
		"GET /v1/legal-entities":     answer(200, `{"items":[]}`),
		"POST /v1/business-partners": receive(got, 201, supplierJSON(created, "pending", "")),
	}}
	pickLists(t, st, nil)
	lists := newLookupStub(t)
	st.routes["GET /v1/lookups/"] = lists.serve()
	_, b, token := stubStack(t, st)
	return st, b, token, created
}

// TestTaxNumbersOfANewPartner: a new supplier's lines go to the API as
// they are, a line without a number naming nothing; further lines are
// asked for without calling it; the empty lines start in the partner's
// country with its default scheme; no number is written back.
func TestTaxNumbersOfANewPartner(t *testing.T) {
	t.Parallel()
	var got sentCall
	_, b, token, created := taxStub(t, &got)
	form := func(cells ...string) url.Values {
		return taxLines(url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, ui.FieldSupplierKind: {"organization"},
			ui.FieldSupplierFullName: {"Sirop"}, ui.FieldSupplierCountry: {"CA"}, ui.FieldSupplierReason: {"New"}}, cells...)
	}
	r := b.do(http.MethodPost, "/suppliers/new", form("CA", "CA_GST_HST", " 123456789 RT0001 ", "CA", "ca_qst", "1234567890TQ0001", "CA", "CA_GST_HST", " "))
	want := `"tax_identifiers":[{"scheme":"CA_GST_HST","value":"123456789 RT0001"},{"scheme":"CA_QST","value":"1234567890TQ0001"}]`
	if r.status != http.StatusSeeOther || r.location() != supplierPath(created)+"?done=created" || !strings.Contains(got.body, want) {
		t.Errorf("two numbers: got %d to %q with %s, want %s", r.status, r.location(), got.body, want)
	}
	got = sentCall{}
	for path, more := range map[string]url.Values{"/suppliers/new": form("CA", "CA_QST", "1234567890TQ0001"), "/customers/new": form("CA", "CA_QST", "1234567890TQ0001")} {
		more.Set(ui.FieldOp, ui.OpAdd)
		r = b.do(http.MethodPost, path, more)
		status(t, path+", more lines", r, http.StatusOK)
		v := formValues(r.page(t).form(path))
		if schemes := v[ui.FieldSupplierTaxScheme]; strings.Join(schemes, " ") != "CA_QST CA_GST_HST CA_GST_HST CA_GST_HST" {
			t.Errorf("%s, more lines: got the schemes %q, want the one sent and three of the country's default", path, schemes)
		}
		holds(t, path+", more lines", r.page(t).mainText(), "Type this number again")
		if strings.Contains(r.body, "1234567890TQ0001") || got.body != "" {
			t.Errorf("%s, more lines: got the number written back or %q sent", path, got.body)
		}
	}
}

// TestTaxNumbersRefused: what is wrong with a line is said on it before
// anything is sent; the API's refusal of a number is said at that number
// in the API's words, and of a scheme at the scheme; one it names that
// was not sent is left to the notice.
func TestTaxNumbersRefused(t *testing.T) {
	var got sentCall
	st, b, token, _ := taxStub(t, &got)
	send := func(cells ...string) response {
		return b.do(http.MethodPost, "/suppliers/new", taxLines(url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
			ui.FieldSupplierKind: {"organization"}, ui.FieldSupplierFullName: {"Sirop"}, ui.FieldSupplierCountry: {"CA"}, ui.FieldSupplierReason: {"New"}}, cells...))
	}
	for name, tc := range map[string]struct {
		cells []string
		want  string
	}{
		"no scheme":       {[]string{"CA", "", "123456789"}, "Choose the scheme this number is given under."},
		"no code":         {[]string{"CA", "qst number", "123456789"}, "This value does not have the form"},
		"another country": {[]string{"CA", "AE_VAT_TRN", "100234567890003"}, "Choose a scheme of the country on this line."},
		"twice":           {[]string{"CA", "CA_QST", "1", "CA", "CA_QST", "2"}, "Another line has this scheme."},
		"too long":        {[]string{"CA", "CA_QST", strings.Repeat("1", 51)}, "This value does not have the form"},
	} {
		t.Run(name, func(t *testing.T) {
			r := send(tc.cells...)
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), "Check these fields", tc.want)
			if got.body != "" {
				t.Errorf("got %s sent, want nothing", got.body)
			}
		})
	}
	st.routes["POST /v1/business-partners"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"partner.tax_number_mismatch",
		"errors":[{"field":"tax_identifiers[0].value","code":"pattern","message":"A GST/HST number is 9 digits, RT and 4 digits, for example 123456789RT0001."},
		{"field":"tax_identifiers[7].value","code":"pattern","message":"elsewhere"},{"field":"tax_identifiers[99999999999999999999].value","code":"pattern","message":"elsewhere"}]}`)
	r := send("CA", "CA_GST_HST", "12")
	status(t, "a number of another form", r, http.StatusUnprocessableEntity)
	holds(t, "a number of another form", r.page(t).mainText(), "for example 123456789RT0001.", "Tax number, line 1", "does not have the form its scheme takes")
	st.routes["POST /v1/business-partners"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"partner.unknown_tax_scheme",
		"errors":[{"field":"tax_identifiers[0].scheme","code":"unknown","message":"x"},{"field":"tax_identifiers[1].value","code":"x","message":"x"}]}`)
	r = send("", "XX_OLD", "12", "CA", "CA_QST", "1")
	holds(t, "a scheme not in the list", r.page(t).mainText(), "This scheme is not in the workspace's list", "The service refused this value.")
}

// TestTaxNumbersOfAChange: a partner's change shows the numbers it holds
// and sends those typed alone, a refusal of one said at its line; asking
// for further lines sends nothing.
func TestTaxNumbersOfAChange(t *testing.T) {
	t.Parallel()
	perms := partnerChangePerms
	st, b, token, id, _ := partnerChangeStub(t, &perms)
	st.routes["GET /v1/business-partners/"+id.String()] = answer(200, strings.Replace(customerJSON(id), `"tax_identifiers":[]`,
		`"tax_identifiers":[{"scheme":"CA_GST_HST","value_last4":"9999","non_resident_registration":true}]`, 1))
	path := ui.PartnerChangePath(id.String())
	holds(t, "the form", b.get(path).page(t).mainText(), "Tax numbers now", "CA_GST_HST •••• 9999 Non-resident simplified registration")
	holds(t, "the customer", b.get(customerPath(id)).page(t).mainText(), "Non-resident simplified registration", "Input tax is not claimed on it without a review")
	var got sentCall
	st.routes["POST /v1/partner-changes"] = receive(&got, 201, partnerChangeJSON(id))
	form := func() url.Values {
		return taxLines(url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldSupplierFullName: {"Northwind"},
			ui.FieldSupplierReason: {"QST"}}, "CA", "CA_QST", "1234567890TQ0001")
	}
	more := form()
	more.Set(ui.FieldOp, ui.OpAdd)
	r := b.do(http.MethodPost, path, more)
	status(t, "more lines", r, http.StatusOK)
	if n := len(formValues(r.page(t).form(path))[ui.FieldSupplierTaxValue]); n != 4 || got.body != "" {
		t.Errorf("more lines: got %d and %q sent, want four and nothing", n, got.body)
	}
	r = b.do(http.MethodPost, path, form())
	want := `{"partner_id":"` + id.String() + `","kind":"update","payload":{"tax_identifiers":[{"scheme":"CA_QST","value":"1234567890TQ0001"}]},"reason":"QST"}`
	if r.status != http.StatusSeeOther || got.body != want {
		t.Errorf("the change: got %d with %s, want %s", r.status, got.body, want)
	}
	st.routes["POST /v1/partner-changes"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"partner.unknown_tax_scheme",
		"errors":[{"field":"payload.tax_identifiers[0].scheme","code":"unknown","message":"x"}]}`)
	r = b.do(http.MethodPost, path, form())
	status(t, "a scheme refused", r, http.StatusUnprocessableEntity)
	holds(t, "a scheme refused", r.page(t).mainText(), "This scheme is not in the workspace's list")
}

// TestCustomerTaxWarning: a new customer whose tax number the API
// recorded with a warning is told so on the customer's page, which has no
// list of its changes; one without a warning, or whose change cannot be
// read, is created alone.
func TestCustomerTaxWarning(t *testing.T) {
	var got sentCall
	st, b, token, created := taxStub(t, &got)
	st.routes["POST /v1/business-partners"] = answer(201, strings.Replace(customerJSON(created), `"tax_identifiers":[]`,
		`"tax_identifiers":[{"scheme":"CA_QST","value_last4":"2345"}]`, 1))
	st.routes["GET /v1/business-partners/"+created.String()] = answer(200, customerJSON(created))
	warned := func(code string) string {
		return `{"items":[` + strings.Replace(partnerChangeJSON(created), `"warnings":[]`, fmt.Sprintf(`"warnings":[{"code":%q,"message":"m"}]`, code), 1) + `]}`
	}
	for name, tc := range map[string]struct {
		changes http.HandlerFunc
		done    string
	}{
		"warned":  {answer(200, warned("partner.tax_number_mismatch")), "created_warned"},
		"another": {answer(200, warned("partner.other")), "created"},
		"refused": {answer(403, problemJSON(403, "identity.permission_missing")), "created"},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes["GET /v1/partner-changes"] = tc.changes
			r := b.do(http.MethodPost, "/customers/new", taxLines(url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
				ui.FieldSupplierKind: {"organization"}, ui.FieldSupplierFullName: {"Sirop"}, ui.FieldSupplierCountry: {"CA"}, ui.FieldSupplierReason: {"New"}},
				"CA", "CA_QST", "12345"))
			if want := customerPath(created) + "?done=" + tc.done; r.status != http.StatusSeeOther || r.location() != want {
				t.Fatalf("got %d to %q, want %q", r.status, r.location(), want)
			}
		})
	}
	holds(t, "the customer", b.get(customerPath(created)+"?done=created_warned").page(t).mainText(), "does not have the usual form of its scheme")
}

// TestTaxSchemeLookup: a line's schemes are asked for again when its
// country changes: that country's, its default chosen unless the line
// holds one of them; without a country every one, none chosen; a country
// that is no code is refused.
func TestTaxSchemeLookup(t *testing.T) {
	c := newLookupStub(t, lookupPermissions...)
	_, b, _ := stubStack(t, c.st)
	ask := func(country, holds string) response {
		q := url.Values{ds.PickQuery: {ui.FieldSupplierTaxScheme}, ds.PickChoose: {ds.PickOptional}, ui.FieldSupplierTaxScheme: {holds}}
		if country != "" {
			q.Set(ui.FieldSupplierTaxCountry, country)
		}
		return b.get(ui.LookupPath(ui.LookupTaxScheme) + "?" + q.Encode())
	}
	for name, tc := range map[string]struct{ country, held, want, without string }{
		"the default":     {"CA", "AE_TIN", `<option selected value="CA_GST_HST">`, "AE_"},
		"one held":        {"CA", "CA_QST", `<option selected value="CA_QST">`, "AE_"},
		"without country": {"", "", `<option value="AE_TIN">`, "XX"},
	} {
		t.Run(name, func(t *testing.T) {
			r := ask(tc.country, tc.held)
			status(t, name, r, http.StatusOK)
			if !strings.Contains(r.body, tc.want) || strings.Contains(r.body, tc.without) {
				t.Errorf("got %s, want %s in it and no %s", r.body, tc.want, tc.without)
			}
		})
	}
	status(t, "no country", ask("Canada", ""), http.StatusBadRequest)
}

// TestDefaultScheme: a line offers its country's default first, and none
// for a country whose list has none.
func TestDefaultScheme(t *testing.T) {
	vat := ds.Entry{Code: "DE_VAT", Country: "DE"}
	for want, entries := range map[string][]ds.Entry{"": {vat}, "DE_TAX": {vat, {Code: "DE_TAX", Country: "DE", Default: true}}} {
		if got := defaultOf(entries); got != want {
			t.Errorf("of %v: got %q, want %q", entries, got, want)
		}
	}
}
