package shipping

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// deliveryOK is the 200 answer the delivery's operations share: ogen
// names the one type after the first of them by name.
type deliveryOK = gen.CancelOutboundDeliveryOKHeaders

// deliveryAPI is a delivery as the API gives it, naming what it names.
func deliveryAPI(d Delivery, r refs) gen.OutboundDelivery {
	plant, loc := r.units[d.PlantID], r.units[d.StorageLocationID]
	out := gen.OutboundDelivery{ID: d.ID, Number: d.Number, LegalEntityID: d.LegalEntityID, CompanyCode: r.companies[d.LegalEntityID].Code,
		FiscalYear: int32(d.FiscalYear), SalesOrderID: d.OrderID, SalesOrderNumber: d.OrderNumber, CustomerID: d.CustomerID,
		CustomerNumber: d.CustomerNumber, CustomerName: r.customers[d.CustomerID].Name, PlantID: d.PlantID, PlantCode: plant.Code, PlantName: plant.Name, StorageLocationID: d.StorageLocationID,
		StorageLocationCode: loc.Code, StorageLocationName: loc.Name, Status: d.Status, PickingStatus: d.PickingStatus(),
		Items: make([]gen.OutboundDeliveryItem, len(d.Items)), Version: d.Version, CreatedAt: d.CreatedAt, CreatedBy: d.CreatedBy,
		UpdatedAt: d.UpdatedAt, UpdatedBy: d.UpdatedBy}
	var total money.Minor
	for i, it := range d.Items {
		out.Items[i] = gen.OutboundDeliveryItem{ItemNo: it.ItemNo, OrderItemNo: it.OrderItemNo, MaterialID: it.MaterialID,
			MaterialNumber: r.materials[it.MaterialID].Number, Description: it.Description, Quantity: gen.Quantity{Value: it.Quantity, Unit: it.Unit},
			PickedQuantity: gen.Quantity{Value: it.Picked, Unit: it.Unit}, OpenQuantity: gen.Quantity{Value: d.openQuantity(it), Unit: it.Unit},
			IssueLines: issueLinesAPI(it.Unit, it.IssueLines), PickedLines: pickedLinesAPI(it.Unit, it.PickedLines)}
		if it.Cost != nil {
			out.Items[i].Cost = gen.NewOptMoney(apitypes.Money(*it.Cost, d.Currency, d.Exponent))
			total += *it.Cost // their sum was posted in one WA entry, whose amounts the ledger keeps within an amount's range
		}
	}
	if d.GoodsIssueDate != nil { // goods-issued, reversed since or not
		out.GoodsIssueDate = apitypes.OptDate(d.GoodsIssueDate)
		out.MaterialDocumentID, out.MaterialDocumentNumber = apitypes.OptUUID(d.MaterialDocumentID), apitypes.OptString(d.MaterialDocumentNumber)
		out.CostOfGoodsSold = gen.NewOptMoney(apitypes.Money(total, d.Currency, d.Exponent))
	}
	if rv := d.Reversal; rv != nil {
		out.GoodsIssueReversalDate = gen.NewOptDate(rv.Date)
		out.ReversalMaterialDocumentID, out.ReversalMaterialDocumentNumber = gen.NewOptUUID(rv.MaterialDocumentID), gen.NewOptString(rv.MaterialDocumentNumber)
	}
	out.ClosedShortDate = apitypes.OptDate(d.ClosedShortDate)
	out.CancelledDate, out.CancellationReason = apitypes.OptDate(d.CancelledDate), apitypes.OptString(d.CancellationReason)
	out.ShortfallReasonCode, out.ShortfallReason = apitypes.OptString(d.Shortfall.ReasonCode), apitypes.OptString(d.Shortfall.Reason)
	out.ShortfallNote = apitypes.OptString(d.Shortfall.Note)
	out.PartialGoodsIssues = partialAPI(d)
	out.ProofOfDelivery = proofAPI(d)
	if s := d.Shipment; s != nil {
		out.Shipment.SetTo(gen.OutboundDeliveryShipment{ShipmentNumber: s.Number, CarrierCode: s.Carrier,
			FreightCost: apitypes.Money(s.Freight, s.Currency, s.Exponent), RecordedAt: s.RecordedAt})
	}
	if d.OrderCreditBlocked {
		out.SalesOrderCreditBlocked = gen.NewOptBool(true)
	}
	if tc := d.TradeCompliance; tc != nil {
		out.TradeCompliance.SetTo(gen.OutboundDeliveryTradeCompliance{Status: tc.Status, ReasonCode: apitypes.OptString(tc.ReasonCode),
			ScreenedAt: apitypes.OptDateTime(tc.ScreenedAt), ReleasedBy: apitypes.OptUUID(tc.ReleasedBy), ReleasedByName: apitypes.OptString(tc.ReleasedByName),
			ReleasedAt: apitypes.OptDateTime(tc.ReleasedAt)})
	}
	return out
}

