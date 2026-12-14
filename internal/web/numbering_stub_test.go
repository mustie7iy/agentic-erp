package web

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// numberingStub is the API of a tenant administrator who reads company
// 2000's number ranges (an unused one, one in use and an exhausted one,
// with a next page), two configuration versions (the active one from a
// change request, restoring the first, with a section of thirty settings
// and custom fields of three entities), a purchase order's custom fields
// and two released country packs, one not signed off.
type numberingStub struct {
	company, rng, active, first, change, by uuid.UUID
}

func newNumberingStub() numberingStub {
	u := uuid.New
	return numberingStub{company: u(), rng: u(), active: u(), first: u(), change: u(), by: u()}
}

// numberingPerms are every permission the lane's pages read with.
var numberingPerms = []string{permReadConfigVersions, permReadConfig, permReadCompanies, permReadOrders}

// numberingRangeJSON is a range of company 2000 from first to last whose
// next number is next.
func (x numberingStub) numberingRangeJSON(id uuid.UUID, docType string, first, last, next int64) string {
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-09T14:03:11Z","created_by":%q,"updated_at":"2026-10-10T09:00:00Z",
		"legal_entity_id":%q,"document_type":%q,"fiscal_year":2026,"prefix":"51","first_value":%d,"last_value":%d,"next_value":%d,
		"is_gapless":true}`, id, x.by, x.company, docType, first, last, next)
}

// numberingDocument is a configuration document: thirty companies'
// codes, a tenant's settings of every kind of value, and the extensions
// of three entities, one the workspace does not know.
func numberingDocument() string {
	companies := make([]string, 30)
	for i := range companies {
		companies[i] = fmt.Sprintf(`{"code":"%d"}`, 1000+i)
	}
	return `{"companies":[` + strings.Join(companies, ",") + `],"tenant":{"name":"Acme","rate":0.05,"strict":true,"note":null,"tags":[],"more":{}},
		"extensions":{"purchase_order":{},"supplier_invoice":{},"vehicle":{}}}`
}

// numberingVersionJSON is a configuration version.
func (x numberingStub) numberingVersionJSON(id uuid.UUID, number int, active bool, extra string) string {
	return fmt.Sprintf(`{"id":%q,"number":%d,"source":"bootstrap","is_active":%t,"document":%s,"activated_at":"2026-10-09T14:03:11Z",
		"activated_by":%q%s}`, id, number, active, numberingDocument(), x.by, extra)
}

// numberingPackJSON is a released country pack, signed off or not.
func numberingPackJSON(country, version string, signed bool) string {
	sign := ""
	if signed {
		sign = `,"sign_off":{"tax_specialist":"A. Specialist","date":"2026-11-09"}`
	}
	return fmt.Sprintf(`{"country":%q,"version":%q,"name":"Pack %s","valid_from":"2026-01-01",
		"hash":"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08","signed_off":%t%s,
		"sources":[{"title":"Federal Decree-Law No. 8 of 2017","url":"https://example.invalid/vat","retrieved":"2026-09-01"}],
		"contents":{"accounts":42,"tax_codes":6,"holidays":11,"number_ranges":4,"payment_terms":3,"retention_rules":1},
		"retention":[{"kind":"journal_entry","years":5,"source":"Article 78"}]}`, country, version, country, signed, sign)
}

// stub is the API's answers.
func (x numberingStub) stub() *stubbed {
	active := x.numberingVersionJSON(x.active, 2, true, fmt.Sprintf(`,"source":"change_request","change_request_id":%q,"restored_from":1`, x.change))
	active = strings.Replace(active, `"source":"bootstrap",`, "", 1)
	schema := `{"entity":"purchase_order","version":2,"config_version":2,"schema":{"type":"object","additionalProperties":false,"required":["budget_code"],
		"properties":{"budget_code":{"type":"string","maxLength":20,"title":"Budget code","x-pii":"none"},
		"priority":{"type":"integer","minimum":1,"maximum":5,"enum":["1","5"],"x-pii":"personal"}}}}`
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(numberingPerms...)),
		"GET /v1/legal-entities":  answer(200, `{"items":[`+companyJSON(x.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/principal-names": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"kind":"human","display_name":"Priya Patel"}]}`, x.by)),
		"GET /v1/number-ranges": answer(200, `{"next_page_token":"t2","items":[`+x.numberingRangeJSON(x.rng, "supplier_invoice", 1, 99, 1)+`,`+
			x.numberingRangeJSON(uuid.New(), "purchase_order", 1, 99, 42)+`,`+x.numberingRangeJSON(uuid.New(), "journal_entry", 1, 99, 100)+`]}`),
		"GET /v1/number-ranges/": answer(200, x.numberingRangeJSON(x.rng, "supplier_invoice", 1, 99, 42)),
		"GET /v1/config-versions": answer(200, `{"next_page_token":"t2","items":[`+active+`,`+
			x.numberingVersionJSON(x.first, 1, false, "")+`]}`),
		"GET /v1/config-versions/": answer(200, active),
		"GET /v1/schemas/":         answer(200, schema),
		"GET /v1/country-packs": answer(200, `{"next_page_token":"t2","items":[`+numberingPackJSON("AE", "2026.6", true)+`,`+
			numberingPackJSON("CA", "2026.9", false)+`]}`),
	}}
}

