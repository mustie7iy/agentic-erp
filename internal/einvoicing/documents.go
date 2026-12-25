package einvoicing

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Documents answers another context about the e-invoices of customer
// documents, in the request's transaction (ADR-0061 As built V307b).
type Documents struct{}

// Rendered tells whether a valid e-invoice was rendered for the customer
// document: a tax invoice or tax credit note kept, final, which the
// company may give the customer or send (E2, E3). Sales reads it to tell
// a tax credit note that was issued, which is never reversed (V307b).
func (Documents) Rendered(ctx context.Context, customerInvoice uuid.UUID) (bool, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return false, err
	}
	var rendered bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM einvoicing.outgoing_einvoice WHERE customer_invoice_id = $1 AND status = $2)`,
		customerInvoice, StatusValid).Scan(&rendered); err != nil {
		return false, fmt.Errorf("einvoicing: is customer document %s rendered: %w", customerInvoice, err)
	}
	return rendered, nil
}