// partialAPI is the delivery's partial goods issues as the API gives
// them; nil when it has none, so the field is absent.
func partialAPI(d Delivery) []gen.OutboundDeliveryPartialIssue {
	if len(d.PartialIssues) == 0 {
		return nil
	}
	units := d.units()
	out := make([]gen.OutboundDeliveryPartialIssue, len(d.PartialIssues))
	for i, pi := range d.PartialIssues {
		var total money.Minor
		items := make([]gen.OutboundDeliveryPartialIssueItem, len(pi.Items))
		for j, it := range pi.Items {
			items[j] = gen.OutboundDeliveryPartialIssueItem{ItemNo: it.ItemNo, Quantity: gen.Quantity{Value: it.Quantity, Unit: units[it.ItemNo]},
				Cost: apitypes.Money(it.Cost, pi.Currency, pi.Exponent), IssueLines: issueLinesAPI(units[it.ItemNo], it.IssueLines)}
			total += it.Cost // their sum was posted in one WA entry, whose amounts the ledger keeps within an amount's range
		}
		out[i] = gen.OutboundDeliveryPartialIssue{GoodsIssueNo: int32(pi.No), GoodsIssueDate: pi.Date, MaterialDocumentID: pi.MaterialDocumentID,
			MaterialDocumentNumber: pi.MaterialDocumentNumber, CostOfGoodsSold: apitypes.Money(total, pi.Currency, pi.Exponent), Items: items}
		if rv := pi.Reversal; rv != nil {
			out[i].ReversalDate, out[i].ReversalMaterialDocumentID = gen.NewOptDate(rv.Date), gen.NewOptUUID(rv.MaterialDocumentID)
			out[i].ReversalMaterialDocumentNumber = gen.NewOptString(rv.MaterialDocumentNumber)
		}
	}
	return out
}

// proofAPI is the delivery's proof of delivery as the API gives it;
// absent before one is recorded.
func proofAPI(d Delivery) gen.OptOutboundDeliveryProofOfDelivery {
	pr := d.Proof
	if pr == nil {
		return gen.OptOutboundDeliveryProofOfDelivery{}
	}
	units := d.units()
	items := make([]gen.OutboundDeliveryProofOfDeliveryItem, len(pr.Items))
	for i, it := range pr.Items {
		u := units[it.ItemNo]
		items[i] = gen.OutboundDeliveryProofOfDeliveryItem{ItemNo: it.ItemNo, IssuedQuantity: gen.Quantity{Value: it.Issued, Unit: u},
			ReceivedQuantity: gen.Quantity{Value: it.Received, Unit: u}, DifferenceQuantity: gen.Quantity{Value: it.difference(), Unit: u},
			DifferenceReason: apitypes.OptString(it.Reason)}
	}
	return gen.NewOptOutboundDeliveryProofOfDelivery(gen.OutboundDeliveryProofOfDelivery{ReceivedDate: pr.ReceivedDate, SignedBy: apitypes.OptString(pr.SignedBy),
		RecordedAt: pr.RecordedAt, RecordedBy: pr.RecordedBy, RecordedByName: pr.RecordedByName, Items: items})
}

