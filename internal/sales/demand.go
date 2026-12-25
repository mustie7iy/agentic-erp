package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// DueRequirement is what a plant's confirmed sales orders due on a day
// ordered of a material in one unit and have not delivered: the demand a
// planning run counts (S2k; ADR-0084 §2) and S&OP's review buckets
// (S2n), as a plain decimal in that unit.
type DueRequirement struct {
	MaterialID uuid.UUID
	Unit       string
	Due        time.Time
	Quantity   string
}

// PlantRequirementsDue is the open demand of the confirmed orders that
// name the plant ($1) for the materials ($2), by the day each item is
// due, the day its customer asked for (the item's own, V253, else the
// order's), else the order's date, by material, unit
// and day in that order: each standing item's ordered quantity less what
// is delivered of it, an item delivered in full counting nothing. It is
// the ordered quantity, not the confirmed one (S2j), so that a planning
// run procures what the availability check could not confirm (SAP's
// sales requirements, from memory); a run sizes period lots by the days
// (ADR-0084 As built, period lot sizes), S&OP's review buckets them by
// month (S2n), as S2m's agent buckets them by week. An item confirmed in
// part on a later date than asked for (S2j3) is due in its two schedule
// lines: that part on its own day, the rest on the item's, what is
// delivered taken from the earlier line first (sales.OrderItem.later
// decides the part, as here). Draft and cancelled orders and removed
// items demand nothing; an order that names no plant is no plant's
// demand. It reads the orders as they are, locking nothing: a run counts
// what was confirmed when it read. Company access is not applied: the
// caller reads a plant of a company it may act in.
func (Orders) PlantRequirementsDue(ctx context.Context, plant uuid.UUID, materials []uuid.UUID) ([]DueRequirement, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT i.material_id, i.uom_code, l.due, trim_scale(sum(l.q))::text
		FROM sales.sales_order_item i JOIN sales.sales_order o ON o.tenant_id = i.tenant_id AND o.id = i.sales_order_id
			CROSS JOIN LATERAL (SELECT coalesce(i.requested_delivery_date, o.requested_delivery_date) AS day) r
			CROSS JOIN LATERAL (SELECT CASE WHEN i.lead_time_later AND (r.day IS NULL OR i.lead_time_date > r.day)
				THEN i.lead_time_quantity ELSE 0 END AS later) p
			CROSS JOIN LATERAL (VALUES (coalesce(r.day, o.order_date), greatest(i.quantity - p.later - i.delivered_quantity, 0)),
				(i.lead_time_date, least(p.later, i.quantity - i.delivered_quantity))) AS l(due, q)
		WHERE o.plant_id = $1 AND o.status = 'confirmed' AND i.material_id = ANY($2) AND i.removed_in_change IS NULL
			AND i.quantity > i.delivered_quantity AND l.q > 0
		GROUP BY i.material_id, i.uom_code, l.due ORDER BY i.material_id, i.uom_code, l.due`, plant, materials)
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[DueRequirement])
	if err != nil {
		return nil, fmt.Errorf("sales: requirements due of %d materials at plant %s: %w", len(materials), plant, err)
	}
	return out, nil
}
