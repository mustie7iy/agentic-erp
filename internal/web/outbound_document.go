package web

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A delivery's page (ADR-0083, S2a–S2s): what it delivers of its order,
// what is picked and still held of each item beside the unrestricted
// stock at its storage location while it may still be picked, its goods
// issue (whole or in parts) with its material documents and cost, its
// reversal, short closure or cancellation, its trade compliance screening
// and the customer's receipt, with its history. With getCurrentPrincipal
// three reads: the API names every party and who released or recorded.

// outboundMaxStock is the most stock rows of the delivery's storage
// location read beside its items: one page.
const outboundMaxStock = 100

// The notices of an action done, by the done parameter of the address the
// action redirects to.
var outboundDone = map[string]i18n.Key{"created": i18n.OutboundDoneCreated, "picked": i18n.OutboundDonePicked, "issued": i18n.OutboundDoneIssued,
	"partial": i18n.OutboundDonePartial, "reversed": i18n.OutboundDoneReversed, "partial-reversed": i18n.OutboundDonePartialReversed,
	"closed": i18n.OutboundDoneClosed, "cancelled": i18n.OutboundDoneCancelled, "released": i18n.OutboundDoneReleased, "proof": i18n.OutboundDoneProof}

// The trade compliance statuses and the reasons an item was received
// short, as the catalog names them.
var (
	outboundScreenings  = map[string]i18n.Key{"pending": i18n.OutboundCompliancePending, "released": i18n.OutboundComplianceReleased, "blocked": i18n.OutboundComplianceBlocked}
	outboundDifferences = map[string]i18n.Key{"short": i18n.OutboundReasonShort, "damaged": i18n.OutboundReasonDamaged}
)

// outboundDelivery is a delivery's page.
func (s *Server) outboundDelivery(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showOutbound(w, r, p, m, id, http.StatusOK, outboundTyped{}, nil)
}

// readOutbound reads the delivery (getOutboundDelivery) and its ETag; ok
// is false when the answer is already written: not found, or the refusal
// on a page of its own.
func (s *Server) readOutbound(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.OutboundDelivery, string, bool) {
	res, err := s.API.GetOutboundDelivery(r.Context(), gen.GetOutboundDeliveryParams{ID: id})
	return readTagged(s, w, r, p, m, outboundRead, res, err, func(got *gen.GetOutboundDeliveryOKHeaders) (gen.OutboundDelivery, string) {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	})
}

// outboundRead is how a delivery's page answers its read refused.
var outboundRead = docRead{op: "getOutboundDelivery", list: ui.OutboundDeliveriesPath, title: i18n.OutboundDocTitle,
	heading: i18n.OutboundDocRefusedTitle, back: i18n.OutboundBack}

// showOutbound reads the delivery and renders its page with status: its
// forms fresh (its current ETag, new idempotency keys) holding what the
// person typed, and the API's refusal of what they asked.
func (s *Server) showOutbound(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t outboundTyped, refused *ui.Refusal) {
	d, tag, ok := s.readOutbound(w, r, p, m, id)
	if !ok {
		return
	}
	op := outboundPage(d, m)
	if d.Status == "created" {
		s.outboundStock(r.Context(), m, d, &op)
	}
	op.Done, op.Refusal = outboundDone[r.URL.Query().Get("done")], refused
	op.Actions = outboundActions(d, p, m, tag, t)
	if a := op.Actions.CloseShort; a != nil {
		a.Reasons = listedOrTyped(s.lookupList(r.Context(), m, ui.LookupShortfallReason, uuid.Nil))
	}
	for i, pi := range d.PartialGoodsIssues {
		if !pi.ReversalDate.Set && !d.ProofOfDelivery.Set && m.may(permPostOutbound) {
			op.Partials[i].Reverse = outboundForm(d, p, tag, ui.OutboundReversePartial, t)
			op.Partials[i].Reverse.IssueNo = pi.GoodsIssueNo
		}
	}
	s.render(w, r, status, ui.OutboundDelivery(s.page(i18n.OutboundDocTitle, ui.OutboundDeliveriesPath, p, m), op))
}

