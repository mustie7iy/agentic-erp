package procurement_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// onDay is e with the API's clock at noon UTC of day, a day of company
// 2000 (Europe/Berlin) too.
func (e env) onDay(t *testing.T, day string) env {
	t.Helper()
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	e.T = t
	e.API = apitest.NewWith(t, func(cfg *app.Config) { cfg.Now = func() time.Time { return at.Add(12 * time.Hour) } })
	return e
}

// priceBody is a price request: amount EUR from day.
func priceBody(day, amount string) string {
	return fmt.Sprintf(`{"valid_from": %q, "unit_price": {"amount": %q, "currency": "EUR"}}`, day, amount)
}

// periods is a catalog item's prices as "from..to amount", "-" for an
// absent day, in the order the item gives them.
func periods(t *testing.T, c map[string]any) string {
	t.Helper()
	var got []string
	for _, p := range apitest.List(t, c, "prices") {
		m := p.(map[string]any)
		day := func(k string) any {
			if v, ok := m[k]; ok {
				return v
			}
			return "-"
		}
		got = append(got, fmt.Sprintf("%v..%v %v", day("valid_from"), day("valid_to"), m["unit_price"].(map[string]any)["amount"]))
	}
	return strings.Join(got, ", ")
}

// priced is a catalog item's price and the day it is valid on.
func priced(c map[string]any) string {
	return fmt.Sprintf("%v %v on %v", c["unit_price"].(map[string]any)["amount"], c["unit_price"].(map[string]any)["currency"], c["price_date"])
}

// TestCatalogItemPrices (T84e, ADR-0071 As built T84e): a catalog item's
// loaded price is its first period; a price added from a later day ends
// it the day before and leaves the item's price on the company's day as
// it was; the read shows the price valid on the company's day and every
// period, and a later day reads the later price. Audited with the price
// before and after, and published with the periods.
func TestCatalogItemPrices(t *testing.T) {
	e := setupIn2026(t)
	chair := e.catalogItem(t, e.Supplier, "CHAIR-01", "Office chair", "450.00", "")
	path := "/v1/catalog-items/" + id(chair)
	if got, want := priced(chair)+"; "+periods(t, chair), "450.00 EUR on 2026-06-15; -..- 450.00"; got != want {
		t.Errorf("loaded: got %s, want %s", got, want)
	}
	c, tag := e.Must(201, "POST", path+"/prices", priceBody("2026-06-16", "480.00"), `"1"`)
	if got, want := priced(c)+"; "+periods(t, c), "450.00 EUR on 2026-06-15; -..2026-06-15 450.00, 2026-06-16..- 480.00"; got != want {
		t.Errorf("a price from tomorrow: got %s, want %s", got, want)
	}
	if tag != `"2"` || c["version"] != float64(2) {
		t.Errorf("the version: got %v and etag %s, want 2 and \"2\"", c["version"], tag)
	}
	c, _ = e.Must(201, "POST", path+"/prices", priceBody("2026-06-20", "490.00"), tag)
	want := "-..2026-06-15 450.00, 2026-06-16..2026-06-19 480.00, 2026-06-20..- 490.00"
	if got := periods(t, c); got != want {
		t.Errorf("a third price: got %s, want %s", got, want)
	}
	for day, price := range map[string]string{"2026-06-15": "450.00 EUR on 2026-06-15", "2026-06-19": "480.00 EUR on 2026-06-19",
		"2026-06-20": "490.00 EUR on 2026-06-20"} {
		t.Run("read on "+day, func(t *testing.T) {
			got, _ := e.onDay(t, day).Must(200, "GET", path, "", "")
			if priced(got) != price {
				t.Errorf("the price: got %s, want %s", priced(got), price)
			}
			if periods(t, got) != want {
				t.Errorf("the periods: got %s, want %s", periods(t, got), want)
			}
			page, _ := e.onDay(t, day).Must(200, "GET", fmt.Sprintf("/v1/catalog-items?legal_entity_id=%s&text=chair-01", e.DE), "", "")
			if got := priced(apitest.List(t, page, "items")[0].(map[string]any)); got != price {
				t.Errorf("found by the search: got %s, want %s", got, price)
			}
		})
	}
	ev := events(t, e, "catalog_item_changed")
	last := ev[len(ev)-1]
	if got := fmt.Sprintf("%v %v %v %v %v", last["status"], last["status_before"], last["version"], last["price_date"], last["unit_price"]); got !=
		"active active 3 2026-06-15 map[amount:450.00 currency:EUR]" {
		t.Errorf("the event: got %s, want active from active at version 3, 450.00 EUR on 2026-06-15", got)
	}
	if got := fmt.Sprint(last["prices"]); !strings.Contains(got, "map[unit_price:map[amount:490.00 currency:EUR] valid_from:2026-06-20 valid_to:<nil>]") {
		t.Errorf("the event's prices: got %s, want the last from 2026-06-20 at 490.00 EUR", got)
	}
	var audit string
	pgtest.Scan(t, `SELECT string_agg(concat_ws(' ', detail->>'valid_from', detail->'unit_price_before'->>'amount', detail->'unit_price'->>'amount'), '; ' ORDER BY seq)
		FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2 AND action = 'procurement.catalog_item.price'`, []any{e.Tenant.ID, id(chair)}, &audit)
	if want := "2026-06-16 450.00 480.00; 2026-06-20 480.00 490.00"; audit != want {
		t.Errorf("the audit records: got %s, want %s", audit, want)
	}
}

