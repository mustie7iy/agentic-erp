package web

import (
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// stockStub is a stub API holding a plant with a storage location, a
// material, its stock, a batch of it and three serial numbers; perms are
// the person's permissions, and down names the one call that answers
// 503 ("" for none). The lists answer 403 for the values named refused;
// held and read replace the answers of a batch's stock and of the batch.
type stockStub struct {
	st              *stubbed
	perms, down     atomic.Value
	held, read      atomic.Value // a batch's stock and the batch: nil as stubbed, else this answer
	plant, location uuid.UUID
	material, batch uuid.UUID
	serial          uuid.UUID
}

// stockPerms are every permission the stock screens hide by.
var stockPerms = []string{permReadStock, permReadMaterials, permReadCompanies}

// stockQty is a quantity in each.
func stockQty(v string) gen.Quantity { return gen.Quantity{Value: v, Unit: "EA"} }

// stockRefusedID is the plant, location or material the stub's lists
// refuse.
var stockRefusedID = uuid.MustParse("00000000-0000-4000-8000-000000000403")

// stockRefusing answers 403 when the query names the refused id or the
// refused number, else the page.
func stockRefusing(t *testing.T, page interface{ MarshalJSON() ([]byte, error) }) http.HandlerFunc {
	t.Helper()
	ok := answerOf(t, page)
	return func(w http.ResponseWriter, r *http.Request) {
		for _, vs := range r.URL.Query() {
			if vs[0] == stockRefusedID.String() || vs[0] == "REFUSED" {
				answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
				return
			}
		}
		ok(w, r)
	}
}

// newStockStub is the stub behind a signed-in browser.
func newStockStub(t *testing.T) (*stockStub, *browser) {
	t.Helper()
	ss := &stockStub{plant: uuid.New(), location: uuid.New(), material: uuid.New(), batch: uuid.New(), serial: uuid.New()}
	ss.perms.Store(stockPerms)
	ss.down.Store("")
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	company, plant := uuid.New(), ss.plant.String()
	stock := gen.Stock{MaterialID: ss.material, MaterialNumber: "MA1", MaterialDescription: "Bracket", PlantID: ss.plant, PlantCode: "P100",
		PlantName: "Main plant", StorageLocationID: ss.location, StorageLocationCode: "P100S", StorageLocationName: "Main store", LegalEntityID: company,
		CompanyCode: "2000", Quantity: stockQty("10"), QualityInspectionQuantity: stockQty("0"), BlockedQuantity: stockQty("1.5")}
	batch := gen.Batch{ID: ss.batch, MaterialID: ss.material, MaterialNumber: "MA1", MaterialDescription: "Bracket", Number: "L1", ManufactureDate: day,
		ExpiryDate: gen.NewOptDate(day.AddDate(1, 0, 0)), CreatedAt: day, CreatedBy: company}
	other := batch
	other.ID, other.MaterialNumber = uuid.New(), "MA2"
	batchStock := gen.BatchStock{MaterialID: ss.material, MaterialNumber: "MA1", MaterialDescription: "Bracket", BatchID: ss.batch, BatchNumber: "L1",
		ManufactureDate: day, PlantID: ss.plant, PlantCode: "P100", PlantName: "Main plant", StorageLocationID: ss.location, StorageLocationCode: "P100S",
		StorageLocationName: "Main store", LegalEntityID: company, CompanyCode: "2000", Quantity: stockQty("4"), QualityInspectionQuantity: stockQty("0"),
		BlockedQuantity: stockQty("0")}
	inStock := gen.SerialNumber{ID: ss.serial, MaterialID: ss.material, MaterialNumber: "MA1", MaterialDescription: "Bracket", Number: "SN1", InStock: true,
		PlantID: gen.NewOptUUID(ss.plant), PlantCode: gen.NewOptString("P100"), PlantName: gen.NewOptString("Main plant"),
		StorageLocationID: gen.NewOptUUID(ss.location), StorageLocationCode: gen.NewOptString("P100S"), StorageLocationName: gen.NewOptString("Main store"),
		LegalEntityID: company, CompanyCode: "2000", CreatedAt: day, UpdatedAt: day}
	transit := gen.SerialNumber{ID: uuid.New(), MaterialID: ss.material, MaterialNumber: "MA1", MaterialDescription: "Bracket", Number: "SN2", InTransit: true,
		LegalEntityID: company, CompanyCode: "2000", CreatedAt: day, UpdatedAt: day}
	gone := transit
	gone.ID, gone.Number, gone.InTransit = uuid.New(), "SN3", false
	withHistory := inStock
	withHistory.History = []gen.SerialNumberMovement{{MaterialDocumentID: company, MaterialDocumentNumber: "4900000012", FiscalYear: 2026, MovementType: "561",
		MovementTypeName: "Initial entry", PostingDate: day, LineNo: 1, Direction: "received", PlantID: ss.plant, PlantCode: "P100",
		StorageLocationID: ss.location, StorageLocationCode: "P100S", PostedBy: company, PostedByName: "Wade"},
		{MaterialDocumentID: company, MaterialDocumentNumber: "4900000013", FiscalYear: 2026, MovementType: "999", MovementTypeName: "Odd", PostingDate: day,
			LineNo: 2, Direction: "counted", InTransit: true, PlantID: ss.plant, PlantCode: "P100", StorageLocationID: ss.location, StorageLocationCode: "P100S",
			PostedBy: company, PostedByName: "Wade"}}
	plants := answer(200, `{"items":[`+orgUnitJSON(ss.plant, company, "plant", "P100", "")+`]}`)
	locations := answer(200, `{"items":[`+orgUnitJSON(ss.location, company, "storage_location", "P100S", plant)+`,`+
		orgUnitJSON(uuid.New(), company, "storage_location", "P200S", uuid.NewString())+`,`+orgUnitJSON(uuid.New(), company, "storage_location", "LOOSE", "")+`]}`)
	held := stockRefusing(t, &gen.BatchStockPage{Items: []gen.BatchStock{batchStock}, NextPageToken: gen.NewOptString("n2")})
	routes := map[string]http.HandlerFunc{
		"GET /v1/me": func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(ss.perms.Load().([]string)...))(w, r) },
		"GET /v1/org-units": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("kind") == "plant" {
				plants(w, r)
				return
			}
			locations(w, r)
		},
		"GET /v1/materials": func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("number") {
			case "MA1":
				answer(200, `{"items":[`+materialJSON(ss.material, "MA1", "Bracket")+`]}`)(w, r)
			case "LOCKED":
				answer(200, `{"items":[`+materialJSON(stockRefusedID, "LOCKED", "Locked")+`]}`)(w, r)
			default:
				answer(200, `{"items":[]}`)(w, r)
			}
		},
		"GET /v1/stock": stockRefusing(t, &gen.StockPage{Items: []gen.Stock{stock}, NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/batches": func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("number") {
			case "L1":
				answerOf(t, &gen.BatchPage{Items: []gen.Batch{batch}})(w, r)
			case "L2":
				answerOf(t, &gen.BatchPage{Items: []gen.Batch{batch, other}})(w, r)
			default:
				answerOf(t, &gen.BatchPage{})(w, r)
			}
		},
		"GET /v1/batches/": func(w http.ResponseWriter, r *http.Request) {
			if h, ok := ss.read.Load().(http.HandlerFunc); ok {
				h(w, r)
				return
			}
			if strings.HasSuffix(r.URL.Path, ss.batch.String()) {
				answerOf(t, &batch)(w, r)
				return
			}
			answer(404, problemJSON(404, "request.not_found"))(w, r)
		},
		"GET /v1/batch-stock": func(w http.ResponseWriter, r *http.Request) {
			if h, ok := ss.held.Load().(http.HandlerFunc); ok {
				h(w, r)
				return
			}
			held(w, r)
		},
		"GET /v1/serial-numbers": stockRefusing(t, &gen.SerialNumberPage{Items: []gen.SerialNumber{inStock, transit, gone},
			NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/serial-numbers/": func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ss.serial.String()) {
				answerOf(t, &withHistory)(w, r)
				return
			}
			answer(404, problemJSON(404, "request.not_found"))(w, r)
		},
		"GET /v1/principal-names": answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: company, DisplayName: "Wade", Kind: "human"}}}),
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	ss.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range routes {
		ss.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if ss.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, _ := stubStack(t, ss.st)
	return ss, b
}

