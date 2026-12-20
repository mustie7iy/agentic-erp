package procurement

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// A requisition of catalog items under a contract ordered at once (V216,
// ADR-0071 §7): when the tenant's purchasing configuration says so
// (order_catalog_requisitions), a requisition approved whose every item
// is a catalog item priced by the requisition's contract becomes a draft
// purchase order against that contract in the approving transaction,
// through the order's own path (createOrder: its checks, validation
// rules, number, audit record, and the requisition moved to ordered).
// The order is created by whoever's action approved the requisition, the
// requester submitting one that needs no approval or the approver's
// decision, and only if they may create orders (procurement.order.create)
// and write (ADR-0036): the configuration saves the buyer a step, it
// grants nobody an order. Whatever the order's path refuses (that
// permission, the company, the supplier, the contract, a rule) leaves the
// requisition approved for a buyer, as before, and is audited as the
// automatic order's refusal; the approval stands.

// orderedFromCatalog orders requisition r, just approved, when the
// configuration and its items allow it, and returns it as it then is.
func (e *Endpoints) orderedFromCatalog(ctx context.Context, tx pgx.Tx, r Requisition) (Requisition, error) {
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return Requisition{}, err
	}
	if !doc.Purchasing.OrderCatalogRequisitions {
		return r, nil
	}
	in, ok, err := e.catalogOrder(ctx, tx, r)
	if err != nil || !ok {
		return r, err
	}
	if _, err := tx.Exec(ctx, `SAVEPOINT catalog_requisition_order`); err != nil {
		return Requisition{}, fmt.Errorf("procurement: savepoint before ordering requisition %s: %w", r.ID, err)
	}
	mark := audit.Mark(ctx)
	_, err = e.orderAsApprover(ctx, in)
	var why *problem.Problem
	switch {
	case err == nil:
		if _, err := tx.Exec(ctx, `RELEASE SAVEPOINT catalog_requisition_order`); err != nil {
			return Requisition{}, fmt.Errorf("procurement: release the order of requisition %s: %w", r.ID, err)
		}
		return getRequisition(ctx, tx, r.ID, false)
	case !errors.As(err, &why) || why.Status >= 500 || why.RetryAfter > 0:
		return Requisition{}, err
	}
	if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT catalog_requisition_order`); err != nil {
		return Requisition{}, fmt.Errorf("procurement: roll back the order of requisition %s: %w", r.ID, err)
	}
	audit.DiscardFrom(ctx, mark)
	return r, orderRefused(ctx, r, why)
}

// orderAsApprover creates the order as whoever approved, under their
// permission to create orders.
func (e *Endpoints) orderAsApprover(ctx context.Context, in NewOrder) (PurchaseOrder, error) {
	if err := authz.Require(ctx, "procurement.order.create"); err != nil {
		return PurchaseOrder{}, err
	}
	return e.createOrder(ctx, in)
}

// orderRefused audits why requisition r was not ordered at once, as
// audit.RefuseProblem records a refusal (whatever its status here: the
// approval stands), marked automatic.
func orderRefused(ctx context.Context, r Requisition, why *problem.Problem) error {
	detail := audit.ProblemDetail(why)
	detail["status"], detail["automatic"] = why.Status, true
	// audit.Refuse fails only outside a request's unit of work (ErrNoBuffer), as RefuseProblem's callers return it.
	return audit.Refuse(ctx, audit.Entry{Action: "procurement.requisition.order", ObjectType: "procurement.requisition", ObjectID: r.ID,
		Outcome: "refused", Detail: detail})
}

// catalogOrder is the purchase order requisition r becomes, and whether
// it becomes one: it names its contract, and every item names a catalog
// item priced by an item of that contract. The order is of the
// requisition's company, supplier, currency and contract, dated the
// company's date today, each item the requisition item's (material,
// description, quantity, account, account assignment, cost center, tax
// code) at its price, on the contract item its catalog item names, which
// createOrder prices it by as any order on a contract.
func (e *Endpoints) catalogOrder(ctx context.Context, tx pgx.Tx, r Requisition) (NewOrder, bool, error) {
	if r.ContractID == nil || r.SupplierID == nil || len(r.Items) == 0 {
		return NewOrder{}, false, nil
	}
	items := make([]ItemInput, len(r.Items))
	for i, it := range r.Items {
		if it.CatalogItemID == nil {
			return NewOrder{}, false, nil
		}
		c, err := e.getCatalogItem(ctx, tx, *it.CatalogItemID, false)
		if err != nil {
			return NewOrder{}, false, err
		}
		if c.ContractID == nil || *c.ContractID != *r.ContractID || c.ContractItemNo == nil {
			return NewOrder{}, false, nil
		}
		assignment := it.assignment()
		items[i] = ItemInput{MaterialID: it.MaterialID, Description: it.Description, Quantity: it.Quantity, Unit: it.Unit,
			Price: it.UnitPrice.Plain(r.Exponent), Currency: r.Currency, PriceUnit: it.PriceUnit, AccountID: it.AccountID, TaxCode: it.TaxCode,
			ContractItemNo: c.ContractItemNo, AccountAssignment: &assignment, CostCenterID: it.CostCenterID, CatalogItemID: it.CatalogItemID}
	}
	today, _, err := e.todayOf(ctx, r.LegalEntityID)
	if err != nil {
		return NewOrder{}, false, err
	}
	return NewOrder{LegalEntityID: r.LegalEntityID, SupplierID: *r.SupplierID, Currency: r.Currency, OrderDate: today, ContractID: r.ContractID,
		RequisitionID: &r.ID, Items: items}, true, nil
}
