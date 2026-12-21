package inventory

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

const countPath = "/v1/physical-inventory-documents/"

// countAPI is a count document as the API gives it, naming its company,
// plant, storage location and materials.
func countAPI(d CountDocument, r refs) gen.PhysicalInventoryDocument {
	plant, loc := r.units[d.PlantID], r.units[d.StorageLocationID]
	out := gen.PhysicalInventoryDocument{ID: d.ID, Version: d.Version, CreatedAt: d.CreatedAt, CreatedBy: d.CreatedBy, UpdatedAt: d.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(d.UpdatedBy), Number: d.Number, LegalEntityID: d.LegalEntityID, CompanyCode: r.companies[d.LegalEntityID].Code,
		FiscalYear: int32(d.FiscalYear), PlantID: d.PlantID, PlantCode: plant.Code, PlantName: plant.Name, StorageLocationID: d.StorageLocationID,
		StorageLocationCode: loc.Code, StorageLocationName: loc.Name, DocumentDate: d.DocumentDate, Status: d.Status,
		Items: make([]gen.PhysicalInventoryItem, len(d.Items))}
	for i, it := range d.Items {
		m := r.materials[it.MaterialID]
		item := gen.PhysicalInventoryItem{ItemNo: int32(it.ItemNo), MaterialID: it.MaterialID, MaterialNumber: m.Number, MaterialDescription: m.Description,
			BookQuantity: gen.Quantity{Value: it.Book, Unit: m.BaseUnit}, CountedAt: apitypes.OptDateTime(it.CountedAt), CountedBy: apitypes.OptUUID(it.CountedBy),
			CountedByName: apitypes.OptString(it.CountedByName), BatchID: apitypes.OptUUID(it.BatchID), BatchNumber: apitypes.OptString(it.BatchNumber),
			Added: it.Added, StockType: gen.NewOptString(it.StockType)}
		if it.Counted != nil {
			item.CountedQuantity = gen.NewOptQuantity(gen.Quantity{Value: *it.Counted, Unit: m.BaseUnit})
			item.EntryQuantity = gen.NewOptQuantity(gen.Quantity{Value: *it.Entry, Unit: *it.EntryUnit})
		}
		if it.ReasonCode != nil {
			item.ReasonCode = gen.NewOptString(*it.ReasonCode)
			item.ReasonDescription = gen.NewOptString(countReasonDescription(it.Book, *it.Counted, *it.ReasonCode, r.reasons))
		}
		if it.Difference != nil {
			item.Difference = gen.NewOptQuantity(gen.Quantity{Value: *it.Difference, Unit: m.BaseUnit})
			item.DifferenceValue = gen.NewOptMoney(apitypes.Money(*it.Amount, d.Currency, d.Exponent))
		}
		item.MaterialDocumentID, item.MaterialDocumentNumber = apitypes.OptUUID(it.MaterialDocumentID), apitypes.OptString(it.MaterialDocumentNumber)
		item.CountNo, item.EarlierCounts = int32(it.CountNo()), earlierAPI(it, m.BaseUnit, r)
		item.RecountDocumentID, item.RecountDocumentNumber = apitypes.OptUUID(it.RecountDocumentID), apitypes.OptString(it.RecountDocumentNumber)
		item.RecountDocumentStatus, item.SerialNumbers = apitypes.OptString(it.RecountDocumentStatus), serialsAPI(it.Serials)
		out.Items[i] = item
	}
	out.WorkflowRequestID = apitypes.OptUUID(d.WorkflowRequestID)
	out.RecountOfID, out.RecountOfNumber = apitypes.OptUUID(d.RecountOf), apitypes.OptString(d.RecountOfNumber)
	if d.DifferenceValue != nil {
		out.DifferenceValue = gen.NewOptMoney(apitypes.Money(*d.DifferenceValue, d.Currency, d.Exponent))
	}
	return out
}

// serialsAPI is an item's units as the API gives them (S2c6); nil, left
// out, for an item without any.
func serialsAPI(serials []CountSerial) []gen.PhysicalInventorySerialNumber {
	if serials == nil {
		return nil
	}
	out := make([]gen.PhysicalInventorySerialNumber, len(serials))
	for i, s := range serials {
		out[i] = gen.PhysicalInventorySerialNumber{SerialNumberID: s.SerialID, SerialNumber: s.Number, Book: s.Book,
			MaterialDocumentID: apitypes.OptUUID(s.MaterialDocumentID), MaterialDocumentNumber: apitypes.OptString(s.MaterialDocumentNumber)}
		if s.Found != nil {
			out[i].Found = gen.NewOptBool(*s.Found)
		}
	}
	return out
}

