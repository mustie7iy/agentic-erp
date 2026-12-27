package web

import (
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Rescheduling on the planning screens (V462; ADR-0084 As built V462):
// a run's proposals to bring an open receipt forward or to push it out,
// shown on the run's page as the API gives them (getMrpRun, no further
// read), with the push-out tolerance each line was planned with. The
// proposals inform only: the page offers no change of an order.

// The open enumerations of a proposal the catalog names: what is
// proposed, the document the receipt is of, and the requirement that
// sets the proposed day.
var (
	mrpReschedActions = map[string]i18n.Key{"bring_forward": i18n.MrpReschedForward, "push_out": i18n.MrpReschedOut}
	mrpReceiptKinds   = map[string]i18n.Key{"purchase_order": i18n.MrpReschedOrder, "requisition": i18n.MrpLineRequisition}
	mrpRequirements   = map[string]i18n.Key{"sales_order": i18n.MrpNeedSales, "intercompany_order": i18n.MrpNeedIntercompany,
		"stock_transport_order": i18n.MrpNeedTransport, "sop_plan": i18n.MrpNeedSop, "stock": i18n.MrpNeedStock}
)

// mrpReschedules are the run's rescheduling proposals as its page shows
// them, in the API's order: by line, and in a line as the run counted
// the receipts. A purchase order or a requisition is linked for a person
// who may read it; a document of a kind the workspace does not know is
// named and not linked.
func mrpReschedules(m me, lines []gen.MrpRunLine) []ui.MrpReschedule {
	paths := map[string]func(uuid.UUID) string{}
	if m.may(permReadOrders) {
		paths["purchase_order"] = func(id uuid.UUID) string { return ui.PurchaseOrderPath(id.String()) }
	}
	if m.may(permReadRequisitions) {
		paths["requisition"] = requisitionPath
	}
	var out []ui.MrpReschedule
	for _, l := range lines {
		for _, x := range l.Rescheduling {
			row := ui.MrpReschedule{Material: l.MaterialNumber, Action: labelOf(mrpReschedActions, x.Action), Kind: labelOf(mrpReceiptKinds, x.ReceiptKind),
				Number: x.DocumentNumber, Item: optionalInt32(x.ItemNo), Open: mrpQuantity(x.Quantity), Present: x.PresentDate, Proposed: x.ProposedDate,
				Requirement: labelOf(mrpRequirements, x.RequirementKind)}
			if path := paths[x.ReceiptKind]; path != nil {
				row.Path = path(x.DocumentID)
			}
			out = append(out, row)
		}
	}
	return out
}
