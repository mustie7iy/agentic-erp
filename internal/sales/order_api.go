package sales

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/operations"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// orderRefs reads what the orders name by id, their plants (S2j)
// among them.
func (e *Endpoints) orderRefs(ctx context.Context, orders []Order) (references, error) {
	docs := make([]named, len(orders))
	var plants []uuid.UUID
	for i, o := range orders {
		docs[i] = named{legalEntity: o.LegalEntityID, customer: o.CustomerID, items: itemsOf(o.Items), parties: o.Parties.all()}
		if o.PlantID != nil {
			plants = append(plants, *o.PlantID)
		}
	}
	refs, err := e.references(ctx, docs)
	if err != nil || len(plants) == 0 {
		return refs, err
	}
	if refs.plants, err = e.LegalEntities.OrgUnits(ctx, plants); err != nil {
		return references{}, fmt.Errorf("sales: plants of %d orders: %w", len(orders), err)
	}
	return refs, nil
}

// orderAPI is a sales order as the API gives it, with what it names by
// id.
func orderAPI(o Order, refs references) gen.SalesOrder {
	le, customer := refs.companies[o.LegalEntityID], refs.partners[o.CustomerID]
	out := gen.SalesOrder{ID: o.ID, Version: o.Version, CreatedAt: o.CreatedAt, CreatedBy: o.CreatedBy, UpdatedAt: o.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(o.UpdatedBy), DocumentNumber: o.DocumentNumber, LegalEntityID: o.LegalEntityID, CompanyCode: le.Code,
		CompanyName: le.Name, CustomerID: o.CustomerID, CustomerNumber: customer.Number, CustomerName: customer.Name,
		ShipTo: orderParty(o.Parties.ShipTo, refs), BillTo: orderParty(o.Parties.BillTo, refs), Payer: orderParty(o.Parties.Payer, refs),
		QuotationID: apitypes.OptUUID(o.QuotationID), QuotationNumber: apitypes.OptString(o.QuotationNumber), SourceDocumentNumber: apitypes.OptString(o.SourceNumber),
		OrderDate:   o.OrderDate,
		PricingDate: gen.NewOptDate(pricedOn(o.PricingDate, o.OrderDate)), Currency: o.Currency, PaymentTermCode: o.PaymentTermCode, NetAmount: apitypes.Money(o.Net, o.Currency, o.Exponent), Status: o.Status,
		CreditBlock: o.CreditBlock, CreditReleasedBy: apitypes.OptUUID(o.CreditReleasedBy),
		CreditReleasedByName: apitypes.OptString(o.CreditReleasedByName), RequestedDeliveryDate: apitypes.OptDate(o.DeliveryDate),
		DeliveryBlockCode: apitypes.OptString(o.DeliveryBlockCode), DeliveryBlock: apitypes.OptString(o.DeliveryBlock), PartialDelivery: o.Partial,
		Changes: o.Changes, CancellationReason: apitypes.OptString(o.CancellationReason), CancelledBy: apitypes.OptUUID(o.CancelledBy),
		CancelledByName: apitypes.OptString(o.CancelledByName),
		CancelledAt:     apitypes.OptDateTime(o.CancelledAt), Items: make([]gen.SalesOrderItem, len(o.Items)), Complete: o.Complete()}
	if o.CreditReleasedAt != nil {
		out.CreditReleasedAt.SetTo(*o.CreditReleasedAt)
	}
	if o.PlantID != nil {
		plant := refs.plants[*o.PlantID] // a stored order's plant exists
		out.PlantID, out.PlantCode, out.PlantName = gen.NewOptUUID(*o.PlantID), gen.NewOptString(plant.Code), gen.NewOptString(plant.Name)
	}
	if c := o.Capture; c != nil {
		captured := gen.SalesOrderCaptured{UploadID: c.UploadID, CustomerReference: c.CustomerReference, CustomerMatchedBy: c.CustomerMatchedBy,
			Confidence: c.Confidence, Items: make([]gen.SalesOrderCapturedItem, len(c.Items))}
		for i, it := range c.Items {
			captured.Items[i] = gen.SalesOrderCapturedItem{ItemNo: it.ItemNo, ItemKey: it.ItemKey, Description: it.Description, Quantity: it.Quantity,
				Unit: it.Unit, UnitPrice: it.UnitPrice, PriceSource: it.PriceSource}
		}
		out.Capture = gen.NewOptSalesOrderCaptured(captured)
	}
	for i, it := range o.Items {
		out.Items[i] = orderItemAPI(it, o, refs)
	}
	out.HeaderConditions = headersAPI(o.Headers, itemsOf(standing(o.Items)), o.Currency, o.Exponent)
	return out
}

