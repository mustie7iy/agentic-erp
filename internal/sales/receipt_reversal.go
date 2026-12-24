package sales

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A return receipt reversed (V432; ADR-0083 As built V432): a person
// undoes a wrong receipt, once. What it received is no longer received of
// the returns order's items, which take a new receipt of it; a receipt
// that received items into stock is reversed in stock by a 654, which
// takes each line out at the value its 653 put in (inventory's reversal
// rule, ADR-0082 §7), the cost of goods sold debited again. The cost it
// took back is then no longer given back of its order item and the
// delivery it names (issueBases, deliveryBases leave reversed receipts
// out), so a later receipt takes it back again.

// ReverseReceipt reverses a return receipt of the returns order, once,
// at the returns order's version the caller read (ifMatch). The returns
// order is read under its row lock (ADR-0008), which receipts of it and
// credit memo requests for it take too (creditLines), so a request
// credits what stays received. A receipt of another returns order or none
// is not found; one reversed already is refused (409
// sales.receipt_reversed), as is one whose quantities the requests not
// rejected credit beyond what then stays received (409
// sales.receipt_credited, notCredited). A receipt into stock is reversed
// under the sales order's receipts-into-stock lock, which receipts take
// before inventory's (receiveStock), on the company's date today; another
// is reversed on that date with nothing posted. The database takes the
// quantities off the returns order's items and moves its version
// (migration 000624). The audit record and ReturnReceiptReversed are
// written in the request's transaction.
func (e *Endpoints) ReverseReceipt(ctx context.Context, returnsID, receiptID uuid.UUID, ifMatch func(int32) error) (ReturnReceipt, ReturnsOrder, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, err
	}
	r, err := returnsOrder(ctx, tx, returnsID, true)
	if err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, err
	}
	if err := ifMatch(r.Version); err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, err
	}
	c, err := reversible(ctx, tx, r, receiptID)
	if err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, r.LegalEntityID) // a stored document's legal entity exists
	if err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, fmt.Errorf("sales: company of returns order %s: %w", r.ID, err)
	}
	day, err := e.today(ctx, le.Code)
	if err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, err
	}
	v, err := e.reverseStock(ctx, tx, r, c, day.Date)
	if err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales.return_receipt_reversal (tenant_id, receipt_id, returns_order_id, reversal_date, material_document_id,
			material_document_number, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		p.TenantID, c.ID, r.ID, v.Date, v.MaterialDocumentID, v.MaterialDocumentNumber, p.ID); err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, fmt.Errorf("sales: reverse receipt %d of returns order %s: %w", c.No, r.DocumentNumber, err)
	}
	return e.recordReceiptReversal(ctx, tx, r, c.ID, le)
}

// reversible reads the returns order's receipt to reverse, under the
// returns order's lock: one not reversed whose quantities the credit memo
// requests do not need (notCredited).
func reversible(ctx context.Context, tx pgx.Tx, r ReturnsOrder, id uuid.UUID) (ReturnReceipt, error) {
	c, err := scanReceipt(tx.QueryRow(ctx, receiptSelect+` WHERE c.id = $1 AND c.returns_order_id = $2`, id, r.ID))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ReturnReceipt{}, problem.NotFound("Returns order " + r.DocumentNumber + " has no receipt with this id.")
	case err != nil:
		return ReturnReceipt{}, fmt.Errorf("sales: read receipt %s of returns order %s: %w", id, r.DocumentNumber, err)
	case c.Reversal != nil:
		return ReturnReceipt{}, problem.Conflict("sales.receipt_reversed", fmt.Sprintf("Receipt %d of returns order %s was reversed on %s; a receipt is reversed once.",
			c.No, r.DocumentNumber, c.Reversal.Date.Format(time.DateOnly)))
	}
	return c, notCredited(ctx, tx, r, c)
}

// notCredited refuses a reversal that would leave an item of the returns
// order received less than the credit memo requests neither rejected nor
// cancelled (freed, V307) credit of it by quantity (409
// sales.receipt_credited naming the first such item): a credit for goods
// no longer received is declined while open, or once posted cancelled,
// first. The
// requests read are those for this returns order, which take its lock.
func notCredited(ctx context.Context, tx pgx.Tx, r ReturnsOrder, c ReturnReceipt) error {
	var no int32
	var left, credited, unit string
	err := tx.QueryRow(ctx, `SELECT ri.item_no, trim_scale(ri.received_quantity - ci.quantity)::text, trim_scale(sum(q.quantity))::text, t.uom_code
		FROM sales.return_receipt_item ci
		JOIN sales.returns_order_item ri ON ri.tenant_id = ci.tenant_id AND ri.returns_order_id = ci.returns_order_id AND ri.item_no = ci.item_no
		JOIN sales.billing_document_item b ON b.tenant_id = ri.tenant_id AND b.billing_document_id = ri.billing_document_id AND b.item_no = ri.billing_item_no
		JOIN sales.sales_order_item t ON t.tenant_id = b.tenant_id AND t.sales_order_id = b.sales_order_id AND t.item_no = b.order_item_no
		JOIN sales.credit_memo_request_item q ON q.tenant_id = ri.tenant_id AND q.returns_order_id = ri.returns_order_id
			AND q.billing_item_no = ri.billing_item_no AND q.quantity IS NOT NULL
		JOIN sales.credit_memo_request m ON m.tenant_id = q.tenant_id AND m.id = q.request_id AND m.status <> ALL($2)
		WHERE ci.receipt_id = $1
		GROUP BY ri.item_no, ri.received_quantity, ci.quantity, t.uom_code
		HAVING sum(q.quantity) > ri.received_quantity - ci.quantity
		ORDER BY ri.item_no LIMIT 1`, c.ID, freed).Scan(&no, &left, &credited, &unit)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("sales: what is credited of receipt %d of returns order %s: %w", c.No, r.DocumentNumber, err)
	}
	return problem.Conflict("sales.receipt_credited", fmt.Sprintf(
		"Credit memo requests credit %s %s of item %d of returns order %s; reversing receipt %d leaves %s %s received. Decline the open requests, or cancel the posted ones (POST /v1/credit-memo-requests/{id}:cancel), first; an approved one is posted and then cancelled.",
		credited, unit, no, r.DocumentNumber, c.No, left, unit))
}

