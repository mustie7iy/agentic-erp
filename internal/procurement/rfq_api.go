package procurement

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The handlers of requests for quotation (ADR-0069), in a file of their
// own beside rfq.go.

func rfqInputs(items []gen.RfqItemInput) []ItemInput {
	out := make([]ItemInput, len(items))
	for i, it := range items {
		out[i] = ItemInput{No: apitypes.Ptr[int32](it.ItemNo), MaterialKey: it.MaterialKey.Value, MaterialID: apitypes.Ptr[uuid.UUID](it.MaterialID),
			Description: it.Description.Value, Quantity: it.Quantity.Value,
			Unit: it.Quantity.Unit, AccountID: it.AccountID, DeliveryDate: apitypes.Ptr[time.Time](it.DeliveryDate)}
	}
	return out
}

func rfqToAPI(r RFQ) gen.Rfq {
	out := gen.Rfq{ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(r.UpdatedBy), DocumentNumber: r.DocumentNumber, LegalEntityID: r.LegalEntityID, CompanyCode: r.CompanyCode,
		CompanyName: r.CompanyName, Currency: r.Currency,
		DueDate: r.DueDate, Status: r.Status, ContractID: apitypes.OptUUID(r.ContractID), ContractDocumentNumber: apitypes.OptString(r.ContractNumber),
		RequisitionID: apitypes.OptUUID(r.RequisitionID), RequisitionDocumentNumber: apitypes.OptString(r.RequisitionNumber),
		PurchaseOrderID: apitypes.OptUUID(r.PurchaseOrderID), PurchaseOrderDocumentNumber: apitypes.OptString(r.PurchaseOrderNumber),
		AwardReason: apitypes.OptString(r.AwardReason), ClosingReason: apitypes.OptString(r.ClosingReason),
		Items: make([]gen.RfqItem, len(r.Items)), Suppliers: make([]gen.RfqSupplier, len(r.Suppliers))}
	for i, it := range r.Items {
		out.Items[i] = gen.RfqItem{ItemNo: gen.NewOptInt32(it.No), MaterialKey: it.MaterialKey, MaterialID: apitypes.OptUUID(it.MaterialID), Description: it.Description,
			Quantity: gen.Quantity{Value: it.Quantity, Unit: it.Unit}, AccountID: it.AccountID,
			AccountNumber: r.Accounts[it.AccountID].Number, AccountName: r.Accounts[it.AccountID].Name,
			DeliveryDate: apitypes.OptDate(it.DeliveryDate), RequisitionItemNo: apitypes.OptInt32(it.RequisitionItemNo)}
	}
	for i, s := range r.Suppliers {
		out.Suppliers[i] = gen.RfqSupplier{SupplierID: s.ID, SupplierNumber: s.Number, SupplierName: s.Name}
	}
	out.WithdrawnAwards = make([]gen.RfqWithdrawnAward, len(r.WithdrawnAwards))
	for i, w := range r.WithdrawnAwards {
		out.WithdrawnAwards[i] = withdrawnToAPI(w)
	}
	return out
}

// withdrawnToAPI shows a withdrawn award (T82j) with what it had created.
func withdrawnToAPI(w WithdrawnAward) gen.RfqWithdrawnAward {
	to := AwardToContract
	if w.PurchaseOrderID != nil {
		to = AwardToOrder
	}
	return gen.RfqWithdrawnAward{ID: w.ID, SupplierQuotationID: w.QuotationID, SupplierID: w.SupplierID, SupplierNumber: w.SupplierNumber,
		SupplierName: w.SupplierName, AwardTo: to, ContractID: apitypes.OptUUID(w.ContractID), ContractDocumentNumber: apitypes.OptString(w.ContractNumber),
		PurchaseOrderID: apitypes.OptUUID(w.PurchaseOrderID), PurchaseOrderDocumentNumber: apitypes.OptString(w.PurchaseOrderNumber),
		AwardReason: apitypes.OptString(w.AwardReason), Reason: w.Reason, WithdrawnAt: w.WithdrawnAt, WithdrawnBy: w.WithdrawnBy}
}