// asked is the query of the stub's last call.
func (ss *stockStub) asked() url.Values {
	ss.st.mu.Lock()
	defer ss.st.mu.Unlock()
	return ss.st.queries[len(ss.st.queries)-1]
}

// TestStockStubbed: each list with its filters and a next page by the
// API's token, a filter that is no id or no choice refused before the
// API is asked, a material or a batch not found said on its field, a
// refusal said in the rows' place; a batch's and a serial number's page
// with their stock and history; the material's page offered only to a
// person who may read materials.
func TestStockStubbed(t *testing.T) {
	ss, b := newStockStub(t)
	plant, location := ss.plant.String(), ss.location.String()
	for name, tc := range map[string]struct {
		path  string
		code  int
		wants []string
	}{
		"overview": {"/stock?page=n1&plant_id=" + plant + "&storage_location_id=" + location + "&material=MA1&stock_type=blocked&as_of=2026-11-30",
			http.StatusOK, []string{"MA1", "Bracket", "Main plant", "P100S", "10", "1.5", "EA", "Its movements", `href="/materials/` + ss.material.String() + `"`,
				`href="/stock-movements?material=MA1&amp;plant_id=` + plant + `"`, "page=n2", "Main store"}},
		"overview plant":    {"/stock?plant_id=" + plant, http.StatusOK, []string{"P100S Unit", "Every storage location"}},
		"overview invalid":  {"/stock?plant_id=x", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"overview location": {"/stock?storage_location_id=x", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"overview type":     {"/stock?stock_type=frozen", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"overview unknown":  {"/stock?material=NONE", http.StatusUnprocessableEntity, []string{"No material has this number."}},
		"overview date":     {"/stock?as_of=yesterday", http.StatusUnprocessableEntity, []string{"Enter a date"}},
		"overview refused":  {"/stock?plant_id=" + stockRefusedID.String(), http.StatusForbidden, []string{"The stock cannot be shown"}},
		"batches": {"/stock/batches?page=n1&material=MA1&batch=L1&in_transit=true", http.StatusOK, []string{"L1", "MA1", "Bracket", "4",
			`href="/stock/batches/` + ss.batch.String() + `"`, "page=n2", "Does not expire"}},
		"batches invalid": {"/stock/batches?in_transit=maybe", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"batches unknown": {"/stock/batches?batch=NONE", http.StatusUnprocessableEntity, []string{"No batch has this number."}},
		"batches long":    {"/stock/batches?batch=ABCDEFGHIJK", http.StatusUnprocessableEntity, []string{"No batch has this number."}},
		"batches several": {"/stock/batches?batch=L2", http.StatusUnprocessableEntity, []string{"Batches of several materials have this number"}},
		"batches refused": {"/stock/batches?material=LOCKED", http.StatusForbidden, []string{"The stock of batches cannot be shown"}},
		"batch": {"/stock/batches/" + ss.batch.String(), http.StatusOK, []string{"Batch", "L1", "Bracket", "Wade", "Main store", "2027-11-20",
			"The batch is at more locations"}},
		"batch not found": {"/stock/batches/" + uuid.NewString(), http.StatusNotFound, nil},
		"batch no id":     {"/stock/batches/x", http.StatusNotFound, nil},
		"serials": {"/stock/serial-numbers?page=n1&serial=SN1&where=in_stock", http.StatusOK, []string{"SN1", "SN2", "SN3", "In stock", "In transit",
			"In no stock", `href="/stock/serial-numbers/` + ss.serial.String() + `"`, "page=n2"}},
		"serials transit": {"/stock/serial-numbers?where=in_transit", http.StatusOK, []string{"SN2"}},
		"serials none":    {"/stock/serial-numbers?where=none", http.StatusOK, []string{"SN3"}},
		"serials invalid": {"/stock/serial-numbers?where=moon", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"serials long":    {"/stock/serial-numbers?serial=ABCDEFGHIJKLMNOPQRS", http.StatusUnprocessableEntity, []string{"at most 18 characters"}},
		"serials refused": {"/stock/serial-numbers?serial=REFUSED", http.StatusForbidden, []string{"The serial numbers cannot be shown"}},
		"serial": {"/stock/serial-numbers/" + ss.serial.String(), http.StatusOK, []string{"Serial number", "SN1", "4900000012", "Received", "counted",
			"In transit", "561 Initial entry", "Wade", `href="/stock-movements/`}},
		"serial not found": {"/stock/serial-numbers/" + uuid.NewString(), http.StatusNotFound, nil},
		"serial no id":     {"/stock/serial-numbers/x", http.StatusNotFound, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.get(tc.path)
			status(t, name, r, tc.code)
			p := r.page(t)
			for _, want := range tc.wants {
				if !strings.Contains(p.mainText(), want) && !strings.Contains(p.raw, want) {
					t.Errorf("got no %q in %s", want, p.mainText())
				}
			}
		})
	}
	b.get("/stock?plant_id=" + plant + "&material=MA1&stock_type=blocked&as_of=2026-11-30&page=n1")
	for k, want := range map[string]string{"plant_id": plant, "material_id": ss.material.String(), "stock_type": "blocked", "as_of": "2026-11-30",
		"page_token": "n1", "page_size": "25"} {
		if got := ss.asked().Get(k); got != want {
			t.Errorf("listStock's %s: got %q, want %q", k, got, want)
		}
	}
	b.get("/stock/serial-numbers?where=none")
	if q := ss.asked(); q.Get("in_stock") != "false" || q.Get("in_transit") != "false" {
		t.Errorf("serial numbers in none: got %v, want in_stock and in_transit false", q)
	}
	b.get("/stock/batches?batch=L1&in_transit=true")
	if q := ss.asked(); q.Get("batch_id") != ss.batch.String() || q.Get("in_transit") != "true" {
		t.Errorf("batches in transit: got %v, want the batch's id and in_transit", q)
	}
}

// TestStockStubbedPermissions: a person who may not read materials is
// told so when they type one, and no row leads to a material's page nor
// to its movements, whose list finds the material by its number; one
// who may not list org units is offered no plant; the plant's locations
// that could not be read are not offered.
func TestStockStubbedPermissions(t *testing.T) {
	ss, b := newStockStub(t)
	ss.perms.Store([]string{permReadStock})
	r := b.get("/stock?material=MA1")
	status(t, "no materials", r, http.StatusUnprocessableEntity)
	holds(t, "no materials", r.page(t).mainText(), "You may not look this up")
	for _, path := range []string{"/stock", "/stock/batches", "/stock/serial-numbers", "/stock/batches/" + ss.batch.String(),
		"/stock/serial-numbers/" + ss.serial.String()} {
		p := b.get(path).page(t)
		if strings.Contains(p.raw, `href="/materials/`) || strings.Contains(p.raw, `href="/stock-movements?material=`) {
			t.Errorf("%s: got a material's page or movements offered, want none without materials.material.read", path)
		}
		if strings.Contains(p.raw, `name="plant_id"`) {
			t.Errorf("%s: got the plants offered, want none without tenancy.org.read", path)
		}
	}
	ss.perms.Store(stockPerms)
	p := b.get("/stock?plant_id=" + ss.plant.String()).page(t)
	if strings.Contains(p.raw, "P200S") || strings.Contains(p.raw, "LOOSE") {
		t.Error("a plant's locations: got another plant's or none's offered, want the plant's alone")
	}
	ss.down.Store("GET /v1/org-units")
	p = b.get("/stock?plant_id=" + ss.plant.String()).page(t)
	if strings.Contains(p.raw, `name="storage_location_id"`) || strings.Contains(p.raw, `name="plant_id"`) {
		t.Error("org units down: got plants or locations offered, want none")
	}
}

// TestStockUnavailable: each page answers the API's failure as the
// workspace's own page; a material or a batch that cannot be looked up
// is said on its field; the stock of a batch that cannot be read is said
// on its page.
func TestStockUnavailable(t *testing.T) {
	ss, b := newStockStub(t)
	for path, route := range map[string]string{
		"/stock":                                      "GET /v1/stock",
		"/stock/batches":                              "GET /v1/batch-stock",
		"/stock/serial-numbers":                       "GET /v1/serial-numbers",
		"/stock/batches/" + ss.batch.String():         "GET /v1/batches/",
		"/stock/serial-numbers/" + ss.serial.String(): "GET /v1/serial-numbers/",
	} {
		ss.down.Store(route)
		status(t, path, b.get(path), http.StatusServiceUnavailable)
	}
	ss.down.Store("GET /v1/me")
	for _, path := range []string{"/stock", "/stock/batches", "/stock/serial-numbers", "/stock/batches/" + ss.batch.String(),
		"/stock/serial-numbers/" + ss.serial.String()} {
		status(t, "who is signed in, "+path, b.get(path), http.StatusServiceUnavailable)
	}
	ss.down.Store("GET /v1/materials")
	r := b.get("/stock?material=MA1")
	status(t, "materials down", r, http.StatusUnprocessableEntity)
	holds(t, "materials down", r.page(t).mainText(), "This could not be looked up just now")
	ss.down.Store("GET /v1/batches")
	r = b.get("/stock/batches?batch=L1")
	status(t, "batches down", r, http.StatusUnprocessableEntity)
	holds(t, "batches down", r.page(t).mainText(), "This could not be looked up just now")
	ss.down.Store("")
	ss.held.Store(answer(403, problemJSON(403, "identity.permission_missing")))
	r = b.get("/stock/batches/" + ss.batch.String())
	status(t, "a batch's stock refused", r, http.StatusOK)
	holds(t, "a batch's stock refused", r.page(t).mainText(), "L1", "The stock of batches cannot be shown")
	ss.held.Store(answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "a batch's stock down", b.get("/stock/batches/"+ss.batch.String()), http.StatusServiceUnavailable)
	ss.read.Store(answer(403, problemJSON(403, "identity.permission_missing")))
	r = b.get("/stock/batches/" + ss.batch.String())
	status(t, "a batch refused", r, http.StatusForbidden)
	holds(t, "a batch refused", r.page(t).mainText(), "The batch cannot be shown")
}
