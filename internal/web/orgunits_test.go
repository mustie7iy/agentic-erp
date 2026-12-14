package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// orgUnitData is what orgUnitStack's tenant holds.
type orgUnitData struct {
	company, plant, location string // company 2000's id, its plant P100 and storage location P100S
}

// orgUnitStack is the workspace in front of a configured tenant whose
// person may manage the organisation: company 2000's active plant P100
// and storage location P100S under it, as fixture's Plant makes them.
func orgUnitStack(t *testing.T) (*stack, *orgUnitData) {
	t.Helper()
	d := &orgUnitData{}
	s := newStack(t, stackOptions{permissions: []string{"tenancy.org.manage"}, seed: func(f fixture.Env) {
		plant, location := f.Plant(t, f.DE, "P100")
		d.company, d.plant, d.location = f.DE.String(), plant.String(), location.String()
	}})
	return s, d
}

// TestOrgUnits: against the real API, the list shows the company's
// units; the plant's page shows the storage location under it; a new
// storage location is created under the plant, and its form sent again
// with the same key replays it rather than creating a second; a code
// taken is refused in the form's words; the new unit is renamed,
// activated, blocked with a reason and unblocked; a new company is
// created inactive, activated and renamed. Each route calls only what its
// inventory lists.
func TestOrgUnits(t *testing.T) {
	t.Parallel()
	s, d := orgUnitStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	list := b.get("/org-units?legal_entity_id=" + d.company)
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /org-units", rec.take())
	holds(t, "the list", list.page(t).mainText(), "P100", "P100S", "Acme GmbH", "Plant", "Storage location")
	plant := "/org-units/" + d.plant
	page := b.get(plant)
	status(t, "the plant", page, http.StatusOK)
	inventoried(t, "GET /org-units/{id}", rec.take())
	holds(t, "the plant", page.page(t).raw, `href="/org-units/`+d.location+`"`)

	form := formTo(b.get("/org-units/new?legal_entity_id="+d.company).page(t), "/org-units/new")
	inventoried(t, "GET /org-units/new", rec.take())
	create := url.Values{"csrf_token": {field(form, "csrf_token")}, "idempotency_key": {field(form, "idempotency_key")}, "legal_entity_id": {d.company},
		"kind": {"storage_location"}, "code": {"cold"}, "name": {"Cold store"}, "parent_id": {d.plant}}
	created := b.do(http.MethodPost, "/org-units/new", create)
	status(t, "created", created, http.StatusSeeOther)
	inventoried(t, "POST /org-units/new", rec.take())
	again := b.do(http.MethodPost, "/org-units/new", create)
	status(t, "sent again", again, http.StatusSeeOther)
	if again.location() != created.location() {
		t.Errorf("sent again: got %q, want the first replayed at %q", again.location(), created.location())
	}
	if n := strings.Count(b.get(plant).page(t).mainText(), "COLD"); n != 1 {
		t.Errorf("sent again: got %d units COLD under the plant, want 1", n)
	}
	rec.take()
	create.Set("idempotency_key", field(formTo(b.get("/org-units/new").page(t), "/org-units/new"), "idempotency_key"))
	taken := b.do(http.MethodPost, "/org-units/new", create)
	status(t, "a code taken", taken, http.StatusConflict)
	holds(t, "a code taken", taken.page(t).mainText(), "The org unit was not created", "already has this code")
	rec.take()

	unit := strings.TrimSuffix(created.location(), "?done=created")
	// send posts the form to path that from's page holds.
	send := func(from, path string, v url.Values) response {
		f := formTo(b.get(from).page(t), path)
		rec.take()
		for _, name := range []string{"csrf_token", "idempotency_key", "if_match"} {
			v.Set(name, field(f, name))
		}
		return b.do(http.MethodPost, path, v)
	}
	renamed := send(unit+"/edit", unit+"/edit", url.Values{"name": {"Cold room"}, "parent_id": {d.plant}})
	status(t, "renamed", renamed, http.StatusSeeOther)
	inventoried(t, "POST /org-units/{id}/edit", rec.take())
	for _, step := range []struct {
		verb, done string
		v          url.Values
	}{{"activate", "The org unit is active.", url.Values{}}, {"block", "The org unit is blocked.", url.Values{"comment": {"Stocktake"}}},
		{"unblock", "The org unit is unblocked.", url.Values{}}} {
		r := send(unit, unit+"/"+step.verb, step.v)
		status(t, step.verb, r, http.StatusSeeOther)
		inventoried(t, "POST /org-units/{id}/"+step.verb, rec.take())
		holds(t, step.verb, b.get(r.location()).page(t).mainText(), step.done, "Cold room")
		rec.take()
	}

	companies := b.get("/companies")
	holds(t, "the companies", companies.page(t).raw, `href="/companies/new"`)
	rec.take()
	newCompany := b.get("/companies/new").page(t)
	form = formTo(newCompany, "/companies/new")
	inventoried(t, "GET /companies/new", rec.take())
	// Companies 1000 and 2000 keep calendars of their own: the form chooses
	// neither, and the new company shares company 2000's.
	calendar := regexp.MustCompile(`<option value="([^"]+)">2000</option>`).FindStringSubmatch(newCompany.raw)
	if calendar == nil {
		t.Fatalf("the new company's form: got no calendar of company 2000 in %s", newCompany.mainText())
	}
	company := b.do(http.MethodPost, "/companies/new", url.Values{"csrf_token": {field(form, "csrf_token")}, "idempotency_key": {field(form, "idempotency_key")},
		"code": {"ae01"}, "name": {"Acme FZE"}, "country_code": {"AE"}, "local_currency": {"AED"}, "fiscal_calendar_id": {calendar[1]}})
	status(t, "a company", company, http.StatusSeeOther)
	inventoried(t, "POST /companies/new", rec.take())
	holds(t, "a company", b.get(company.location()).page(t).mainText(), "The company is created, inactive.", "AE01", "Acme FZE")
	rec.take()
	co := strings.TrimSuffix(company.location(), "?done=created")
	activated := send(co, co+"/activate", url.Values{})
	status(t, "the company activated", activated, http.StatusSeeOther)
	inventoried(t, "POST /companies/{id}/activate", rec.take())
	edit := formTo(b.get(co+"/edit").page(t), co+"/edit")
	inventoried(t, "GET /companies/{id}/edit", rec.take())
	r := b.do(http.MethodPost, co+"/edit", url.Values{"csrf_token": {field(edit, "csrf_token")}, "idempotency_key": {field(edit, "idempotency_key")},
		"if_match": {field(edit, "if_match")}, "name": {"Acme Free Zone"}})
	status(t, "the company renamed", r, http.StatusSeeOther)
	inventoried(t, "POST /companies/{id}/edit", rec.take())
	holds(t, "the company renamed", b.get(r.location()).page(t).mainText(), "The company is changed.", "Acme Free Zone", "Active")
}
