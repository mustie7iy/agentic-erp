package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/language"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// lookupStub is the API of a company with what the pick lists read: two
// pages of cost centers, a profit center, two accounts, partners the API
// searches itself, a material, the units and two kinds of org unit.
type lookupStub struct {
	st      *stubbed
	company uuid.UUID
}

// namedCenterJSON is a cost center of the company with the code and name.
func namedCenterJSON(company uuid.UUID, code, name string) string {
	return strings.Replace(centerJSON(uuid.New(), company, code), `"name":"Center"`, fmt.Sprintf(`"name":%q`, name), 1)
}

// lookupPermissions are the reads of every list a lookup has today.
var lookupPermissions = []string{permReadCenters, permReadAccounts, permReadSuppliers, permReadMaterials, permReadCompanies}

func newLookupStub(t *testing.T, permissions ...string) lookupStub {
	t.Helper()
	c := lookupStub{company: uuid.New()}
	day := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	partner := func(number, name string) string { return partnerJSON(uuid.New(), number, name) }
	c.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(permissions...)),
		// Two pages, out of order, to be read whole and sorted by code.
		"GET /v1/cost-centers": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page_token") == "" {
				answer(200, `{"items":[`+namedCenterJSON(c.company, "CC-200", "Sales")+`,`+namedCenterJSON(c.company, "MKT", "Events")+`],"next_page_token":"p2"}`)(w, r)
				return
			}
			answer(200, `{"items":[`+namedCenterJSON(c.company, "CC-100", "Marketing <EMEA>")+`]}`)(w, r)
		},
		"GET /v1/profit-centers": answerOf(t, &gen.ProfitCenterPage{Items: []gen.ProfitCenter{{ID: uuid.New(), Version: 1, CreatedAt: day, CreatedBy: uuid.New(),
			UpdatedAt: day, Code: "PC1", Name: "Retail", Responsible: "J", Status: "active", LegalEntityIds: []uuid.UUID{c.company}, Periods: []gen.ProfitCenterPeriod{}}}}),
		"GET /v1/accounts": answer(200, `{"items":[`+accountJSON(1, false)+`,`+accountJSON(2, true)+`]}`),
		// The API's own search: by the start of a name, or a whole number.
		"GET /v1/business-partners": func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			switch {
			case q.Has("name_prefix") && utf8.RuneCountInString(q.Get("name_prefix")) < minNamePrefix, utf8.RuneCountInString(q.Get("number")) > maxSupplierNumber:
				answer(400, problemJSON(400, "platform.invalid_request"))(w, r) // as the API's own validation answers
			case q.Get("name_prefix") != "":
				answer(200, `{"items":[`+partner("BP200", "Sam Sales and Partners Ltd")+`]}`)(w, r)
			case q.Get("number") != "":
				answer(200, `{"items":[`+partner("BP100", "Acme Supplies")+`]}`)(w, r)
			default:
				answer(200, `{"items":[`+partner("BP300", "Zed")+`,`+partner("BP100", "Acme Supplies")+`],"next_page_token":"more"}`)(w, r)
			}
		},
		"GET /v1/materials":        answer(200, `{"items":[`+materialJSON(uuid.New(), "M-100", "Bolt M8")+`]}`),
		"GET /v1/units-of-measure": answer(200, `{"items":[{"code":"EA","name":"Each","dimension":"count","standard":true,"retired":false},{"code":"KG","name":"Kilogram","dimension":"mass","standard":true,"retired":false}]}`),
		"GET /v1/org-units": func(w http.ResponseWriter, r *http.Request) {
			kind := r.URL.Query().Get("kind")
			answer(200, `{"items":[`+orgUnitJSON(uuid.New(), c.company, kind, strings.ToUpper(kind[:1])+"100", "")+`]}`)(w, r)
		},
	}}
	return c
}

// asks is a lookup's address: the kind, what the field named exp holds,
// and more of the query.
func (c lookupStub) asks(kind, typed string, more ...string) string {
	q := url.Values{ds.PickQuery: {"exp"}, "exp": {typed}, ui.FieldCompany: {c.company.String()}}
	for i := 0; i+1 < len(more); i += 2 {
		q.Set(more[i], more[i+1])
	}
	return ui.LookupPath(kind) + "?" + q.Encode()
}

