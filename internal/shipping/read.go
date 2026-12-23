package shipping

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// deliverySelect reads a delivery with its items by item number.
const deliverySelect = `SELECT d.id, d.legal_entity_id, d.fiscal_year, d.number, d.sales_order_id, d.sales_order_number, d.customer_id,
		d.customer_number, d.plant_id, d.storage_location_id, d.status, d.goods_issue_date, d.material_document_id, d.material_document_number,
		coalesce(d.currency, ''), coalesce((SELECT c.exponent FROM ref.currency c WHERE c.code = d.currency), 0),
		(SELECT json_agg(json_build_object('item_no', i.item_no, 'order_item_no', i.order_item_no, 'material_id', i.material_id, 'item_key', i.item_key,
			'description', i.description, 'quantity', trim_scale(i.quantity)::text, 'unit', i.uom_code,
			'picked_quantity', trim_scale(i.picked_quantity)::text, 'cost_amount', i.cost_amount,
			'partly_issued', coalesce((SELECT trim_scale(sum(q.quantity))::text FROM shipping.outbound_delivery_partial_issue_item q
			 WHERE q.tenant_id = i.tenant_id AND q.outbound_delivery_id = i.outbound_delivery_id AND q.item_no = i.item_no), '0'),
			'issue_lines', (SELECT json_agg(json_build_object('line_no', l.line_no, 'quantity', trim_scale(l.quantity)::text, 'batch_id', l.batch_id,
				'batch_number', l.batch_number, 'serial_numbers', l.serial_numbers) ORDER BY l.line_no)
			 FROM shipping.outbound_delivery_issue_line l
			 WHERE l.tenant_id = i.tenant_id AND l.outbound_delivery_id = i.outbound_delivery_id AND l.item_no = i.item_no),
			'picked_lines', (SELECT json_agg(json_build_object('line_no', k.line_no, 'quantity', trim_scale(k.quantity)::text, 'batch_id', k.batch_id,
				'batch_number', k.batch_number, 'serial_numbers', k.serial_numbers) ORDER BY k.line_no)
			 FROM shipping.outbound_delivery_pick_line k
			 WHERE k.tenant_id = i.tenant_id AND k.outbound_delivery_id = i.outbound_delivery_id AND k.item_no = i.item_no AND k.pick_no = i.pick_no))
			ORDER BY i.item_no)
		 FROM shipping.outbound_delivery_item i WHERE i.tenant_id = d.tenant_id AND i.outbound_delivery_id = d.id),
		d.version, d.created_at, d.created_by, d.updated_at, d.updated_by,
		d.shipment_number, d.carrier_code, d.freight_amount, d.freight_currency,
		coalesce((SELECT c.exponent FROM ref.currency c WHERE c.code = d.freight_currency), 0), d.shipment_recorded_at,
		d.trade_compliance_status, d.trade_compliance_reason, d.trade_compliance_screened_at, d.trade_compliance_released_by,
		d.trade_compliance_released_by_name, d.trade_compliance_released_at,
		d.goods_issue_reversal_date, d.reversal_material_document_id, d.reversal_material_document_number, d.closed_short_date,
		d.cancelled_date, d.cancellation_reason, d.shortfall_reason_code, d.shortfall_reason, d.shortfall_note,
		(SELECT json_agg(json_build_object('issue_no', p.issue_no, 'date', to_char(p.goods_issue_date, 'YYYY-MM-DD"T00:00:00Z"'),
			'material_document_id', p.material_document_id, 'material_document_number', p.material_document_number, 'currency', p.currency,
			'exponent', (SELECT c.exponent FROM ref.currency c WHERE c.code = p.currency),
			'reversal', CASE WHEN p.reversal_date IS NOT NULL THEN json_build_object('date', to_char(p.reversal_date, 'YYYY-MM-DD"T00:00:00Z"'),
				'material_document_id', p.reversal_material_document_id, 'material_document_number', p.reversal_material_document_number) END,
			'items', (SELECT json_agg(json_build_object('item_no', q.item_no, 'quantity', trim_scale(q.quantity)::text, 'cost_amount', q.cost_amount,
				'issue_lines', (SELECT json_agg(json_build_object('line_no', l.line_no, 'quantity', trim_scale(l.quantity)::text, 'batch_id', l.batch_id,
					'batch_number', l.batch_number, 'serial_numbers', l.serial_numbers) ORDER BY l.line_no)
				 FROM shipping.outbound_delivery_partial_issue_line l WHERE l.tenant_id = q.tenant_id AND l.outbound_delivery_id = q.outbound_delivery_id
				 AND l.issue_no = q.issue_no AND l.item_no = q.item_no)) ORDER BY q.item_no)
			 FROM shipping.outbound_delivery_partial_issue_item q WHERE q.tenant_id = p.tenant_id AND q.outbound_delivery_id = p.outbound_delivery_id
			 AND q.issue_no = p.issue_no)) ORDER BY p.issue_no)
		 FROM shipping.outbound_delivery_partial_issue p WHERE p.tenant_id = d.tenant_id AND p.outbound_delivery_id = d.id),
		(SELECT json_build_object('received_date', to_char(r.received_date, 'YYYY-MM-DD"T00:00:00Z"'), 'signed_by', r.signed_by_name,
			'recorded_at', r.recorded_at, 'recorded_by', r.recorded_by, 'recorded_by_name', r.recorded_by_name,
			'items', (SELECT json_agg(json_build_object('item_no', q.item_no, 'issued_quantity', trim_scale(q.issued_quantity)::text,
				'received_quantity', trim_scale(q.received_quantity)::text, 'difference_reason', q.difference_reason) ORDER BY q.item_no)
			 FROM shipping.outbound_delivery_proof_item q WHERE q.tenant_id = r.tenant_id AND q.outbound_delivery_id = r.outbound_delivery_id))
		 FROM shipping.outbound_delivery_proof r WHERE r.tenant_id = d.tenant_id AND r.outbound_delivery_id = d.id)
	FROM shipping.outbound_delivery d`

