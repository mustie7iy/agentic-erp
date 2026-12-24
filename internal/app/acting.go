package app

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/agents"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/mrp"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/procurement"
	"github.com/mustie7iy/agentic-erp/internal/replenishmentagent"
)

// recommendationActs does what accepting a recommendation makes
// (agents.Acting; V466, ADR-0072 As built V466): the replenishment agent's
// order on a planning run's proposal, read back from its first line, is
// ordered at the plant the run planned, by each lot's day, where the
// purchasing configuration orders accepted proposals
// (procurement.Endpoints.OrderProposal). Only an agent of the
// replenishment agent's type is trusted for it: any agent session may
// record a recommendation, and only that agent's own run checks an order
// against what the run read (replenishmentagent's check). Any other
// recommendation's acceptance makes nothing.
type recommendationActs struct{ procurement *procurement.Endpoints }

// Acting is what accepting a recommendation makes, as the API wires the
// agents context.
func Acting(cfg Config) agents.Acting { return recommendationActs{procurement: Procurement(cfg)} }

// orderedObject is the type an accepted recommendation names the purchase
// order it made by.
const orderedObject = "purchase_order"

func (a recommendationActs) Accepted(ctx context.Context, r agents.Recommendation) (*agents.Acted, error) {
	if r.ObjectType != replenishmentagent.RequisitionObject || r.Kind != replenishmentagent.Order {
		return nil, nil
	}
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	if kind, err := identity.AgentKind(ctx, tx, r.AgentID); err != nil || kind != replenishmentagent.Type {
		return nil, err
	}
	o, ok := replenishmentagent.OrderOf(r.Content)
	if !ok {
		return nil, nil
	}
	p, ok, err := mrp.Plans{}.Proposed(ctx, r.ObjectID)
	if err != nil || !ok {
		return nil, err
	}
	id, err := a.procurement.OrderProposal(ctx, procurement.ProposalOrder{RequisitionID: r.ObjectID, Quantity: o.Quantity, Unit: o.Unit,
		SupplierID: o.SupplierID, ContractID: o.ContractID, ContractItemNo: o.ContractItemNo, CatalogItemID: o.CatalogItemID,
		PurchaseOrderID: o.PurchaseOrderID, PlantID: p.PlantID, Lots: p.Lots})
	if err != nil || id == nil {
		return nil, err
	}
	return &agents.Acted{ObjectType: orderedObject, ObjectID: *id}, nil
}