// TestNumberingStubbed: each list and page shows what the API returns and
// asks for what its address names: the ranges' company by code and their
// state as their numbers tell it, a range's company and who set it up, a
// version's source, its change request and the version it restores, a
// section's settings a page at a time as the document writes them, the
// custom fields each entity's read allows, a field's limits, and a pack's
// sign-off, sources and retention.
func TestNumberingStubbed(t *testing.T) {
	t.Parallel()
	x := newNumberingStub()
	st := x.stub()
	_, b, _ := stubStack(t, st)
	c := x.company.String()

	p := b.get("/number-ranges?legal_entity_id=" + c + "&document_type=supplier_invoice&fiscal_year=2026").page(t)
	holds(t, "the ranges", p.mainText(), "supplier_invoice 2000 2026 51", "Unused", "In use", "Exhausted")
	wantAsked(t, "the ranges", st.asked("document_type"), map[string]string{"legal_entity_id": c, "document_type": "supplier_invoice",
		"fiscal_year": "2026", "page_size": "25"})
	if next := nextPageOf(p, 0); !strings.Contains(next, "page=t2") || !strings.Contains(next, "document_type=supplier_invoice") {
		t.Errorf("the ranges' next page: got %q, want the API's token with the filters", next)
	}

	rp := b.get("/number-ranges/" + x.rng.String()).page(t)
	holds(t, "a range", rp.mainText(), "supplier_invoice", "Acme GmbH", "2000", "1 to 99", "42", "Priya Patel", "change request")
	numberingLinks(t, "a range", rp, "/companies/"+c, "/change-requests")

	vl := b.get("/config-versions?number=2&active=true").page(t)
	holds(t, "the versions", vl.mainText(), "2 Change request Active", "1 Initial set-up Not active", "Priya Patel")
	wantAsked(t, "the versions", st.asked("is_active"), map[string]string{"number": "2", "is_active": "true", "page_size": "25"})
	numberingLinks(t, "the versions", vl, "/change-requests/"+x.change.String(), "/config-versions/"+x.active.String())
	b.get("/config-versions?active=false")
	wantAsked(t, "the inactive versions", st.asked("is_active"), map[string]string{"is_active": "false"})

	v := "/config-versions/" + x.active.String()
	vp := b.get(v).page(t)
	holds(t, "a version", vp.mainText(), "companies 30", "extensions 3", "tenant 6", "Version 1")
	numberingLinks(t, "a version", vp, "/custom-fields/purchase_order", "/custom-fields/vehicle", "/config-versions?number=1",
		v+"?section=companies")
	for _, a := range vp.all("a", "") {
		if attrOf(a, "href") == "/custom-fields/supplier_invoice" {
			t.Errorf("a version: got the supplier invoices' custom fields linked, want none for a person who may not read invoices")
		}
	}
	sp := b.get(v + "?section=companies&at=25").page(t)
	holds(t, "a section's last page", sp.mainText(), "companies[25].code 1025", "companies[29].code 1029", "26 to 30 of 30")
	numberingLinks(t, "a section's last page", sp, v+"?at=0&section=companies")
	holds(t, "a section's first page", b.get(v+"?section=companies").page(t).mainText(), "companies[0].code 1000", "1 to 25 of 30")
	holds(t, "every kind of value", b.get(v+"?section=tenant").page(t).mainText(), "tenant.more {}", "tenant.name Acme", "tenant.note null",
		"tenant.rate 0.05", "tenant.strict true", "tenant.tags []")

	cf := b.get("/custom-fields/purchase_order").page(t)
	holds(t, "the custom fields", cf.mainText(), "budget_code Budget code string Yes", "At most 20 characters", "priority", "At least 1", "At most 5", "One of 1, 5",
		"Personal")
	numberingLinks(t, "the custom fields", cf, "/config-versions?number=2")

	pl := b.get("/country-packs?country=ae").page(t)
	holds(t, "the packs", pl.mainText(), "Pack AE AE 2026.6", "Signed off", "Not signed off")
	wantAsked(t, "the packs", st.asked("country"), map[string]string{"country": "AE", "page_size": "25"})
	holds(t, "a pack", b.get("/country-packs/AE/2026.6").page(t).mainText(), "A. Specialist", "2026-11-09", "Federal Decree-Law No. 8 of 2017",
		"journal_entry 5 Article 78", "42")
	wantAsked(t, "a pack", st.asked("country"), map[string]string{"country": "AE", "page_size": "500"})
	holds(t, "a pack not signed off", b.get("/country-packs/CA/2026.9").page(t).mainText(), "Not signed off")
}