// TestCatalogItemPriceRefused (T84e): a price from the company's day or
// an earlier one (review round 1: a draft raised today keeps its price),
// or from a day a price already starts on or before a later
// one's, is refused, as are a price in another currency, of nothing, at
// another version, of a retired item, and one another company's or a
// reader may not give; a refusal changes nothing.
func TestCatalogItemPriceRefused(t *testing.T) {
	e := setupIn2026(t)
	chair := e.catalogItem(t, e.Supplier, "CHAIR-01", "Office chair", "450.00", "")
	path := "/v1/catalog-items/" + id(chair)
	e.Must(201, "POST", path+"/prices", priceBody("2026-06-20", "480.00"), `"1"`)
	for _, c := range []struct {
		name, body, ifMatch, code, field string
		status                           int
	}{
		{"a day before the company's", priceBody("2026-06-14", "470.00"), `"2"`, "procurement.invalid_validity", "valid_from", 422},
		{"the company's day", priceBody("2026-06-15", "470.00"), `"2"`, "procurement.invalid_validity", "valid_from", 422},
		{"the day the last price starts", priceBody("2026-06-20", "470.00"), `"2"`, "procurement.catalog_price_overlap", "", 409},
		{"a day before the last price starts", priceBody("2026-06-18", "470.00"), `"2"`, "procurement.catalog_price_overlap", "", 409},
		{"another currency", `{"valid_from": "2026-06-25", "unit_price": {"amount": "470.00", "currency": "USD"}}`, `"2"`,
			"procurement.currency_mismatch", "unit_price.currency", 422},
		{"a price of nothing", priceBody("2026-06-25", "0.00"), `"2"`, "procurement.invalid_amount", "unit_price.amount", 422},
		{"another version", priceBody("2026-06-25", "470.00"), `"1"`, "request.version_mismatch", "", 412},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := e.in(t).Problem(c.status, c.code, "POST", path+"/prices", c.body, c.ifMatch)
			if c.field != "" {
				if got := fmt.Sprint(p["errors"].([]any)[0].(map[string]any)["field"]); got != c.field {
					t.Errorf("the field: got %s, want %s", got, c.field)
				}
			}
		})
	}
	got, tag := e.Must(200, "GET", path, "", "")
	if want := "-..2026-06-19 450.00, 2026-06-20..- 480.00"; periods(t, got) != want || tag != `"2"` {
		t.Errorf("after the refusals: got %s at %s, want %s at \"2\"", periods(t, got), tag, want)
	}
	other := e.As(e.Reader(t, "us only", e.US))
	other.Problem(404, "request.not_found", "POST", path+"/prices", priceBody("2026-06-25", "470.00"), tag)
	retired, tag := e.Must(200, "POST", path+":retire", "", tag)
	if retired["status"] != "retired" {
		t.Fatalf("retired: got %v, want retired", retired["status"])
	}
	e.Problem(409, "procurement.invalid_status", "POST", path+"/prices", priceBody("2026-06-25", "470.00"), tag)
}

