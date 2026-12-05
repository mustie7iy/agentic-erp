package procurement

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// An award withdrawn (T82j, ADR-0069 As built): the buyer who may award
// withdraws an RFQ's award, with a reason, while what it created can
// still be cancelled by its own cancellation, which runs in the same
// transaction: the award's draft contract (cancelContract), or its
// purchase order (cancelLoaded), which may be cancelled while nothing is
// received, invoiced or in transit against it. A contract released is
// refused: no cancellation of an active contract exists. The RFQ is then
// published again without the award, its quotations recorded again,
// comparable and awardable to the same or another supplier, and a
// requisition it was created from is in sourcing again, as before the
// award. The withdrawn award is kept in the RFQ's history
// (procurement.rfq_award_withdrawal). Nothing is posted: an award commits
// no budget and posts nothing.

// The withdrawal's audit action and RfqChanged's change.
const (
	withdrawAction = "withdraw_award"
	AwardWithdrawn = "award_withdrawn"
)

// WithdrawnAward is an RFQ's award as it stood when it was withdrawn: the
// quotation that had won and its supplier, the document it created (a
// contract or a purchase order, cancelled with the withdrawal) and the
// reason recorded with it, and why, when and by whom it was withdrawn.
// SupplierNumber and SupplierName are filled when the RFQ is shown
// (named), from the suppliers invited.
type WithdrawnAward struct {
	ID                  uuid.UUID  `json:"id"`
	QuotationID         uuid.UUID  `json:"supplier_quotation_id"`
	SupplierID          uuid.UUID  `json:"supplier_id"`
	SupplierNumber      string     `json:"-"`
	SupplierName        string     `json:"-"`
	ContractID          *uuid.UUID `json:"contract_id"`
	ContractNumber      *string    `json:"contract_document_number"`
	PurchaseOrderID     *uuid.UUID `json:"purchase_order_id"`
	PurchaseOrderNumber *string    `json:"purchase_order_document_number"`
	AwardReason         *string    `json:"award_reason"`
	Reason              string     `json:"reason"`
	WithdrawnAt         time.Time  `json:"withdrawn_at"`
	WithdrawnBy         uuid.UUID  `json:"withdrawn_by"`
}

// withdrawnAwards is rfqSelect's column of the RFQ's withdrawn awards, as
// json, in the order they were withdrawn (rfq_award_withdrawal_by_rfq).
const withdrawnAwards = `coalesce((SELECT json_agg(json_build_object('id', w.id, 'supplier_quotation_id', w.supplier_quotation_id,
			'supplier_id', q.supplier_id, 'contract_id', w.contract_id, 'contract_document_number', ct.document_number,
			'purchase_order_id', w.purchase_order_id, 'purchase_order_document_number', po.document_number, 'award_reason', w.award_reason,
			'reason', w.reason, 'withdrawn_at', w.withdrawn_at, 'withdrawn_by', w.withdrawn_by) ORDER BY w.withdrawn_at, w.id)
		 FROM procurement.rfq_award_withdrawal w
		 JOIN procurement.supplier_quotation q ON q.tenant_id = w.tenant_id AND q.id = w.supplier_quotation_id
		 LEFT JOIN procurement.contract ct ON ct.tenant_id = w.tenant_id AND ct.id = w.contract_id
		 LEFT JOIN procurement.purchase_order po ON po.tenant_id = w.tenant_id AND po.id = w.purchase_order_id
		 WHERE w.tenant_id = r.tenant_id AND w.rfq_id = r.id), '[]')`

// awardDocument is the document an award created, read under its row
// lock: a contract or a purchase order.
type awardDocument struct {
	contract *Contract
	order    *PurchaseOrder
}

