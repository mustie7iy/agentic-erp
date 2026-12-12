package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// movementData is what movementsStack's tenant holds.
type movementData struct {
	number string       // the material's
	viewer pgtest.Actor // may read stock alone
}

// movementsStack is the workspace in front of a configured tenant whose
// person keeps stock in company 2000: plant P100 with its storage
// location P100S, where the material "Bolt M8" (EA, moving average 2.50
// EUR) holds its opening stock of 100 EA, entered as a 561; a viewer
// may read stock but not post movements.
func movementsStack(t *testing.T) (*stack, *movementData) {
	t.Helper()
	d := &movementData{}
	permissions := append([]string{permReadStock, permReadEntries}, fixture.InventoryPermissions...)
	s := newStack(t, stackOptions{permissions: permissions, extend: fixture.Inventory, seed: func(f fixture.Env) {
		plant, location := f.Plant(t, f.DE, "P100")
		_, d.number = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: "100"})
		d.viewer = roleHolder(t, f, "viewer", permReadStock, permReadCompanies)
	}})
	return s, d
}

// sendMovement posts the movement form of the type, as a browser holds
// it, with the header and the one line given.
func sendMovement(t *testing.T, b *browser, kind string, header map[string]string, line [5]string) response {
	t.Helper()
	action := ui.NewMovementFor(kind)
	f := b.get(action).page(t).form(action)
	if f == nil {
		t.Fatalf("the form of %s: not on the page", kind)
	}
	v := url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")}, "type": {kind}}
	for k, val := range header {
		v.Set(k, val)
	}
	for i, name := range movementLineFields {
		v.Set(name, line[i])
	}
	return b.do(http.MethodPost, action, v)
}

// TestMovements: against the real API, the list shows the opening
// stock's document, filtered by its material; its page shows its line
// and value; ten more are entered from the form and its page says so; a
// transfer to where it comes from is refused in the form's words with
// what was typed kept; the entry is reversed and its reversal's page
// says so. A viewer reads the list but gets no form and no reversal.
// Each route calls only what its inventory lists.
func TestMovements(t *testing.T) {
	t.Parallel()
	s, d := movementsStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	list := b.get(ui.MovementsFor(d.number, ""))
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /stock-movements", rec.take())
	lp := list.page(t)
	holds(t, "the list", lp.mainText(), "Initial entry of stock (561)", d.number+" P100 P100S 100 EA")
	opening := ""
	for href := range links(lp) {
		if strings.HasPrefix(href, ui.MovementsPath+"/") && !strings.HasPrefix(href, ui.NewMovementPath) {
			opening = href
		}
	}
	doc := b.get(opening)
	status(t, "the opening stock", doc, http.StatusOK)
	inventoried(t, "GET /stock-movements/{id}", rec.take())
	holds(t, "the opening stock", doc.page(t).mainText(), "Bolt M8", "100 EA", "250.00 EUR", "Reverse this document")

	form := b.get(ui.NewMovementFor("561"))
	status(t, "the form", form, http.StatusOK)
	inventoried(t, "GET /stock-movements/new", rec.take())
	posted := sendMovement(t, b, "561", map[string]string{"header_text": "Found in store"}, [5]string{d.number, "P100", "P100S", "10", ""})
	if posted.status != http.StatusSeeOther || !strings.HasSuffix(posted.location(), "?done=posted") {
		t.Fatalf("posted: got %d to %q, want the document's page", posted.status, posted.location())
	}
	inventoried(t, "POST /stock-movements/new", rec.take())
	holds(t, "the document posted", b.get(posted.location()).page(t).mainText(), "The movement is posted.", "Found in store", "10 EA")
	rec.take()

	refused := sendMovement(t, b, "311", map[string]string{"to_location": "P100S"}, [5]string{d.number, "P100", "P100S", "1", ""})
	status(t, "a transfer to where it is", refused, http.StatusUnprocessableEntity)
	rp := refused.page(t)
	holds(t, "a transfer to where it is", rp.mainText(), "The movement was not posted", "A transfer is received where it is issued.")
	if got := formValues(rp.form(ui.NewMovementFor("311"))); got.Get("item_material") != d.number || got.Get("to_location") != "P100S" {
		t.Errorf("a refused transfer: got %v, want what was typed kept", got)
	}

	path := opening + "/reverse"
	f := formTo(doc.page(t), path)
	rec.take()
	reversed := b.do(http.MethodPost, path, url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
		"if_match": {field(f, "if_match")}})
	if reversed.status != http.StatusSeeOther || !strings.HasSuffix(reversed.location(), "?done=reversed") {
		t.Fatalf("reversed: got %d to %q, want the reversal's page", reversed.status, reversed.location())
	}
	inventoried(t, "POST /stock-movements/{id}/reverse", rec.take())
	holds(t, "the reversal", b.get(reversed.location()).page(t).mainText(), "The document is reversed", "Reversal of an initial entry (562)", "(100) EA")

	viewer := s.as(d.viewer)
	vl := viewer.get(ui.MovementsPath)
	status(t, "the viewer's list", vl, http.StatusOK)
	if linked(vl.page(t), ui.NewMovementPath) {
		t.Error("the viewer is offered the form")
	}
	vd := viewer.get(opening)
	status(t, "the viewer's document", vd, http.StatusOK)
	if strings.Contains(vd.page(t).mainText(), "Reverse this document") {
		t.Error("the viewer is offered the reversal")
	}
	status(t, "the viewer's form", viewer.get(ui.NewMovementFor("561")), http.StatusForbidden)
}