// CreateRfq implements POST /v1/rfqs.
func (e *Endpoints) CreateRfq(ctx context.Context, req *gen.RfqCreate, _ gen.CreateRfqParams) (gen.CreateRfqRes, error) {
	r, err := e.createRFQ(ctx, NewRFQ{LegalEntityID: req.LegalEntityID, RequisitionID: apitypes.Ptr[uuid.UUID](req.RequisitionID),
		Currency: req.Currency.Value, DueDate: req.DueDate, Items: rfqInputs(req.Items), Suppliers: req.SupplierIds})
	if err != nil {
		return nil, err
	}
	return &gen.RfqHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Location: gen.NewOptString("/v1/rfqs/" + r.ID.String()),
		Response: rfqToAPI(r)}, nil
}

// GetRfq implements GET /v1/rfqs/{id}.
func (e *Endpoints) GetRfq(ctx context.Context, params gen.GetRfqParams) (gen.GetRfqRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	r, err := getRFQ(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	named, err := e.named(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.GetRfqOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: rfqToAPI(named[0])}, nil
}

var rfqSort = pagination.Sort{Default: "due_date", Fields: []pagination.Field{
	{Name: "due_date", Column: "r.due_date", Type: "date"}, {Name: "document_number", Column: "r.document_number", Type: "text"},
}}

// ListRfqs implements GET /v1/rfqs.
func (e *Endpoints) ListRfqs(ctx context.Context, params gen.ListRfqsParams) (gen.ListRfqsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, supplier, req := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.SupplierID), apitypes.Ptr[uuid.UUID](params.RequisitionID)
	ks, err := e.Pages.Keyset(rfqSort, fmt.Sprintf("listRfqs|%v|%v|%s|%s|%v", le, supplier, params.Status.Value, params.DocumentNumber.Value, req),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(rfqSelect+` WHERE ($1 OR r.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR r.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR EXISTS (SELECT FROM procurement.rfq_supplier s WHERE s.tenant_id = r.tenant_id AND s.rfq_id = r.id AND s.supplier_id = $4))
		AND ($5 = '' OR r.status = $5) AND ($6 = '' OR r.document_number = $6) AND ($7::uuid IS NULL OR r.requisition_id = $7)`,
		[]any{access.All, access.IDs, le, supplier, params.Status.Value, params.DocumentNumber.Value, req})
	rows, _ := tx.Query(ctx, q, args...)
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RFQ, error) { return scanRFQ(r) })
	if err != nil {
		return nil, fmt.Errorf("procurement: list RFQs: %w", err)
	}
	if list, err = e.named(ctx, list...); err != nil {
		return nil, err
	}
	items, next := apitypes.PageOf(ks, list, func(r RFQ) (string, uuid.UUID) {
		if ks.Field() == "document_number" {
			return r.DocumentNumber, r.ID
		}
		return r.DueDate.Format(time.DateOnly), r.ID
	}, rfqToAPI)
	return &gen.RfqPage{Items: items, NextPageToken: next}, nil
}

// PublishRfq implements POST /v1/rfqs/{id}:publish.
func (e *Endpoints) PublishRfq(ctx context.Context, params gen.PublishRfqParams) (gen.PublishRfqRes, error) {
	r, err := e.publishRFQ(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	// The generator names the identical answer of :publish and :award after the first of them.
	return &gen.AwardRfqOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: rfqToAPI(r)}, nil
}

// quotationToAPI shows quotation q beside its RFQ r, whose suppliers are
// named: each price with the RFQ item it prices and its value, the total
// and the RFQ items left out, in the quotation's currency.
func quotationToAPI(r RFQ, q Quotation) gen.SupplierQuotation {
	priced, unquoted := q.priced(r)
	supplier := r.Suppliers[slices.Index(r.supplierIDs(), q.SupplierID)]
	out := gen.SupplierQuotation{ID: q.ID, Version: q.Version, CreatedAt: q.CreatedAt, CreatedBy: q.CreatedBy, UpdatedAt: q.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(q.UpdatedBy), RfqID: r.ID, RfqDocumentNumber: r.DocumentNumber, SupplierID: q.SupplierID,
		SupplierNumber: supplier.Number, SupplierName: supplier.Name, SupplierReference: q.Reference, ValidUntil: q.ValidUntil, Currency: q.Currency, Status: q.Status,
		Complete: len(unquoted) == 0, UnquotedItemNos: unquoted, Total: apitypes.Money(total(priced), q.Currency, q.Exponent),
		Items: make([]gen.SupplierQuotationItem, len(priced))}
	for i, it := range priced {
		value, _ := money.Scale(it.UnitPrice, it.Quantity, int64(it.PriceUnit)) // in range: recording refused it otherwise
		out.Items[i] = gen.SupplierQuotationItem{RfqItemNo: it.No, MaterialKey: it.MaterialKey, Description: it.Description,
			Quantity: gen.Quantity{Value: it.Quantity, Unit: it.Unit}, UnitPrice: apitypes.Money(it.UnitPrice, q.Currency, q.Exponent),
			PriceUnit: it.PriceUnit, Amount: apitypes.Money(value, q.Currency, q.Exponent)}
	}
	return out
}

