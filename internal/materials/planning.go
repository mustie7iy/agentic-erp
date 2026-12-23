package materials

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
)

// A material's planning data at its plants, on its read (ADR-0084 As
// built V311; SAP MARC's MRP view): the mrp context keeps them, changed
// by a planner without a master data approval (ADR-0084 §4), and a
// material's plants show them, so a reader sees how each plant plans the
// material without a second read per plant. mrp is a leaf that reads
// materials (ADR-0084 §1), so materials reads it through the Planning
// port the composition root wires, never an import.

// planReadPermission reads planning data (ADR-0084 §5): a material's
// plants show theirs only to a caller who may use it, as an expansion
// never crosses permissions (04 §4.4).
const planReadPermission = "mrp.plan.read"

// PlantPlanning is a material's planning data at a plant as its read
// shows it: the plan's id and version, its MRP type, its reorder point in
// the base unit (a plain decimal), its lot sizing procedure and its
// replenishment lead time in days (nil for none).
type PlantPlanning struct {
	PlanID, PlantID       uuid.UUID
	MRPType, ReorderPoint string
	LotSize               string
	LeadTimeDays          *int32
	Version               int32
}

// Planning reads materials' planning data at their plants, by material,
// in the request's transaction (the mrp context's published read).
type Planning interface {
	PlantPlans(ctx context.Context, materials []uuid.UUID) (map[uuid.UUID][]PlantPlanning, error)
}

// plantPlans reads the planning data of the materials at their plants,
// by material and plant, for a caller who may read planning data; none
// for another, whose materials' plants show none.
func (e *Endpoints) plantPlans(ctx context.Context, ms []Material) (map[uuid.UUID]map[uuid.UUID]PlantPlanning, error) {
	may, err := authz.MayUse(ctx, planReadPermission)
	if err != nil {
		return nil, fmt.Errorf("materials: may the caller read planning data: %w", err)
	}
	out := map[uuid.UUID]map[uuid.UUID]PlantPlanning{}
	if !may {
		return out, nil
	}
	ids := make([]uuid.UUID, len(ms))
	for i, m := range ms {
		ids[i] = m.ID
	}
	plans, err := e.Planning.PlantPlans(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("materials: planning data of %d materials: %w", len(ids), err)
	}
	for material, ps := range plans {
		out[material] = make(map[uuid.UUID]PlantPlanning, len(ps))
		for _, p := range ps {
			out[material][p.PlantID] = p
		}
	}
	return out, nil
}

// planningAPI is a plant's planning data as the material's read shows it,
// absent when it has none.
func planningAPI(p PlantPlanning, ok bool, baseUnit string) gen.OptMaterialPlantPlanning {
	if !ok {
		return gen.OptMaterialPlantPlanning{}
	}
	return gen.NewOptMaterialPlantPlanning(gen.MaterialPlantPlanning{MaterialPlanID: p.PlanID, MrpType: p.MRPType,
		ReorderPoint: gen.Quantity{Value: p.ReorderPoint, Unit: baseUnit}, LotSize: p.LotSize, ReplenishmentLeadTimeDays: apitypes.OptInt32(p.LeadTimeDays),
		Version: p.Version})
}