// earlierAPI is an item's earlier counts as the API gives them, in count
// order, each reason described as the item's (S2d3); none is an empty
// list.
func earlierAPI(it CountItem, base string, r refs) []gen.PhysicalInventoryEarlierCount {
	out := make([]gen.PhysicalInventoryEarlierCount, len(it.Earlier))
	for i, c := range it.Earlier {
		out[i] = gen.PhysicalInventoryEarlierCount{CountNo: int32(c.CountNo), CountedQuantity: gen.Quantity{Value: c.Counted, Unit: base},
			EntryQuantity: gen.Quantity{Value: c.Entry, Unit: c.EntryUnit}, CountedAt: c.CountedAt, CountedBy: c.CountedBy,
			CountedByName: apitypes.OptString(c.CountedByName), RecountedAt: c.RecountedAt, RecountedBy: c.RecountedBy, RecountedByName: c.RecountedByName}
		if c.ReasonCode != nil {
			out[i].ReasonCode = gen.NewOptString(*c.ReasonCode)
			out[i].ReasonDescription = gen.NewOptString(countReasonDescription(it.Book, c.Counted, *c.ReasonCode, r.reasons))
		}
	}
	return out
}

// RecountPhysicalInventoryItems implements POST
// /v1/physical-inventory-documents/{id}:recount.
func (e *Endpoints) RecountPhysicalInventoryItems(ctx context.Context, req *gen.PhysicalInventoryRecount,
	params gen.RecountPhysicalInventoryItemsParams) (gen.RecountPhysicalInventoryItemsRes, error) {
	nos := make([]int, len(req.Items))
	for i, it := range req.Items {
		nos[i] = int(it.ItemNo)
	}
	d, err := e.Recount(ctx, params.ID, versionOf(params.IfMatch), nos)
	out, tag, err := e.oneCount(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &gen.EnterPhysicalInventoryCountOKHeaders{ETag: tag, Response: out}, nil
}

// CreatePhysicalInventoryRecountDocument implements POST
// /v1/physical-inventory-documents/{id}:createRecountDocument (S2d5): the
// recount document, its ETag and where it is read.
func (e *Endpoints) CreatePhysicalInventoryRecountDocument(ctx context.Context, req *gen.PhysicalInventoryRecount,
	params gen.CreatePhysicalInventoryRecountDocumentParams) (gen.CreatePhysicalInventoryRecountDocumentRes, error) {
	nos := make([]int, len(req.Items))
	for i, it := range req.Items {
		nos[i] = int(it.ItemNo)
	}
	d, err := e.RecountByDocument(ctx, params.ID, versionOf(params.IfMatch), nos)
	out, tag, err := e.oneCount(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &gen.PhysicalInventoryDocumentHeaders{ETag: tag, Location: gen.NewOptString(countPath + d.ID.String()), Response: out}, nil
}

// PostPhysicalInventoryDifferences implements POST
// /v1/physical-inventory-documents/{id}:postDifferences, with the reasons
// its body names (S2d4).
func (e *Endpoints) PostPhysicalInventoryDifferences(ctx context.Context, req gen.OptPhysicalInventoryDifferencePosting,
	params gen.PostPhysicalInventoryDifferencesParams) (gen.PostPhysicalInventoryDifferencesRes, error) {
	reasons := make([]DifferenceReason, len(req.Value.Items)) // none without a body
	for i, it := range req.Value.Items {
		reasons[i] = DifferenceReason{ItemNo: int(it.ItemNo), ReasonCode: it.ReasonCode}
	}
	d, err := e.PostDifferences(ctx, params.ID, versionOf(params.IfMatch), reasons)
	out, tag, err := e.oneCount(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &gen.EnterPhysicalInventoryCountOKHeaders{ETag: tag, Response: out}, nil
}

// oneCount is a single count document as the API gives it, with its ETag,
// its version.
func (e *Endpoints) oneCount(ctx context.Context, d CountDocument, err error) (gen.PhysicalInventoryDocument, gen.OptString, error) {
	if err != nil {
		return gen.PhysicalInventoryDocument{}, gen.OptString{}, err
	}
	r, err := e.documentCountRefs(ctx, []CountDocument{d})
	if err != nil {
		return gen.PhysicalInventoryDocument{}, gen.OptString{}, err
	}
	return countAPI(d, r), gen.NewOptString(etag.Format(d.Version)), nil
}

// CreatePhysicalInventoryDocument implements POST /v1/physical-inventory-documents.
func (e *Endpoints) CreatePhysicalInventoryDocument(ctx context.Context, req *gen.PhysicalInventoryDocumentCreate,
	_ gen.CreatePhysicalInventoryDocumentParams) (gen.CreatePhysicalInventoryDocumentRes, error) {
	ms, types := make([]uuid.UUID, len(req.Items)), make([]string, len(req.Items))
	for i, it := range req.Items {
		ms[i], types[i] = it.MaterialID, it.StockType.Value
	}
	d, err := e.CreateCount(ctx, CountInput{PlantID: req.PlantID, StorageLocationID: req.StorageLocationID, Materials: ms, StockTypes: types})
	out, tag, err := e.oneCount(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &gen.PhysicalInventoryDocumentHeaders{ETag: tag, Location: gen.NewOptString(countPath + d.ID.String()), Response: out}, nil
}

// GetPhysicalInventoryDocument implements GET /v1/physical-inventory-documents/{id}.
func (e *Endpoints) GetPhysicalInventoryDocument(ctx context.Context, params gen.GetPhysicalInventoryDocumentParams) (gen.GetPhysicalInventoryDocumentRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	d, err := loadCount(ctx, tx, params.ID, false)
	out, tag, err := e.oneCount(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &gen.GetPhysicalInventoryDocumentOKHeaders{ETag: tag, Response: out}, nil
}

// EnterPhysicalInventoryCount implements POST /v1/physical-inventory-documents/{id}:enterCount.
func (e *Endpoints) EnterPhysicalInventoryCount(ctx context.Context, req *gen.PhysicalInventoryCountEntry,
	params gen.EnterPhysicalInventoryCountParams) (gen.EnterPhysicalInventoryCountRes, error) {
	entries := make([]CountEntry, len(req.Items))
	for i, it := range req.Items {
		entries[i] = CountEntry{ItemNo: int(it.ItemNo.Value), MaterialID: apitypes.Ptr[uuid.UUID](it.MaterialID), BatchNumber: apitypes.Ptr[string](it.BatchNumber),
			Quantity: it.Quantity.Value, Unit: it.Quantity.Unit, ReasonCode: apitypes.Ptr[string](it.ReasonCode), SerialNumbers: it.SerialNumbers,
			StockType: apitypes.Ptr[string](it.StockType)}
	}
	d, err := e.EnterCount(ctx, params.ID, versionOf(params.IfMatch), entries)
	out, tag, err := e.oneCount(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &gen.EnterPhysicalInventoryCountOKHeaders{ETag: tag, Response: out}, nil
}

// versionOf checks a count document against the version a request read.
func versionOf(ifMatch string) func(CountDocument) error {
	return func(d CountDocument) error { return etag.Check(ifMatch, d.Version) }
}

var countSort = pagination.Sort{Default: "created_at", DefaultDesc: true,
	Fields: []pagination.Field{{Name: "created_at", Column: "created_at", Type: "timestamptz"}}}

// ListPhysicalInventoryDocuments implements GET
// /v1/physical-inventory-documents: the count documents of the companies
// the caller may act in, the latest first, filtered by plant, storage
// location, status, a material one of their items counts and a reason an
// item's latest count names (S2d3).
func (e *Endpoints) ListPhysicalInventoryDocuments(ctx context.Context, params gen.ListPhysicalInventoryDocumentsParams) (gen.ListPhysicalInventoryDocumentsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	plant, loc, material := apitypes.Ptr[uuid.UUID](params.PlantID), apitypes.Ptr[uuid.UUID](params.StorageLocationID), apitypes.Ptr[uuid.UUID](params.MaterialID)
	scope := fmt.Sprintf("listPhysicalInventoryDocuments|%s|%s|%s|%s|%s", plant, loc, material, params.Status.Value, params.ReasonCode.Value)
	ks, err := e.Pages.Keyset(countSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("inventory: page of count documents: %w", err)
	}
	a, err := access(ctx)
	if err != nil {
		return nil, err
	}
	query, args := ks.SQL(`SELECT * FROM (`+countSelect+` WHERE ($1 OR d.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR d.plant_id = $3)
		AND ($4::uuid IS NULL OR d.storage_location_id = $4) AND ($5 = '' OR d.status = $5)
		AND ($6::uuid IS NULL OR EXISTS (SELECT FROM inventory.count_item i WHERE i.tenant_id = d.tenant_id AND i.count_document_id = d.id
			AND i.material_id = $6))
		AND ($7 = '' OR EXISTS (SELECT FROM inventory.count_item i WHERE i.tenant_id = d.tenant_id AND i.count_document_id = d.id
			AND i.reason_code = $7))) x WHERE true`,
		[]any{a.All, a.IDs, plant, loc, params.Status.Value, material, params.ReasonCode.Value})
	rows, _ := tx.Query(ctx, query, args...)
	ds, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CountDocument, error) { return scanCount(r) })
	if err != nil {
		return nil, fmt.Errorf("inventory: list count documents: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, ds, func(d CountDocument) (string, uuid.UUID) { return pagination.Instant(d.CreatedAt), d.ID },
		func(page []CountDocument) (refs, error) { return e.documentCountRefs(ctx, page) }, countAPI)
	if err != nil {
		return nil, err
	}
	return &gen.PhysicalInventoryDocumentPage{Items: items, NextPageToken: next}, nil
}