// outboundPage is a delivery as its page shows it: what the API says of
// it and the pages it leads to, each where the person may open it.
func outboundPage(d gen.OutboundDelivery, m me) ui.OutboundPage {
	op := ui.OutboundPage{ID: d.ID.String(), Number: d.Number, Company: d.CompanyCode, Customer: codeName(d.CustomerNumber, d.CustomerName),
		Order: d.SalesOrderNumber, Plant: codeName(d.PlantCode, d.PlantName), Location: codeName(d.StorageLocationCode, d.StorageLocationName),
		Status: labelOf(outboundStatuses, d.Status), Picking: labelOf(outboundPicking, d.PickingStatus), Next: outboundNext[d.Status],
		Created: d.CreatedAt, Cost: optionalMoneyOf(d.CostOfGoodsSold), Links: outboundLinks(d, m)}
	for _, it := range d.Items {
		item := ui.OutboundItem{No: it.ItemNo, OrderItem: it.OrderItemNo, Material: it.MaterialNumber, Description: it.Description, Unit: it.Quantity.Unit,
			Quantity: it.Quantity.Value, Picked: it.PickedQuantity.Value, Open: it.OpenQuantity.Value, Cost: optionalMoneyOf(it.Cost)}
		if m.may(permReadMaterials) {
			item.MaterialPath = ui.MaterialPath(it.MaterialID.String())
		}
		op.Items = append(op.Items, item)
	}
	op.Issue = outboundMove(m, d.GoodsIssueDate, d.MaterialDocumentID, d.MaterialDocumentNumber)
	op.Reversal = outboundMove(m, d.GoodsIssueReversalDate, d.ReversalMaterialDocumentID, d.ReversalMaterialDocumentNumber)
	if day, ok := d.ClosedShortDate.Get(); ok {
		op.ClosedShort = &ui.OutboundClosed{Date: day, Code: d.ShortfallReasonCode.Or(""), Reason: d.ShortfallReason.Or(""), Note: d.ShortfallNote.Or("")}
	}
	if day, ok := d.CancelledDate.Get(); ok {
		op.Cancelled = &ui.OutboundClosed{Date: day, Reason: d.CancellationReason.Or("")}
	}
	for _, pi := range d.PartialGoodsIssues {
		op.Partials = append(op.Partials, ui.OutboundPartialIssue{No: pi.GoodsIssueNo, Cost: moneyOf(pi.CostOfGoodsSold), Items: outboundIssued(pi.Items),
			Issue:    *outboundMove(m, gen.NewOptDate(pi.GoodsIssueDate), gen.NewOptUUID(pi.MaterialDocumentID), gen.NewOptString(pi.MaterialDocumentNumber)),
			Reversal: outboundMove(m, pi.ReversalDate, pi.ReversalMaterialDocumentID, pi.ReversalMaterialDocumentNumber)})
	}
	op.Compliance, op.Proof = outboundCompliance(d.TradeCompliance), outboundProof(d.ProofOfDelivery)
	return op
}

// outboundIssued is what a partial goods issue issued of each item, in
// the order the API gives them.
func outboundIssued(items []gen.OutboundDeliveryPartialIssueItem) []ui.OutboundIssued {
	out := make([]ui.OutboundIssued, 0, len(items))
	for _, it := range items {
		out = append(out, ui.OutboundIssued{No: it.ItemNo, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit})
	}
	return out
}

// outboundLinks are the pages a delivery leads to: its order, its
// customer, the form that bills the order once something of it is issued,
// and its audit trail.
func outboundLinks(d gen.OutboundDelivery, m me) ui.OutboundLinks {
	l := ui.OutboundLinks{Audit: auditLink(m, d.ID)}
	if m.may(permReadSalesOrders) {
		l.Order = ui.SalesOrderPath(d.SalesOrderID.String())
	}
	if m.may(permReadSuppliers) {
		l.Customer = ui.CustomerPath(d.CustomerID.String())
	}
	issued := d.Status == "goods_issued" || d.Status == "closed_short" || len(d.PartialGoodsIssues) > 0
	if issued && m.may(permWriteBilling) {
		l.Bill = ui.NewBillingFor(d.SalesOrderID.String())
	}
	return l
}