// CreateSupplierQuotation implements POST /v1/rfqs/{id}/quotations. The
// quotation has no address of its own: Location is the RFQ's list of
// quotations filtered to its supplier, which holds this one alone.
func (e *Endpoints) CreateSupplierQuotation(ctx context.Context, req *gen.SupplierQuotationCreate, params gen.CreateSupplierQuotationParams) (gen.CreateSupplierQuotationRes, error) {
	in := NewQuotation{SupplierID: req.SupplierID, Reference: req.SupplierReference, ValidUntil: req.ValidUntil, Currency: req.Currency.Value,
		Prices: make([]PriceInput, len(req.Items))}
	for i, it := range req.Items {
		in.Prices[i] = PriceInput{RFQItemNo: it.RfqItemNo, Price: it.UnitPrice.Amount, Currency: it.UnitPrice.Currency, PriceUnit: it.PriceUnit.Value}
	}
	r, q, err := e.recordQuotation(ctx, params.ID, in)
	if err != nil {
		return nil, err
	}
	return &gen.SupplierQuotationHeaders{ETag: gen.NewOptString(etag.Format(q.Version)),
		Location: gen.NewOptString("/v1/rfqs/" + r.ID.String() + "/quotations?supplier_id=" + q.SupplierID.String()), Response: quotationToAPI(r, q)}, nil
}

var quotationSort = pagination.Sort{Default: "created_at", Fields: []pagination.Field{
	{Name: "created_at", Column: "q.created_at", Type: "timestamptz"},
}}

// ListSupplierQuotations implements GET /v1/rfqs/{id}/quotations.
func (e *Endpoints) ListSupplierQuotations(ctx context.Context, params gen.ListSupplierQuotationsParams) (gen.ListSupplierQuotationsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	r, err := getRFQ(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	supplier := apitypes.Ptr[uuid.UUID](params.SupplierID)
	ks, err := e.Pages.Keyset(quotationSort, fmt.Sprintf("listSupplierQuotations|%s|%v", r.ID, supplier),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(quotationSelect+` WHERE q.rfq_id = $1 AND ($2::uuid IS NULL OR q.supplier_id = $2)`, []any{r.ID, supplier})
	rows, _ := tx.Query(ctx, q, args...)
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Quotation, error) { return scanQuotation(row) })
	if err != nil {
		return nil, fmt.Errorf("procurement: list supplier quotations of RFQ %s: %w", r.ID, err)
	}
	named, err := e.named(ctx, r)
	if err != nil {
		return nil, err
	}
	items, next := apitypes.PageOf(ks, list, func(q Quotation) (string, uuid.UUID) { return pagination.Instant(q.CreatedAt), q.ID },
		func(q Quotation) gen.SupplierQuotation { return quotationToAPI(named[0], q) })
	return &gen.SupplierQuotationPage{Items: items, NextPageToken: next}, nil
}

// comparisonToAPI shows a comparison: the RFQ's items with the lowest
// amount quoted for each, in the company's currency, and one row per
// supplier invited.
func comparisonToAPI(c Comparison) *gen.RfqComparison {
	r := c.RFQ
	answered, ranked := c.counts()
	out := &gen.RfqComparison{RfqID: r.ID, RfqDocumentNumber: r.DocumentNumber, LegalEntityID: r.LegalEntityID, CompanyCode: r.CompanyCode,
		CompanyName: r.CompanyName, Currency: r.Currency, ComparisonCurrency: c.Currency, RateType: RateType, Status: r.Status, DueDate: r.DueDate, AsOf: c.AsOf, InvitedCount: int32(len(c.Rows)),
		AnsweredCount: answered, RankedCount: ranked, LastPurchaseShown: c.Refs.LastShown, ContractPriceShown: c.Refs.ContractShown,
		Items: make([]gen.RfqComparisonItem, len(r.Items)), Suppliers: make([]gen.RfqComparisonSupplier, len(c.Rows))}
	for i, it := range r.Items {
		out.Items[i] = gen.RfqComparisonItem{RfqItemNo: it.No, MaterialKey: it.MaterialKey, Description: it.Description,
			Quantity: gen.Quantity{Value: it.Quantity, Unit: it.Unit}, MaterialID: apitypes.OptUUID(it.MaterialID)}
		if low, ok := c.Lowest[it.No]; ok {
			out.Items[i].LowestAmount.SetTo(apitypes.Money(low, c.Currency, c.Exponent))
		}
		referencesToAPI(c, it.No, it.Unit, &out.Items[i])
	}
	for i, row := range c.Rows {
		out.Suppliers[i] = comparedToAPI(c, row)
	}
	return out
}