// orderParty is a party of the order as the API gives it, by its
// number and current name.
func orderParty(id uuid.UUID, refs references) gen.SalesOrderParty {
	p := refs.partners[id]
	return gen.SalesOrderParty{PartnerID: id, PartnerNumber: p.Number, PartnerName: p.Name}
}

// orderItemAPI is an item of the order as the API gives it.
func orderItemAPI(it OrderItem, o Order, refs references) gen.SalesOrderItem {
	base := itemAPI(it.Item, o.Currency, o.Exponent, refs)
	out := gen.SalesOrderItem{ItemNo: base.ItemNo, ItemKey: base.ItemKey, MaterialID: base.MaterialID, Description: base.Description, Quantity: base.Quantity,
		UnitPrice: base.UnitPrice, PriceUnit: base.PriceUnit, PriceSource: base.PriceSource, Conditions: base.Conditions, NetAmount: base.NetAmount, AccountID: base.AccountID,
		AccountNumber: base.AccountNumber, AccountName: base.AccountName, TaxCode: base.TaxCode, TaxJurisdiction: base.TaxJurisdiction, PriceConversion: base.PriceConversion,
		BillingBasis:      base.BillingBasis,
		DeliveredQuantity: gen.Quantity{Value: it.Delivered, Unit: it.Unit}, InDeliveryQuantity: gen.Quantity{Value: it.InDelivery, Unit: it.Unit},
		BilledQuantity:   gen.Quantity{Value: it.Billed, Unit: it.Unit},
		ReturnedQuantity: gen.Quantity{Value: it.Returned, Unit: it.Unit}, RemovedInChange: apitypes.OptInt32(it.RemovedInChange),
		RejectedInChange: apitypes.OptInt32(it.RejectedInChange), RequestedDeliveryDate: apitypes.OptDate(it.Requested)}
	if it.Confirmed != nil {
		out.ConfirmedQuantity = gen.NewOptQuantity(gen.Quantity{Value: *it.Confirmed, Unit: it.Unit})
	}
	if l := it.LeadTime; l != nil {
		out.LeadTimeQuantity, out.LeadTimeDate = gen.NewOptQuantity(gen.Quantity{Value: l.Quantity, Unit: it.Unit}), gen.NewOptDate(l.Date)
	}
	if it.RejectedInChange != nil {
		out.RejectedQuantity = gen.NewOptQuantity(gen.Quantity{Value: *it.RejectedQuantity, Unit: it.Unit})
		out.RejectionReasonCode, out.RejectionReason = apitypes.OptString(it.RejectionReasonCode), apitypes.OptString(it.RejectionReason)
	}
	if w := it.RejectionWithdrawal; w != nil {
		out.RejectionWithdrawnInChange, out.RejectionWithdrawnAt, out.RejectionWithdrawnBy = gen.NewOptInt32(w.InChange), gen.NewOptDateTime(w.At), gen.NewOptUUID(w.By)
		out.RejectionWithdrawnByName, out.RejectionWithdrawalReason = gen.NewOptString(w.ByName), gen.NewOptString(w.Reason)
	}
	out.ScheduleLines = scheduleLinesAPI(it, o.requestedOf(it))
	return out
}

// scheduleLinesAPI are the item's schedule lines (S2j3), numbered from 1;
// nil, absent, for an item not checked, and none for one confirmed
// nothing.
func scheduleLinesAPI(it OrderItem, requested *time.Time) []gen.SalesOrderScheduleLine {
	if it.Confirmed == nil {
		return nil
	}
	lines := it.ScheduleLines(requested)
	out := make([]gen.SalesOrderScheduleLine, len(lines))
	for i, l := range lines {
		out[i] = gen.SalesOrderScheduleLine{LineNo: int32(i + 1), ConfirmedQuantity: gen.Quantity{Value: l.Quantity, Unit: it.Unit}} // at most two lines
		if l.Date != nil {
			out[i].Date = gen.NewOptDate(*l.Date)
		}
	}
	return out
}

