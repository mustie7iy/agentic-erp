package mrp

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// PlantPlans are the materials' planning data at their plants, by
// material (ADR-0084 As built V311): what the materials context shows on
// a material's plants. Company access is not applied: the material's read
// shows the plants of the companies its caller may act in alone. The plans
// are read without a lock, as any read of them is.
func (Plans) PlantPlans(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]materials.PlantPlanning, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	type plan struct {
		Material uuid.UUID
		materials.PlantPlanning
	}
	rows, _ := tx.Query(ctx, `SELECT material_id, id, plant_id, mrp_type, trim_scale(reorder_point)::text, lot_size, replenishment_lead_time_days,
			version
		FROM mrp.material_plan WHERE material_id = ANY($1)`, ids)
	plans, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (plan, error) {
		var p plan
		err := r.Scan(&p.Material, &p.PlanID, &p.PlantID, &p.MRPType, &p.ReorderPoint, &p.LotSize, &p.LeadTimeDays, &p.Version)
		return p, errs.Wrapf(err, "scan a material plan")
	})
	if err != nil {
		return nil, fmt.Errorf("mrp: planning data of %d materials: %w", len(ids), err)
	}
	out := map[uuid.UUID][]materials.PlantPlanning{}
	for _, p := range plans {
		out[p.Material] = append(out[p.Material], p.PlantPlanning)
	}
	return out, nil
}
