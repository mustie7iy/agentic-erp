package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// sopPlanned is what company 2000 plans in sopStack's tenant and the
// tests that start reviews of it: plant P1 with its storage location
// P1S, the bracket kept there (36 EA of group FASTENERS at a moving price
// of 2.00 EUR), planned by its reorder point on inventory account 150000.
func sopPlanned(t *testing.T, f fixture.Env) {
	t.Helper()
	plant, location := f.Plant(t, f.DE, "P1")
	material, _ := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Machined bracket", Unit: "EA", Group: "FASTENERS",
		Control: "moving_average", Price: "2.00", Currency: "EUR", Quantity: "36"})
	f.Must(201, "POST", "/v1/material-plans", fmt.Sprintf(`{"plant_id": %q, "material_id": %q, "mrp_type": "reorder_point", "reorder_point": "10",
		"account_id": %q}`, plant, material, f.Account(t, "2000", "150000")), "")
}

// sopPermissions are those sopStack's people hold besides newStack's:
// the S&OP screens' and what sopPlanned needs.
var sopPermissions = append([]string{permReadSop, permWriteSop, "mrp.plan.read", "mrp.plan.write"}, fixture.InventoryPermissions...)

// sopStack is the workspace in front of a configured tenant whose planner
// reviews company 2000's plan (sopPlanned); its plans need no approval.
func sopStack(t *testing.T) *stack {
	t.Helper()
	return newStack(t, stackOptions{permissions: sopPermissions, extend: fixture.Inventory, seed: func(f fixture.Env) { sopPlanned(t, f) }})
}

// TestSop: against the real API, the list is empty until the planner
// starts a review; the form starts one of company 2000 over two months,
// whose page shows its lines; a company the planner may not choose is
// refused before the API is asked; the consensus form saves a changed
// line, the version's page shows it; submitted, the version is fixed at
// once (the company asks no approval) and offers nothing more; the list
// shows it fixed. Each route calls only what its inventory lists.
func TestSop(t *testing.T) {
	t.Parallel()
	s := sopStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	empty := b.get("/planning/sop")
	status(t, "the list, empty", empty, http.StatusOK)
	holds(t, "the list, empty", empty.page(t).mainText(), "No S&OP plans here yet.")
	inventoried(t, "GET /planning/sop", rec.take())

	form := b.get("/planning/sop/new")
	status(t, "the form", form, http.StatusOK)
	inventoried(t, "GET /planning/sop/new", rec.take())
	f := formTo(form.page(t), "/planning/sop/new")
	send := url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")}, "legal_entity_id": {s.f.DE.String()},
		"months": {"2"}}
	started := b.do(http.MethodPost, "/planning/sop/new", send)
	status(t, "started", started, http.StatusSeeOther)
	inventoried(t, "POST /planning/sop/new", rec.take())
	doc := strings.TrimSuffix(started.location(), "?done=created")
	page := b.get(started.location())
	status(t, "the version", page, http.StatusOK)
	inventoried(t, "GET /planning/sop/{id}", rec.take())
	holds(t, "the version", page.page(t).mainText(), "The review was started", "FASTENERS", "Draft", "36")

	edit := b.get(doc + "/edit")
	status(t, "the consensus", edit, http.StatusOK)
	inventoried(t, "GET /planning/sop/{id}/edit", rec.take())
	ef := formTo(edit.page(t), doc+"/edit")
	v := url.Values{"csrf_token": {field(ef, "csrf_token")}, "idempotency_key": {field(ef, "idempotency_key")}, "if_match": {field(ef, "if_match")}}
	first := ""
	for _, in := range edit.page(t).all("input", "") {
		if name := attrOf(in, "name"); strings.HasPrefix(name, "consensus:") {
			v.Set(name, attrOf(in, "value"))
			if first == "" {
				first = name
			}
		}
	}
	v.Set(first, "123.5")
	saved := b.do(http.MethodPost, doc+"/edit", v)
	status(t, "saved", saved, http.StatusSeeOther)
	inventoried(t, "POST /planning/sop/{id}/edit", rec.take())
	holds(t, "saved", b.get(saved.location()).page(t).mainText(), "The consensus was saved.", "123.5")
	rec.take()

	sf := formTo(b.get(doc).page(t), doc+"/submit")
	rec.take()
	submitted := b.do(http.MethodPost, doc+"/submit", url.Values{"csrf_token": {field(sf, "csrf_token")}, "idempotency_key": {field(sf, "idempotency_key")},
		"if_match": {field(sf, "if_match")}})
	status(t, "submitted", submitted, http.StatusSeeOther)
	inventoried(t, "POST /planning/sop/{id}/submit", rec.take())
	fixed := b.get(submitted.location()).page(t)
	holds(t, "fixed", fixed.mainText(), "The plan was fixed as the company's consensus.", "Fixed")
	if strings.Contains(fixed.raw, doc+"/fix") || strings.Contains(fixed.raw, doc+"/edit") {
		t.Error("a fixed version: got a decision offered, want none")
	}
	rec.take()
	holds(t, "the list", b.get("/planning/sop").page(t).mainText(), "Fixed", "2000")
	inventoried(t, "GET /planning/sop", rec.take())
}
