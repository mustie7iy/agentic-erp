package agents

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// HeldInvoices finds a supplier invoice by its id, whatever the caller's
// company access, which the run applies (the payables context's, wired by
// the composition root).
type HeldInvoices interface {
	Invoice(ctx context.Context, id uuid.UUID) (inv HeldInvoiceState, found bool, err error)
}

// HeldInvoiceState is what a run asks of a supplier invoice: its company
// and whether it is on hold.
type HeldInvoiceState struct {
	Company uuid.UUID
	OnHold  bool
}

// heldInvoices refuses a parameter naming a supplier invoice (HeldInvoice)
// the agent has nothing to look into on: one of no company access allows,
// told as one that does not exist so that ids cannot be probed; one that
// is not on hold; one an agent's recommendation is still open on (422
// agents.invalid_parameters, the field error's code saying which); whom
// says whose access it is.
func (e *Endpoints) heldInvoices(ctx context.Context, tx pgx.Tx, a Askable, params map[string]string, access authz.Access, whom string) error {
	for _, p := range a.Params {
		v, given := params[p.Name]
		if p.Kind != HeldInvoice || !given {
			continue
		}
		id, _ := uuid.Parse(v) // check held the value to an id; the zero id a failure gives names no invoice
		refuse := func(code, detail, message string) error {
			return problem.Unprocessable("agents.invalid_parameters", detail, problem.FieldError{Field: "parameters." + p.Name, Code: code, Message: message})
		}
		inv, found, err := e.HeldInvoices.Invoice(ctx, id)
		switch {
		case err != nil:
			return fmt.Errorf("agents: supplier invoice %s of a run of %s: %w", id, a.Name, err)
		case !found || !access.Allows(inv.Company):
			return refuse("unknown", "Agent "+a.Name+" is asked for a supplier invoice that is not one of a company "+whom+".",
				"the id of a supplier invoice of a company "+whom)
		case !inv.OnHold:
			return refuse("not_on_hold", "The supplier invoice is not on hold, so the agent has nothing to look into.", "a supplier invoice on hold")
		}
		var open bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agents.recommendation WHERE object_type = 'supplier_invoice' AND object_id = $1
			AND outcome IS NULL)`, id).Scan(&open); err != nil {
			return fmt.Errorf("agents: open recommendations on supplier invoice %s: %w", id, err)
		}
		if open {
			return refuse("recommendation_open", "An agent's recommendation on the supplier invoice is still open; decide it before asking again.",
				"a supplier invoice without an open recommendation")
		}
	}
	return nil
}