// TestLookup: each kind answers its entries, code and name, as options,
// by code: those whose code or name begins with what was typed, whatever
// the case, read over every page of the API's list; a company's list
// asked without a company is empty; partners are searched by the API,
// by name and by number; a drop-down's options start with its empty
// choice and keep the value held only when the list holds it; and the
// lists the workspace ships are answered to anyone signed in.
func TestLookup(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	_, b, _ := stubStack(t, c.st)
	opt := func(code, label string) string { return `<option value="` + code + `">` + label + `</option>` }
	for name, tc := range map[string]struct {
		path string
		want string
	}{
		"cost centers, nothing typed: the first page": {c.asks(ui.LookupCostCenter, ""), opt("CC-200", "CC-200 Sales") + opt("MKT", "MKT Events")},
		"cost centers by the start of a code":         {c.asks(ui.LookupCostCenter, "cc-"), opt("CC-100", "CC-100 Marketing &lt;EMEA&gt;") + opt("CC-200", "CC-200 Sales")},
		"cost centers by the start of a name":         {c.asks(ui.LookupCostCenter, " mark "), opt("CC-100", "CC-100 Marketing &lt;EMEA&gt;")},
		"cost centers by a name and a code alike":     {c.asks(ui.LookupCostCenter, "m"), opt("CC-100", "CC-100 Marketing &lt;EMEA&gt;") + opt("MKT", "MKT Events")},
		"cost centers, no match":                      {c.asks(ui.LookupCostCenter, "zz"), ""},
		"cost centers without a company":              {c.asks(ui.LookupCostCenter, "cc", ui.FieldCompany, ""), ""},
		"profit centers":                              {c.asks(ui.LookupProfitCenter, "ret"), opt("PC1", "PC1 Retail")},
		"accounts":                                    {c.asks(ui.LookupAccount, "100002"), opt("100002", "100002 An account named at the length of a long one, 2")},
		"suppliers, nothing typed":                    {c.asks(ui.LookupSupplier, ""), opt("BP100", "BP100 Acme Supplies") + opt("BP300", "BP300 Zed")},
		"employees by the start of a name":            {c.asks(ui.LookupEmployee, "sam"), opt("BP200", "BP200 Sam Sales and Partners Ltd")},
		"suppliers by one character, a number alone":  {c.asks(ui.LookupSupplier, "s"), ""},
		"suppliers by a text longer than a number":    {c.asks(ui.LookupSupplier, "sam sales and partners"), opt("BP200", "BP200 Sam Sales and Partners Ltd")},
		"customers by a whole number":                 {c.asks(ui.LookupCustomer, "BP100"), opt("BP100", "BP100 Acme Supplies")},
		"materials":                                   {c.asks(ui.LookupMaterial, "bolt"), opt("M-100", "M-100 Bolt M8")},
		"units":                                       {c.asks(ui.LookupUnit, "k"), opt("KG", "KG Kilogram")},
		"plants":                                      {c.asks(ui.LookupPlant, ""), opt("P100", "P100 Unit")},
		"storage locations":                           {c.asks(ui.LookupStorageLocation, ""), opt("S100", "S100 Unit")},
		"currencies":                                  {c.asks(ui.LookupCurrency, "ca"), opt("CAD", "CAD")},
		"countries, by name":                          {c.asks(ui.LookupCountry, "united a"), opt("AE", "AE United Arab Emirates")},
		"languages, by name":                          {c.asks(ui.LookupLanguage, "fra"), opt("gur", "gur Frafra")},
		"a drop-down's options, the value held":       {c.asks(ui.LookupUnit, "KG", ds.PickChoose, ds.PickOptional), `<option value="">None</option>` + opt("EA", "EA Each") + `<option selected value="KG">KG Kilogram</option>`},
		"a drop-down's options, another company's value": {c.asks(ui.LookupCostCenter, "OLD", ds.PickChoose, ds.PickRequired),
			`<option selected value="">Choose</option>` + opt("CC-100", "CC-100 Marketing &lt;EMEA&gt;") + opt("CC-200", "CC-200 Sales") + opt("MKT", "MKT Events")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := b.get(tc.path)
			status(t, name, r, http.StatusOK)
			if r.body != tc.want {
				t.Errorf("got %s, want %s", r.body, tc.want)
			}
			if got := r.header.Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control: got %q, want no-store", got)
			}
		})
	}
}

// TestLookupLongText: a text longer than a code or a name is searched by
// its first lookupLongest characters, cut between characters.
func TestLookupLongText(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	_, b, _ := stubStack(t, c.st)
	typed := strings.Repeat("é", lookupLongest+5)
	status(t, "a long text", b.get(c.asks(ui.LookupSupplier, typed)), http.StatusOK)
	c.st.mu.Lock()
	defer c.st.mu.Unlock()
	asked := map[string]bool{}
	for _, q := range c.st.queries {
		if q.Has("role") { // the partners' reads, not the person's
			asked[q.Get("name_prefix")+"|"+q.Get("number")+"|"+q.Get("role")] = true
		}
	}
	cut := strings.Repeat("é", lookupLongest)
	if !asked[cut+"||supplier"] || len(asked) != 1 {
		t.Errorf("a long text: the API was asked %v, want the suppliers by the first %d characters as a name alone", asked, lookupLongest)
	}
}

