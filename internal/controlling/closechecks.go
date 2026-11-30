package controlling

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// CloseChecks is controlling's published port for a financial close's
// settlement check (ADR-0058 §2, §6, ADR-0064 As built T60p), run in the
// request's transaction under row-level security.
type CloseChecks struct{}

// UnsettledOrder is an internal order a close's settlement check names:
// its code and name, and what it holds up to the period, the total of its
// accounts' balances in local currency, debit positive.
type UnsettledOrder struct {
	ID         uuid.UUID
	Code, Name string
	Amount     money.Minor
}

// Unsettled is how many of a company's orders hold costs unsettled up to
// a period, and the first of them by code.
type Unsettled struct {
	Count  int
	Orders []UnsettledOrder
}

// Unsettled reads the legal entity's released internal orders that hold a
// balance on an account up to the fiscal year and period in the leading
// ledger, through a settlement run's own selection (runSelection), and
// names the first limit of them by code. A settlement up to the period,
// single or a run's, leaves its order nothing there, and its reversal
// gives it back. An order settled up to a later period by a settlement in
// force is left out: that settlement moved what it held up to this period
// too, and one of this period is refused (notBeforeLastSettlement). A
// legal entity the caller may not act in is an error, not "nothing
// unsettled": a check must not pass on what it could not read.
func (CloseChecks) Unsettled(ctx context.Context, legalEntity uuid.UUID, fiscalYear, period int16, limit int) (Unsettled, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Unsettled{}, fmt.Errorf("controlling: unsettled orders of %s: %w", legalEntity, err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return Unsettled{}, fmt.Errorf("controlling: unsettled orders of %s: %w", legalEntity, err)
	}
	if !access.Allows(legalEntity) {
		return Unsettled{}, fmt.Errorf("controlling: unsettled orders of %s: not a company the caller may act in", legalEntity)
	}
	cs, err := runSelection(ctx, tx, ledger.AssignmentBalances{}, legalEntity, ledger.PeriodKey{FiscalYear: fiscalYear, Period: period}, nil, true)
	if err != nil {
		return Unsettled{}, fmt.Errorf("controlling: unsettled orders of %s: %w", legalEntity, err)
	}
	out := Unsettled{Count: len(cs)}
	for _, c := range cs[:min(len(cs), max(limit, 0))] {
		out.Orders = append(out.Orders, UnsettledOrder{ID: c.order.ID, Code: c.order.Code, Name: c.order.Name, Amount: c.unsettled.Amount})
	}
	return out, nil
}
