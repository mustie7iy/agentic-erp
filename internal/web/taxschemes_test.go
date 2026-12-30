package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// taxSchemePerms are the pages' permissions.
var taxSchemePerms = []string{permReadConfigVersions, permManageTaxSchemes, permReadSuppliers, permLookupCodes}

// TestTaxSchemesAgainstTheAPI: an administrator reads the tenant's ten
// schemes, adds one and takes it out of use, and reads the numbers whose
// scheme is not in the list; each page calls only what its inventory
// lists.
func TestTaxSchemesAgainstTheAPI(t *testing.T) {
	t.Parallel()
	s := newStack(t, stackOptions{permissions: taxSchemePerms[:2], seed: func(fixture.Env) {}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	l := b.get("/tax-number-schemes?country_code=ca&state=in_use")
	status(t, "the list", l, http.StatusOK)
	inventoried(t, "GET /tax-number-schemes", rec.take())
	holds(t, "the list", l.page(t).mainText(), "not signed off by a tax adviser", "CA_GST_HST GST/HST number CA", "Is refused Yes In use", "CA_QST QST number CA QC",
		"Is recorded with a warning")
	if strings.Contains(l.page(t).mainText(), "AE_VAT_TRN") {
		t.Error("Canada's list: holds a scheme of the United Arab Emirates")
	}
	token := field(b.get(ui.NewTaxSchemePath).page(t).form(ui.NewTaxSchemePath), "csrf_token")
	inventoried(t, "GET /tax-number-schemes/new", rec.take())
	add := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldTaxSchemeCountry: {"DE"}, ui.FieldTaxSchemeCode: {"de_vat"},
		ui.FieldTaxSchemeName: {"VAT number"}, ui.FieldTaxSchemePattern: {`^DE\d{9}$`}, ui.FieldTaxSchemeMismatch: {ui.TaxMismatchWarned}, ui.FieldTaxSchemeDefault: {"true"}}
	r := b.do(http.MethodPost, ui.NewTaxSchemePath, add)
	if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=created") {
		t.Fatalf("a scheme added: got %d to %q: %s", r.status, r.location(), r.page(t).mainText())
	}
	inventoried(t, "POST /tax-number-schemes/new", rec.take())
	path, _, _ := strings.Cut(r.location(), "?")
	p := b.get(r.location()).page(t)
	inventoried(t, "GET /tax-number-schemes/{id}", rec.take())
	holds(t, "the scheme", p.mainText(), "The scheme is added.", "VAT number", "DE_VAT", "In use")
	change := formValues(p.form(path))
	change.Del(ui.FieldTaxSchemeActive)
	change.Set(ui.FieldTaxSchemePattern, "")
	r = b.do(http.MethodPost, path, change)
	if r.status != http.StatusSeeOther || r.location() != path+"?done=changed" {
		t.Fatalf("a scheme retired: got %d to %q: %s", r.status, r.location(), r.page(t).mainText())
	}
	inventoried(t, "POST /tax-number-schemes/{id}", rec.take())
	holds(t, "the scheme retired", b.get(r.location()).page(t).mainText(), "The scheme is changed.", "Out of use")
	rec.take()
	u := b.get(ui.UnlistedTaxPath + "?code=ca_tax")
	status(t, "the unlisted numbers", u, http.StatusOK)
	inventoried(t, "GET /tax-number-schemes/unlisted", rec.take())
	holds(t, "the unlisted numbers", u.page(t).mainText(), "Every tax number's scheme is in the list.")
}