// issueLinesAPI is what an item's goods issue lines issued, in its unit,
// as the API gives them; nil when it has none, so the field is absent.
func issueLinesAPI(unit string, lines []IssueLine) []gen.OutboundDeliveryIssueLine {
	if len(lines) == 0 {
		return nil
	}
	out := make([]gen.OutboundDeliveryIssueLine, len(lines))
	for i, l := range lines {
		out[i] = gen.OutboundDeliveryIssueLine{LineNo: int32(l.LineNo), Quantity: gen.Quantity{Value: l.Quantity, Unit: unit},
			BatchID: apitypes.OptUUID(l.BatchID), BatchNumber: apitypes.OptString(l.BatchNumber), SerialNumbers: l.SerialNumbers}
	}
	return out
}

// pickedLinesAPI is the lines an item's latest pick named, in its
// unit, as the API gives them; nil when it named none, so the field is
// absent.
func pickedLinesAPI(unit string, lines []PickedLine) []gen.OutboundDeliveryPickedLine {
	if len(lines) == 0 {
		return nil
	}
	out := make([]gen.OutboundDeliveryPickedLine, len(lines))
	for i, l := range lines {
		out[i] = gen.OutboundDeliveryPickedLine{LineNo: int32(l.LineNo), Quantity: gen.Quantity{Value: l.Quantity, Unit: unit},
			BatchID: apitypes.OptUUID(l.BatchID), BatchNumber: apitypes.OptString(l.BatchNumber), SerialNumbers: l.SerialNumbers}
	}
	return out
}

// one is a single delivery as the API gives it, with its ETag, the
// version every change moves.
func (e *Endpoints) one(ctx context.Context, d Delivery, err error) (gen.OutboundDelivery, gen.OptString, error) {
	if err != nil {
		return gen.OutboundDelivery{}, gen.OptString{}, err
	}
	r, err := e.refs(ctx, []Delivery{d})
	if err != nil {
		return gen.OutboundDelivery{}, gen.OptString{}, err
	}
	return deliveryAPI(d, r), gen.NewOptString(etag.Format(d.Version)), nil
}

// CreateOutboundDelivery implements POST /v1/outbound-deliveries.
func (e *Endpoints) CreateOutboundDelivery(ctx context.Context, req *gen.OutboundDeliveryCreate, _ gen.CreateOutboundDeliveryParams) (gen.CreateOutboundDeliveryRes,
	error) {
	in := Input{OrderID: req.SalesOrderID, PlantID: req.PlantID, StorageLocationID: req.StorageLocationID}
	if req.Items != nil {
		in.Items = make([]sales.ItemQuantity, len(req.Items))
		for i, it := range req.Items {
			in.Items[i] = sales.ItemQuantity{ItemNo: it.OrderItemNo, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit}
		}
	}
	d, err := e.Create(ctx, in)
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &gen.OutboundDeliveryHeaders{ETag: tag, Location: gen.NewOptString("/v1/outbound-deliveries/" + d.ID.String()), Response: out}, nil
}

// GetOutboundDelivery implements GET /v1/outbound-deliveries/{id}.
func (e *Endpoints) GetOutboundDelivery(ctx context.Context, params gen.GetOutboundDeliveryParams) (gen.GetOutboundDeliveryRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	d, err := accessible(ctx, tx, params.ID, false)
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &gen.GetOutboundDeliveryOKHeaders{ETag: tag, Response: out}, nil
}

// PickOutboundDelivery implements POST /v1/outbound-deliveries/{id}:pick.
func (e *Endpoints) PickOutboundDelivery(ctx context.Context, req *gen.OutboundDeliveryPick, params gen.PickOutboundDeliveryParams) (gen.PickOutboundDeliveryRes,
	error) {
	in := make([]PickInput, len(req.Items))
	for i, it := range req.Items {
		in[i] = PickInput{ItemNo: it.ItemNo, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit}
		for _, l := range it.Lines {
			in[i].Lines = append(in[i].Lines, PickLine{Quantity: l.Quantity.Value, Unit: l.Quantity.Unit, Batch: l.BatchNumber.Value,
				SerialNumbers: l.SerialNumbers})
		}
	}
	d, err := e.Pick(ctx, params.ID, etag.IfMatch(params.IfMatch), in)
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &deliveryOK{ETag: tag, Response: out}, nil
}

