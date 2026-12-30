package web

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The tax number schemes (lane tns, ADR-0088): the tenant's list
// (listTaxNumberSchemes), one scheme's page with the form that changes it
// or takes it out of use (getTaxNumberScheme, updateTaxNumberScheme), the
// form that adds one (createTaxNumberScheme) and the numbers recorded
// under a scheme that is not in the list (listUnlistedTaxNumbers). Every
// rule is the API's, said by the problem's code with what was typed kept.

// permManageTaxSchemes is the x-permission of the list's writes.
const permManageTaxSchemes = "partner.tax_scheme.manage"

// taxSchemePageSize is how many schemes, or partners with unlisted
// numbers, a page shows.
const taxSchemePageSize = 50

// The schemes' operations.
var (
	opTaxSchemes  = Operation{ID: "listTaxNumberSchemes", HiddenBy: permReadConfigVersions}
	opTaxScheme   = Operation{ID: "getTaxNumberScheme", HiddenBy: permReadConfigVersions}
	opUnlistedTax = Operation{ID: "listUnlistedTaxNumbers", HiddenBy: permReadSuppliers}
)

// taxSchemeScreens are the operations each of the pages' routes calls, by
// its pattern; operations.go's Screens takes them in.
var taxSchemeScreens = map[string][]Operation{
	"GET /tax-number-schemes":     {opMe, opTaxSchemes},
	"GET /tax-number-schemes/new": {opMe},
	"POST /tax-number-schemes/new": {opMe,
		{ID: "createTaxNumberScheme", HiddenBy: permManageTaxSchemes, HumanOnly: true}},
	"GET /tax-number-schemes/{id}": {opMe, opTaxScheme},
	"POST /tax-number-schemes/{id}": {opMe, opTaxScheme,
		{ID: "updateTaxNumberScheme", HiddenBy: permManageTaxSchemes, HumanOnly: true, Write: true}},
	"GET /tax-number-schemes/unlisted": {opMe, opUnlistedTax},
}

// taxSchemeRoutes routes the pages; routes.go's laterScreenRoutes calls it.
func (s *Server) taxSchemeRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.TaxSchemesPath, s.signedIn(s.taxSchemes))
	route("GET "+ui.NewTaxSchemePath, s.signedIn(s.newTaxScheme))
	route("POST "+ui.NewTaxSchemePath, s.signedIn(s.csrf(s.addTaxScheme)))
	route("GET "+ui.UnlistedTaxPath, s.signedIn(s.unlistedTax))
	route("GET "+ui.TaxSchemesPath+"/{id}", s.signedIn(s.taxSchemePage))
	route("POST "+ui.TaxSchemesPath+"/{id}", s.signedIn(s.csrf(s.changeTaxScheme)))
}

// taxMismatches are the words for what a mismatch is.
var taxMismatches = map[string]i18n.Key{ui.TaxMismatchError: i18n.TaxSchemeError, ui.TaxMismatchWarned: i18n.TaxSchemeWarning}

// taxSchemeRow is a scheme as the list and its page show it.
func taxSchemeRow(x gen.TaxNumberScheme) ui.TaxSchemeRow {
	return ui.TaxSchemeRow{Path: ui.TaxSchemePath(x.ID.String()), Code: x.Code, Country: x.CountryCode, Region: x.Region.Or(""), Name: x.Name,
		Pattern: x.Pattern.Or(""), Mismatch: labelOf(taxMismatches, x.OnMismatch), Default: x.IsDefault, Active: x.IsActive}
}