// taxSchemeJSON is a scheme as the API answers it.
func taxSchemeJSON(id uuid.UUID, more string) string {
	return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-12-30T10:00:00Z","created_by":%q,"updated_at":"2026-12-30T10:00:00Z","code":"CA_QST",
		"country_code":"CA","name":"QST number","is_default":false,"on_mismatch":"warning","is_active":true,"updated_by":%q%s}`, id, uuid.New(), uuid.New(), more)
}

// TestTaxSchemesStubbed: the list pages on with its filters; a filter
// that is none is said and nothing asked; what is wrong with a form is
// said on its field before the API; the API's refusals are said where
// they belong with what was typed kept; a reader changes nothing; a read
// refused is said in its place; the unlisted numbers lead to their
// partner.
func TestTaxSchemesStubbed(t *testing.T) {
	t.Parallel()
	id, partner := uuid.New(), uuid.New()
	perms := taxSchemePerms
	one := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"1"`)
		answer(200, taxSchemeJSON(id, `,"region":"QC","pattern":"^x$"`))(w, r)
	}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                                  func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(perms...))(w, r) },
		"GET /v1/tax-number-schemes":                  answer(200, `{"next_page_token":"t2","items":[`+taxSchemeJSON(id, "")+`]}`),
		"GET /v1/tax-number-schemes/" + id.String():   one,
		"PATCH /v1/tax-number-schemes/" + id.String(): answer(409, problemJSON(409, "partner.tax_scheme_default_taken")),
		"POST /v1/tax-number-schemes":                 answer(409, problemJSON(409, "partner.tax_scheme_taken")),
		"GET /v1/unlisted-tax-numbers": answer(200, fmt.Sprintf(`{"next_page_token":"t2","items":[{"partner_id":%q,"partner_number":"BP7","partner_name":"Northwind",
			"partner_country_code":"CA","tax_identifiers":[{"scheme":"CA_TAX","value_last4":"0001"}]}]}`, partner)),
	}}
	_, b, token := stubStack(t, st)
	path := ui.TaxSchemePath(id.String())
	l := b.get("/tax-number-schemes?state=retired").page(t)
	if asked := st.asked("is_active"); asked.Get("is_active") != "false" {
		t.Errorf("the retired schemes: got %v asked", asked)
	}
	if next := nextPageOf(l, 0); !strings.Contains(next, "page=t2") || !strings.Contains(next, "state=retired") {
		t.Errorf("the next page: got %q, want the token with the filter", next)
	}
	for _, q := range []string{"state=gone", "country_code=Canada"} {
		status(t, q, b.get("/tax-number-schemes?"+q), http.StatusBadRequest)
	}
	u := b.get(ui.UnlistedTaxPath)
	holds(t, "the unlisted numbers", u.page(t).mainText(), "BP7 Northwind CA CA_TAX •••• 0001")
	if !strings.Contains(u.body, `href="`+supplierPath(partner)+`"`) || !strings.Contains(nextPageOf(u.page(t), 0), "page=t2") {
		t.Error("the unlisted numbers: no way to the partner or to the next page")
	}
	status(t, "a scheme that is no code", b.get(ui.UnlistedTaxPath+"?code=a+b"), http.StatusBadRequest)

	form := func(cells ...string) url.Values {
		v := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, "if_match": {`"1"`}, ui.FieldTaxSchemeCountry: {"CA"},
			ui.FieldTaxSchemeCode: {"CA_NEW"}, ui.FieldTaxSchemeName: {"New number"}, ui.FieldTaxSchemeMismatch: {ui.TaxMismatchError}}
		for i := 0; i < len(cells); i += 2 {
			v.Set(cells[i], cells[i+1])
		}
		return v
	}
	for name, tc := range map[string]struct{ field, value, want string }{
		"no country":      {ui.FieldTaxSchemeCountry, "", "Enter this value."},
		"no code":         {ui.FieldTaxSchemeCode, "NEW", "Enter two capital letters"},
		"no name":         {ui.FieldTaxSchemeName, " ", "Enter this value."},
		"a long name":     {ui.FieldTaxSchemeName, strings.Repeat("n", 101), "This value does not have the form"},
		"a long region":   {ui.FieldTaxSchemeRegion, "QUEBEC", "Enter one to three capital letters or digits."},
		"a long pattern":  {ui.FieldTaxSchemePattern, strings.Repeat("1", 201), "This value does not have the form"},
		"a region's sign": {ui.FieldTaxSchemeRegion, "Q-C", "Enter one to three capital letters or digits."},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, ui.NewTaxSchemePath, form(tc.field, tc.value))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), "Check these fields", tc.want)
		})
	}
	status(t, "a change not valid", b.do(http.MethodPost, path, form(ui.FieldTaxSchemeName, "")), http.StatusUnprocessableEntity)
	taken := b.do(http.MethodPost, ui.NewTaxSchemePath, form())
	status(t, "a code taken", taken, http.StatusConflict)
	holds(t, "a code taken", taken.page(t).mainText(), "The scheme was not added", "A scheme with this code exists.")
	if field(taken.page(t).form(ui.NewTaxSchemePath), ui.FieldTaxSchemeName) != "New number" {
		t.Error("a code taken: the name typed is not kept")
	}
	second := b.do(http.MethodPost, path, form(ui.FieldTaxSchemeDefault, "true"))
	status(t, "a second default", second, http.StatusConflict)
	holds(t, "a second default", second.page(t).mainText(), "The scheme was not changed", "Another scheme of this country is offered first.")

	for name, tc := range map[string]struct {
		method, path string
		status       int
	}{
		"no scheme":           {http.MethodGet, "/tax-number-schemes/x", http.StatusNotFound},
		"no scheme to change": {http.MethodPost, "/tax-number-schemes/x", http.StatusNotFound},
		"no key":              {http.MethodPost, ui.NewTaxSchemePath, http.StatusBadRequest},
		"no version":          {http.MethodPost, path, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			status(t, name, b.do(tc.method, tc.path, url.Values{"csrf_token": {token}}), tc.status)
		})
	}
	perms = []string{permReadConfigVersions}
	status(t, "a reader adds none", b.get(ui.NewTaxSchemePath), http.StatusForbidden)
	status(t, "a reader sends none", b.do(http.MethodPost, ui.NewTaxSchemePath, form()), http.StatusForbidden)
	read := b.get(path).page(t)
	holds(t, "a reader's scheme", read.mainText(), "an administrator changes it")
	if offeredForm(read, path) != nil {
		t.Error("a reader's scheme: a form is offered")
	}
	refused := answer(403, problemJSON(403, "identity.permission_missing"))
	for route, at := range map[string]string{"GET /v1/tax-number-schemes": ui.TaxSchemesPath, "GET /v1/tax-number-schemes/" + id.String(): path,
		"GET /v1/unlisted-tax-numbers": ui.UnlistedTaxPath} {
		st.routes[route] = refused
		status(t, at+" refused", b.get(at), http.StatusForbidden)
	}
}

