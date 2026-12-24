package procurement

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A planning run's proposal ordered when a person accepts the replenishment
// agent's order on it (V466, ADR-0072 As built V466): where the tenant's
// purchasing configuration says so (order_accepted_proposals), accepting
// the recommendation creates a draft purchase order of the proposal's
// items from the supplier and source the recommendation names, in the
// deciding transaction, through the order's own path (createOrder: its
// checks, validation rules, number and audit record), and cancels the
// proposal, which the plant's next run closes; the order counts as its
// open receipt instead. The order names no requisition: the proposal is a
// draft nobody approved, and an order within an approved requisition's
// total is released without the release strategy (T47c), which this one
// goes through as any order a buyer creates. It is created by whoever
// accepts, only if they may create orders (procurement.order.create) and
// write (ADR-0036). Whatever the order's path refuses, or a proposal or
// source no longer as the recommendation read it, leaves the proposal as
// it was for a buyer and is audited as the automatic order's refusal, as
// V216's is; the acceptance stands.

// ProposalOrder is the order an accepted recommendation names of a
// planning run's proposal: the requisition, the order's quantity and unit
// (the proposal's, which the agent's check held it to), the supplier and
// one source, a contract's item, a catalog item or an earlier purchase
// order of the material, priced as the source prices it. PlantID is the
// plant the run proposed it for; Lots the day each of the proposal's
// items, a lot, is needed by (S2k3), in their order, none for a proposal
// needed by its own day.
type ProposalOrder struct {
	RequisitionID   uuid.UUID
	Quantity, Unit  string
	SupplierID      uuid.UUID
	ContractID      *uuid.UUID
	ContractItemNo  *int32
	CatalogItemID   *uuid.UUID
	PurchaseOrderID *uuid.UUID
	PlantID         uuid.UUID
	Lots            []time.Time
}

// OrderProposal orders the proposal as in names it, where the
// configuration orders accepted proposals, and returns the order's id: nil
// when it does not, or when the order was refused, which is audited.
func (e *Endpoints) OrderProposal(ctx context.Context, in ProposalOrder) (*uuid.UUID, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return nil, err
	}
	if !doc.Purchasing.OrderAcceptedProposals {
		return nil, nil
	}
	var id uuid.UUID
	ordered, err := e.orderOrRefuse(ctx, tx, "accepted_proposal_order", in.RequisitionID, func() error {
		o, err := e.proposalOrder(ctx, tx, p, in)
		id = o.ID
		return err
	})
	if err != nil || !ordered {
		return nil, err
	}
	return &id, nil
}

// staleRecommendation refuses an order of a proposal or source no longer
// as the accepted recommendation read it.
func staleRecommendation(why string) error {
	return problem.Conflict("procurement.recommendation_stale", "The recommendation no longer fits: "+why+".")
}