// lockAwardDocument reads RFQ id, then the document its award created
// under its row lock, then the RFQ under its own: the order the
// cancellation of an award's order takes them in (cancelOrder, then
// unsourced), so a withdrawal and that cancellation run one after the
// other. The RFQ must be awarded at the version the caller read, and
// still at the version read first, so the document locked is its award's.
func lockAwardDocument(ctx context.Context, tx pgx.Tx, id uuid.UUID, ifMatch func(int32) error) (RFQ, awardDocument, error) {
	first, err := getRFQ(ctx, tx, id, false)
	if err != nil {
		return RFQ{}, awardDocument{}, err
	}
	var doc awardDocument
	switch {
	case first.ContractID != nil:
		c, err := getContract(ctx, tx, *first.ContractID, true)
		if err != nil {
			return RFQ{}, awardDocument{}, err
		}
		doc.contract = &c
	case first.PurchaseOrderID != nil:
		o, err := getOrder(ctx, tx, *first.PurchaseOrderID, true)
		if err != nil {
			return RFQ{}, awardDocument{}, err
		}
		doc.order = &o
	}
	r, err := getRFQ(ctx, tx, id, true)
	if err != nil {
		return RFQ{}, awardDocument{}, err
	}
	if err := ifMatch(r.Version); err != nil {
		return RFQ{}, awardDocument{}, err
	}
	if r.Status != RFQAwarded {
		return RFQ{}, awardDocument{}, statusConflict("RFQ", r.Status, "withdraw the award", RFQAwarded)
	}
	// Changed between the two reads (withdrawn and awarded again): answered
	// as a version the caller did not read.
	if err := etag.IfMatch(etag.Format(first.Version))(r.Version); err != nil {
		return RFQ{}, awardDocument{}, err
	}
	return r, doc, nil
}

// cancel cancels the award's document by its own cancellation, leaves a
// contract the buyer already cancelled as it is (contracts/{id}:cancel
// leaves its RFQ awarded, so nothing hangs on the award), or refuses the
// withdrawal naming the document: a contract active, terminated or expired
// (procurement.award_not_withdrawable), an order received, invoiced or in
// transit (cancelLoaded's refusals) or no longer cancellable. Cancelling
// the award's order needs procurement.order.create, as its cancellation
// through the API does (cancelPurchaseOrder); the award's draft contract
// is cancelled under procurement.rfq.award alone, as the award created it
// without procurement.contract.manage.
func (e *Endpoints) cancel(ctx context.Context, tx pgx.Tx, p reqctx.Principal, doc awardDocument) error {
	if c := doc.contract; c != nil {
		if c.Status == Cancelled {
			return nil
		}
		if c.Status != Draft {
			return problem.Conflict("procurement.award_not_withdrawable", fmt.Sprintf(
				"Contract %s, which the award created, is %s: an award is withdrawn only while its contract is a draft, cancelled with it.",
				c.DocumentNumber, c.Status))
		}
		_, err := e.moveContract(ctx, tx, p, *c, cancelContract, "")
		return err
	}
	o := doc.order
	if err := authz.Require(ctx, "procurement.order.create"); err != nil {
		return err
	}
	if !slices.Contains(cancellable, o.Status) {
		return problem.Conflict("procurement.award_not_withdrawable", fmt.Sprintf(
			"Purchase order %s, which the award created, is %s: an award is withdrawn only while its order can be cancelled with it.",
			o.DocumentNumber, o.Status))
	}
	_, err := e.cancelLoaded(ctx, tx, p, *o, nil)
	return err
}