// PostOutboundDeliveryGoodsIssue implements POST
// /v1/outbound-deliveries/{id}:postGoodsIssue.
func (e *Endpoints) PostOutboundDeliveryGoodsIssue(ctx context.Context, req gen.OptOutboundDeliveryGoodsIssue,
	params gen.PostOutboundDeliveryGoodsIssueParams) (gen.PostOutboundDeliveryGoodsIssueRes, error) {
	in := make([]IssueInput, len(req.Value.Items))
	for i, it := range req.Value.Items {
		in[i] = IssueInput{ItemNo: it.ItemNo, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit, Batch: it.BatchNumber.Value, SerialNumbers: it.SerialNumbers}
	}
	d, err := e.PostGoodsIssue(ctx, params.ID, etag.IfMatch(params.IfMatch), in)
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &deliveryOK{ETag: tag, Response: out}, nil
}

// ReverseOutboundDeliveryGoodsIssue implements POST
// /v1/outbound-deliveries/{id}:reverseGoodsIssue (S2b3).
func (e *Endpoints) ReverseOutboundDeliveryGoodsIssue(ctx context.Context, params gen.ReverseOutboundDeliveryGoodsIssueParams) (
	gen.ReverseOutboundDeliveryGoodsIssueRes, error) {
	d, err := e.ReverseGoodsIssue(ctx, params.ID, etag.IfMatch(params.IfMatch))
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &deliveryOK{ETag: tag, Response: out}, nil
}

// PostOutboundDeliveryPartialGoodsIssue implements POST
// /v1/outbound-deliveries/{id}:postPartialGoodsIssue (S2b5).
func (e *Endpoints) PostOutboundDeliveryPartialGoodsIssue(ctx context.Context, req *gen.OutboundDeliveryPartialGoodsIssue,
	params gen.PostOutboundDeliveryPartialGoodsIssueParams) (gen.PostOutboundDeliveryPartialGoodsIssueRes, error) {
	in := make([]IssueInput, len(req.Items))
	for i, it := range req.Items {
		in[i] = IssueInput{ItemNo: it.ItemNo, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit, Batch: it.BatchNumber.Value, SerialNumbers: it.SerialNumbers}
	}
	d, err := e.PostPartialGoodsIssue(ctx, params.ID, etag.IfMatch(params.IfMatch), in)
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &deliveryOK{ETag: tag, Response: out}, nil
}

// ReverseOutboundDeliveryPartialGoodsIssue implements POST
// /v1/outbound-deliveries/{id}:reversePartialGoodsIssue (S2b5).
func (e *Endpoints) ReverseOutboundDeliveryPartialGoodsIssue(ctx context.Context, req *gen.OutboundDeliveryPartialGoodsIssueReversal,
	params gen.ReverseOutboundDeliveryPartialGoodsIssueParams) (gen.ReverseOutboundDeliveryPartialGoodsIssueRes, error) {
	d, err := e.ReversePartialGoodsIssue(ctx, params.ID, etag.IfMatch(params.IfMatch), req.GoodsIssueNo)
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &deliveryOK{ETag: tag, Response: out}, nil
}

// CloseOutboundDeliveryShort implements POST
// /v1/outbound-deliveries/{id}:closeShort (S2b6).
func (e *Endpoints) CloseOutboundDeliveryShort(ctx context.Context, req gen.OptOutboundDeliveryShortClosureInput,
	params gen.CloseOutboundDeliveryShortParams) (gen.CloseOutboundDeliveryShortRes, error) {
	in := ShortfallInput{ReasonCode: req.Value.ReasonCode.Value, Note: apitypes.Ptr[string](req.Value.Note)} // an absent body names neither
	d, err := e.CloseShort(ctx, params.ID, etag.IfMatch(params.IfMatch), in)
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &deliveryOK{ETag: tag, Response: out}, nil
}