func scanDelivery(row pgx.Row) (Delivery, error) {
	var d Delivery
	var number, carrier, currency *string
	var freight *money.Minor
	var exp int
	var recorded *time.Time
	var tc TradeCompliance
	var tradeStatus *string
	var reversed *time.Time
	var reversal *uuid.UUID
	var reversalNumber *string
	err := row.Scan(&d.ID, &d.LegalEntityID, &d.FiscalYear, &d.Number, &d.OrderID, &d.OrderNumber, &d.CustomerID, &d.CustomerNumber, &d.PlantID,
		&d.StorageLocationID, &d.Status, &d.GoodsIssueDate, &d.MaterialDocumentID, &d.MaterialDocumentNumber, &d.Currency, &d.Exponent, &d.Items,
		&d.Version, &d.CreatedAt,
		&d.CreatedBy, &d.UpdatedAt, &d.UpdatedBy, &number, &carrier, &freight, &currency, &exp, &recorded,
		&tradeStatus, &tc.ReasonCode, &tc.ScreenedAt, &tc.ReleasedBy, &tc.ReleasedByName, &tc.ReleasedAt,
		&reversed, &reversal, &reversalNumber, &d.ClosedShortDate, &d.CancelledDate, &d.CancellationReason,
		&d.Shortfall.ReasonCode, &d.Shortfall.Reason, &d.Shortfall.Note, &d.PartialIssues, &d.Proof)
	if err == nil && number != nil { // outbound_delivery_shipment: all five or none
		d.Shipment = &Shipment{Number: *number, Carrier: *carrier, Freight: *freight, Currency: *currency, Exponent: exp, RecordedAt: *recorded}
	}
	if err == nil && tradeStatus != nil { // outbound_delivery_trade_compliance: none of it without a status
		tc.Status = *tradeStatus
		d.TradeCompliance = &tc
	}
	if err == nil && reversed != nil { // outbound_delivery_goods_issue_reversal: all three or none
		d.Reversal = &Reversal{Date: *reversed, MaterialDocumentID: *reversal, MaterialDocumentNumber: *reversalNumber}
	}
	return d, errs.Wrapf(err, "scan outbound delivery")
}

