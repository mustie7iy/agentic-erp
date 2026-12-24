package shipping

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Partial goods issues (S2b5; ADR-0083 As built S2b5): while a delivery
// is created, a person issues part of its picked quantities, each issue a
// 601 of its own whose sales delivery billing bills; the delivery holds
// the rest on the order until further partial goods issues or its goods
// issue (S2b1) issue it, the goods issue closing it. Each partial goods
// issue is reversed on its own by a 602, its quantity open on the order
// again rather than held by the delivery, as a goods issue's reversal
// gives it back to the order (S2b3).

// maxPartialIssues is how many partial goods issues a delivery takes
// (outbound_delivery_partial_issue_no_check).
const maxPartialIssues = 999

// PartialIssue is a partial goods issue of a delivery: its number from 1,
// the company's date it posted on, its material document (601), the
// cost's currency and exponent, what it issued of each item, and its
// reversal (602), nil while it is not reversed.
type PartialIssue struct {
	No                     int16         `json:"issue_no"`
	Date                   time.Time     `json:"date"`
	MaterialDocumentID     uuid.UUID     `json:"material_document_id"`
	MaterialDocumentNumber string        `json:"material_document_number"`
	Currency               string        `json:"currency"`
	Exponent               int           `json:"exponent"`
	Items                  []PartialItem `json:"items"`
	Reversal               *Reversal     `json:"reversal"`
}

// PartialItem is what a partial goods issue issued of the delivery's item
// ItemNo, in its unit, what that took from the stock and, for a
// batch-managed or serial-managed material, its lines.
type PartialItem struct {
	ItemNo     int32       `json:"item_no"`
	Quantity   string      `json:"quantity"`
	Cost       money.Minor `json:"cost_amount"`
	IssueLines []IssueLine `json:"issue_lines"`
}

// PostPartialGoodsIssue posts a goods issue of part of a delivery's
// picked quantities: the delivery read under its row lock (ADR-0008) at
// the version the caller read, while it is created (409
// shipping.goods_issued, shipping.goods_issue_reversed,
// shipping.closed_short, shipping.cancelled), its trade
// compliance released when screened (409 shipping.trade_compliance_block),
// with fewer than maxPartialIssues before (409
// shipping.partial_issues_exhausted). in names what it issues
// (entries, partialPlan): of each item at most what is picked and no
// earlier partial goods issue took, leaving the delivery something to
// issue. Inventory posts it as a 601 as it posts the goods issue
// (IssueForDelivery, which locks the valuations and stock after the
// delivery); sales then gives back what it issued of the delivery's hold
// and delivers it, with its cost, under the order's lock (Issue), so
// billing bills it. The issue, its items and its lines are written, the
// delivery's version moves, and its audit record and
// OutboundDeliveryChanged are written in the request's transaction. Locks
// are taken as the goods issue takes them. The batches an item's latest
// pick named (V400) are dropped once it issues something of the item
// (dropPicked).
func (e *Endpoints) PostPartialGoodsIssue(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, in []IssueInput) (Delivery, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Delivery{}, err
	}
	d, err := open(ctx, tx, id, ifMatch)
	if err != nil {
		return Delivery{}, err
	}
	if err := tradeHeld(d); err != nil {
		return Delivery{}, err
	}
	if len(d.PartialIssues) >= maxPartialIssues {
		return Delivery{}, problem.Conflict("shipping.partial_issues_exhausted", fmt.Sprintf("Outbound delivery %s has %d partial goods issues, "+
			"as many as a delivery takes; its goods issue issues the rest.", d.Number, maxPartialIssues))
	}
	r, err := e.entries(ctx, d, in)
	if err != nil {
		return Delivery{}, err
	}
	plan, err := r.partialPlan(d, in)
	if err != nil {
		return Delivery{}, err
	}
	doc, err := e.Stock.IssueForDelivery(ctx, d.Number, plan.items)
	if err != nil {
		return Delivery{}, plan.asRequest(err)
	}
	issued := salesIssue(d, doc)
	for i, q := range plan.quantities(len(d.Items)) {
		issued.Items[i] = sales.IssuedItem{ItemNo: d.Items[i].OrderItemNo, Held: money.PlainQuantity(q), Issued: money.PlainQuantity(q)}
	}
	plan.costs(doc, issued.Items)
	if _, err := e.Shipments.Issue(ctx, holding(issued)); err != nil {
		return Delivery{}, err
	}
	no, err := writePartial(ctx, tx, p, d, doc, issued)
	if err != nil {
		return Delivery{}, err
	}
	if err := plan.writeLines(ctx, tx, d, doc, no); err != nil {
		return Delivery{}, err
	}
	if err := dropPicked(ctx, tx, d, in); err != nil {
		return Delivery{}, err
	}
	after, err := touch(ctx, tx, p, d)
	if err != nil {
		return Delivery{}, err
	}
	return after, e.record(ctx, "shipping.outbound_delivery.partial_goods_issue", after, map[string]any{"goods_issue_no": no,
		"material_document_number": doc.Number, "journal_entry_number": doc.EntryNumber})
}