// orderAnswer is an order as an action answers it.
func (e *Endpoints) orderAnswer(ctx context.Context, o Order) (gen.SalesOrder, error) {
	refs, err := e.orderRefs(ctx, []Order{o})
	if err != nil {
		return gen.SalesOrder{}, err
	}
	return orderAPI(o, refs), nil
}

// CreateSalesOrder implements POST /v1/sales-orders.
func (e *Endpoints) CreateSalesOrder(ctx context.Context, req *gen.SalesOrderCreate, _ gen.CreateSalesOrderParams) (gen.CreateSalesOrderRes, error) {
	in := OrderInput{QuotationID: apitypes.Ptr[uuid.UUID](req.QuotationID), LegalEntityID: apitypes.Ptr[uuid.UUID](req.LegalEntityID),
		CustomerID: apitypes.Ptr[uuid.UUID](req.CustomerID), Currency: apitypes.Ptr[string](req.Currency),
		PaymentTermCode: apitypes.Ptr[string](req.PaymentTermCode), DeliveryDate: apitypes.Ptr[time.Time](req.RequestedDeliveryDate),
		PlantID: apitypes.Ptr[uuid.UUID](req.PlantID), Headers: headerInputs(req.HeaderConditions),
		DeliveryBlockCode: apitypes.Ptr[string](req.DeliveryBlockCode), ShipTo: apitypes.Ptr[uuid.UUID](req.ShipToID),
		BillTo: apitypes.Ptr[uuid.UUID](req.BillToID), Payer: apitypes.Ptr[uuid.UUID](req.PayerID)}
	if req.Items != nil {
		in.Items = itemInputs(req.Items)
	}
	o, err := e.MakeOrder(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := e.orderAnswer(ctx, o)
	if err != nil {
		return nil, err
	}
	return &gen.SalesOrderHeaders{ETag: gen.NewOptString(etag.Format(o.Version)), Location: gen.NewOptString("/v1/sales-orders/" + o.ID.String()),
		Response: out}, nil
}

// CaptureSalesOrder implements POST /v1/sales-orders:capture.
func (e *Endpoints) CaptureSalesOrder(ctx context.Context, req *gen.SalesOrderCaptureRequest, _ gen.CaptureSalesOrderParams) (gen.CaptureSalesOrderRes, error) {
	op, err := e.CaptureOrder(ctx, CaptureInput{LegalEntityID: req.LegalEntityID, UploadID: req.UploadID, AccountID: req.AccountID,
		TaxCode: apitypes.Ptr[string](req.TaxCode), TaxJurisdiction: apitypes.Ptr[string](req.TaxJurisdiction)})
	if err != nil {
		return nil, err
	}
	return &gen.OperationHeaders{Location: gen.NewOptString("/v1/operations/" + op.ID.String()), Response: operations.ToAPI(op)}, nil
}

// GetSalesOrder implements GET /v1/sales-orders/{id}.
func (e *Endpoints) GetSalesOrder(ctx context.Context, params gen.GetSalesOrderParams) (gen.GetSalesOrderRes, error) {
	o, err := GetOrder(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, err := e.orderAnswer(ctx, o)
	if err != nil {
		return nil, err
	}
	return &gen.GetSalesOrderOKHeaders{ETag: gen.NewOptString(etag.Format(o.Version)), Response: out}, nil
}

// ConfirmSalesOrder implements POST /v1/sales-orders/{id}:confirm.
func (e *Endpoints) ConfirmSalesOrder(ctx context.Context, params gen.ConfirmSalesOrderParams) (gen.ConfirmSalesOrderRes, error) {
	o, err := e.ConfirmOrder(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	out, err := e.orderAnswer(ctx, o)
	if err != nil {
		return nil, err
	}
	return &gen.CancelSalesOrderOKHeaders{ETag: gen.NewOptString(etag.Format(o.Version)), Response: out}, nil
}

// ReleaseSalesOrderCreditBlock implements POST
// /v1/sales-orders/{id}:releaseCreditBlock.
func (e *Endpoints) ReleaseSalesOrderCreditBlock(ctx context.Context, params gen.ReleaseSalesOrderCreditBlockParams) (gen.ReleaseSalesOrderCreditBlockRes, error) {
	o, err := e.ReleaseCreditBlock(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	out, err := e.orderAnswer(ctx, o)
	if err != nil {
		return nil, err
	}
	return &gen.CancelSalesOrderOKHeaders{ // ogen gives the order's actions one answer type
		ETag: gen.NewOptString(etag.Format(o.Version)), Response: out}, nil
}

// RejectSalesOrderCreditBlock implements POST
// /v1/sales-orders/{id}:rejectCreditBlock.
func (e *Endpoints) RejectSalesOrderCreditBlock(ctx context.Context, req *gen.ReasonInput,
	params gen.RejectSalesOrderCreditBlockParams) (gen.RejectSalesOrderCreditBlockRes, error) {
	o, err := e.RejectCreditBlock(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	out, err := e.orderAnswer(ctx, o)
	if err != nil {
		return nil, err
	}
	return &gen.CancelSalesOrderOKHeaders{ETag: gen.NewOptString(etag.Format(o.Version)), Response: out}, nil
}

var orderSort = pagination.Sort{Default: "order_date", Fields: []pagination.Field{
	{Name: "order_date", Column: "o.order_date", Type: "date"}, {Name: "document_number", Column: "o.document_number", Type: "text"},
}}

// takenOverScope is the taken_over filter in a page token's scope: "" for
// none.
func takenOverScope(v *bool) string {
	if v == nil {
		return ""
	}
	return strconv.FormatBool(*v)
}

// ListSalesOrders implements GET /v1/sales-orders: the orders of the
// companies the caller may act in. plant_id and material_id (S2m) find a
// plant's and a material's orders, an order with a standing item of the
// material answered whole; delivery_blocked the orders with or without a
// delivery block (V259).
func (e *Endpoints) ListSalesOrders(ctx context.Context, params gen.ListSalesOrdersParams) (gen.ListSalesOrdersRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, customer, quotation := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.CustomerID), apitypes.Ptr[uuid.UUID](params.QuotationID)
	plant, material, blocked := apitypes.Ptr[uuid.UUID](params.PlantID), apitypes.Ptr[uuid.UUID](params.MaterialID), apitypes.Ptr[bool](params.DeliveryBlocked)
	source, takenOver := apitypes.Ptr[string](params.SourceDocumentNumber), apitypes.Ptr[bool](params.TakenOver)
	scope := fmt.Sprintf("listSalesOrders|%s|%s|%s|%s|%s|%s|%s|%s|%v|%s|%s", le, customer, params.Status.Value, params.DocumentNumber.Value, quotation,
		params.CreditBlock.Value, plant, material, params.DeliveryBlocked, params.SourceDocumentNumber.Value, takenOverScope(takenOver))
	ks, err := e.Pages.Keyset(orderSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("sales: page of sales orders: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("sales: company access for sales orders: %w", err)
	}
	query, args := ks.SQL(orderSelect+` WHERE ($1 OR o.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR o.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR o.customer_id = $4) AND ($5 = '' OR o.status = $5) AND ($6 = '' OR o.document_number = $6)
		AND ($7::uuid IS NULL OR o.quotation_id = $7) AND ($8 = '' OR o.credit_block = $8) AND ($9::uuid IS NULL OR o.plant_id = $9)
		AND ($10::uuid IS NULL OR EXISTS (SELECT 1 FROM sales.sales_order_item mi WHERE mi.tenant_id = o.tenant_id AND mi.sales_order_id = o.id
			AND mi.material_id = $10 AND mi.removed_in_change IS NULL))
		AND ($11::boolean IS NULL OR (o.delivery_block_code IS NOT NULL) = $11)
		AND ($12::text IS NULL OR o.source_document_number = $12) AND ($13::boolean IS NULL OR (o.source_document_number IS NOT NULL) = $13)`,
		[]any{access.All, access.IDs, le, customer, params.Status.Value, params.DocumentNumber.Value, quotation, params.CreditBlock.Value, plant, material,
			blocked, source, takenOver})
	rows, _ := tx.Query(ctx, query, args...)
	orders, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Order, error) { return scanOrder(r) })
	if err != nil {
		return nil, fmt.Errorf("sales: list sales orders: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, orders, func(o Order) (string, uuid.UUID) {
		if ks.Field() == "document_number" {
			return o.DocumentNumber, o.ID
		}
		return o.OrderDate.Format(time.DateOnly), o.ID
	}, func(page []Order) (references, error) { return e.orderRefs(ctx, page) }, orderAPI)
	if err != nil {
		return nil, err
	}
	return &gen.SalesOrderPage{Items: items, NextPageToken: next}, nil
}
