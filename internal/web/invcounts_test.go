package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// invCountData is what invCountStack's tenant holds.
type invCountData struct {
	plant, location string
	bolt, bracket   string // the materials' numbers
}

// invCountStack is the workspace in front of a configured tenant whose
// person counts stock in company 2000: plant P100 with its storage
// location P100S holding 10 EA of a bolt and 5 EA of a bracket, both
// valued at 2.50 EUR and given cycle counting indicator A (every 30
// days), so both are due; differences post to account 541000 and are
// posted without approval up to 1,000.00.
func invCountStack(t *testing.T) (*stack, *invCountData) {
	t.Helper()
	d := &invCountData{}
	permissions := append([]string{permReadStock, permInvCountWrite, permInvCountPost, "inventory.count_plan.write"}, fixture.InventoryPermissions...)
	extend := func(c *config.Config) {
		fixture.Inventory(c)
		co := c.Company("2000")
		co.InventoryDifferenceTolerance = "1000.00"
		for i := range co.AccountDetermination.Inventory {
			co.AccountDetermination.Inventory[i].Difference = "541000"
		}
	}
	s := newStack(t, stackOptions{permissions: permissions, extend: extend, seed: func(f fixture.Env) {
		plant, location := f.Plant(t, f.DE, "P100")
		d.plant, d.location = plant.String(), location.String()
		item := fixture.StockItem{Unit: "EA", Group: "BOLTS", Control: "moving_average", Price: "2.50", Currency: "EUR"}
		item.Description, item.Quantity = "Bolt M8", "10"
		bolt, number := f.Stock(t, f.DE, plant, location, item)
		d.bolt = number
		item.Description, item.Quantity = "Bracket", "5"
		bracket, number := f.Stock(t, f.DE, plant, location, item)
		d.bracket = number
		got, _ := f.Must(201, "POST", "/v1/cycle-count-indicators", `{"plant_id":"`+d.plant+`","code":"A","interval_days":30}`, "")
		for _, m := range []string{bolt, bracket} {
			f.Must(201, "POST", "/v1/cycle-count-materials", `{"material_id":"`+m+`","indicator_id":"`+got["id"].(string)+`"}`, "")
		}
	}})
	return s, d
}

// sendInvCount posts the page's form to path with its hidden fields and
// the values given.
func sendInvCount(t *testing.T, b *browser, p page, path string, more url.Values) response {
	t.Helper()
	f := formTo(p, path)
	if f == nil {
		t.Fatalf("the form to %s: not on the page", path)
	}
	v := url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")}, "if_match": {field(f, "if_match")}}
	for k, vs := range more {
		v[k] = vs
	}
	return b.do(http.MethodPost, path, v)
}

// TestInvCounts: against the real API, the counts due list both
// materials and lead to the new document's form with them; the form
// creates the document; a count of the bolt below its book and of the
// bracket as booked is entered; the bolt is recounted and counted again;
// the differences are posted and the page shows the bolt's loss and its
// material document; the list shows the document posted. Each route
// calls only what its inventory lists.
func TestInvCounts(t *testing.T) {
	t.Parallel()
	s, d := invCountStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)

	at := ui.InvCountsDueFor(url.Values{ui.FieldPlant: {d.plant}, ui.FieldInvCountLocation: {d.location}})
	due := b.get(at)
	status(t, "the counts due", due, http.StatusOK)
	inventoried(t, "GET /counts/due", rec.take())
	dp := due.page(t)
	holds(t, "the counts due", dp.mainText(), d.bolt+" Bolt M8 P100S", d.bracket+" Bracket P100S", "Never counted")
	form := ui.NewInvCountFor(d.plant, d.location, []string{d.bolt, d.bracket})
	if !linked(dp, form) {
		t.Fatalf("the counts due: got no link to %s", form)
	}
	fp := b.get(form)
	status(t, "the form", fp, http.StatusOK)
	inventoried(t, "GET /counts/new", rec.take())
	created := sendInvCount(t, b, fp.page(t), ui.NewCountPath, url.Values{"storage_location_id": {d.location}, "materials": {d.bolt + "\n" + d.bracket}})
	if created.status != http.StatusSeeOther || !strings.HasSuffix(created.location(), "?done=created") {
		t.Fatalf("created: got %d to %q, want the document's page", created.status, created.location())
	}
	inventoried(t, "POST /counts/new", rec.take())
	doc := strings.TrimSuffix(created.location(), "?done=created")

	read := func(what, path string) page {
		t.Helper()
		r := b.get(path)
		status(t, what, r, http.StatusOK)
		inventoried(t, "GET /counts/{id}", rec.take())
		return r.page(t)
	}
	cp := read("the new document", doc)
	holds(t, "the new document", cp.mainText(), "Counting", "Item 1: "+d.bolt+" Bolt M8 (EA)", "Item 2: "+d.bracket+" Bracket (EA)")
	act := func(what, verb string, p page, more url.Values, done string) page {
		t.Helper()
		r := sendInvCount(t, b, p, doc+"/"+verb, more)
		if r.status != http.StatusSeeOther || r.location() != doc+"?done="+done {
			t.Fatalf("%s: got %d to %q, want the page saying %s", what, r.status, r.location(), done)
		}
		inventoried(t, "POST /counts/{id}/"+verb, rec.take())
		return read(what, r.location())
	}
	cp = act("counted", ui.InvCountEnter, cp, url.Values{"quantity_1": {"8"}, "quantity_2": {"5"}}, "counted")
	holds(t, "counted", cp.mainText(), "The counts are entered.", "Counted", "Post the differences")
	cp = act("recounted", ui.InvCountRecount, cp, url.Values{"item": {"1"}, "op": {ui.InvCountRecountHere}}, "recounted")
	holds(t, "recounted", cp.mainText(), "Earlier counts", "Item 1: "+d.bolt)
	cp = act("counted again", ui.InvCountEnter, cp, url.Values{"quantity_1": {"9"}}, "counted")
	cp = act("posted", ui.InvCountPost, cp, nil, "posted")
	holds(t, "posted", cp.mainText(), "The differences are posted.", "Posted", "(1) EA (2.50) EUR")

	list := b.get(ui.CountsPath + "?status=posted&plant_id=" + d.plant + "&material=" + d.bolt)
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /counts", rec.take())
	holds(t, "the list", list.page(t).mainText(), "P100 Unit P100 P100S Unit P100S 2 Posted")
}