// CancelOutboundDelivery implements POST
// /v1/outbound-deliveries/{id}:cancel (S2b7).
func (e *Endpoints) CancelOutboundDelivery(ctx context.Context, req *gen.ReasonInput, params gen.CancelOutboundDeliveryParams) (
	gen.CancelOutboundDeliveryRes, error) {
	d, err := e.Cancel(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &deliveryOK{ETag: tag, Response: out}, nil
}

// ReleaseOutboundDeliveryTradeComplianceBlock implements POST
// /v1/outbound-deliveries/{id}:releaseTradeComplianceBlock (S2s).
func (e *Endpoints) ReleaseOutboundDeliveryTradeComplianceBlock(ctx context.Context, params gen.ReleaseOutboundDeliveryTradeComplianceBlockParams) (
	gen.ReleaseOutboundDeliveryTradeComplianceBlockRes, error) {
	d, err := e.ReleaseTradeComplianceBlock(ctx, params.ID, etag.IfMatch(params.IfMatch))
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &deliveryOK{ETag: tag, Response: out}, nil
}

// ConfirmOutboundDeliveryProofOfDelivery implements POST
// /v1/outbound-deliveries/{id}:confirmProofOfDelivery (S2a2).
func (e *Endpoints) ConfirmOutboundDeliveryProofOfDelivery(ctx context.Context, req *gen.OutboundDeliveryProofOfDeliveryInput,
	params gen.ConfirmOutboundDeliveryProofOfDeliveryParams) (gen.ConfirmOutboundDeliveryProofOfDeliveryRes, error) {
	in := ProofInput{ReceivedDate: req.ReceivedDate, SignedBy: apitypes.Ptr[string](req.SignedBy), Items: make([]ReceivedInput, len(req.Items))}
	for i, it := range req.Items {
		in.Items[i] = ReceivedInput{ItemNo: it.ItemNo, Quantity: it.ReceivedQuantity.Value, Unit: it.ReceivedQuantity.Unit, Reason: it.DifferenceReason.Value}
	}
	d, err := e.ConfirmProofOfDelivery(ctx, params.ID, etag.IfMatch(params.IfMatch), in)
	out, tag, err := e.one(ctx, d, err)
	if err != nil {
		return nil, err
	}
	return &deliveryOK{ETag: tag, Response: out}, nil
}

var deliverySort = pagination.Sort{Default: "created_at", DefaultDesc: true,
	Fields: []pagination.Field{{Name: "created_at", Column: "created_at", Type: "timestamptz"}}}

// ListOutboundDeliveries implements GET /v1/outbound-deliveries: the
// deliveries of the companies the caller may act in, the latest first,
// filtered by company, number, sales order, status, trade compliance
// status and the reason a delivery was closed short for (S2b8): a number
// finds the delivery a document's reference names, as a stock transport
// order's does (each company numbers its own per fiscal
// year).
func (e *Endpoints) ListOutboundDeliveries(ctx context.Context, params gen.ListOutboundDeliveriesParams) (gen.ListOutboundDeliveriesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, order := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.SalesOrderID)
	scope := fmt.Sprintf("listOutboundDeliveries|%s|%s|%s|%s|%s|%s", le, order, params.Status.Value, params.Number.Value,
		params.TradeComplianceStatus.Value, params.ShortfallReasonCode.Value)
	ks, err := e.Pages.Keyset(deliverySort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("shipping: page of outbound deliveries: %w", err)
	}
	a, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("shipping: company access: %w", err)
	}
	// The deliveries' columns have names of their own, so the page's
	// condition and order name them.
	query, args := ks.SQL(`SELECT * FROM (`+deliverySelect+` WHERE ($1 OR d.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR d.legal_entity_id = $3)
			AND ($4::uuid IS NULL OR d.sales_order_id = $4) AND ($5 = '' OR d.status = $5) AND ($6 = '' OR d.number = $6)
			AND ($7 = '' OR d.trade_compliance_status = $7) AND ($8 = '' OR d.shortfall_reason_code = $8)) x WHERE true`,
		[]any{a.All, a.IDs, le, order, params.Status.Value, params.Number.Value, params.TradeComplianceStatus.Value, params.ShortfallReasonCode.Value})
	rows, _ := tx.Query(ctx, query, args...)
	ds, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Delivery, error) { return scanDelivery(r) })
	if err != nil {
		return nil, fmt.Errorf("shipping: list outbound deliveries: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, ds, func(d Delivery) (string, uuid.UUID) { return pagination.Instant(d.CreatedAt), d.ID },
		func(page []Delivery) (refs, error) { return e.refs(ctx, page) }, deliveryAPI)
	if err != nil {
		return nil, err
	}
	return &gen.OutboundDeliveryPage{Items: items, NextPageToken: next}, nil
}