// numberingLinks checks that the page links every address.
func numberingLinks(t *testing.T, what string, p page, wants ...string) {
	t.Helper()
	links := map[string]bool{}
	for _, a := range p.all("a", "") {
		links[attrOf(a, "href")] = true
	}
	for _, want := range wants {
		if !links[want] {
			t.Errorf("%s: got no link to %s among %v", what, want, links)
		}
	}
}

// TestNumberingWithoutTheirReads: a person who may read neither the
// change requests nor the companies sees a range by its company's code,
// with no change request linked, and a version without its change request
// or a custom field of an entity they may not read.
func TestNumberingWithoutTheirReads(t *testing.T) {
	t.Parallel()
	x := newNumberingStub()
	st := x.stub()
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadConfigVersions))
	st.routes["GET /v1/legal-entities"] = answer(403, problemJSON(403, "identity.permission_missing"))
	_, b, _ := stubStack(t, st)
	for _, path := range []string{"/number-ranges/" + x.rng.String(), "/config-versions", "/config-versions/" + x.active.String()} {
		p := b.get(path)
		status(t, path, p, http.StatusOK)
		for _, a := range p.page(t).all("a", "") {
			href := attrOf(a, "href")
			if strings.HasPrefix(href, "/change-requests") || strings.HasPrefix(href, "/companies/") || href == "/custom-fields/purchase_order" {
				t.Errorf("%s: got a link to %s, want none the person may not follow", path, href)
			}
		}
	}
	holds(t, "a range without its company", b.get("/number-ranges/"+x.rng.String()).page(t).mainText(), "supplier_invoice")
	holds(t, "an unknown entity's fields stay linked", b.get("/config-versions/"+x.active.String()).page(t).mainText(), "vehicle")
}

