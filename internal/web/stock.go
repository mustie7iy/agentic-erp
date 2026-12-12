package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Stock: what is on hand by material, plant, storage location and stock
// type, and the stock of batches and serial numbers (batch 120, lane
// stock; ADR-0052 §2, ADR-0082, ADR-0085). This file is the lane's: its
// routes, its inventory, the filters its three lists share and the stock
// overview; the batches are in stock_batches.go, the serial numbers in
// stock_serials.go. routes.go and operations.go already call both and
// need no further change. Every figure is the API's: the workspace adds
// no quantity to another.

// stockRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) stockRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.StockPath, s.signedIn(s.stockOverview))
	route("GET "+ui.BatchStockPath, s.signedIn(s.stockBatches))
	route("GET "+ui.BatchStockPath+"/{id}", s.signedIn(s.stockBatch))
	route("GET "+ui.SerialNumbersPath, s.signedIn(s.stockSerials))
	route("GET "+ui.SerialNumbersPath+"/{id}", s.signedIn(s.stockSerial))
}

// The reads the lists share: the plants and a plant's storage locations
// (listOrgUnits, each by its kind), the material by its number
// (listMaterials), and the stock of batches, which a batch's page reads
// too.
var (
	opStockPlants     = Operation{ID: "listOrgUnits", HiddenBy: permReadCompanies}
	opStockLocations  = Operation{ID: "listOrgUnits", HiddenBy: permReadCompanies}
	opStockMaterial   = Operation{ID: "listMaterials", HiddenBy: permReadMaterials}
	opStockBatchStock = Operation{ID: "listBatchStock", HiddenBy: permReadStock}
)

// stockScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. The lists
// read the plants, the chosen plant's storage locations and the material
// typed besides their own; the stock of batches finds a batch typed by
// its number (listBatches).
var stockScreens = map[string][]Operation{
	"GET /stock": {opMe, opStockPlants, opStockLocations, opStockMaterial, {ID: "listStock", HiddenBy: permReadStock}},
	"GET /stock/batches": {opMe, opStockPlants, opStockLocations, opStockMaterial, {ID: "listBatches", HiddenBy: permReadStock},
		opStockBatchStock},
	"GET /stock/batches/{id}":        {opMe, {ID: "getBatch", HiddenBy: permReadStock}, opStockBatchStock, opNames},
	"GET /stock/serial-numbers":      {opMe, opStockPlants, opStockLocations, opStockMaterial, {ID: "listSerialNumbers", HiddenBy: permReadStock}},
	"GET /stock/serial-numbers/{id}": {opMe, {ID: "getSerialNumber", HiddenBy: permReadStock}},
}

// A page of a stock list shows stockPageSize rows.
const stockPageSize = 25

// stockWhere are the API's filters the three lists share, as the query
// asks for them.
type stockWhere struct {
	plant, location, material gen.OptUUID
}

// stockFilters reads the filters the lists share into f: the plants to
// choose from, the chosen plant's storage locations, and the material
// typed, found by its number (its field's error when none has it or it
// cannot be looked up). valid is false when the plant or the location
// is no id, and then nothing is read.
func (s *Server) stockFilters(ctx context.Context, m me, q url.Values, f *ui.StockWhere) (where stockWhere, valid bool) {
	var plantOK, locationOK bool
	where.plant, plantOK = idParam(q.Get(ui.FieldPlant))
	where.location, locationOK = idParam(q.Get(ui.FieldStockLocation))
	f.Material = strings.TrimSpace(q.Get(ui.FieldMaterial))
	if !plantOK || !locationOK {
		return where, false
	}
	f.Plants = s.plantOptions(ctx, m, q.Get(ui.FieldPlant))
	if plant, ok := where.plant.Get(); ok {
		f.Locations = s.stockLocations(ctx, m, plant, q.Get(ui.FieldStockLocation))
	}
	switch {
	case f.Material == "":
	case !m.may(permReadMaterials):
		f.MaterialError = i18n.EntryLookupRefused
	default:
		id, found, why := s.materialFinder(ctx, map[uuid.UUID]gen.Material{})(f.Material)
		switch {
		case why != "":
			f.MaterialError = why
		case !found:
			f.MaterialError = i18n.StockMaterialUnknown
		default:
			where.material = gen.NewOptUUID(id)
		}
	}
	return where, true
}