// TestLookupMatches: a search is answered its first lookupMatches
// matches, and a list longer than a search reads is searched in the
// pages read, which the log says.
func TestLookupMatches(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	pages := 0
	c.st.routes["GET /v1/cost-centers"] = func(w http.ResponseWriter, r *http.Request) {
		pages++ // one request at a time: the test's own
		var items []string
		for i := range 10 {
			items = append(items, namedCenterJSON(c.company, fmt.Sprintf("CC-%d%d", pages, i), "Center"))
		}
		answer(200, `{"items":[`+strings.Join(items, ",")+`],"next_page_token":"next"}`)(w, r)
	}
	s, b, _ := stubStack(t, c.st)
	r := b.get(c.asks(ui.LookupCostCenter, "cc"))
	status(t, "a long list", r, http.StatusOK)
	if got := strings.Count(r.body, "<option"); got != lookupMatches || pages != lookupPages {
		t.Errorf("a long list: got %d matches from %d pages, want %d from %d", got, pages, lookupMatches, lookupPages)
	}
	holds(t, "the log", s.logs.String(), "a pick list is longer than a search reads", "listCostCenters")
	if pages = 0; b.get(c.asks(ui.LookupCostCenter, "")).status != http.StatusOK || pages != 1 {
		t.Errorf("nothing typed: got %d pages read, want the first alone", pages)
	}
}

// TestLookupRefusals: a kind the workspace does not list is no page; a
// person who may not read a kind's list is answered 403 and nothing, the
// API not asked; a company that is no id 400; a list the API refuses or
// cannot answer 502, logged; and a person who is not signed in is sent
// to sign in.
func TestLookupRefusals(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, permReadCenters, permReadSuppliers)
	s, b, _ := stubStack(t, c.st)
	status(t, "an unknown kind", b.get(c.asks("tax-code", "")), http.StatusNotFound)
	c.st.mu.Lock()
	c.st.queries = nil
	c.st.mu.Unlock()
	for name, kind := range map[string]string{"accounts": ui.LookupAccount, "materials": ui.LookupMaterial, "plants": ui.LookupPlant} {
		r := b.get(c.asks(kind, ""))
		if r.status != http.StatusForbidden || r.body != "" {
			t.Errorf("%s, not permitted: got %d %q, want 403 and nothing", name, r.status, r.body)
		}
	}
	c.st.mu.Lock()
	calls := len(c.st.queries)
	c.st.mu.Unlock()
	if calls != 3 {
		t.Errorf("not permitted: got %d API calls, want the person read each time and no list", calls)
	}
	if r := b.get(c.asks(ui.LookupCostCenter, "", ui.FieldCompany, "x")); r.status != http.StatusBadRequest || r.body != "" {
		t.Errorf("a company that is no id: got %d %q, want 400 and nothing", r.status, r.body)
	}
	c.st.routes["GET /v1/cost-centers"] = answer(403, problemJSON(403, "identity.permission_missing"))
	if r := b.get(c.asks(ui.LookupCostCenter, "")); r.status != http.StatusBadGateway || r.body != "" {
		t.Errorf("refused by the API: got %d %q, want 502 and nothing", r.status, r.body)
	}
	holds(t, "the log", s.logs.String(), "a pick list could not be read", "listCostCenters")
	c.st.routes["GET /v1/business-partners"] = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("number") != "" {
			rfqUnavailable(w, r)
			return
		}
		answer(200, `{"items":[]}`)(w, r)
	}
	status(t, "the search by number unanswered", b.get(c.asks(ui.LookupSupplier, "BP1")), http.StatusBadGateway)
	c.st.routes["GET /v1/business-partners"] = rfqUnavailable
	status(t, "the search by name unanswered", b.get(c.asks(ui.LookupSupplier, "BP1")), http.StatusBadGateway)
	c.st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "the person unread", b.get(c.asks(ui.LookupCurrency, "")), http.StatusServiceUnavailable)
	if r := s.browser().get(c.asks(ui.LookupCurrency, "")); r.status != http.StatusSeeOther || !strings.HasPrefix(r.location(), "/login?") {
		t.Errorf("not signed in: got %d to %q, want 303 to the sign-in", r.status, r.location())
	}
}