// TestCatalogItemPriceOfAContractItem (T84e, T84c): an item a contract
// item prices takes a new price only at that item's price, and none once
// the contract is no longer active, as on loading; a requisition from it
// takes the contract's amount on either side of the new price's first
// day (batch 110S).
func TestCatalogItemPriceOfAContractItem(t *testing.T) {
	e := setupIn2026(t)
	active := e.contract(t, e.Supplier.String(), "")
	e.act(t, "/v1/contracts/"+id(active), "release", "")
	paper := e.catalogItem(t, e.Supplier, "PAPER", "Paper", "5.00", fmt.Sprintf(`, "contract_id": %q, "contract_item_no": 1`, id(active)))
	path := "/v1/catalog-items/" + id(paper)
	p := e.Problem(422, "procurement.catalog_item_price", "POST", path+"/prices", priceBody("2026-06-16", "6.00"), `"1"`)
	if detail := fmt.Sprint(p["errors"]); !strings.Contains(detail, "item 1 of contract") {
		t.Errorf("the refusal: got %s, want it to name the contract item", detail)
	}
	_, tag := e.Must(201, "POST", path+"/prices", priceBody("2026-06-16", "5.00"), `"1"`)
	tomorrow := e.onDay(t, "2026-06-16")
	for _, c := range []struct {
		day string
		x   env
	}{{"2026-06-15", e}, {"2026-06-16", tomorrow}} {
		day, x := c.day, c.x
		t.Run("a requisition on "+day, func(t *testing.T) {
			r := x.requisition(t, items(x.fromCatalog(id(paper), "2", "")), "")
			if got := fmt.Sprint(r["requisition_date"], " ", firstItem(t, r)["unit_price"].(map[string]any)["amount"], " ", r["contract_id"]); got != day+" 5.00 "+id(active) {
				t.Errorf("got %s, want %s 5.00 at the contract item's price, under contract %s", got, day, id(active))
			}
		})
	}
	e.act(t, "/v1/contracts/"+id(active), "terminate", `{"reason": "Supplier left"}`)
	e.Problem(422, "procurement.invalid_contract", "POST", path+"/prices", priceBody("2026-06-20", "5.00"), tag)
}

// TestRequisitionAtTheCatalogPriceOfItsDate (T84e, ADR-0071 §6): a
// requisition takes the catalog item's price valid on its date, the
// company's day it is raised; one raised before a later price keeps its
// price, read back and when its items are sent again, and one raised on a
// day of the later price takes it.
func TestRequisitionAtTheCatalogPriceOfItsDate(t *testing.T) {
	e := setupIn2026(t)
	chair := e.catalogItem(t, e.Supplier, "CHAIR-01", "Office chair", "450.00", "")
	e.Must(201, "POST", "/v1/catalog-items/"+id(chair)+"/prices", priceBody("2026-06-16", "480.00"), `"1"`)
	before := e.requisition(t, items(e.fromCatalog(id(chair), "2", "")), "")
	tomorrow := e.onDay(t, "2026-06-16")
	after := tomorrow.requisition(t, items(tomorrow.fromCatalog(id(chair), "2", "")), "")
	sentBack, _ := tomorrow.Must(200, "PATCH", "/v1/requisitions/"+id(before), `{"items": `+items(tomorrow.fromCatalog(id(chair), "3", ""))+`}`, `"1"`)
	for name, c := range map[string]struct {
		r    map[string]any
		want string
	}{
		"raised before the later price": {before, "2026-06-15 450.00 900.00"},
		"raised on its first day":       {after, "2026-06-16 480.00 960.00"},
		"raised before, changed after":  {sentBack, "2026-06-15 450.00 1350.00"},
	} {
		t.Run(name, func(t *testing.T) {
			got := fmt.Sprint(c.r["requisition_date"], " ", firstItem(t, c.r)["unit_price"].(map[string]any)["amount"], " ", c.r["total_amount"].(map[string]any)["amount"])
			if got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	tomorrow.Problem(422, "procurement.catalog_item_override", "PATCH", "/v1/requisitions/"+id(after),
		`{"items": `+items(tomorrow.fromCatalog(id(chair), "2", `, "unit_price": {"amount": "450.00", "currency": "EUR"}`))+`}`, `"1"`)
}

// TestCatalogItemWithBrokenPrices (T84e): an item none of whose periods
// covers the company's day, or the first day of a new price, which the
// database's rules and the trigger never leave, is reported as broken
// data (500), never read or priced at nothing.
func TestCatalogItemWithBrokenPrices(t *testing.T) {
	e := setupIn2026(t)
	chair := e.catalogItem(t, e.Supplier, "CHAIR-01", "Office chair", "450.00", "")
	path := "/v1/catalog-items/" + id(chair)
	// The loaded price ended today, with no price after it.
	pgtest.Exec(t, `UPDATE procurement.catalog_item_price SET valid_to = '2026-06-15' WHERE catalog_item_id = $1`, id(chair))
	e.Problem(500, "platform.internal", "POST", path+"/prices", priceBody("2026-06-20", "480.00"), `"1"`)
	// No price at all.
	pgtest.Exec(t, `DELETE FROM procurement.catalog_item_price WHERE catalog_item_id = $1`, id(chair))
	e.Problem(500, "platform.internal", "GET", path, "", "")
}