// taxSchemes is the list, by code, of the country and the state the query
// names.
func (s *Server) taxSchemes(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.TaxSchemeList{Country: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldTaxSchemeCountry))), State: q.Get(ui.FieldTaxSchemeState),
		Countries: s.lookupList(r.Context(), m, ui.LookupCountry, uuid.Nil)}
	if m.may(permManageTaxSchemes) {
		l.New = ui.NewTaxSchemePath
	}
	if m.may(permReadSuppliers) {
		l.Unlisted = ui.UnlistedTaxPath
	}
	params := gen.ListTaxNumberSchemesParams{PageSize: gen.NewOptInt32(taxSchemePageSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	setString(&params.CountryCode, l.Country)
	switch l.State {
	case "":
	case ui.TaxSchemeInUse, ui.TaxSchemeRetired:
		params.IsActive = gen.NewOptBool(l.State == ui.TaxSchemeInUse)
	default:
		l.Invalid = true
	}
	l.Invalid = l.Invalid || (l.Country != "" && !countryCode.MatchString(l.Country))
	status := http.StatusBadRequest
	if !l.Invalid {
		res, err := s.API.ListTaxNumberSchemes(r.Context(), params)
		page, isPage := res.(*gen.TaxNumberSchemePage)
		if !isPage {
			prob, show := s.refusal(w, r, p, opTaxSchemes.ID, res, err)
			if !show {
				return
			}
			l.Refusal, status = explain(i18n.TaxSchemesRefused, prob, m), int(prob.Status)
		} else {
			status = http.StatusOK
			for _, x := range page.Items {
				l.Rows = append(l.Rows, taxSchemeRow(x))
			}
			l.More = nextList(ui.TaxSchemesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.TaxSchemes(s.page(i18n.TaxSchemesTitle, ui.TaxSchemesPath, p, m), l))
}

// taxSchemeTyped is a scheme's form as the person sent it: what was typed
// by field (a box ticked "true") and what is wrong with each.
type taxSchemeTyped struct {
	values map[string]string
	errs   map[string]ui.FormSaid
}

// The forms' fields: those typed and those ticked.
var (
	taxSchemeTexts = []string{ui.FieldTaxSchemeCountry, ui.FieldTaxSchemeCode, ui.FieldTaxSchemeName, ui.FieldTaxSchemeRegion, ui.FieldTaxSchemePattern,
		ui.FieldTaxSchemeMismatch}
	taxSchemeTicks = []string{ui.FieldTaxSchemeDefault, ui.FieldTaxSchemeActive}
)

// readTaxScheme reads a posted form, its codes in capitals.
func readTaxScheme(f url.Values) taxSchemeTyped {
	t := taxSchemeTyped{values: map[string]string{}, errs: map[string]ui.FormSaid{}}
	for _, name := range taxSchemeTexts {
		t.values[name] = strings.TrimSpace(f.Get(name))
	}
	for _, name := range []string{ui.FieldTaxSchemeCountry, ui.FieldTaxSchemeCode, ui.FieldTaxSchemeRegion} {
		t.values[name] = strings.ToUpper(t.values[name])
	}
	for _, name := range taxSchemeTicks {
		if f.Get(name) != "" {
			t.values[name] = "true"
		}
	}
	return t
}

// taxSchemeValues are the scheme as its form holds it.
func taxSchemeValues(x gen.TaxNumberScheme) taxSchemeTyped {
	t := taxSchemeTyped{values: map[string]string{ui.FieldTaxSchemeName: x.Name, ui.FieldTaxSchemeRegion: x.Region.Or(""),
		ui.FieldTaxSchemePattern: x.Pattern.Or(""), ui.FieldTaxSchemeMismatch: x.OnMismatch}}
	if x.IsDefault {
		t.values[ui.FieldTaxSchemeDefault] = "true"
	}
	if x.IsActive {
		t.values[ui.FieldTaxSchemeActive] = "true"
	}
	return t
}

// The lengths the API takes.
const (
	maxSchemeCode    = 40
	maxSchemeName    = 100
	maxSchemePattern = 200
)

// check says what is wrong with the fields' shapes before the API is
// called; a scheme that is added has its country and its code besides.
func (t taxSchemeTyped) check(added bool) bool {
	v := t.values
	fail := func(field string, k i18n.Key) { t.errs[field] = ui.FormSaid{Key: k} }
	if added {
		if !countryCode.MatchString(v[ui.FieldTaxSchemeCountry]) {
			fail(ui.FieldTaxSchemeCountry, i18n.SupplierFieldNeeded)
		}
		if code := v[ui.FieldTaxSchemeCode]; len(code) > maxSchemeCode || !taxScheme.MatchString(code) {
			fail(ui.FieldTaxSchemeCode, i18n.TaxSchemeCodeInvalid)
		}
	}
	if n := utf8.RuneCountInString(v[ui.FieldTaxSchemeName]); n == 0 {
		fail(ui.FieldTaxSchemeName, i18n.SupplierFieldNeeded)
	} else if n > maxSchemeName {
		fail(ui.FieldTaxSchemeName, i18n.SupplierFieldInvalid)
	}
	if region := v[ui.FieldTaxSchemeRegion]; region != "" && !taxSchemeRegion(region) {
		fail(ui.FieldTaxSchemeRegion, i18n.TaxSchemeRegionInvalid)
	}
	if utf8.RuneCountInString(v[ui.FieldTaxSchemePattern]) > maxSchemePattern {
		fail(ui.FieldTaxSchemePattern, i18n.SupplierFieldInvalid)
	}
	return len(t.errs) == 0
}

// taxSchemeRegion reports whether v is a region's code without its
// country: one to three capital letters or digits.
func taxSchemeRegion(v string) bool {
	return len(v) <= 3 && strings.Trim(v, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") == ""
}

// taxSchemeSays is where on the form the API's refusal belongs, by its
// code, and in what words.
var taxSchemeSays = map[string]struct {
	field string
	key   i18n.Key
}{
	"partner.tax_scheme_taken":            {ui.FieldTaxSchemeCode, i18n.TaxSchemeProblemTaken},
	"partner.tax_scheme_country_mismatch": {ui.FieldTaxSchemeCode, i18n.TaxSchemeProblemCountry},
	"partner.unknown_country":             {ui.FieldTaxSchemeCountry, i18n.SupplierProblemUnknownCountry},
	"partner.tax_scheme_default_taken":    {ui.FieldTaxSchemeDefault, i18n.TaxSchemeProblemDefault},
	"partner.invalid_tax_scheme_pattern":  {ui.FieldTaxSchemePattern, i18n.TaxSchemeProblemPattern},
}

// refused says the API's refusal at the field it is about, and in the
// form's notice.
func (t taxSchemeTyped) refused(prob gen.Problem, title i18n.Key, m me) *ui.Refusal {
	if say, ok := taxSchemeSays[prob.Code]; ok {
		t.errs[say.field] = ui.FormSaid{Key: say.key}
	}
	return explainIn(i18n.TaxSchemeProblems, title, prob, m)
}

// newTaxScheme is the form that adds a scheme, fresh.
func (s *Server) newTaxScheme(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showNewTaxScheme(w, r, p, m, http.StatusOK, taxSchemeTyped{}, nil)
}

// showNewTaxScheme renders it with status; a person who may not change
// the list gets no form.
func (s *Server) showNewTaxScheme(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t taxSchemeTyped, refused *ui.Refusal) {
	f := ui.TaxSchemeForm{Barred: !m.may(permManageTaxSchemes), Countries: s.lookupList(r.Context(), m, ui.LookupCountry, uuid.Nil), CSRF: p.CSRF,
		Key: uuid.NewString(), Values: t.values, Errors: t.errs, Refusal: refused}
	if f.Barred {
		status = http.StatusForbidden
	}
	s.render(w, r, status, ui.NewTaxScheme(s.page(i18n.TaxSchemeNew, ui.TaxSchemesPath, p, m), f))
}

// addTaxScheme adds the scheme (createTaxNumberScheme): done, the person
// goes to its page; not valid or refused, the form says why with what was
// typed.
func (s *Server) addTaxScheme(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewTaxSchemePath, i18n.TaxSchemesBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := readTaxScheme(r.PostForm)
	if !m.may(permManageTaxSchemes) || !t.check(true) {
		s.showNewTaxScheme(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	v := t.values
	body := &gen.TaxNumberSchemeCreate{Code: v[ui.FieldTaxSchemeCode], CountryCode: v[ui.FieldTaxSchemeCountry], Name: v[ui.FieldTaxSchemeName],
		Region: optText(v[ui.FieldTaxSchemeRegion]), Pattern: optText(v[ui.FieldTaxSchemePattern]), OnMismatch: optText(v[ui.FieldTaxSchemeMismatch]),
		IsDefault: gen.NewOptBool(v[ui.FieldTaxSchemeDefault] != "")}
	res, err := s.API.CreateTaxNumberScheme(r.Context(), body, gen.CreateTaxNumberSchemeParams{IdempotencyKey: key})
	if got, ok := res.(*gen.TaxNumberSchemeHeaders); ok {
		http.Redirect(w, r, ui.TaxSchemePath(got.Response.ID.String())+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createTaxNumberScheme", res, err); show {
		refused := t.refused(prob, i18n.TaxSchemeAddRefused, m)
		s.showNewTaxScheme(w, r, p, m, int(prob.Status), t, refused)
	}
}

// taxSchemeDone are the notices of what was just done.
var taxSchemeDone = map[string]i18n.Key{"created": i18n.TaxSchemeDoneCreated, "changed": i18n.TaxSchemeDoneChanged}

// taxSchemePage is a scheme's page.
func (s *Server) taxSchemePage(w http.ResponseWriter, r *http.Request, p *person) {
	s.showTaxScheme(w, r, p, http.StatusOK, nil, nil)
}

// showTaxScheme reads the scheme and renders its page with status, its
// form holding what the person typed (nil: the scheme as it is) at the
// scheme's version now.
func (s *Server) showTaxScheme(w http.ResponseWriter, r *http.Request, p *person, status int, typed *taxSchemeTyped, refused func(me) *ui.Refusal) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetTaxNumberScheme(r.Context(), gen.GetTaxNumberSchemeParams{ID: id})
	got, ok := res.(*gen.GetTaxNumberSchemeOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, opTaxScheme.ID, res, err, ui.TaxSchemesPath, i18n.TaxSchemeOne, i18n.TaxSchemesRefused, i18n.TaxSchemesBack)
		return
	}
	row := taxSchemeRow(got.Response)
	t := taxSchemeValues(got.Response)
	if typed != nil {
		t = *typed
	}
	f := ui.TaxSchemeForm{Row: &row, Barred: !m.may(permManageTaxSchemes), CSRF: p.CSRF, Key: uuid.NewString(), ETag: got.ETag.Or(""),
		Values: t.values, Errors: t.errs, Done: taxSchemeDone[r.URL.Query().Get("done")]}
	if refused != nil {
		f.Refusal = refused(m)
	}
	s.render(w, r, status, ui.TaxScheme(s.page(i18n.TaxSchemeOne, ui.TaxSchemesPath, p, m), f))
}

// changeTaxScheme changes the scheme at the version the form was drawn
// from (updateTaxNumberScheme): every field as the form holds it, an
// emptied region or pattern as none.
func (s *Server) changeTaxScheme(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.TaxSchemePath(id.String()), i18n.TaxSchemesBack)
	if !ok {
		return
	}
	t := readTaxScheme(r.PostForm)
	if !t.check(false) {
		s.showTaxScheme(w, r, p, http.StatusUnprocessableEntity, &t, nil)
		return
	}
	v := t.values
	body := &gen.TaxNumberSchemeUpdate{Name: gen.NewOptString(v[ui.FieldTaxSchemeName]), Region: textOrNull(v[ui.FieldTaxSchemeRegion]),
		Pattern: textOrNull(v[ui.FieldTaxSchemePattern]), OnMismatch: optText(v[ui.FieldTaxSchemeMismatch]),
		IsDefault: gen.NewOptBool(v[ui.FieldTaxSchemeDefault] != ""), IsActive: gen.NewOptBool(v[ui.FieldTaxSchemeActive] != "")}
	res, err := s.API.UpdateTaxNumberScheme(r.Context(), body, gen.UpdateTaxNumberSchemeParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateTaxNumberSchemeOKHeaders); ok {
		http.Redirect(w, r, ui.TaxSchemePath(id.String())+"?done=changed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateTaxNumberScheme", res, err); show {
		s.showTaxScheme(w, r, p, int(prob.Status), &t, func(m me) *ui.Refusal { return t.refused(prob, i18n.TaxSchemeChangeRefused, m) })
	}
}

// textOrNull is a text the form always sends: null when it is empty.
func textOrNull(v string) gen.OptNilString {
	out := gen.NewOptNilString(v)
	out.Null = v == ""
	return out
}

// unlistedTax is the list of the partners holding a number under a scheme
// that is not in the list, by number, of the scheme the query names.
func (s *Server) unlistedTax(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.UnlistedTaxList{Scheme: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldTaxSchemeCode)))}
	status := http.StatusOK
	if l.Scheme != "" && !taxScheme.MatchString(l.Scheme) {
		l.SchemeError, status = i18n.TaxSchemeCodeInvalid, http.StatusBadRequest
	} else {
		params := gen.ListUnlistedTaxNumbersParams{PageSize: gen.NewOptInt32(taxSchemePageSize)}
		setString(&params.PageToken, q.Get(ui.FieldPage))
		setString(&params.Scheme, l.Scheme)
		res, err := s.API.ListUnlistedTaxNumbers(r.Context(), params)
		page, isPage := res.(*gen.UnlistedTaxNumbersPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, opUnlistedTax.ID, res, err)
			if !show {
				return
			}
			l.Refusal, status = explain(i18n.UnlistedTaxRefused, prob, m), int(prob.Status)
		} else {
			for _, x := range page.Items {
				l.Rows = append(l.Rows, unlistedTaxRow(x))
			}
			l.More = nextList(ui.UnlistedTaxFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.UnlistedTax(s.page(i18n.UnlistedTaxTitle, ui.TaxSchemesPath, p, m), l))
}

// unlistedTaxRow is a partner of the list.
func unlistedTaxRow(x gen.UnlistedTaxNumbers) ui.UnlistedTaxRow {
	row := ui.UnlistedTaxRow{Path: supplierPath(x.PartnerID), Number: x.PartnerNumber, Name: x.PartnerName, Country: x.PartnerCountryCode}
	for _, id := range x.TaxIdentifiers {
		row.Taxes = append(row.Taxes, ui.SupplierTaxID{Scheme: id.Scheme, Last4: id.ValueLast4})
	}
	return row
}
