package closing

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// The settlement check (ADR-0064 As built T60p, ADR-0058 §6): a close task
// of kind check naming internal_orders_settled passes when none of the
// company's internal orders holds costs unsettled up to the close's
// period, as controlling's settlement run of that period would select
// them; it names the first of those that do, with what each holds. A
// settlement up to the period, single or by a run, satisfies it, and its
// reversal opens it again. It blocks the sign-off as every check does: the
// sign-off runs it again and refuses while it fails.

// foundOrder is an internal order an internal_orders_settled check found
// holding costs unsettled up to the period, with what it held then as a
// decimal in the local currency's digits.
type foundOrder struct {
	ID        uuid.UUID `json:"internal_order_id"`
	Code      string    `json:"internal_order_code"`
	Name      string    `json:"internal_order_name"`
	Unsettled string    `json:"unsettled"`
	Currency  string    `json:"currency"`
}

// ordersSettled passes when no internal order of the close's company holds
// costs unsettled up to its fiscal year and period, and names the first of
// those that do by code.
func (e *Endpoints) ordersSettled(ctx context.Context, tx pgx.Tx, t task) (bool, found, error) {
	n, orders, err := e.Settlement.Unsettled(ctx, t.LegalEntityID, t.FiscalYear, t.FiscalPeriod, maxNamed)
	if err != nil {
		return false, found{}, fmt.Errorf("closing: unsettled internal orders of %s: %w", t.LegalEntityID, err)
	}
	f := found{Settlement: true, OrdersCount: n, Orders: make([]foundOrder, len(orders))}
	if len(orders) > 0 {
		co, err := e.company(ctx, t.LegalEntityID)
		if err != nil {
			return false, found{}, err
		}
		exp, err := currency.Exponent(ctx, tx, co.LocalCurrency, nil)
		if err != nil {
			return false, found{}, fmt.Errorf("closing: digits of %s: %w", co.LocalCurrency, err)
		}
		for i, o := range orders {
			f.Orders[i] = foundOrder{ID: o.ID, Code: o.Code, Name: o.Name, Unsettled: o.Amount.Plain(exp), Currency: co.LocalCurrency}
		}
	}
	upTo := fmt.Sprintf("%d/%d", t.FiscalYear, t.FiscalPeriod)
	switch n {
	case 0:
		f.Summary = "No internal order holds costs unsettled up to " + upTo + "."
	case 1:
		f.Summary = "1 internal order holds costs unsettled up to " + upTo + "; settle it first."
	default:
		f.Summary = fmt.Sprintf("%d internal orders hold costs unsettled up to %s; settle them first.", n, upTo)
	}
	return n == 0, f, nil
}

// ordersToAPI shows what an internal_orders_settled check found: how many
// orders, and the first of them.
func (f *found) ordersToAPI(out *gen.CloseCheckResult) {
	if f.Settlement {
		out.InternalOrdersCount.SetTo(int32(f.OrdersCount)) // at most a company's orders
	}
	out.InternalOrders = make([]gen.CloseCheckInternalOrder, len(f.Orders))
	for i, o := range f.Orders {
		out.InternalOrders[i] = gen.CloseCheckInternalOrder{InternalOrderID: o.ID, InternalOrderCode: o.Code, InternalOrderName: o.Name,
			Unsettled: gen.Money{Amount: o.Unsettled, Currency: o.Currency}}
	}
}