// TestTaxSchemesSignedOut: a session the API holds for over leads each
// page's read and each write to the sign-in.
func TestTaxSchemesSignedOut(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	path := ui.TaxSchemePath(id.String())
	over := answer(401, problemJSON(401, "identity.unauthenticated"))
	for name, call := range map[string]struct{ route, path string }{
		"list":     {"GET /v1/tax-number-schemes", ui.TaxSchemesPath},
		"scheme":   {"GET /v1/tax-number-schemes/" + id.String(), path},
		"unlisted": {"GET /v1/unlisted-tax-numbers", ui.UnlistedTaxPath},
		"add":      {"POST /v1/tax-number-schemes", ui.NewTaxSchemePath},
		"change":   {"PATCH /v1/tax-number-schemes/" + id.String(), path},
	} {
		t.Run(name, func(t *testing.T) {
			_, b, token := stubStack(t, &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(taxSchemePerms...)), call.route: over}})
			method, form := http.MethodGet, url.Values(nil)
			if !strings.HasPrefix(call.route, "GET") {
				method, form = http.MethodPost, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, "if_match": {`"1"`},
					ui.FieldTaxSchemeCountry: {"CA"}, ui.FieldTaxSchemeCode: {"CA_NEW"}, ui.FieldTaxSchemeName: {"New"}}
			}
			if r := b.do(method, call.path, form); r.status != http.StatusSeeOther {
				t.Errorf("got %d, want the way to the sign-in", r.status)
			}
		})
	}
}

// TestTaxSchemesDown: with the API down at the person's own read, every
// page says so and no form is lost in silence.
func TestTaxSchemesDown(t *testing.T) {
	t.Parallel()
	st := &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(500, problemJSON(500, "platform.internal"))}}
	_, b, token := stubStack(t, st)
	form := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, "if_match": {`"1"`}, ui.FieldTaxSchemeName: {"x"}}
	path := ui.TaxSchemePath(uuid.NewString())
	for _, r := range []response{b.get(ui.TaxSchemesPath), b.get(ui.NewTaxSchemePath), b.get(ui.UnlistedTaxPath), b.get(path),
		b.do(http.MethodPost, ui.NewTaxSchemePath, form)} {
		if r.status < http.StatusInternalServerError {
			t.Errorf("got %d, want a server's error", r.status)
		}
	}
}