// TestNumberingRefused: a filter or an address typed wrong is said
// without asking the API; the API's refusal by its code in the lane's
// words; what is not there is not found.
func TestNumberingRefused(t *testing.T) {
	t.Parallel()
	x := newNumberingStub()
	forbidden := answer(403, problemJSON(403, "identity.permission_missing"))
	down := answer(500, problemJSON(500, "platform.internal"))
	missing := answer(404, problemJSON(404, "request.not_found"))
	v := "/config-versions/" + x.active.String()
	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		path   string
		status int
		want   string
		asked  bool
	}{
		"bad company":       {"", nil, "/number-ranges?legal_entity_id=x", 400, "A filter in the address is not valid.", false},
		"bad type":          {"", nil, "/number-ranges?document_type=Supplier", 400, "small letters and underscores", false},
		"bad year":          {"", nil, "/number-ranges?fiscal_year=12", 400, "Enter a fiscal year of four digits", false},
		"ranges refused":    {"GET /v1/number-ranges", forbidden, "/number-ranges", 403, "You do not have the permission this needs.", true},
		"ranges down":       {"GET /v1/number-ranges", down, "/number-ranges", 503, "", true},
		"range id":          {"", nil, "/number-ranges/x", 404, "", false},
		"range refused":     {"GET /v1/number-ranges/", forbidden, "/number-ranges/" + x.rng.String(), 403, "permission", true},
		"range missing":     {"GET /v1/number-ranges/", missing, "/number-ranges/" + x.rng.String(), 404, "", true},
		"bad number":        {"", nil, "/config-versions?number=0", 400, "", false},
		"bad state":         {"", nil, "/config-versions?active=maybe", 400, "A filter in the address is not valid.", false},
		"versions refused":  {"GET /v1/config-versions", forbidden, "/config-versions", 403, "permission", true},
		"versions down":     {"GET /v1/config-versions", down, "/config-versions", 503, "", true},
		"version id":        {"", nil, "/config-versions/x", 404, "", false},
		"version refused":   {"GET /v1/config-versions/", forbidden, v, 403, "permission", true},
		"version missing":   {"GET /v1/config-versions/", missing, v, 404, "", true},
		"no section":        {"", nil, v + "?section=nowhere", 400, "The configuration has no such section", true},
		"beyond section":    {"", nil, v + "?section=companies&at=30", 400, "The configuration has no such section", true},
		"bad first":         {"", nil, v + "?section=companies&at=x", 400, "The configuration has no such section", true},
		"fields refused":    {"GET /v1/schemas/", forbidden, "/custom-fields/purchase_order", 403, "permission", true},
		"fields missing":    {"GET /v1/schemas/", missing, "/custom-fields/vehicle", 404, "", true},
		"bad country":       {"", nil, "/country-packs?country=A1", 400, "two letters", false},
		"packs refused":     {"GET /v1/country-packs", forbidden, "/country-packs", 403, "permission", true},
		"packs down":        {"GET /v1/country-packs", down, "/country-packs", 503, "", true},
		"pack country":      {"", nil, "/country-packs/ae/2026.6", 404, "", false},
		"pack version":      {"", nil, "/country-packs/AE/2026", 404, "", false},
		"pack not released": {"", nil, "/country-packs/AE/2026.7", 404, "", true},
		"pack refused":      {"GET /v1/country-packs", forbidden, "/country-packs/AE/2026.6", 403, "permission", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := x.stub()
			if tc.route != "" {
				st.routes[tc.route] = tc.answer
			}
			var calls atomic.Int32
			for _, read := range []string{"GET /v1/number-ranges", "GET /v1/number-ranges/", "GET /v1/config-versions", "GET /v1/config-versions/",
				"GET /v1/schemas/", "GET /v1/country-packs"} {
				h := st.routes[read]
				st.routes[read] = func(w http.ResponseWriter, r *http.Request) { calls.Add(1); h(w, r) }
			}
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
			if got := calls.Load() > 0; got != tc.asked {
				t.Errorf("the API asked: got %v, want %v", got, tc.asked)
			}
		})
	}
}

// TestNumberingWithoutMe: when the person cannot be read, each of the
// lane's pages says the workspace is unavailable.
func TestNumberingWithoutMe(t *testing.T) {
	t.Parallel()
	x := newNumberingStub()
	st := x.stub()
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	_, b, _ := stubStack(t, st)
	for _, path := range []string{"/number-ranges", "/number-ranges/" + x.rng.String(), "/config-versions", "/config-versions/" + x.active.String(),
		"/custom-fields/purchase_order", "/country-packs", "/country-packs/AE/2026.6"} {
		status(t, path, b.get(path), http.StatusServiceUnavailable)
	}
}

// TestNumberingDocumentParts: a value that is no JSON is shown as it
// came; extensions that are no object link nothing; a schema whose parts
// the contract does not describe shows no field rather than a wrong one.
func TestNumberingDocumentParts(t *testing.T) {
	t.Parallel()
	if got := numberingFlatten("x", []byte("{")); len(got) != 1 || got[0].Value != "{" {
		t.Errorf("a value that is no JSON: got %v, want it as it came", got)
	}
	if got := numberingCustomLinks([]byte("[]"), me{}); got != nil {
		t.Errorf("extensions that are a list: got %v, want no link", got)
	}
	for name, schema := range map[string]string{"properties": `[]`, "required": `{}`} {
		if got := numberingFields(gen.CustomFieldSchemaSchema{name: []byte(schema)}); got != nil {
			t.Errorf("a schema whose %s is wrong: got %v, want no field", name, got)
		}
	}
}
