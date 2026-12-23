package mrp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// ProposedFor is what a run recorded of a requisition it proposed: the
// plant it planned, and the day each of its lots is needed by, in the
// requisition's items' order, for a line sized by period (S2k3; none for
// another, whose lots are all needed by the requisition's day).
type ProposedFor struct {
	PlantID uuid.UUID
	Lots    []time.Time
}

// Proposed is what the run that proposed the requisition recorded of it
// (V466: an accepted order of it is ordered there), false for a
// requisition no run proposed. It reads the run's records, which never
// change once written (proposal_moves, run_line_immutable). Company access
// is not applied: the caller orders the requisition, which applies it.
func (Plans) Proposed(ctx context.Context, requisition uuid.UUID) (ProposedFor, bool, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return ProposedFor{}, false, err
	}
	var out ProposedFor
	err = tx.QueryRow(ctx, `SELECT p.plant_id, array(SELECT l.needed_by FROM mrp.run_line_lot l
			WHERE l.tenant_id = p.tenant_id AND l.run_id = p.run_id AND l.material_id = p.material_id ORDER BY l.lot_no)
		FROM mrp.proposal p WHERE p.requisition_id = $1`, requisition).Scan(&out.PlantID, &out.Lots)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProposedFor{}, false, nil
	}
	if err != nil {
		return ProposedFor{}, false, fmt.Errorf("mrp: the proposal of requisition %s: %w", requisition, err)
	}
	return out, true, nil
}
