package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// numberingStack is the workspace in front of a configured tenant whose
// approver reads the number ranges, the configuration versions, the
// change requests and the purchase orders (so their custom fields, which
// the configuration declares, fixture.CostObjectFields).
func numberingStack(t *testing.T) *stack {
	t.Helper()
	return newStack(t, stackOptions{permissions: []string{permReadConfigVersions, permReadConfig, permReadOrders}, extend: fixture.CostObjectFields,
		seed: func(fixture.Env) {}})
}

// numberingFirst is the first link of the page whose address starts with
// prefix, failing the test when there is none.
func numberingFirst(t *testing.T, p page, prefix string) string {
	t.Helper()
	for _, a := range p.all("a", "") {
		if href := attrOf(a, "href"); strings.HasPrefix(href, prefix) {
			return href
		}
	}
	t.Fatalf("got no link starting %s, want one", prefix)
	return ""
}

// TestNumberingAgainstTheAPI: a tenant administrator reads, against the
// real API, company 2000's number ranges and one of them, the
// configuration versions and the active one with a section and the
// purchase orders' custom fields it declares, and the released country
// packs and one of them; each page calls only the operations its
// inventory lists.
func TestNumberingAgainstTheAPI(t *testing.T) {
	t.Parallel()
	s := numberingStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		inventoried(t, route, rec.take())
		p := r.page(t)
		holds(t, path, p.mainText(), wants...)
		return p
	}
	ranges := get("GET /number-ranges", "/number-ranges?legal_entity_id="+s.f.DE.String()+"&fiscal_year=2026", "2000", "2026", "Unused")
	get("GET /number-ranges/{id}", numberingFirst(t, ranges, "/number-ranges/"), "Number range", "Acme")
	versions := get("GET /config-versions", "/config-versions?active=true", "Initial set-up", "Active")
	version := numberingFirst(t, versions, "/config-versions/")
	get("GET /config-versions/{id}", version, "companies", "extensions")
	get("GET /config-versions/{id}", version+"?section=companies", "companies[0]")
	get("GET /custom-fields/{entity}", "/custom-fields/purchase_order", "cost_center", "cost_object")
	packs := get("GET /country-packs", "/country-packs", "Country packs")
	get("GET /country-packs/{country}/{version}", numberingFirst(t, packs, "/country-packs/"), "Legal sources")
	status(t, "the invoices' custom fields without their read", b.get("/custom-fields/supplier_invoice"), http.StatusForbidden)
}