// stockLocations are the plant's storage locations by code, the chosen
// one marked: listOrgUnits has no parent filter, so the tenant's first
// maxOrgUnits are read and the plant's kept. nil when they could not be
// listed.
func (s *Server) stockLocations(ctx context.Context, m me, plant uuid.UUID, chosen string) []ui.Option {
	page, ok := listed[*gen.OrgUnitPage](ctx, s, m, permReadCompanies, "listOrgUnits", func() (any, error) {
		return s.API.ListOrgUnits(ctx, gen.ListOrgUnitsParams{Kind: gen.NewOptString("storage_location"), PageSize: gen.NewOptInt32(maxOrgUnits),
			OrderBy: gen.NewOptString("code")})
	})
	if !ok {
		return nil
	}
	out := []ui.Option{}
	for _, u := range page.Items {
		if parent, ok := u.ParentID.Get(); ok && parent == plant {
			out = append(out, ui.Option{Value: u.ID.String(), Text: codeName(u.Code, u.Name), Selected: u.ID.String() == chosen})
		}
	}
	return out
}

// stockPage is the page token the query asks for.
func stockPage(q url.Values) gen.OptString {
	if v := q.Get(ui.FieldPage); v != "" {
		return gen.NewOptString(v)
	}
	return gen.OptString{}
}

// stockOverview is the stock by material, plant and storage location
// (listStock), filtered by the query: a filter that is no id or no
// stock type is refused before the API is asked, and a material not
// found or a day that is none is its field's error, with nothing read.
func (s *Server) stockOverview(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	kind := q.Get(ui.FieldStockType)
	l := ui.StockList{Filters: ui.StockFilters{AsOf: strings.TrimSpace(q.Get(ui.FieldStockAsOf)), Types: choices(stockTypes, kind)}}
	f := &l.Filters
	where, valid := s.stockFilters(ctx, m, q, &f.StockWhere)
	params := gen.ListStockParams{PlantID: where.plant, StorageLocationID: where.location, MaterialID: where.material,
		PageSize: gen.NewOptInt32(stockPageSize), PageToken: stockPage(q)}
	params.AsOf, f.AsOfError = dateParam(f.AsOf)
	if kind != "" {
		_, known := stockTypes[kind]
		valid = valid && known
		params.StockType = gen.NewOptString(kind)
	}
	status := http.StatusOK
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case f.MaterialError != "" || f.AsOfError != "":
		status = http.StatusUnprocessableEntity
	default:
		res, err := s.API.ListStock(ctx, params)
		page, ok := res.(*gen.StockPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listStock", res, err)
			if !show {
				return
			}
			l.Refusal, status = explain(i18n.StockRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = stockRows(page.Items, m), nextList(ui.StockListFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.StockOverview(s.page(i18n.StockTitle, ui.StockPath, p, m), l))
}

// stockRows are a page of stock as the overview shows it; a material
// leads to its page for a person who may read materials.
func stockRows(items []gen.Stock, m me) []ui.StockRow {
	out := make([]ui.StockRow, 0, len(items))
	for _, st := range items {
		out = append(out, ui.StockRow{Material: st.MaterialNumber, Description: st.MaterialDescription, Path: stockMaterialPath(st.MaterialID, m),
			Plant: ui.StockPlace{Code: st.PlantCode, Name: st.PlantName}, Location: ui.StockPlace{Code: st.StorageLocationCode, Name: st.StorageLocationName},
			Company: st.CompanyCode, Stock: stockQuantities(st.Quantity, st.QualityInspectionQuantity, st.BlockedQuantity),
			Movements: ui.MovementsFor(st.MaterialNumber, st.PlantID.String())})
	}
	return out
}

// stockMaterialPath is a material's page, "" for a person who may not
// read materials.
func stockMaterialPath(id uuid.UUID, m me) string {
	if !m.may(permReadMaterials) {
		return ""
	}
	return ui.MaterialPath(id.String())
}

// stockQuantities are a location's stock by type as the API gives it,
// all three in the material's base unit.
func stockQuantities(unrestricted, quality, blocked gen.Quantity) ui.StockQuantities {
	return ui.StockQuantities{Unrestricted: unrestricted.Value, Quality: quality.Value, Blocked: blocked.Value, Unit: unrestricted.Unit}
}