// comparedToAPI shows one supplier's row of comparison c: its quotation's
// amounts in its currency and, converted, in the company's, with the rate.
func comparedToAPI(c Comparison, row Compared) gen.RfqComparisonSupplier {
	out := gen.RfqComparisonSupplier{SupplierID: row.Supplier.ID, SupplierNumber: row.Supplier.Number, SupplierName: row.Supplier.Name,
		Answered: row.Quotation != nil, Complete: row.Quotation != nil && len(row.Unquoted) == 0, Expired: row.Expired,
		ExchangeRateMissing: row.NoRate, UnquotedItemNos: row.Unquoted, Prices: make([]gen.RfqComparisonPrice, len(row.Priced))}
	if row.Rank > 0 {
		out.Rank.SetTo(row.Rank)
	}
	q := row.Quotation
	if q == nil {
		return out
	}
	out.SupplierQuotationID.SetTo(q.ID)
	out.SupplierReference.SetTo(q.Reference)
	out.ValidUntil.SetTo(q.ValidUntil)
	out.QuotationStatus.SetTo(q.Status)
	out.Currency.SetTo(q.Currency)
	out.Total.SetTo(apitypes.Money(row.Total, q.Currency, q.Exponent))
	if row.Rate != nil {
		out.ConvertedTotal.SetTo(apitypes.Money(row.ConvertedTotal, c.Currency, c.Exponent))
		if row.Rate.From != row.Rate.To {
			out.ExchangeRate.SetTo(rateToAPI(*row.Rate))
		}
	}
	for i, it := range row.Priced {
		out.Prices[i] = gen.RfqComparisonPrice{RfqItemNo: it.No, UnitPrice: apitypes.Money(it.UnitPrice, q.Currency, q.Exponent),
			PriceUnit: it.PriceUnit, Amount: apitypes.Money(row.Amounts[i], q.Currency, q.Exponent), Lowest: c.lowest(row, i)}
		if row.Rate != nil {
			out.Prices[i].ConvertedAmount.SetTo(apitypes.Money(row.Converted[i], c.Currency, c.Exponent))
		}
		if d, ok := c.Refs.lastDifference(row, i); ok {
			out.Prices[i].LastPurchaseDifferencePercent.SetTo(gen.Decimal(d))
		}
		if d, ok := c.Refs.contractDifference(row, i); ok {
			out.Prices[i].ContractDifferencePercent.SetTo(gen.Decimal(d))
		}
	}
	return out
}

// rateToAPI shows the rate a comparison converts at.
func rateToAPI(c ledger.Conversion) gen.RfqComparisonRate {
	return gen.RfqComparisonRate{FromCurrency: c.From, ToCurrency: c.To, RateType: RateType, Rate: gen.Decimal(c.Rate), ValidFrom: c.ValidFrom}
}

