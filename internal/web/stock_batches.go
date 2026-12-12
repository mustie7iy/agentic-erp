package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The stock of batches and a batch's page (ADR-0082 As built S2f): read
// only. A batch is created by createBatch, which waits for January
// (stock-screens plan, lane 2); a batch typed by its number is found by
// listBatches.

// batchLocations is the most locations a batch's page shows its stock
// at: a page of listBatchStock.
const batchLocations = 100

// stockBatches is the stock of batches (listBatchStock), held at a
// location or in transit to it, filtered by the query: a filter that is
// no id or no choice is refused before the API is asked, and a material
// or a batch not found is its field's error, with nothing read.
func (s *Server) stockBatches(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	transit := q.Get(ui.FieldStockTransit)
	l := ui.BatchStockList{Filters: ui.BatchStockFilters{Batch: strings.TrimSpace(q.Get(ui.FieldStockBatch)), Transit: transit == "true"}}
	f := &l.Filters
	where, valid := s.stockFilters(ctx, m, q, &f.StockWhere)
	valid = valid && (transit == "" || f.Transit)
	params := gen.ListBatchStockParams{PlantID: where.plant, StorageLocationID: where.location, MaterialID: where.material,
		PageSize: gen.NewOptInt32(stockPageSize), PageToken: stockPage(q)}
	if f.Transit {
		params.InTransit = gen.NewOptBool(true)
	}
	if valid && f.Batch != "" && f.MaterialError == "" {
		params.BatchID, f.BatchError = s.batchByNumber(ctx, f.Batch, where.material)
	}
	status := http.StatusOK
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case f.MaterialError != "" || f.BatchError != "":
		status = http.StatusUnprocessableEntity
	default:
		res, err := s.API.ListBatchStock(ctx, params)
		page, ok := res.(*gen.BatchStockPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listBatchStock", res, err)
			if !show {
				return
			}
			l.Refusal, status = explain(i18n.StockBatchRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = batchStockRows(page.Items, m), nextList(ui.BatchStockFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.BatchStock(s.page(i18n.StockBatchTitle, ui.StockPath, p, m), l))
}

// batchByNumber is the batch of the number (listBatches), of the
// material when one is chosen; else why there is none: no batch has the
// number, batches of several materials have it, or they could not be
// looked up.
func (s *Server) batchByNumber(ctx context.Context, number string, material gen.OptUUID) (gen.OptUUID, i18n.Key) {
	if len(number) > batchNumberLength {
		return gen.OptUUID{}, i18n.StockBatchUnknown
	}
	res, err := s.API.ListBatches(ctx, gen.ListBatchesParams{Number: gen.NewOptString(number), MaterialID: material, PageSize: gen.NewOptInt32(2)})
	page, ok := res.(*gen.BatchPage)
	switch {
	case !ok:
		return gen.OptUUID{}, s.lookupUnread(ctx, "listBatches", res, err)
	case len(page.Items) == 0:
		return gen.OptUUID{}, i18n.StockBatchUnknown
	case len(page.Items) > 1:
		return gen.OptUUID{}, i18n.StockBatchSeveral
	}
	return gen.NewOptUUID(page.Items[0].ID), ""
}

// batchNumberLength is the longest number a batch has (the contract's
// maxLength): a longer one is no batch's, and the API is not asked.
const batchNumberLength = 10

// batchStockRows are a page of the stock of batches as the list shows
// it; a material leads to its page for a person who may read materials.
func batchStockRows(items []gen.BatchStock, m me) []ui.BatchStockRow {
	out := make([]ui.BatchStockRow, 0, len(items))
	for _, b := range items {
		out = append(out, ui.BatchStockRow{Batch: b.BatchNumber, Path: ui.BatchPath(b.BatchID.String()), Material: b.MaterialNumber,
			Description: b.MaterialDescription, Owner: stockMaterialPath(b.MaterialID, m), Made: b.ManufactureDate, Expires: optionalDay(b.ExpiryDate),
			Plant: ui.StockPlace{Code: b.PlantCode, Name: b.PlantName}, Location: ui.StockPlace{Code: b.StorageLocationCode, Name: b.StorageLocationName},
			Company: b.CompanyCode, Stock: stockQuantities(b.Quantity, b.QualityInspectionQuantity, b.BlockedQuantity)})
	}
	return out
}

// stockBatch is a batch's page (getBatch): its material, dates and
// creator, and its stock by location (listBatchStock), whose refusal is
// said in its place.
func (s *Server) stockBatch(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := s.API.GetBatch(ctx, gen.GetBatchParams{ID: id})
	got, ok := res.(*gen.GetBatchOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getBatch", res, err, ui.StockPath, i18n.StockBatchPageTitle, i18n.StockBatchDocRefused, i18n.StockBatchBack)
		return
	}
	b := got.Response
	bp := ui.BatchPage{Number: b.Number, Material: b.MaterialNumber, Description: b.MaterialDescription, MaterialPath: stockMaterialPath(b.MaterialID, m),
		Made: b.ManufactureDate, Expires: optionalDay(b.ExpiryDate), Created: b.CreatedAt,
		CreatedBy: s.names(ctx, p, []uuid.UUID{b.CreatedBy})[b.CreatedBy]}
	sres, err := s.API.ListBatchStock(ctx, gen.ListBatchStockParams{BatchID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(batchLocations)})
	if page, ok := sres.(*gen.BatchStockPage); ok {
		bp.Rows, bp.More = batchStockRows(page.Items, m), page.NextPageToken.Set
	} else {
		prob, show := s.refusal(w, r, p, "listBatchStock", sres, err)
		if !show {
			return
		}
		bp.Refusal = explain(i18n.StockBatchRefusedTitle, prob, m)
	}
	s.render(w, r, http.StatusOK, ui.Batch(s.page(i18n.StockBatchPageTitle, ui.StockPath, p, m), bp))
}
