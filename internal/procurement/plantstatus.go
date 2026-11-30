package procurement

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// plantStatus refuses a new stock item whose material has a status at
// its plant that refuses purchasing on the company's day today (422
// procurement.material_blocked_at_plant naming the item's plant_id;
// ADR-0082 As built S1a5, SAP's plant-specific material status, from
// memory). Only a new item is judged: an item a released order keeps,
// its receipts and its returns go on, so what was ordered before the
// status still arrives.
func (e *Endpoints) plantStatus(ctx context.Context, h orderHeader, field string, m materials.Material, plant uuid.UUID) error {
	s, blocked, err := materials.Blocking(ctx, e.Settings, m, plant, config.FunctionPurchasing, func(ctx context.Context) (time.Time, error) {
		day, _, err := e.today(ctx, h.le.Code)
		return day, err
	})
	switch {
	case err != nil:
		return fmt.Errorf("procurement: status of material %s at plant %s: %w", m.Number, plant, err)
	case blocked:
		return problem.Invalid("procurement.material_blocked_at_plant", field+".plant_id", m.BlockedText(s, "a new purchase order item"))
	}
	return nil
}