// referencesToAPI shows the reference prices of RFQ item no of comparison
// c on its item (T82i): each in its document's currency and unit, and
// converted to the item's unit and the company's currency (T82l).
func referencesToAPI(c Comparison, no int32, unit string, out *gen.RfqComparisonItem) {
	if l, ok := c.Refs.Last[no]; ok {
		v := gen.RfqComparisonLastPurchase{PurchaseOrderID: l.OrderID, PurchaseOrderDocumentNumber: l.OrderNumber, ItemNo: l.ItemNo,
			OrderDate: l.OrderDate, SupplierID: l.SupplierID, SupplierNumber: l.SupplierNumber, SupplierName: l.SupplierName,
			UnitPrice: apitypes.Money(l.UnitPrice, l.Currency, l.Exponent), PriceUnit: l.PriceUnit, Unit: l.Unit}
		v.Converted, v.NotConvertedReason = convertedToAPI(c, l.RefPrice, l.Conv, unit)
		out.LastPurchase.SetTo(v)
	}
	if k, ok := c.Refs.Contract[no]; ok {
		v := gen.RfqComparisonContractPrice{ContractID: k.ContractID, ContractDocumentNumber: k.ContractNumber, ItemNo: k.ItemNo,
			SupplierID: k.SupplierID, SupplierNumber: k.SupplierNumber, SupplierName: k.SupplierName,
			UnitPrice: apitypes.Money(k.UnitPrice, k.Currency, k.Exponent), PriceUnit: k.PriceUnit, Unit: k.Unit, ValidFrom: k.ValidFrom, ValidTo: k.ValidTo}
		v.Converted, v.NotConvertedReason = convertedToAPI(c, k.RefPrice, k.Conv, unit)
		out.ContractPrice.SetTo(v)
	}
}

// convertedToAPI shows reference price p converted to RFQ unit `unit` in
// comparison c's currency, or the reason it is not.
func convertedToAPI(c Comparison, p RefPrice, conv Converted, unit string) (gen.OptRfqComparisonConvertedPrice, gen.OptString) {
	if conv.Reason != "" {
		return gen.OptRfqComparisonConvertedPrice{}, gen.NewOptString(conv.Reason)
	}
	v := gen.RfqComparisonConvertedPrice{UnitPrice: apitypes.Money(conv.UnitPrice, c.Currency, c.Exponent), PriceUnit: p.PriceUnit, Unit: unit}
	if conv.Rate.From != conv.Rate.To {
		v.ExchangeRate.SetTo(rateToAPI(conv.Rate))
	}
	return gen.NewOptRfqComparisonConvertedPrice(v), gen.OptString{}
}

// GetRfqComparison implements GET /v1/rfqs/{id}/comparison.
func (e *Endpoints) GetRfqComparison(ctx context.Context, params gen.GetRfqComparisonParams) (gen.GetRfqComparisonRes, error) {
	c, err := e.comparison(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	return comparisonToAPI(c), nil
}

// AwardRfq implements POST /v1/rfqs/{id}:award.
func (e *Endpoints) AwardRfq(ctx context.Context, req *gen.RfqAward, params gen.AwardRfqParams) (gen.AwardRfqRes, error) {
	to := req.AwardTo.Or(AwardToContract)
	r, err := e.awardRFQ(ctx, params.ID, etag.IfMatch(params.IfMatch), Award{QuotationID: req.QuotationID, To: to,
		ValidFrom: apitypes.Ptr[time.Time](req.ValidFrom), ValidTo: apitypes.Ptr[time.Time](req.ValidTo), Reason: apitypes.Ptr[string](req.Reason)})
	if err != nil {
		return nil, err
	}
	return &gen.AwardRfqOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: rfqToAPI(r)}, nil
}

// CancelRfq implements POST /v1/rfqs/{id}:cancel.
func (e *Endpoints) CancelRfq(ctx context.Context, req *gen.RfqClosing, params gen.CancelRfqParams) (gen.CancelRfqRes, error) {
	r, err := e.endRFQ(ctx, params.ID, etag.IfMatch(params.IfMatch), rfqCancelling, req.Reason)
	if err != nil {
		return nil, err
	}
	return &gen.AwardRfqOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: rfqToAPI(r)}, nil
}

// CloseRfq implements POST /v1/rfqs/{id}:close.
func (e *Endpoints) CloseRfq(ctx context.Context, req *gen.RfqClosing, params gen.CloseRfqParams) (gen.CloseRfqRes, error) {
	r, err := e.endRFQ(ctx, params.ID, etag.IfMatch(params.IfMatch), rfqClosing, req.Reason)
	if err != nil {
		return nil, err
	}
	return &gen.AwardRfqOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: rfqToAPI(r)}, nil
}

// WithdrawRfqAward implements POST /v1/rfqs/{id}:withdrawAward.
func (e *Endpoints) WithdrawRfqAward(ctx context.Context, req *gen.RfqAwardWithdrawal, params gen.WithdrawRfqAwardParams) (gen.WithdrawRfqAwardRes, error) {
	r, err := e.withdrawAward(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	return &gen.AwardRfqOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: rfqToAPI(r)}, nil
}