// quantities are what the plan issues of each of the delivery's n items.
func (p issuePlan) quantities(n int) []*big.Rat {
	out := make([]*big.Rat, n)
	for i := range out {
		out[i] = new(big.Rat)
	}
	for k, s := range p.src {
		out[s.item].Add(out[s.item], money.ParseRat(p.items[k].Quantity))
	}
	return out
}

// writePartial writes the partial goods issue of the material document,
// numbered next within the delivery, with an item per delivery item it
// issued something of, and answers its number.
func writePartial(ctx context.Context, tx pgx.Tx, p reqctx.Principal, d Delivery, doc inventory.Document, in sales.GoodsIssue) (int16, error) {
	var no int16
	if err := tx.QueryRow(ctx, `INSERT INTO shipping.outbound_delivery_partial_issue (tenant_id, outbound_delivery_id, issue_no, goods_issue_date,
			material_document_id, material_document_number, currency, created_by)
		SELECT $1, $2, coalesce(max(issue_no), 0) + 1, $3, $4, $5, $6, $7 FROM shipping.outbound_delivery_partial_issue WHERE outbound_delivery_id = $2
		RETURNING issue_no`, p.TenantID, d.ID, doc.PostingDate.Format(time.DateOnly), doc.ID, doc.Number, doc.Currency, p.ID).Scan(&no); err != nil {
		return 0, fmt.Errorf("shipping: partial goods issue of outbound delivery %s: %w", d.Number, err)
	}
	var items []int32
	var quantities []string
	var costs []money.Minor
	for i, it := range in.Items {
		if money.ParseRat(it.Issued).Sign() == 0 {
			continue
		}
		items, quantities, costs = append(items, d.Items[i].ItemNo), append(quantities, it.Issued), append(costs, it.Cost)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO shipping.outbound_delivery_partial_issue_item (tenant_id, outbound_delivery_id, issue_no, item_no, quantity,
			cost_amount)
		SELECT $1, $2, $3, x.i, x.q, x.c FROM unnest($4::integer[], $5::numeric[], $6::bigint[]) AS x (i, q, c) ORDER BY x.i`,
		p.TenantID, d.ID, no, items, quantities, costs); err != nil {
		return 0, fmt.Errorf("shipping: items of partial goods issue %d of outbound delivery %s: %w", no, d.Number, err)
	}
	return no, nil
}

// ReversePartialGoodsIssue reverses partial goods issue no of a delivery,
// once: the delivery read under its row lock (ADR-0008) at the version
// the caller read, whatever its status but cancelled (409
// shipping.cancelled, S2b7: nothing of it stands issued); an issue it
// does not have is refused (422 shipping.unknown_goods_issue), as is one
// reversed already
// (409 shipping.goods_issue_reversed), as is any once the customer's
// receipt is confirmed (409 shipping.proof_of_delivery_recorded, S2a2).
// Inventory posts the issue's 601's
// reversal, a 602 naming it, as the goods issue's reversal does
// (ReverseForDelivery); sales then reverses the issue's delivery of the
// order under the order's lock and the availability check's locks
// (ReverseIssue: 409 sales.delivery_billed when an item stays billed
// beyond what is delivered), so its quantity is open on the order again.
// The issue names its reversal, the delivery's version moves, and its
// audit record and OutboundDeliveryChanged are written in the request's
// transaction. Locks are taken as the goods issue's reversal takes them.
func (e *Endpoints) ReversePartialGoodsIssue(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, no int32) (Delivery, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Delivery{}, err
	}
	d, err := accessible(ctx, tx, id, true)
	if err != nil {
		return Delivery{}, err
	}
	if err := ifMatch(d.Version); err != nil {
		return Delivery{}, err
	}
	if d.Status == Cancelled { // every partial goods issue of it is reversed (unissued)
		return Delivery{}, cancelled(d)
	}
	if err := proofRecorded(d); err != nil {
		return Delivery{}, err
	}
	pi, err := partialIssue(d, no)
	if err != nil {
		return Delivery{}, err
	}
	// Before inventory's locks, as a return receipt naming the delivery
	// takes it (V433).
	if err := e.Shipments.HoldReturns(ctx, d.ID); err != nil {
		return Delivery{}, err
	}
	doc, err := e.Stock.ReverseForDelivery(ctx, pi.MaterialDocumentID, d.Number)
	if err != nil {
		return Delivery{}, err
	}
	if _, err := e.Shipments.ReverseIssue(ctx, sales.IssueReversal{OrderID: d.OrderID, DeliveryID: d.ID, DeliveryNumber: d.Number, PlantID: d.PlantID,
		IssueDocumentID: pi.MaterialDocumentID, MaterialDocumentID: doc.ID, MaterialDocumentNumber: doc.Number, Date: doc.PostingDate}); err != nil {
		return Delivery{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE shipping.outbound_delivery_partial_issue SET reversal_date = $3, reversal_material_document_id = $4,
			reversal_material_document_number = $5 WHERE outbound_delivery_id = $1 AND issue_no = $2`,
		d.ID, pi.No, doc.PostingDate.Format(time.DateOnly), doc.ID, doc.Number); err != nil {
		return Delivery{}, fmt.Errorf("shipping: reverse partial goods issue %d of outbound delivery %s: %w", pi.No, d.Number, err)
	}
	after, err := touch(ctx, tx, p, d)
	if err != nil {
		return Delivery{}, err
	}
	return after, e.record(ctx, "shipping.outbound_delivery.reverse_partial_goods_issue", after, map[string]any{"goods_issue_no": pi.No,
		"material_document_number": pi.MaterialDocumentNumber, "reversal_material_document_number": doc.Number, "journal_entry_number": doc.EntryNumber})
}

// partialIssue is the delivery's partial goods issue no, refusing one it
// does not have and one reversed already.
func partialIssue(d Delivery, no int32) (PartialIssue, error) {
	if no < 1 || int(no) > len(d.PartialIssues) { // numbered from 1 in order (writePartial)
		return PartialIssue{}, problem.Invalid("shipping.unknown_goods_issue", "goods_issue_no", fmt.Sprintf("Outbound delivery %s has no partial "+
			"goods issue %d.", d.Number, no))
	}
	pi := d.PartialIssues[no-1]
	if pi.Reversal != nil {
		return PartialIssue{}, problem.Conflict("shipping.goods_issue_reversed", fmt.Sprintf("Partial goods issue %d of outbound delivery %s (%s) is "+
			"reversed (%s); it is reversed once.", pi.No, d.Number, pi.MaterialDocumentNumber, pi.Reversal.MaterialDocumentNumber))
	}
	return pi, nil
}