// load reads a delivery whatever its company, forUpdate under its row
// lock (ADR-0008), taken by a statement of its own so the read that
// follows sees the items as the transaction it waited for left them.
func load(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (Delivery, error) {
	if forUpdate {
		if _, err := tx.Exec(ctx, `SELECT FROM shipping.outbound_delivery WHERE id = $1 FOR UPDATE`, id); err != nil {
			return Delivery{}, fmt.Errorf("shipping: lock outbound delivery %s: %w", id, err)
		}
	}
	d, err := scanDelivery(tx.QueryRow(ctx, deliverySelect+` WHERE d.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Delivery{}, problem.NotFoundOf("outbound delivery")
	}
	if err != nil {
		return Delivery{}, fmt.Errorf("shipping: read outbound delivery %s: %w", id, err)
	}
	return d, nil
}

// accessible reads a delivery of a company the caller may act in,
// forUpdate under its row lock; another's is not found, so ids cannot be
// probed (04 §4.9).
func accessible(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (Delivery, error) {
	a, err := authz.Companies(ctx)
	if err != nil {
		return Delivery{}, fmt.Errorf("shipping: company access: %w", err)
	}
	d, err := load(ctx, tx, id, forUpdate)
	if err == nil && !a.Allows(d.LegalEntityID) {
		return Delivery{}, problem.NotFoundOf("outbound delivery")
	}
	return d, err
}

// PickingStatus is the delivery's picking status (SAP KOSTK, from
// memory): not_picked while nothing is picked, picked when every item is
// picked in full, partly_picked between.
func (d Delivery) PickingStatus() string {
	var some, all = false, true
	for _, it := range d.Items {
		picked := money.ParseRat(it.Picked)
		some = some || picked.Sign() > 0
		all = all && picked.Cmp(money.ParseRat(it.Quantity)) == 0
	}
	switch {
	case !some:
		return NotPicked
	case all:
		return Picked
	}
	return PartlyPicked
}

// refs is what deliveries name by id, as their consumer reads them
// (REVIEW.md, API-consumer classes): their companies by code, their
// plants and storage locations by code and name and their materials by
// number and their customers by name.
type refs struct {
	companies map[uuid.UUID]tenancy.Entity
	units     map[uuid.UUID]tenancy.Unit
	materials map[uuid.UUID]materials.Material
	customers map[uuid.UUID]partner.Named
}

// refs reads what the deliveries name, each once.
func (e *Endpoints) refs(ctx context.Context, ds []Delivery) (refs, error) {
	r := refs{companies: map[uuid.UUID]tenancy.Entity{}}
	var units, ms, customers []uuid.UUID
	for _, d := range ds {
		units, customers = append(units, d.PlantID, d.StorageLocationID), append(customers, d.CustomerID)
		for _, it := range d.Items {
			ms = append(ms, it.MaterialID)
		}
		if _, ok := r.companies[d.LegalEntityID]; ok {
			continue
		}
		le, _, err := e.LegalEntities.Entity(ctx, d.LegalEntityID) // a stored delivery's company exists
		if err != nil {
			return refs{}, fmt.Errorf("shipping: company %s: %w", d.LegalEntityID, err)
		}
		r.companies[d.LegalEntityID] = le
	}
	var err error
	if r.units, err = e.LegalEntities.OrgUnits(ctx, units); err != nil {
		return refs{}, fmt.Errorf("shipping: %d plants and storage locations: %w", len(units), err)
	}
	if r.materials, err = e.Materials.Materials(ctx, ms); err != nil {
		return refs{}, fmt.Errorf("shipping: %d materials: %w", len(ms), err)
	}
	if r.customers, err = e.Partners.Names(ctx, customers); err != nil {
		return refs{}, fmt.Errorf("shipping: %d customers: %w", len(customers), err)
	}
	return r, nil
}

// record adds the audit record of a delivery's change and publishes
// OutboundDeliveryChanged in the same transaction (ADR-0007, ADR-0011),
// both naming its company, order, customer, plant, storage location and
// materials by id and code or number, never the customer by name
// (product owner, 2026-11-05). detail adds to the audit record's.
func (e *Endpoints) record(ctx context.Context, action string, d Delivery, detail map[string]any) error {
	r, err := e.refs(ctx, []Delivery{d})
	if err != nil {
		return err
	}
	items := make([]map[string]any, len(d.Items))
	for i, it := range d.Items {
		items[i] = map[string]any{"item_no": it.ItemNo, "order_item_no": it.OrderItemNo, "material_id": it.MaterialID,
			"material_number": r.materials[it.MaterialID].Number, "quantity": map[string]string{"value": it.Quantity, "unit": it.Unit},
			"picked_quantity": map[string]string{"value": it.Picked, "unit": it.Unit}, "cost": nil,
			"open_quantity": map[string]string{"value": d.openQuantity(it), "unit": it.Unit}}
		if it.Cost != nil {
			items[i]["cost"] = money.EventAmount(*it.Cost, d.Currency, d.Exponent)
		}
		if len(it.IssueLines) > 0 {
			items[i]["issue_lines"] = issueLinesEvent(it)
		}
		if len(it.PickedLines) > 0 {
			items[i]["picked_lines"] = pickedLinesEvent(it)
		}
	}
	issued, closed := dayOf(d.GoodsIssueDate), dayOf(d.ClosedShortDate)
	payload := map[string]any{"outbound_delivery_id": d.ID, "number": d.Number, "legal_entity_id": d.LegalEntityID,
		"legal_entity_code": r.companies[d.LegalEntityID].Code, "sales_order_id": d.OrderID, "sales_order_number": d.OrderNumber,
		"customer_id": d.CustomerID, "customer_number": d.CustomerNumber, "plant_id": d.PlantID, "plant_code": r.units[d.PlantID].Code,
		"storage_location_id": d.StorageLocationID, "storage_location_code": r.units[d.StorageLocationID].Code, "status": d.Status,
		"picking_status": d.PickingStatus(), "goods_issue_date": issued, "material_document_id": d.MaterialDocumentID,
		"material_document_number": d.MaterialDocumentNumber, "items": items, "shipment": shipmentEvent(d.Shipment),
		"trade_compliance": tradeEvent(d.TradeCompliance), "goods_issue_reversal": reversalEvent(d.Reversal), "partial_goods_issues": partialEvent(d),
		"proof_of_delivery": proofEvent(d), "closed_short_date": closed, "cancelled_date": dayOf(d.CancelledDate),
		"cancellation_reason": d.CancellationReason, "shortfall_reason_code": d.Shortfall.ReasonCode, "version": d.Version}
	audited := map[string]any{"number": d.Number, "sales_order_id": d.OrderID, "sales_order_number": d.OrderNumber, "status": d.Status,
		"picking_status": d.PickingStatus(), "items": items}
	for k, v := range detail {
		audited[k] = v
	}
	if err := audit.Record(ctx, action, "shipping.outbound_delivery", d.ID, audited,
		outbox.Event{Context: "shipping", Name: "outbound_delivery_changed", AggregateType: "shipping.outbound_delivery", AggregateID: d.ID,
			Payload: payload}); err != nil {
		return fmt.Errorf("shipping: record %s of outbound delivery %s: %w", action, d.Number, err)
	}
	return nil
}

// dayOf is a day as an event gives it; nil for none.
func dayOf(day *time.Time) *string {
	if day == nil {
		return nil
	}
	s := day.Format(time.DateOnly)
	return &s
}

// issueLinesEvent is what an item's goods issue lines issued as
// OutboundDeliveryChanged gives it: each line's quantity in the item's
// unit, its batch and its serial numbers, null when it has none.
func issueLinesEvent(it Item) []map[string]any {
	out := make([]map[string]any, len(it.IssueLines))
	for i, l := range it.IssueLines {
		out[i] = map[string]any{"line_no": l.LineNo, "quantity": map[string]string{"value": l.Quantity, "unit": it.Unit}, "batch_id": l.BatchID,
			"batch_number": l.BatchNumber, "serial_numbers": l.SerialNumbers}
	}
	return out
}

// pickedLinesEvent is the lines an item's latest pick named as
// OutboundDeliveryChanged gives them: each line's quantity in the item's
// unit, its batch and its serial numbers.
func pickedLinesEvent(it Item) []map[string]any {
	out := make([]map[string]any, len(it.PickedLines))
	for i, l := range it.PickedLines {
		out[i] = map[string]any{"line_no": l.LineNo, "quantity": map[string]string{"value": l.Quantity, "unit": it.Unit}, "batch_id": l.BatchID,
			"batch_number": l.BatchNumber, "serial_numbers": l.SerialNumbers}
	}
	return out
}

// openQuantity is what the delivery holds of the item's order item for a
// goods issue: what its partial goods issues did not take while it is
// created, nothing once its goods issue is posted, it is closed short or
// it is cancelled.
func (d Delivery) openQuantity(it Item) string {
	if d.Status != Created {
		return "0"
	}
	return money.PlainQuantity(it.holds())
}

// partialEvent is the delivery's partial goods issues as
// OutboundDeliveryChanged gives them: each with its items, by number, and
// its reversal, null while it has none.
func partialEvent(d Delivery) []map[string]any {
	units := d.units()
	out := make([]map[string]any, len(d.PartialIssues))
	for i, pi := range d.PartialIssues {
		items := make([]map[string]any, len(pi.Items))
		for j, it := range pi.Items {
			items[j] = map[string]any{"item_no": it.ItemNo, "quantity": map[string]string{"value": it.Quantity, "unit": units[it.ItemNo]},
				"cost": money.EventAmount(it.Cost, pi.Currency, pi.Exponent)}
		}
		out[i] = map[string]any{"goods_issue_no": pi.No, "date": pi.Date.Format(time.DateOnly), "material_document_id": pi.MaterialDocumentID,
			"material_document_number": pi.MaterialDocumentNumber, "items": items, "reversal": reversalEvent(pi.Reversal)}
	}
	return out
}

// units are the delivery's items' units by item number.
func (d Delivery) units() map[int32]string {
	out := make(map[int32]string, len(d.Items))
	for _, it := range d.Items {
		out[it.ItemNo] = it.Unit
	}
	return out
}