// reverseStock reverses the receipt's stock posting, if it has one, by a
// 654 (ReturnStock), under the sales order's receipts-into-stock lock,
// so a receipt into stock of the order reads the cost pools after it
// (issuedCosts). The reversal is dated the 654's day, the company's date
// today; a receipt that posted nothing is reversed on day.
func (e *Endpoints) reverseStock(ctx context.Context, tx pgx.Tx, r ReturnsOrder, c ReturnReceipt, day time.Time) (ReceiptReversal, error) {
	if c.MaterialDocumentID == nil {
		return ReceiptReversal{Date: day}, nil
	}
	if err := database.LockTenant(ctx, tx, "sales.return_stock", r.OrderID.String()); err != nil {
		return ReceiptReversal{}, fmt.Errorf("sales: lock the receipts into stock of sales order %s: %w", r.OrderNumber, err)
	}
	got, err := e.Returns.ReverseReturn(ctx, *c.MaterialDocumentID, r.DocumentNumber)
	if err != nil {
		return ReceiptReversal{}, err
	}
	return ReceiptReversal{Date: got.Date, MaterialDocumentID: &got.MaterialDocumentID, MaterialDocumentNumber: &got.MaterialDocumentNumber}, nil
}

// recordReceiptReversal reads the receipt reversed and the returns order
// after it, and writes the audit record and ReturnReceiptReversed in the same
// transaction (ADR-0007, ADR-0011). The event is the returns order's: it
// carries the receipt's items with what is received of each returns order
// item after the reversal and names the customer by id and number, never
// by name (product owner, 2026-11-05).
func (e *Endpoints) recordReceiptReversal(ctx context.Context, tx pgx.Tx, r ReturnsOrder, id uuid.UUID, le tenancy.Entity) (ReturnReceipt, ReturnsOrder, error) {
	c, err := scanReceipt(tx.QueryRow(ctx, receiptSelect+` WHERE c.id = $1`, id))
	if err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, fmt.Errorf("sales: read return receipt %s: %w", id, err)
	}
	after, err := scanReturns(tx.QueryRow(ctx, returnsSelect+` WHERE r.id = $1`, r.ID))
	if err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, fmt.Errorf("sales: read returns order %s: %w", r.ID, err)
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{r.CustomerID})
	if err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, fmt.Errorf("sales: customer of returns order %s: %w", r.ID, err)
	}
	received := make(map[int32]string, len(after.Items))
	for _, it := range after.Items {
		received[it.ItemNo] = it.Received
	}
	items := make([]map[string]any, len(c.Items))
	for i, it := range c.Items {
		items[i] = map[string]any{"item_no": it.ItemNo, "billing_item_no": it.BillingItemNo, "quantity": map[string]string{"value": it.Quantity, "unit": it.Unit},
			"received_quantity": map[string]string{"value": received[it.ItemNo], "unit": it.Unit}}
	}
	v, date := c.Reversal, c.Date.Format(time.DateOnly)
	payload := map[string]any{"receipt_id": c.ID, "receipt_no": c.No, "returns_order_id": after.ID, "document_number": after.DocumentNumber,
		"legal_entity_id": after.LegalEntityID, "legal_entity_code": le.Code, "customer_id": after.CustomerID, "customer_number": names[r.CustomerID].Number,
		"sales_order_id": after.OrderID, "sales_order_number": after.OrderNumber, "receipt_date": date, "reversal_date": v.Date.Format(time.DateOnly),
		"items": items, "material_document_id": v.MaterialDocumentID, "material_document_number": v.MaterialDocumentNumber, "version": after.Version}
	detail := map[string]any{"returns_order_id": after.ID, "document_number": after.DocumentNumber, "receipt_no": c.No, "receipt_date": date,
		"reversal_date": v.Date.Format(time.DateOnly), "items": items, "material_document_number": v.MaterialDocumentNumber}
	if err := audit.Record(ctx, "sales.return_receipt.reverse", "sales.return_receipt", c.ID, detail,
		outbox.Event{Context: "sales", Name: "return_receipt_reversed", AggregateType: "sales.returns_order", AggregateID: after.ID, Payload: payload}); err != nil {
		return ReturnReceipt{}, ReturnsOrder{}, fmt.Errorf("sales: record the reversal of receipt %s of returns order %s: %w", c.ID, after.ID, err)
	}
	return c, after, nil
}

// ReverseReturnReceipt implements POST
// /v1/returns-orders/{id}/receipts/{receipt_id}:reverse: the receipt with
// its reversal, tagged with the returns order's new version.
func (e *Endpoints) ReverseReturnReceipt(ctx context.Context, params gen.ReverseReturnReceiptParams) (gen.ReverseReturnReceiptRes, error) {
	c, r, err := e.ReverseReceipt(ctx, params.ID, params.ReceiptID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	return &gen.ReverseReturnReceiptOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: receiptAPI(c)}, nil
}
