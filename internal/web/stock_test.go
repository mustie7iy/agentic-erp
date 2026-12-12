package web

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// stockData is what stockStack's tenant holds.
type stockData struct {
	plant, location string
	material        string // the number of the material kept at the plant
	batch, serial   string // a batch's id and a serial number's id
	outsider        pgtest.Actor
}

// stockManaged creates a material of the company's plant managed in
// batches or by serial number (kind), approved and valued, and returns
// its id: the stock tests' batches and serial numbers are a person's
// work through the API, as Env.Stock's material is.
func stockManaged(t *testing.T, f fixture.Env, plant, location uuid.UUID, description, kind string) string {
	t.Helper()
	m, _ := f.Must(201, "POST", "/v1/materials", fmt.Sprintf(`{"legal_entity_id":%q,"description":%q,"base_unit":"EA","material_type":"trading_good",
		"material_group":"PARTS","confirm_duplicate":true,%q:true,"plants":[{"plant_id":%q,"storage_location_ids":[%q]}]}`, f.DE, description, kind, plant,
		location), "")
	f.Approve(t, m["pending_change_id"].(string))
	id := m["id"].(string)
	f.Must(201, "POST", "/v1/material-valuations", fmt.Sprintf(`{"material_id":%q,"plant_id":%q,"valuation_class":"3000","price_control":"moving_average",
		"price":{"amount":"2.00","currency":"EUR"}}`, id, plant), "")
	return id
}

// stockStack is the workspace in front of a configured tenant whose
// approver reads the stock: a plant P100 of company 2000 holding ten
// brackets, a batch L1 of four tubes of sealant, and two gauges by
// serial number, SN-1 and SN-2, each entered as opening stock (561).
// Another person may list companies and materials, and not read stock.
func stockStack(t *testing.T) (*stack, *stockData) {
	t.Helper()
	d := &stockData{}
	perms := slices.Concat([]string{permReadStock, "inventory.batch.write"}, fixture.InventoryPermissions)
	s := newStack(t, stackOptions{permissions: perms, extend: fixture.Inventory, seed: func(f fixture.Env) {
		plant, location := f.Plant(t, f.DE, "P100")
		d.plant, d.location = plant.String(), location.String()
		_, d.material = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: "10"})
		sealant := stockManaged(t, f, plant, location, "Sealant", "batch_managed")
		b, _ := f.Must(201, "POST", "/v1/batches", fmt.Sprintf(`{"material_id":%q,"number":"L1","manufacture_date":"2026-11-01"}`, sealant), "")
		d.batch = b["id"].(string)
		gauge := stockManaged(t, f, plant, location, "Gauge", "serial_managed")
		for _, item := range []string{fmt.Sprintf(`"material_id":%q,"quantity":{"value":"4","unit":"EA"},"batch_id":%q`, sealant, d.batch),
			fmt.Sprintf(`"material_id":%q,"quantity":{"value":"2","unit":"EA"},"serial_numbers":["SN-1","SN-2"]`, gauge)} {
			f.Must(201, "POST", "/v1/material-documents", fmt.Sprintf(`{"movement_type":"561","items":[{"plant_id":%q,"storage_location_id":%q,%s}]}`,
				plant, location, item), "")
		}
		sn, _ := f.Must(200, "GET", "/v1/serial-numbers?number=SN-1", "", "")
		d.serial = sn["items"].([]any)[0].(map[string]any)["id"].(string)
		d.outsider = roleHolder(t, f, "outsider", permReadCompanies, permReadMaterials)
	}})
	return s, d
}

// TestStockPages: against the real API, the overview shows the plant's
// stock of each material with its unit, filtered by the material typed
// and the plant chosen; the stock of batches finds L1 by its number and
// leads to its page; the serial numbers lead to SN-1's history of its
// opening entry; each page calls only the operations its inventory lists
// and stays far below a page's weight; a person who may not read stock
// is refused by the API on each list.
func TestStockPages(t *testing.T) {
	t.Parallel()
	s, d := stockStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	for _, tc := range []struct {
		route, path string
		wants       []string
	}{
		{"GET /stock", "/stock?plant_id=" + d.plant + "&storage_location_id=" + d.location + "&material=" + d.material,
			[]string{d.material, "Bracket", "Unit P100", "P100S", "10 EA"}},
		{"GET /stock", "/stock?stock_type=unrestricted", []string{"Bracket", "Sealant", "4 EA", "Gauge", "2 EA"}},
		{"GET /stock/batches", "/stock/batches?batch=L1", []string{"L1", "Sealant", "4 EA", "Does not expire", `href="/stock/batches/` + d.batch + `"`}},
		{"GET /stock/batches/{id}", "/stock/batches/" + d.batch, []string{"Batch", "L1", "Sealant", "P100S", "4 EA"}},
		{"GET /stock/serial-numbers", "/stock/serial-numbers?where=in_stock", []string{"SN-1", "SN-2", "Gauge", "In stock",
			`href="/stock/serial-numbers/` + d.serial + `"`}},
		{"GET /stock/serial-numbers/{id}", "/stock/serial-numbers/" + d.serial, []string{"SN-1", "561", "Received", "P100S", `href="/stock-movements/`}},
	} {
		r := b.get(tc.path)
		status(t, tc.path, r, http.StatusOK)
		holds(t, tc.path, r.page(t).mainText()+r.page(t).raw, tc.wants...)
		inventoried(t, tc.route, rec.take())
		if len(r.body) > 100_000 {
			t.Errorf("%s: got a page of %d bytes, want at most 100,000", tc.path, len(r.body))
		}
	}

	outsider := s.as(d.outsider)
	for _, path := range []string{"/stock", "/stock/batches", "/stock/serial-numbers"} {
		r := outsider.get(path)
		status(t, "the outsider's "+path, r, http.StatusForbidden)
		holds(t, "the outsider's "+path, r.page(t).mainText(), "cannot be shown", "You do not have the permission this needs.")
	}
}