// withdrawAward withdraws RFQ id's award with a reason (T82j): the
// document it created is cancelled, the withdrawal recorded, the RFQ's
// quotations recorded again and the RFQ published again without the
// award, in that order, as the database checks each step against the
// one before (000561); a requisition the RFQ was created from moves from
// ordered back to in sourcing, as before the award. Locks: the document,
// the RFQ, then the requisition (lockAwardDocument).
func (e *Endpoints) withdrawAward(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (RFQ, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return RFQ{}, err
	}
	if err := problem.RequireText("reason", reason); err != nil {
		return RFQ{}, err
	}
	r, doc, err := lockAwardDocument(ctx, tx, id, ifMatch)
	if err != nil {
		return RFQ{}, err
	}
	if err := e.cancel(ctx, tx, p, doc); err != nil {
		return RFQ{}, err
	}
	var quotation, supplier uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id, supplier_id FROM procurement.supplier_quotation WHERE rfq_id = $1 AND status = $2`, id, QuotationAwarded).
		Scan(&quotation, &supplier); err != nil {
		return RFQ{}, fmt.Errorf("procurement: withdraw the award of RFQ %s: read its awarded quotation: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO procurement.rfq_award_withdrawal (tenant_id, id, rfq_id, supplier_quotation_id, contract_id, purchase_order_id,
			award_reason, reason, withdrawn_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		p.TenantID, uuid.Must(uuid.NewV7()), id, quotation, r.ContractID, r.PurchaseOrderID, r.AwardReason, reason, p.ID); err != nil {
		return RFQ{}, fmt.Errorf("procurement: withdraw the award of RFQ %s: record it: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.supplier_quotation SET status = $2, version = version + 1, updated_by = $3
		WHERE rfq_id = $1 AND status IN ($4, $5)`, id, Recorded, p.ID, QuotationAwarded, QuotationNotAwarded); err != nil {
		return RFQ{}, fmt.Errorf("procurement: withdraw the award of RFQ %s: record its quotations again: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.rfq SET status = $2, contract_id = NULL, purchase_order_id = NULL, award_reason = NULL,
			version = version + 1, updated_by = $3 WHERE id = $1 AND status = $4`, id, RFQPublished, p.ID, RFQAwarded); err != nil {
		return RFQ{}, fmt.Errorf("procurement: withdraw the award of RFQ %s: %w", id, err)
	}
	if err := e.resourced(ctx, tx, p, r); err != nil {
		return RFQ{}, err
	}
	detail := map[string]any{"from_status": r.Status, "supplier_quotation_id": quotation, "supplier_id": supplier, "contract_id": r.ContractID,
		"purchase_order_id": r.PurchaseOrderID, "award_reason": r.AwardReason, "reason": reason}
	return e.recorded(ctx, tx, id, withdrawAction, AwardWithdrawn, detail, func(stored RFQ) outbox.Event {
		return withdrawnEvent(stored, r, quotation, supplier, reason)
	})
}

// resourced moves the requisition RFQ r was created from, if any, from
// ordered (by the award's order, now cancelled) back to in sourcing,
// read under its row lock: the RFQ sources it again. Audited as
// procurement.requisition.in_sourcing, without a requisition event, as
// when the RFQ was created from it (T82e): RfqChanged names it. It does
// not check that the requisition is ordered, because it cannot be
// otherwise: an RFQ from a requisition is awarded only to an order naming
// it (rfq_award_of_quotation), whose creation moved it from in sourcing
// to ordered (createOrder), and only that order's cancellation outside a
// withdrawal (unsourced) moves it on, which leaves the RFQ
// order_cancelled, an award lockAwardDocument refuses to withdraw.
func (e *Endpoints) resourced(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r RFQ) error {
	if r.RequisitionID == nil {
		return nil
	}
	req, err := getRequisition(ctx, tx, *r.RequisitionID, true)
	if err != nil {
		return err
	}
	_, err = e.setStatus(ctx, tx, p, req, InSourcing, req.WorkflowRequestID, "", nil)
	return err
}

// withdrawnEvent is RfqAwardWithdrawn: the RFQ published again, the award
// withdrawn (its quotation, supplier and the document cancelled with it,
// as RFQ awarded named them) and the reason.
func withdrawnEvent(stored, awarded RFQ, quotation, supplier uuid.UUID, reason string) outbox.Event {
	payload := map[string]any{"rfq_id": stored.ID, "document_number": stored.DocumentNumber, "legal_entity_id": stored.LegalEntityID,
		"legal_entity_code": stored.CompanyCode, "status": stored.Status, "supplier_quotation_id": quotation, "supplier_id": supplier, "reason": reason}
	if awarded.ContractID != nil {
		payload["contract_id"], payload["contract_document_number"] = *awarded.ContractID, *awarded.ContractNumber
	}
	if awarded.PurchaseOrderID != nil {
		payload["purchase_order_id"], payload["purchase_order_document_number"] = *awarded.PurchaseOrderID, *awarded.PurchaseOrderNumber
	}
	if stored.RequisitionID != nil {
		payload["requisition_id"], payload["requisition_document_number"] = *stored.RequisitionID, *stored.RequisitionNumber
	}
	return event("rfq_award_withdrawn", "rfq", stored.ID, payload)
}