// proposalOrder creates the order of the proposal and cancels it.
func (e *Endpoints) proposalOrder(ctx context.Context, tx pgx.Tx, p reqctx.Principal, in ProposalOrder) (PurchaseOrder, error) {
	r, err := getRequisition(ctx, tx, in.RequisitionID, true)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if r.Status != Draft {
		return PurchaseOrder{}, statusConflict("requisition", r.Status, "ordering it as recommended", Draft)
	}
	if err := proposalAsRead(r, in); err != nil {
		return PurchaseOrder{}, err
	}
	today, _, err := e.todayOf(ctx, r.LegalEntityID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	src, err := e.proposalSource(ctx, tx, r, in, today)
	if err != nil {
		return PurchaseOrder{}, err
	}
	no, err := e.proposalItems(ctx, r, in, src, today)
	if err != nil {
		return PurchaseOrder{}, err
	}
	o, err := e.orderAsApprover(ctx, no)
	if err != nil {
		return PurchaseOrder{}, err
	}
	return o, e.cancelProposal(ctx, tx, p, r)
}

// proposalAsRead refuses a proposal changed since the recommendation: its
// items of one material in the order's unit, adding up to its quantity,
// one day for each when the run named its lots' days.
func proposalAsRead(r Requisition, in ProposalOrder) error {
	sum, want := money.ParseRat("0"), money.ParseRat(in.Quantity)
	for _, it := range r.Items {
		if it.MaterialID == nil || *it.MaterialID != *r.Items[0].MaterialID || it.Unit != in.Unit {
			return staleRecommendation("the proposal's items are no longer of one material in " + in.Unit)
		}
		sum.Add(sum, money.ParseRat(it.Quantity))
	}
	switch {
	case len(r.Items) == 0 || sum.Cmp(want) != 0:
		return staleRecommendation(fmt.Sprintf("the proposal is no longer of %s %s", in.Quantity, in.Unit))
	case len(in.Lots) != 0 && len(in.Lots) != len(r.Items):
		return staleRecommendation("the proposal's items are no longer the run's lots")
	}
	return nil
}

// source is what the order takes from the source the recommendation
// names: its currency, contract and contract item, catalog item, and the
// price and tax code of each item.
type source struct {
	currency       string
	contractID     *uuid.UUID
	contractItemNo *int32
	catalogItemID  *uuid.UUID
	price          string
	priceUnit      int32
	taxCode        *string
}

// proposalSource reads the source of the proposal's material from the
// supplier; the contract's validity is createOrder's to check
// (contractUsable).
func (e *Endpoints) proposalSource(ctx context.Context, tx pgx.Tx, r Requisition, in ProposalOrder, today time.Time) (source, error) {
	material := *r.Items[0].MaterialID
	switch {
	case in.ContractID != nil && in.ContractItemNo != nil:
		return contractSource(ctx, tx, in, material)
	case in.CatalogItemID != nil:
		return e.catalogSource(ctx, tx, r, in, today)
	case in.PurchaseOrderID != nil:
		return orderSource(ctx, tx, r, in)
	}
	return source{}, staleRecommendation("it names no source")
}

// contractSource is the contract's item of the material in the order's
// unit, from the supplier.
func contractSource(ctx context.Context, tx pgx.Tx, in ProposalOrder, material uuid.UUID) (source, error) {
	c, err := getContract(ctx, tx, *in.ContractID, false)
	if err != nil {
		return source{}, err
	}
	for _, it := range c.Items {
		if it.No == *in.ContractItemNo && c.SupplierID == in.SupplierID && it.MaterialID != nil && *it.MaterialID == material && it.Unit == in.Unit {
			return source{currency: c.Currency, contractID: &c.ID, contractItemNo: &it.No, price: it.UnitPrice.Plain(c.Exponent),
				priceUnit: it.PriceUnit, taxCode: it.TaxCode}, nil
		}
	}
	return source{}, staleRecommendation("the contract has no such item of the material from the supplier")
}

// catalogSource is the catalog item of the material from the supplier, as
// a requisition takes one (usableCatalogItem: the proposal's company, active,
// in its currency), at its price on the company's day, on the contract item
// that prices it if one does.
func (e *Endpoints) catalogSource(ctx context.Context, tx pgx.Tx, r Requisition, in ProposalOrder, today time.Time) (source, error) {
	c, err := e.usableCatalogItem(ctx, tx, *in.CatalogItemID, r.LegalEntityID, r.Currency, today, "catalog_item_id")
	if err != nil {
		return source{}, err
	}
	if c.SupplierID != in.SupplierID || c.MaterialID == nil || *c.MaterialID != *r.Items[0].MaterialID || c.Unit != in.Unit {
		return source{}, staleRecommendation("the catalog item is not of the material from the supplier")
	}
	return source{currency: c.Currency, contractID: c.ContractID, contractItemNo: c.ContractItemNo, catalogItemID: &c.ID,
		price: c.UnitPrice.Plain(c.Exponent), priceUnit: c.PriceUnit}, nil
}

// orderSource is the earlier purchase order's first live item of the
// material in the order's unit, of the proposal's company and from the
// supplier, not cancelled, at its price.
func orderSource(ctx context.Context, tx pgx.Tx, r Requisition, in ProposalOrder) (source, error) {
	o, err := getOrder(ctx, tx, *in.PurchaseOrderID, false)
	if err != nil {
		return source{}, err
	}
	if o.LegalEntityID != r.LegalEntityID || o.Status == Cancelled {
		return source{}, staleRecommendation("the purchase order is cancelled or another company's")
	}
	for _, it := range o.Items {
		if o.SupplierID == in.SupplierID && it.MaterialID != nil && *it.MaterialID == *r.Items[0].MaterialID && it.Unit == in.Unit {
			return source{currency: o.Currency, price: it.UnitPrice.Plain(o.Exponent), priceUnit: it.PriceUnit, taxCode: it.TaxCode}, nil
		}
	}
	return source{}, staleRecommendation("the purchase order has no item of the material from the supplier")
}

// proposalItems is the order: of the proposal's company, from the
// supplier in the source's currency, dated the company's date today, each
// item the proposal's item (material, description, quantity, unit,
// account) at the source's price, delivered by its lot's day (else the
// proposal's) at the run's plant into the first storage location the
// material is kept at there.
func (e *Endpoints) proposalItems(ctx context.Context, r Requisition, in ProposalOrder, src source, today time.Time) (NewOrder, error) {
	material := *r.Items[0].MaterialID
	ms, err := e.Materials.Materials(ctx, []uuid.UUID{material})
	if err != nil {
		return NewOrder{}, fmt.Errorf("procurement: material %s of requisition %s: %w", material, r.ID, err)
	}
	var location *uuid.UUID
	for _, p := range ms[material].Plants {
		if p.PlantID == in.PlantID && len(p.StorageLocations) > 0 {
			location = &p.StorageLocations[0]
		}
	}
	items := make([]ItemInput, len(r.Items))
	for i, it := range r.Items {
		day := r.NeededBy
		if len(in.Lots) > 0 {
			day = &in.Lots[i]
		}
		items[i] = ItemInput{MaterialID: &material, Description: it.Description, Quantity: it.Quantity, Unit: it.Unit, Price: src.price,
			Currency: src.currency, PriceUnit: src.priceUnit, AccountID: it.AccountID, TaxCode: cmp.Or(src.taxCode, it.TaxCode),
			ContractItemNo: src.contractItemNo, CatalogItemID: src.catalogItemID, DeliveryDate: day, PlantID: &in.PlantID, StorageLocationID: location}
	}
	return NewOrder{LegalEntityID: r.LegalEntityID, SupplierID: in.SupplierID, Currency: src.currency, OrderDate: today, ContractID: src.contractID,
		Items: items}, nil
}
