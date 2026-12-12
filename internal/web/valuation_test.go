package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// valuationData is what valuationStack's tenant holds.
type valuationData struct {
	plant, valued, unvalued string // the plant's id, the numbers of a valued material and of one not valued yet
}

// valuationStack is the workspace in front of a configured tenant whose
// approver values materials: plant P100 of company 2000 (EUR), the
// moving-priced material Bracket valued there at 2.50 with 10 EA of
// opening stock, and an approved material kept at the plant that is not
// valued yet.
func valuationStack(t *testing.T) (*stack, *valuationData) {
	t.Helper()
	d := &valuationData{}
	perms := slices.Concat([]string{permReadStock, permReadEntries}, fixture.InventoryPermissions)
	s := newStack(t, stackOptions{permissions: perms, extend: fixture.Inventory, seed: func(f fixture.Env) {
		plant, location := f.Plant(t, f.DE, "P100")
		d.plant = plant.String()
		_, d.valued = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: "10"})
		m, _ := f.Must(201, "POST", "/v1/materials", fmt.Sprintf(`{"legal_entity_id": %q, "description": "Hinge", "base_unit": "EA",
			"material_type": "trading_good", "material_group": "HINGES", "confirm_duplicate": true,
			"plants": [{"plant_id": %q, "storage_location_ids": [%q]}]}`, f.DE, plant, location), "")
		f.Approve(t, m["pending_change_id"].(string))
		d.unvalued = m["number"].(string)
	}})
	return s, d
}

// TestValuations: against the real API, the list shows the valued
// material at its plant with its price, quantity and value as the API
// keeps them; its page shows its opening stock's document; the price is
// changed, which revalues the stock and posts the difference, shown as
// the latest change and as a revaluation with its journal entry; a class
// the company does not hold is refused in the form's words; the material
// not valued yet is valued through the form and listed. Each route calls
// only what its inventory lists.
func TestValuations(t *testing.T) {
	t.Parallel()
	s, d := valuationStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	list := b.get("/valuations?material=" + d.valued)
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /valuations", rec.take())
	lp := list.page(t)
	holds(t, "the list", lp.mainText(), d.valued, "Bracket", "P100", "Moving average price", "2.50", "10", "25.00")
	var doc string
	for _, a := range lp.all("a", "") {
		if h := attrOf(a, "href"); strings.HasPrefix(h, "/valuations/") && !strings.HasPrefix(h, "/valuations/new") {
			doc = h
		}
	}
	page := b.get(doc)
	status(t, "the valuation", page, http.StatusOK)
	inventoried(t, "GET /valuations/{id}", rec.take())
	holds(t, "the valuation", page.page(t).mainText(), "Initial entry", "No price change or invoice difference")

	act := func(verb string, v url.Values) response {
		f := formTo(b.get(doc).page(t), doc+"/"+verb)
		rec.take()
		for _, name := range []string{"csrf_token", "idempotency_key", "if_match"} {
			v.Set(name, field(f, name))
		}
		r := b.do(http.MethodPost, doc+"/"+verb, v)
		inventoried(t, "POST /valuations/{id}/"+verb, rec.take())
		return r
	}
	unknown := act("class", url.Values{"valuation_class": {"9999"}})
	status(t, "an unknown class", unknown, http.StatusUnprocessableEntity)
	holds(t, "an unknown class", unknown.page(t).mainText(), "has no such valuation class")
	priced := act("price", url.Values{"price": {"3"}})
	status(t, "priced", priced, http.StatusSeeOther)
	p := b.get(priced.location()).page(t)
	holds(t, "priced", p.mainText(), "The price was changed.", "3.00", "Price change", "5.00", "of fiscal year")
	if !strings.Contains(p.raw, `href="/journal/entries/`) {
		t.Errorf("priced: got no link to the revaluation's entry in %s", p.mainText())
	}
	inventoried(t, "GET /valuations/{id}", rec.take())

	form := b.get("/valuations/new?material=" + d.unvalued + "&plant_id=" + d.plant)
	status(t, "the form", form, http.StatusOK)
	inventoried(t, "GET /valuations/new", rec.take())
	holds(t, "the form", form.page(t).mainText(), "P100", "EUR")
	send := func(class string) response {
		f := formTo(b.get("/valuations/new?plant_id="+d.plant).page(t), "/valuations/new")
		rec.take()
		r := b.do(http.MethodPost, "/valuations/new", url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")},
			"plant_id": {field(f, "plant_id")}, "material": {d.unvalued}, "valuation_class": {class}, "price_control": {"standard"}, "price": {"4.00"}})
		inventoried(t, "POST /valuations/new", rec.take())
		return r
	}
	refused := send("9999")
	status(t, "a class the company does not hold", refused, http.StatusUnprocessableEntity)
	holds(t, "a class the company does not hold", refused.page(t).mainText(), "The material was not valued", "has no such valuation class")
	valued := send("3000")
	status(t, "valued", valued, http.StatusSeeOther)
	holds(t, "valued", b.get(valued.location()).page(t).mainText(), "The material was valued at this plant.", d.unvalued, "Hinge", "Standard price", "4.00")
	holds(t, "the list", b.get("/valuations?plant_id="+d.plant).page(t).mainText(), d.valued, d.unvalued)
}
