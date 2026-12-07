package inventory

import (
	"context"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// movable refuses a posting with a line of a material whose status at the
// line's plant, in force on the posting's day, refuses goods movements
// (422 inventory.material_blocked_at_plant naming the material, the plant
// and the status; ADR-0082 As built V330; SAP's MARC-MMSTA with
// T141-DBEST). Every goods movement is written by write or by lock
// (writeOrder), which ask movable first, so the decision is made here
// once for every entry point: a person's movement (Post), a purchase
// order's goods receipt and return, a delivery's goods issue, a stock
// transport order's issue and receipt, an intercompany 643, a customer's
// return and an SAP migration's initial entry. A reversal and a count's
// differences are posted whatever the status, as stock must stay
// correctable (decided by default). The configuration is read only for a line whose
// material has a status at its plant (materials.Blocking). The status is
// read without a lock, as a new document reads it (As built S1a5): a
// movement committing beside the status's approval is one made just
// before it.
func (e *Endpoints) movable(ctx context.Context, in posting, r refs) error {
	if in.reversalOf != nil || in.mt().count {
		return nil
	}
	day := func(context.Context) (time.Time, error) { return in.day, nil }
	for _, l := range in.lines {
		m := r.materials[l.MaterialID]
		s, blocked, err := materials.Blocking(ctx, e.Settings, m, l.PlantID, config.FunctionGoodsMovements, day)
		if err != nil {
			return err
		}
		if blocked {
			return problem.Unprocessable("inventory.material_blocked_at_plant", m.BlockedAt(s, "plant "+r.units[l.PlantID].Code, "its goods movements",
				"a reversal and a count's differences are still posted"))
		}
	}
	return nil
}
