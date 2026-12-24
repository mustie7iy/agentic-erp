package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// priceBatchVersion is the version of every price batch: it is written
// once and never changed.
const priceBatchVersion = 1

// priceChangeInput is a mass change as the API sends it.
func priceChangeInput(req *gen.SalesPriceChangeCreate) PriceChange {
	in := PriceChange{LegalEntityID: req.LegalEntityID, ValidFrom: req.ValidFrom, ValidTo: apitypes.Ptr[time.Time](req.ValidTo), Reason: req.Reason,
		ConditionType: apitypes.Ptr[string](req.ConditionType), ItemKeys: req.ItemKeys, CustomerID: apitypes.Ptr[uuid.UUID](req.CustomerID),
		PriceGroup: apitypes.Ptr[string](req.PriceGroup), Currency: apitypes.Ptr[string](req.Currency), Percent: apitypes.Ptr[string](req.Percent)}
	if a, ok := req.Amount.Get(); ok {
		in.Amount = &Amount{Value: a.Amount, Currency: a.Currency}
	}
	return in
}

// PreviewSalesPriceChange implements POST /v1/sales-price-changes/preview.
func (e *Endpoints) PreviewSalesPriceChange(ctx context.Context, req *gen.SalesPriceChangeCreate, _ gen.PreviewSalesPriceChangeParams) (gen.PreviewSalesPriceChangeRes, error) {
	le, shown, err := e.PreviewPriceChange(ctx, priceChangeInput(req))
	if err != nil {
		return nil, err
	}
	return e.previewAnswer(ctx, le, shown)
}

// ChangeSalesPrices implements POST /v1/sales-price-changes.
func (e *Endpoints) ChangeSalesPrices(ctx context.Context, req *gen.SalesPriceChangeCreate, _ gen.ChangeSalesPricesParams) (gen.ChangeSalesPricesRes, error) {
	b, err := e.ChangePrices(ctx, priceChangeInput(req))
	if err != nil {
		return nil, err
	}
	return e.batchAnswer(ctx, b)
}

// PreviewSalesPriceUpload implements POST /v1/sales-price-uploads/preview.
func (e *Endpoints) PreviewSalesPriceUpload(ctx context.Context, req *gen.SalesPriceUploadMultipart, _ gen.PreviewSalesPriceUploadParams) (gen.PreviewSalesPriceUploadRes, error) {
	le, shown, err := e.PreviewPriceUpload(ctx, req.LegalEntityID, req.Reason, []byte(req.File))
	if err != nil {
		return nil, err
	}
	return e.previewAnswer(ctx, le, shown)
}

// UploadSalesPrices implements POST /v1/sales-price-uploads.
func (e *Endpoints) UploadSalesPrices(ctx context.Context, req *gen.SalesPriceUploadMultipart, _ gen.UploadSalesPricesParams) (gen.UploadSalesPricesRes, error) {
	b, err := e.UploadPrices(ctx, req.LegalEntityID, req.Reason, []byte(req.File))
	if err != nil {
		return nil, err
	}
	return e.batchAnswer(ctx, b)
}

// batchAnswer is a recorded batch as its operation answers it, with its
// company's code and name.
func (e *Endpoints) batchAnswer(ctx context.Context, b PriceBatch) (*gen.SalesPriceBatchHeaders, error) {
	refs, err := e.references(ctx, []named{{legalEntity: b.LegalEntityID}})
	if err != nil {
		return nil, err
	}
	le := refs.companies[b.LegalEntityID]
	return &gen.SalesPriceBatchHeaders{Response: gen.SalesPriceBatch{ID: b.ID, Version: priceBatchVersion, CreatedAt: b.CreatedAt, CreatedBy: b.CreatedBy,
		UpdatedAt: b.CreatedAt, UpdatedBy: gen.NewOptUUID(b.CreatedBy), LegalEntityID: b.LegalEntityID, CompanyCode: le.Code, CompanyName: le.Name,
		Origin: b.Origin, Reason: b.Reason, Records: int32(b.Records)}}, nil // at most maxBatchRecords
}

// previewAPI is a batch's proposed records as a preview answers them.
func previewAPI(le tenancy.Entity, shown []Proposal, customers map[uuid.UUID]partner.Named) gen.SalesPriceBatchPreview {
	out := gen.SalesPriceBatchPreview{LegalEntityID: le.ID, CompanyCode: le.Code, CompanyName: le.Name, Count: int32(len(shown)), // at most maxBatchRecords
		Records: make([]gen.SalesPriceProposal, len(shown))}
	for i, p := range shown {
		r := gen.SalesPriceProposal{ItemKey: p.ItemKey, CustomerID: apitypes.OptUUID(p.CustomerID), PriceGroup: apitypes.OptString(p.PriceGroup), Kind: p.Kind,
			ConditionType: apitypes.OptString(p.ConditionType), Unit: apitypes.OptString(p.Unit), PriceUnit: apitypes.OptInt32(p.PriceUnit),
			Percent: apitypes.OptString(p.Percent), ValidFrom: p.ValidFrom, ValidTo: apitypes.OptDate(p.ValidTo), ScaleBasis: apitypes.OptString(p.ScaleBasis),
			Scale: scaleAPI(p.Price)}
		r.UnitPrice, r.Amount = rates(p.Price)
		if p.CustomerID != nil {
			c := customers[*p.CustomerID] // checked a customer of the company in this transaction, so named
			r.CustomerNumber, r.CustomerName = gen.NewOptString(c.Number), gen.NewOptString(c.Name)
		}
		if p.Line > 0 {
			r.Line = gen.NewOptInt32(int32(p.Line)) // a line of a file of at most 1 MB
		}
		if src := p.BasedOn; src != nil {
			s := gen.SalesPriceChangeSource{PriceID: src.ID, ValidFrom: src.ValidFrom, ValidTo: apitypes.OptDate(src.ValidTo)}
			s.UnitPrice, s.Amount = rates(*src)
			r.BasedOn = gen.NewOptSalesPriceChangeSource(s)
		}
		out.Records[i] = r
	}
	return out
}

// previewAnswer is a preview with the names of the customers its records
// are for, read once for all of them.
func (e *Endpoints) previewAnswer(ctx context.Context, le tenancy.Entity, shown []Proposal) (*gen.SalesPriceBatchPreviewHeaders, error) {
	var ids []uuid.UUID
	for _, p := range shown {
		if p.CustomerID != nil {
			ids = append(ids, *p.CustomerID)
		}
	}
	customers, err := e.Partners.Names(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("sales: customers of a price preview: %w", err)
	}
	return &gen.SalesPriceBatchPreviewHeaders{Response: previewAPI(le, shown, customers)}, nil
}

// rates are a record's price and fixed amount as the API gives them, each
// in the record's currency, absent when it has none.
func rates(p Price) (gen.OptMoney, gen.OptMoney) {
	var price, fixed gen.OptMoney
	if p.UnitPrice != nil {
		price = gen.NewOptMoney(apitypes.Money(*p.UnitPrice, *p.Currency, *p.Exponent))
	}
	if p.Amount != nil {
		fixed = gen.NewOptMoney(apitypes.Money(*p.Amount, *p.Currency, *p.Exponent))
	}
	return price, fixed
}