// outboundMove is a goods issue or its reversal, its material document
// linked for a person who may read the stock's documents; nil where the
// API names none.
func outboundMove(m me, day gen.OptDate, doc gen.OptUUID, number gen.OptString) *ui.OutboundMove {
	date, ok := day.Get()
	if !ok {
		return nil
	}
	mv := &ui.OutboundMove{Date: date, Document: number.Or("")}
	if id, ok := doc.Get(); ok && m.may(permReadStock) {
		mv.Path = ui.MovementPath(id.String())
	}
	return mv
}

// outboundCompliance is the delivery's trade compliance screening; nil
// where no service screened it.
func outboundCompliance(tc gen.OptOutboundDeliveryTradeCompliance) *ui.OutboundCompliance {
	c, ok := tc.Get()
	if !ok {
		return nil
	}
	return &ui.OutboundCompliance{Status: labelOf(outboundScreenings, c.Status), Reason: c.ReasonCode.Or(""), By: c.ReleasedByName.Or(""),
		At: instantOf(c.ReleasedAt)}
}

// outboundProof is the customer's receipt as confirmed; nil until it is.
func outboundProof(pod gen.OptOutboundDeliveryProofOfDelivery) *ui.OutboundProofView {
	pd, ok := pod.Get()
	if !ok {
		return nil
	}
	pv := &ui.OutboundProofView{Received: pd.ReceivedDate, SignedBy: pd.SignedBy.Or(""), By: pd.RecordedByName, At: pd.RecordedAt}
	for _, it := range pd.Items {
		pv.Items = append(pv.Items, ui.OutboundProofItem{No: it.ItemNo, Unit: it.IssuedQuantity.Unit, Issued: it.IssuedQuantity.Value,
			Received: it.ReceivedQuantity.Value, Difference: it.DifferenceQuantity.Value, Reason: outboundReason(it.DifferenceReason)})
	}
	return pv
}

// outboundReason is why an item was received short, as the catalog names
// it; none where the API gives none.
func outboundReason(reason gen.OptString) ui.Label {
	v, ok := reason.Get()
	if !ok {
		return ui.Label{}
	}
	return labelOf(outboundDifferences, v)
}

// outboundStock puts beside each item the unrestricted stock of its
// material at the delivery's storage location (listStock), what the
// picker takes from; the page says so where it could not be read, and
// shows nothing more for a person who may not read the stock.
func (s *Server) outboundStock(ctx context.Context, m me, d gen.OutboundDelivery, op *ui.OutboundPage) {
	if !m.may(permReadStock) {
		return
	}
	stock, ok := s.outboundStockAt(ctx, d.PlantID, d.StorageLocationID)
	if !ok {
		op.StockUnread = true
		return
	}
	for i, it := range d.Items {
		if q, ok := stock[it.MaterialID]; ok {
			op.Items[i].Stock, op.Items[i].StockUnit = q.Value, q.Unit
		}
	}
}

// outboundStockAt is the unrestricted stock at a storage location, by
// material, in each material's base unit (a page of listStock); ok is
// false when it could not be read (logged).
func (s *Server) outboundStockAt(ctx context.Context, plant, location uuid.UUID) (map[uuid.UUID]gen.Quantity, bool) {
	res, err := s.API.ListStock(ctx, gen.ListStockParams{PlantID: gen.NewOptUUID(plant), StorageLocationID: gen.NewOptUUID(location),
		PageSize: gen.NewOptInt32(outboundMaxStock)})
	page, ok := res.(*gen.StockPage)
	if !ok {
		s.warnUnread(ctx, "web: the stock beside an outbound delivery could not be read", "listStock", res, err)
		return nil, false
	}
	out := make(map[uuid.UUID]gen.Quantity, len(page.Items))
	for _, st := range page.Items {
		out[st.MaterialID] = st.Quantity
	}
	return out, true
}
