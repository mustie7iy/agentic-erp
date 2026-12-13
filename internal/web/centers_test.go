package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// centerData is what centerStack's tenant holds.
type centerData struct {
	company, admin, sales string // company 2000's id, cost centers 1000 (with PC1) and 2000
}

// centerStack is the workspace in front of a configured tenant whose
// approver may request cost center changes: company 2000's cost centers
// 1000 (ADMIN, profit center PC1), 2000 (SALES) and 3000 (locked), as
// fixture.CostCenters approves them.
func centerStack(t *testing.T) (*stack, *centerData) {
	t.Helper()
	d := &centerData{}
	s := newStack(t, stackOptions{seed: func(f fixture.Env) {
		c := f.CostCenters(t, nil)
		d.company, d.admin, d.sales = f.DE.String(), c.Admin.String(), c.Sales.String()
	}})
	return s, d
}

// TestCenters: against the real API, the list shows the company's active
// cost centers; a center's page shows its profit center and its place in
// the standard hierarchy; its texts are saved at once; a lock request
// waits for approval, shown on the center's page, and its resubmit with
// the same key replays it rather than asking twice; a new request while
// it waits is refused in the form's words; a new cost center with a
// category the configuration does not hold is refused, then requested
// and shown pending. Each route calls only what its inventory lists.
func TestCenters(t *testing.T) {
	t.Parallel()
	s, d := centerStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	list := b.get("/cost-centers")
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /cost-centers", rec.take())
	holds(t, "the list", list.page(t).mainText(), "1000", "2000", "3000", "Acme GmbH")
	admin := "/cost-centers/" + d.admin
	page := b.get(admin)
	status(t, "the center", page, http.StatusOK)
	inventoried(t, "GET /cost-centers/{id}", rec.take())
	holds(t, "the center", page.page(t).mainText(), "PC1", "ADMIN", "UNASSIGNED")

	send := func(path, verb string, v url.Values) response {
		f := formTo(b.get(path+"/"+verb).page(t), path+"/"+verb)
		inventoried(t, "GET /cost-centers/{id}/"+verb, rec.take())
		for _, name := range []string{"csrf_token", "idempotency_key", "if_match"} {
			if !v.Has(name) {
				v.Set(name, field(f, name))
			}
		}
		r := b.do(http.MethodPost, path+"/"+verb, v)
		inventoried(t, "POST /cost-centers/{id}/"+verb, rec.take())
		return r
	}
	texts := send(admin, "edit", url.Values{"name": {"Head office"}, "responsible": {"Jane Doe"}, "description": {"Admin and finance"}})
	status(t, "texts", texts, http.StatusSeeOther)
	holds(t, "texts", b.get(texts.location()).page(t).mainText(), "The texts were saved.", "Head office", "Admin and finance")
	inventoried(t, "GET /cost-centers/{id}", rec.take())

	sales := "/cost-centers/" + d.sales
	lock := url.Values{"valid_from": {"2026-12-01"}, "lock_actual_cost": {"lock"}, "reason": {"Wound down"}}
	locked := send(sales, "lock", lock)
	status(t, "a lock", locked, http.StatusSeeOther)
	p := b.get(locked.location()).page(t)
	rec.take()
	holds(t, "a lock", p.mainText(), "Your request was sent for approval.", "A change waits for approval", "Wound down")
	again := b.do(http.MethodPost, sales+"/lock", lock)
	status(t, "the lock sent again", again, http.StatusSeeOther)
	if n := strings.Count(b.get(sales).page(t).mainText(), "Wound down"); n != 1 {
		t.Errorf("the lock sent again: got %d lock changes, want the first replayed", n)
	}
	rec.take()
	refused := send(sales, "redate", url.Values{"valid_to": {"2027-01-01"}, "reason": {"Closes"}})
	status(t, "a request while one waits", refused, http.StatusConflict)
	holds(t, "a request while one waits", refused.page(t).mainText(), "Nothing was changed", "already waits for approval")

	create := func(category string) response {
		f := formTo(b.get("/cost-centers/new?legal_entity_id="+d.company).page(t), "/cost-centers/new")
		inventoried(t, "GET /cost-centers/new", rec.take())
		r := b.do(http.MethodPost, "/cost-centers/new", url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
			"legal_entity_id": {d.company}, "code": {"4000"}, "name": {"Research"}, "responsible": {"Joe"}, "category": {category},
			"valid_from": {"2026-01-01"}, "reason": {"New lab"}})
		inventoried(t, "POST /cost-centers/new", rec.take())
		return r
	}
	unknown := create("LAB")
	status(t, "an unknown category", unknown, http.StatusUnprocessableEntity)
	holds(t, "an unknown category", unknown.page(t).mainText(), "The cost center was not requested", "no active category of this code")
	created := create("ADMIN")
	status(t, "requested", created, http.StatusSeeOther)
	holds(t, "requested", b.get(created.location()).page(t).mainText(), "It becomes active when a controller approves it.", "4000", "Pending",
		"New cost center")
}