// TestLookupCallsItsInventory: every kind's lookup calls only operations
// the route's inventory lists (Screens).
func TestLookupCallsItsInventory(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	s, b, _ := stubStack(t, c.st)
	router, err := gen.NewServer(gen.UnimplementedHandler{}, anyToken{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(c.st)
	t.Cleanup(srv.Close)
	rec := &recorded{next: http.DefaultTransport, router: router, ids: map[string]bool{}}
	if s.srv.API, err = NewAPI(srv.URL, &http.Client{Transport: rec}); err != nil {
		t.Fatal(err)
	}
	for kind := range lookupKinds() {
		status(t, kind, b.get(c.asks(kind, "a")), http.StatusOK)
		inventoried(t, "GET /lookups/{kind}", rec.take())
	}
}

// TestLookupLists: a form's drop-down is read with the form, for a
// company's list the company's; a kind the workspace does not list, a
// list the person may not read and one that could not be read leave the
// field typed, the last two saying so.
func TestLookupLists(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	s, _, _ := stubStack(t, c.st)
	ctx := WithToken(context.Background(), "the person's") // the stub asks for none
	all := me{permissions: map[string]bool{permReadCenters: true, permReadMaterials: true}}
	if l := s.srv.lookupList(ctx, all, ui.LookupCostCenter, c.company); !l.Listed || l.Unread || len(l.Entries) != 3 || l.Entries[0] != (ds.Entry{Code: "CC-100", Name: "Marketing <EMEA>"}) {
		t.Errorf("a company's cost centers: got %+v, want the three, by code", l)
	}
	if l := s.srv.lookupList(ctx, all, ui.LookupCostCenter, uuid.Nil); !l.Listed || l.Unread || len(l.Entries) != 0 {
		t.Errorf("no company chosen: got %+v, want an empty list", l)
	}
	if l := s.srv.lookupList(ctx, all, ui.LookupCurrency, uuid.Nil); l.Unread || len(l.Entries) < 100 {
		t.Errorf("the currencies: got %d, want the list the workspace ships", len(l.Entries))
	}
	if l := s.srv.lookupList(ctx, all, ui.LookupTaxCode, c.company); l.Listed || l.Unread || l.Kind != ui.LookupTaxCode {
		t.Errorf("a kind not listed: got %+v, want it left typed", l)
	}
	if l := s.srv.lookupList(ctx, me{}, ui.LookupUnit, uuid.Nil); !l.Listed || !l.Unread || l.Entries != nil {
		t.Errorf("a person who may not read the units: got %+v, want it unread and nothing read", l)
	}
	c.st.routes["GET /v1/units-of-measure"] = rfqUnavailable
	if l := s.srv.lookupList(ctx, all, ui.LookupUnit, uuid.Nil); !l.Listed || !l.Unread {
		t.Errorf("a list that could not be read: got %+v, want it unread", l)
	}
}

// TestShippedLists: the currencies are the ISO 4217 codes in use, each
// once, by code; the countries and languages are named in the request's
// language, in English where CLDR has no names in it.
func TestShippedLists(t *testing.T) {
	t.Parallel()
	codes := map[string]int{}
	for i, e := range currencies(context.Background()) {
		if codes[e.Code]++; e.Name != "" || len(e.Code) != 3 || (i > 0 && currencies(context.Background())[i-1].Code >= e.Code) {
			t.Errorf("currency %d: got %+v, want a code alone, after the one before it", i, e)
		}
	}
	for _, code := range []string{"AED", "CAD", "EUR", "USD"} {
		if codes[code] != 1 {
			t.Errorf("currency %s: got it %d times, want once", code, codes[code])
		}
	}
	named := func(list []ds.Entry, code string) string {
		for _, e := range list {
			if e.Code == code {
				return e.Name
			}
		}
		return ""
	}
	cat, err := i18n.Load(false)
	if err != nil {
		t.Fatal(err)
	}
	french := i18n.With(context.Background(), cat.Match("fr-CA"))
	unnamed := i18n.With(context.Background(), i18n.Locale{Tag: language.MustParse("tlh")})
	for name, tc := range map[string]struct{ got, want string }{
		"a country, no locale":        {named(countries(context.Background()), "DE"), "Germany"},
		"a country, in French":        {named(countries(french), "DE"), "Allemagne"},
		"a country, no names in CLDR": {named(countries(unnamed), "AE"), "United Arab Emirates"},
		"a region that is no country": {named(countries(context.Background()), "001"), ""},
		"a language, no locale":       {named(languages(context.Background()), "ar"), "Arabic"},
		"a language, in French":       {named(languages(french), "ar"), "arabe"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: got %q, want %q", name, tc.got, tc.want)
		}
	}
}
